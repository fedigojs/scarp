package remote

import (
	"context"
	"errors"
	"fmt"
	"os"
	"regexp"
	"strings"
	"sync"
	"time"

	"scarp/internal/applog"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/zalando/go-keyring"
)

// Host sign-in methods.
const (
	AuthKey      = "key"
	AuthPassword = "password"
)

// EventAuthPrompt asks the frontend to show a sign-in prompt (AuthPrompt); EventAuthPromptDone
// tells it the prompt was answered or given up (payload: prompt id).
const (
	EventAuthPrompt     = "remote:auth-prompt"
	EventAuthPromptDone = "remote:auth-prompt-done"
)

const sshKeyringService = "Scarp SSH"

// HostAuth is how Scarp signs in to one SSH host.
type HostAuth struct {
	Mode             string `json:"mode"`             // key | password
	SavePassword     bool   `json:"savePassword"`     // keep the password in the OS keychain
	HasSavedPassword bool   `json:"hasSavedPassword"` // read-only: a password is in the keychain
}

// HostAuthConfig is the part of HostAuth kept in remote-projects.json (never the password).
type HostAuthConfig struct {
	Mode         string `json:"mode"`
	SavePassword bool   `json:"savePassword"`
}

// AuthPrompt is one question ssh asks while signing in.
type AuthPrompt struct {
	ID     string `json:"id"`
	Alias  string `json:"alias"`
	Prompt string `json:"prompt"`
	// Kind: "password" (this host's password, can be saved), "secret" (any other hidden
	// answer: key passphrase, one-time code, a jump host's password), "confirm" (yes/no,
	// such as trusting a new host key).
	Kind        string `json:"kind"`
	CanRemember bool   `json:"canRemember"`
	Remember    bool   `json:"remember"` // initial state of the "Save in Keychain" box
	// Retry is set when the saved password was just rejected by the server.
	Retry bool `json:"retry"`
}

type authReply struct {
	answer    string
	remember  bool
	cancelled bool
}

// secretKeyring is the OS keychain; swapped in tests.
type secretKeyring interface {
	Get(alias string) (string, error)
	Set(alias, password string) error
	Delete(alias string) error
}

type osSSHKeyring struct{}

func (osSSHKeyring) Get(a string) (string, error) { return keyring.Get(sshKeyringService, a) }
func (osSSHKeyring) Set(a, p string) error        { return keyring.Set(sshKeyringService, a, p) }
func (osSSHKeyring) Delete(a string) error {
	if err := keyring.Delete(sshKeyringService, a); err != nil && !errors.Is(err, keyring.ErrNotFound) {
		return err
	}
	return nil
}

// errAuthCancelled is returned when the person closed a sign-in prompt.
var errAuthCancelled = errors.New("SSH sign-in cancelled")

func normalizeAuthMode(m string) string {
	if strings.EqualFold(strings.TrimSpace(m), AuthPassword) {
		return AuthPassword
	}
	return AuthKey
}

func (s *Service) keyring() secretKeyring {
	if s.secrets != nil {
		return s.secrets
	}
	return osSSHKeyring{}
}

func (s *Service) authConfigFor(alias string) HostAuthConfig {
	s.mu.Lock()
	defer s.mu.Unlock()
	cfg := s.loadRemoteStateLocked().AuthByHost[alias]
	cfg.Mode = normalizeAuthMode(cfg.Mode)
	return cfg
}

// GetHostAuth returns how Scarp signs in to alias and whether a password is saved for it.
func (s *Service) GetHostAuth(alias string) (*HostAuth, error) {
	if !isValidHostAlias(alias) {
		return nil, fmt.Errorf("invalid SSH host alias %q", alias)
	}
	cfg := s.authConfigFor(alias)
	out := &HostAuth{Mode: cfg.Mode, SavePassword: cfg.SavePassword}
	if cfg.Mode == AuthPassword && cfg.SavePassword {
		if pw, err := s.keyring().Get(alias); err == nil && pw != "" {
			out.HasSavedPassword = true
		}
	}
	return out, nil
}

// SetHostAuth saves how Scarp signs in to alias. originalAlias is the host's previous alias
// when it was renamed: its saved password moves to the new alias. An empty password keeps the
// saved one. Choosing key sign-in or turning saving off removes the saved password.
func (s *Service) SetHostAuth(alias, originalAlias, mode string, savePassword bool, password string) error {
	alias = strings.TrimSpace(alias)
	originalAlias = strings.TrimSpace(originalAlias)
	if !isValidHostAlias(alias) {
		return fmt.Errorf("invalid SSH host alias %q", alias)
	}
	mode = normalizeAuthMode(mode)
	kr := s.keyring()

	if originalAlias != "" && originalAlias != alias && isValidHostAlias(originalAlias) {
		if err := s.moveHostAuth(originalAlias, alias); err != nil {
			return err
		}
	}
	prev := s.authConfigFor(alias)

	if mode == AuthPassword && savePassword && password != "" {
		if err := kr.Set(alias, password); err != nil {
			return fmt.Errorf("save password in Keychain: %w", err)
		}
	}
	// Only touch the keychain when a password may be there: key hosts never had one, and on
	// macOS every keychain call can cost the person a permission prompt.
	if prev.Mode == AuthPassword && (mode == AuthKey || !savePassword) {
		if err := kr.Delete(alias); err != nil {
			return fmt.Errorf("remove password from Keychain: %w", err)
		}
	}

	s.mu.Lock()
	st := s.loadRemoteStateLocked()
	if mode == AuthKey {
		delete(st.AuthByHost, alias)
	} else {
		st.AuthByHost[alias] = HostAuthConfig{Mode: mode, SavePassword: savePassword}
	}
	err := s.saveRemoteStateLocked(st)
	delete(s.rejectedPassword, alias)
	s.mu.Unlock()
	return err
}

// moveHostAuth carries the sign-in settings and saved password of a renamed host over.
func (s *Service) moveHostAuth(from, to string) error {
	if s.authConfigFor(from).Mode != AuthPassword {
		return nil
	}
	kr := s.keyring()
	if pw, err := kr.Get(from); err == nil && pw != "" {
		if err := kr.Set(to, pw); err != nil {
			return fmt.Errorf("move password in Keychain: %w", err)
		}
	}
	if err := kr.Delete(from); err != nil {
		return fmt.Errorf("remove old password from Keychain: %w", err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	st := s.loadRemoteStateLocked()
	st.AuthByHost[to] = st.AuthByHost[from]
	delete(st.AuthByHost, from)
	delete(s.rejectedPassword, from)
	return s.saveRemoteStateLocked(st)
}

// forgetHostAuth drops the sign-in settings and saved password of a removed host.
func (s *Service) forgetHostAuth(alias string) {
	if s.authConfigFor(alias).Mode != AuthPassword {
		return
	}
	if err := s.keyring().Delete(alias); err != nil {
		// The host is gone from the config either way; do not fail the removal over this.
		applog.Warn("remote", "remove SSH password from keychain failed", "host", alias, "err", err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	st := s.loadRemoteStateLocked()
	delete(st.AuthByHost, alias)
	delete(s.rejectedPassword, alias)
	if err := s.saveRemoteStateLocked(st); err != nil {
		applog.Warn("remote", "save remote state failed", "err", err)
	}
}

// lookupHost returns alias's entry from the ssh config (just the alias when it has none).
func (s *Service) lookupHost(alias string) SSHHost {
	if raw, err := os.ReadFile(s.sshConfigPath()); err == nil {
		for _, h := range parseSSHConfig(string(raw)) {
			if h.Alias == alias {
				return h
			}
		}
	}
	return SSHHost{Alias: alias}
}

// userAtHostRe finds "user@host" in ssh prompts: "user@host's password: " (password auth)
// and "(user@host) Password: " (keyboard-interactive, OpenSSH 8.0+).
var userAtHostRe = regexp.MustCompile(`([^\s()@']+)@([^\s()']+?)(?:'s\b|\))`)

// isTargetPasswordPrompt reports whether prompt asks for host's own login password (and not,
// say, a jump host's password, a key passphrase or a one-time code).
func isTargetPasswordPrompt(prompt string, host SSHHost) bool {
	l := strings.ToLower(prompt)
	if !strings.Contains(l, "password") || strings.Contains(l, "passphrase") {
		return false
	}
	m := userAtHostRe.FindStringSubmatch(prompt)
	if m == nil {
		// A bare "Password:" could come from the jump host as well.
		return strings.TrimSpace(host.ProxyJump) == ""
	}
	name := strings.TrimSpace(host.HostName)
	if name == "" {
		name = host.Alias
	}
	hostOK := strings.EqualFold(m[2], name) || strings.EqualFold(m[2], host.Alias)
	userOK := strings.TrimSpace(host.User) == "" || m[1] == strings.TrimSpace(host.User)
	return hostOK && userOK
}

func classifyPrompt(prompt string) string {
	if strings.Contains(strings.ToLower(prompt), "(yes/no") {
		return "confirm"
	}
	return "secret"
}

// connectAuth answers the prompts of one ControlMaster start.
type connectAuth struct {
	s     *Service
	alias string
	host  SSHHost
	cfg   HostAuthConfig

	mu        sync.Mutex
	usedSaved bool   // the saved password was sent
	typed     string // a password the person typed for this host
	remember  bool   // ...and asked to keep
	cancelled bool
}

func (s *Service) newConnectAuth(alias string) *connectAuth {
	return &connectAuth{s: s, alias: alias, host: s.lookupHost(alias), cfg: s.authConfigFor(alias)}
}

func (c *connectAuth) answer(ctx context.Context, prompt string) (string, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.cancelled {
		return "", false
	}
	if c.cfg.Mode == AuthPassword && isTargetPasswordPrompt(prompt, c.host) {
		rejected := c.s.passwordRejected(c.alias)
		if c.cfg.SavePassword && !c.usedSaved && !rejected {
			if pw, err := c.s.keyring().Get(c.alias); err == nil && pw != "" {
				c.usedSaved = true
				return pw, true
			}
		}
		r := c.s.askUser(ctx, AuthPrompt{
			Alias: c.alias, Prompt: prompt, Kind: "password",
			CanRemember: true, Remember: c.cfg.SavePassword, Retry: rejected || c.usedSaved,
		})
		if r.cancelled {
			c.cancelled = true
			return "", false
		}
		c.typed, c.remember = r.answer, r.remember
		return r.answer, true
	}
	r := c.s.askUser(ctx, AuthPrompt{Alias: c.alias, Prompt: prompt, Kind: classifyPrompt(prompt)})
	if r.cancelled {
		c.cancelled = true
		return "", false
	}
	return r.answer, true
}

// finish records the outcome of the sign-in and returns the error to report instead of ssh's
// own message, if any: a typed password the person asked to keep is
// saved only once the server accepted it, and a saved password the server rejected is not
// sent again (a retry loop would trip fail2ban) until the person types a new one.
func (c *connectAuth) finish(runErr error, sshLog string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if runErr == nil {
		c.s.setPasswordRejected(c.alias, false)
		if c.typed != "" && c.remember {
			if err := c.s.keyring().Set(c.alias, c.typed); err != nil {
				// Connected all the same; it will just be asked again next time.
				applog.Warn("remote", "save SSH password in keychain failed", "host", c.alias, "err", err)
			} else {
				c.s.setSavePassword(c.alias, true)
			}
		} else if c.typed != "" && c.cfg.SavePassword {
			// The person unticked "Save in Keychain": forget the old one too.
			_ = c.s.keyring().Delete(c.alias)
			c.s.setSavePassword(c.alias, false)
		}
		return nil
	}
	if c.cancelled {
		return errAuthCancelled
	}
	if c.usedSaved && c.typed == "" && strings.Contains(sshLog, "Permission denied") {
		c.s.setPasswordRejected(c.alias, true)
		return fmt.Errorf("%s rejected the saved password. Connect again to enter the new one", c.alias)
	}
	return nil
}

func (s *Service) passwordRejected(alias string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.rejectedPassword[alias]
}

func (s *Service) setPasswordRejected(alias string, v bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if v {
		s.rejectedPassword[alias] = true
	} else {
		delete(s.rejectedPassword, alias)
	}
}

func (s *Service) setSavePassword(alias string, save bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := s.loadRemoteStateLocked()
	cfg, ok := st.AuthByHost[alias]
	if !ok || cfg.SavePassword == save {
		return
	}
	cfg.SavePassword = save
	st.AuthByHost[alias] = cfg
	_ = s.saveRemoteStateLocked(st)
}

// askUser shows a sign-in prompt and waits for the answer.
func (s *Service) askUser(ctx context.Context, p AuthPrompt) authReply {
	p.ID = randomHex(8)
	ch := make(chan authReply, 1)
	s.mu.Lock()
	s.prompts[p.ID] = ch
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		delete(s.prompts, p.ID)
		s.mu.Unlock()
		s.emitAuth(EventAuthPromptDone, p.ID)
	}()
	s.emitAuth(EventAuthPrompt, p)

	timer := time.NewTimer(askpassAnswerTimeout)
	defer timer.Stop()
	select {
	case r := <-ch:
		return r
	case <-ctx.Done():
	case <-timer.C:
	}
	return authReply{cancelled: true}
}

// AnswerAuthPrompt delivers the person's answer to a sign-in prompt.
func (s *Service) AnswerAuthPrompt(id string, answer string, remember bool, cancelled bool) error {
	s.mu.Lock()
	ch, ok := s.prompts[id]
	delete(s.prompts, id)
	s.mu.Unlock()
	if !ok {
		return errors.New("this sign-in prompt has expired")
	}
	ch <- authReply{answer: answer, remember: remember, cancelled: cancelled}
	return nil
}

func (s *Service) emitAuth(name string, payload any) {
	if s.authEmit != nil {
		s.authEmit(name, payload)
		return
	}
	if app := application.Get(); app != nil {
		app.Event.Emit(name, payload)
	}
}

// TerminalSSHArgs signs in to alias (asking for a password if needed) and returns the ssh
// options an interactive terminal needs to reuse that connection, so the password is not asked
// a second time. Put them before the alias.
func (s *Service) TerminalSSHArgs(alias string) ([]string, error) {
	if !isValidHostAlias(alias) {
		return nil, fmt.Errorf("invalid SSH host alias %q", alias)
	}
	if err := s.ensureControlMaster(context.Background(), alias); err != nil {
		return nil, err
	}
	args := []string{"-o", "ControlMaster=no", "-o", "ControlPath=" + s.controlPath(alias)}
	if s.sshConfig != "" {
		args = append(args, "-F", s.sshConfig)
	}
	return args, nil
}
