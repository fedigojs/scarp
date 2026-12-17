package remote

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha1"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

// SSHHost represents one concrete `Host` entry parsed from ~/.ssh/config.
type SSHHost struct {
	Alias        string `json:"alias"`
	HostName     string `json:"hostName"`
	User         string `json:"user"`
	Port         int    `json:"port"`
	IdentityFile string `json:"identityFile"`
	ProxyJump    string `json:"proxyJump"`
	ForwardAgent bool   `json:"forwardAgent"`
	Connected    bool   `json:"connected"`
}

// HostConnectionInfo summarizes a live SSH connection probe.
type HostConnectionInfo struct {
	Alias     string `json:"alias"`
	Connected bool   `json:"connected"`
	Hostname  string `json:"hostname"`
	OSInfo    string `json:"osInfo"`
	HomeDir   string `json:"homeDir"`
	HasDocker bool   `json:"hasDocker"`
	LatencyMs int64  `json:"latencyMs"`
}

// Service manages ~/.ssh/config hosts, multiplexed SSH connections, remote files, and local/remote Docker.
type Service struct {
	mu           sync.Mutex
	sshConfig    string // optional override for tests; defaults to ~/.ssh/config
	ctlDir       string
	ctlMu        sync.Mutex
	ctlLocks     map[string]*sync.Mutex // per-alias: a sign-in waiting for a password must not block other hosts
	connected    map[string]*HostConnectionInfo
	logStreams   map[string]context.CancelFunc
	logEmit      func(DockerLogEvent)
	helperMu     sync.Mutex
	helpers      map[string]*hostHelper
	helperEmit   func(HelperStatus)
	fsChangeEmit func(RemoteFSChangeEvent)

	secrets          secretKeyring             // nil = OS keychain
	rejectedPassword map[string]bool           // alias -> saved password was refused by the server
	prompts          map[string]chan authReply // open sign-in prompts by id
	authEmit         func(name string, payload any)
}

// NewService constructs a Remote Service.
func NewService() *Service {
	ctlDir := filepath.Join(os.TempDir(), "scarp-ssh-ctl")
	_ = os.MkdirAll(ctlDir, 0o700)
	return &Service{
		ctlDir:     ctlDir,
		connected:  make(map[string]*HostConnectionInfo),
		logStreams: make(map[string]context.CancelFunc),
		helpers:    make(map[string]*hostHelper),
		ctlLocks:   make(map[string]*sync.Mutex),

		rejectedPassword: make(map[string]bool),
		prompts:          make(map[string]chan authReply),
	}
}

func (s *Service) sshConfigPath() string {
	if s.sshConfig != "" {
		return s.sshConfig
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".ssh", "config")
}

// GetSSHConfigPath returns the absolute path to ~/.ssh/config so the user can open it directly in the editor.
func (s *Service) GetSSHConfigPath() string {
	return s.sshConfigPath()
}

// ReadSSHConfig reads the raw contents of ~/.ssh/config (returns empty string if it doesn't exist yet).
func (s *Service) ReadSSHConfig() (string, error) {
	p := s.sshConfigPath()
	if p == "" {
		return "", errors.New("cannot resolve ~/.ssh/config")
	}
	data, err := os.ReadFile(p)
	if err != nil {
		if os.IsNotExist(err) {
			return "", nil
		}
		return "", err
	}
	return string(data), nil
}

// WriteSSHConfig saves updated raw contents to ~/.ssh/config with 0600 permissions.
func (s *Service) WriteSSHConfig(content string) error {
	p := s.sshConfigPath()
	if p == "" {
		return errors.New("cannot resolve ~/.ssh/config")
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return err
	}
	return os.WriteFile(p, []byte(content), 0o600)
}

// ListSSHHosts parses ~/.ssh/config and returns all named (non-wildcard) hosts with their live connection status.
func (s *Service) ListSSHHosts() ([]SSHHost, error) {
	p := s.sshConfigPath()
	data, err := os.ReadFile(p)
	if err != nil {
		if os.IsNotExist(err) {
			return []SSHHost{}, nil
		}
		return nil, err
	}

	hosts := parseSSHConfig(string(data))
	s.mu.Lock()
	for i := range hosts {
		if info, ok := s.connected[hosts[i].Alias]; ok && info.Connected {
			hosts[i].Connected = true
		}
	}
	s.mu.Unlock()
	return hosts, nil
}

func parseSSHConfig(content string) []SSHHost {
	var hosts []SSHHost
	var cur *SSHHost

	flush := func() {
		if cur != nil && cur.Alias != "" {
			if cur.Port == 0 {
				cur.Port = 22
			}
			hosts = append(hosts, *cur)
		}
		cur = nil
	}

	scanner := bufio.NewScanner(strings.NewReader(content))
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, val := splitSSHDirective(line)
		if key == "" {
			continue
		}
		switch strings.ToLower(key) {
		case "host":
			flush()
			// Take the first non-wildcard pattern in `Host foo bar`
			fields := strings.Fields(val)
			alias := ""
			for _, f := range fields {
				if !strings.ContainsAny(f, "*?!") {
					alias = f
					break
				}
			}
			if alias != "" {
				cur = &SSHHost{Alias: alias, Port: 22}
			}
		case "match":
			flush()
		default:
			if cur == nil {
				continue
			}
			switch strings.ToLower(key) {
			case "hostname":
				cur.HostName = val
			case "user":
				cur.User = val
			case "port":
				if p, err := strconv.Atoi(val); err == nil && p > 0 && p <= 65535 {
					cur.Port = p
				}
			case "identityfile":
				cur.IdentityFile = val
			case "proxyjump":
				cur.ProxyJump = val
			case "forwardagent":
				cur.ForwardAgent = strings.EqualFold(val, "yes")
			}
		}
	}
	flush()
	return hosts
}

func splitSSHDirective(line string) (string, string) {
	// Handles both `Key Value` and `Key=Value`
	idx := strings.IndexAny(line, " \t=")
	if idx == -1 {
		return line, ""
	}
	key := strings.TrimSpace(line[:idx])
	val := strings.TrimSpace(line[idx+1:])
	val = strings.TrimLeft(val, "= \t")
	// Strip inline comments only if preceded by space and not inside quotes
	if !strings.HasPrefix(val, `"`) {
		if c := strings.Index(val, " #"); c != -1 {
			val = strings.TrimSpace(val[:c])
		}
	}
	val = strings.Trim(val, `"`)
	return key, val
}

func isValidHostAlias(alias string) bool {
	if alias == "" || len(alias) > 128 {
		return false
	}
	for _, r := range alias {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' || r == '.' {
			continue
		}
		return false
	}
	return true
}

func formatHostBlock(h SSHHost) string {
	var b strings.Builder
	b.WriteString("Host " + h.Alias + "\n")
	if strings.TrimSpace(h.HostName) != "" {
		b.WriteString("    HostName " + strings.TrimSpace(h.HostName) + "\n")
	}
	if strings.TrimSpace(h.User) != "" {
		b.WriteString("    User " + strings.TrimSpace(h.User) + "\n")
	}
	if h.Port > 0 && h.Port != 22 {
		b.WriteString(fmt.Sprintf("    Port %d\n", h.Port))
	}
	if strings.TrimSpace(h.IdentityFile) != "" {
		b.WriteString("    IdentityFile " + strings.TrimSpace(h.IdentityFile) + "\n")
	}
	if strings.TrimSpace(h.ProxyJump) != "" {
		b.WriteString("    ProxyJump " + strings.TrimSpace(h.ProxyJump) + "\n")
	}
	if h.ForwardAgent {
		b.WriteString("    ForwardAgent yes\n")
	}
	return b.String()
}

// SaveSSHHost adds a new Host block or updates an existing Host block in ~/.ssh/config,
// preserving all other blocks, comments, and global rules intact.
func (s *Service) SaveSSHHost(host SSHHost, originalAlias string) error {
	host.Alias = strings.TrimSpace(host.Alias)
	if !isValidHostAlias(host.Alias) {
		return errors.New("host alias must contain only letters, digits, '.', '-', or '_'")
	}
	if strings.TrimSpace(host.HostName) == "" {
		return errors.New("HostName (IP or domain) is required")
	}

	p := s.sshConfigPath()
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return err
	}
	existing := ""
	if raw, err := os.ReadFile(p); err == nil {
		existing = string(raw)
	}

	targetAlias := strings.TrimSpace(originalAlias)
	if targetAlias == "" {
		targetAlias = host.Alias
	}

	updated, replaced := replaceOrDeleteHostBlock(existing, targetAlias, formatHostBlock(host))
	if !replaced {
		if updated != "" && !strings.HasSuffix(updated, "\n") {
			updated += "\n"
		}
		if updated != "" && !strings.HasSuffix(updated, "\n\n") {
			updated += "\n"
		}
		updated += formatHostBlock(host)
	}

	return os.WriteFile(p, []byte(updated), 0o600)
}

// DeleteSSHHost removes the named Host block from ~/.ssh/config.
func (s *Service) DeleteSSHHost(alias string) error {
	alias = strings.TrimSpace(alias)
	if !isValidHostAlias(alias) {
		return errors.New("invalid host alias")
	}
	_ = s.DisconnectHost(alias)

	p := s.sshConfigPath()
	raw, err := os.ReadFile(p)
	if err != nil {
		return err
	}
	updated, replaced := replaceOrDeleteHostBlock(string(raw), alias, "")
	if !replaced {
		return fmt.Errorf("host %q not found in %s", alias, p)
	}
	if err := os.WriteFile(p, []byte(updated), 0o600); err != nil {
		return err
	}
	s.forgetHostAuth(alias)
	return nil
}

func replaceOrDeleteHostBlock(content, targetAlias, replacement string) (string, bool) {
	lines := strings.Split(content, "\n")
	var out []string
	skipping := false
	replaced := false

	for i, rawLine := range lines {
		trimmed := strings.TrimSpace(rawLine)
		if trimmed != "" && !strings.HasPrefix(trimmed, "#") {
			key, val := splitSSHDirective(trimmed)
			lkey := strings.ToLower(key)
			if lkey == "host" || lkey == "match" {
				if skipping {
					skipping = false
				}
				if lkey == "host" {
					fields := strings.Fields(val)
					matched := false
					for _, f := range fields {
						if f == targetAlias {
							matched = true
							break
						}
					}
					if matched && len(fields) == 1 {
						skipping = true
						replaced = true
						if replacement != "" {
							repLines := strings.Split(strings.TrimRight(replacement, "\n"), "\n")
							out = append(out, repLines...)
						}
						continue
					}
				}
			}
		}
		if skipping {
			// Skip trailing blank line after deleted block
			if trimmed == "" && i+1 < len(lines) && strings.HasPrefix(strings.ToLower(strings.TrimSpace(lines[i+1])), "host ") {
				skipping = false
				if replacement != "" {
					out = append(out, "")
				}
				continue
			}
			continue
		}
		out = append(out, rawLine)
	}

	res := strings.Join(out, "\n")
	for strings.Contains(res, "\n\n\n") {
		res = strings.ReplaceAll(res, "\n\n\n", "\n\n")
	}
	return res, replaced
}

// ==================== ControlMaster SSH Transport ====================

func (s *Service) controlPath(alias string) string {
	// Keep socket path short (Unix socket sun_path limit is 104 bytes on macOS!).
	sum := sha1.Sum([]byte(alias))
	return filepath.Join(s.ctlDir, "ctl-"+hex.EncodeToString(sum[:8]))
}

func (s *Service) sshBaseArgs(alias string) []string {
	args := []string{
		"-o", "BatchMode=yes",
		"-o", "ConnectTimeout=10",
		"-o", "ServerAliveInterval=30",
		"-o", "ControlMaster=no",
		"-o", "ControlPath=" + s.controlPath(alias),
	}
	if s.sshConfig != "" {
		args = append(args, "-F", s.sshConfig)
	}
	return args
}

// masterStartTimeout bounds one ControlMaster start, including the time the person takes to
// answer a password or host key prompt. It is independent of the caller's command timeout.
const masterStartTimeout = askpassAnswerTimeout + 30*time.Second

func (s *Service) masterLock(alias string) *sync.Mutex {
	s.ctlMu.Lock()
	defer s.ctlMu.Unlock()
	if s.ctlLocks == nil {
		s.ctlLocks = make(map[string]*sync.Mutex)
	}
	lk := s.ctlLocks[alias]
	if lk == nil {
		lk = &sync.Mutex{}
		s.ctlLocks[alias] = lk
	}
	return lk
}

// ensureControlMaster starts a detached background ControlMaster (`ssh -MNf`) with NO Go stdout/stderr pipes
// so exec.Cmd.Run() never hangs waiting on a background ControlPersist daemon to close inherited FDs.
// Only the master signs in: every other ssh call rides its socket. Prompts (password, key
// passphrase, one-time code, new host key) go through Scarp's askpass to the UI.
func (s *Service) ensureControlMaster(ctx context.Context, alias string) error {
	lk := s.masterLock(alias)
	lk.Lock()
	defer lk.Unlock()

	ctl := s.controlPath(alias)
	checkArgs := []string{"-o", "BatchMode=yes", "-o", "ControlPath=" + ctl, "-O", "check"}
	if s.sshConfig != "" {
		checkArgs = append(checkArgs, "-F", s.sshConfig)
	}
	checkArgs = append(checkArgs, alias)
	checkCmd := exec.CommandContext(ctx, "ssh", checkArgs...)
	checkCmd.Env = augmentedRemoteEnv()
	if checkCmd.Run() == nil {
		return nil
	}

	_ = os.Remove(ctl)

	errPath := ""
	if f, err := os.CreateTemp(s.ctlDir, "ssh-err-*.log"); err == nil {
		errPath = f.Name()
		_ = f.Close()
		defer os.Remove(errPath)
	}

	auth := s.newConnectAuth(alias)
	ap, apErr := startAskpass(s.ctlDir, auth.answer)
	batch := "BatchMode=no"
	if apErr != nil {
		batch = "BatchMode=yes" // no way to ask: fail fast as before
	}
	args := []string{
		"-M", "-N", "-f",
		"-o", batch,
		"-o", "ConnectTimeout=10",
		"-o", "ServerAliveInterval=30",
		"-o", "ControlMaster=yes",
		"-o", "ControlPersist=10m",
		"-o", "ControlPath=" + ctl,
		// One try per password: a wrong saved password sent three times in a row is what
		// gets an IP banned by fail2ban.
		"-o", "NumberOfPasswordPrompts=1",
	}
	if auth.cfg.Mode == AuthPassword {
		// Skip keys from the agent: each one counts against the server's MaxAuthTries.
		args = append(args, "-o", "PreferredAuthentications=keyboard-interactive,password")
	}
	if errPath != "" {
		args = append(args, "-E", errPath)
	}
	if s.sshConfig != "" {
		args = append(args, "-F", s.sshConfig)
	}
	args = append(args, alias)

	mctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), masterStartTimeout)
	defer cancel()
	cmd := exec.CommandContext(mctx, "ssh", args...)
	cmd.Env = augmentedRemoteEnv()
	if ap != nil {
		cmd.Env = append(cmd.Env, ap.env()...)
	}
	// Critically keep Stdin/Stdout/Stderr disconnected from Go pipes (os.DevNull).
	cmd.Stdin = nil
	cmd.Stdout = nil
	cmd.Stderr = nil

	runErr := cmd.Run()
	if ap != nil {
		ap.close()
	}
	sshLog := ""
	if errPath != "" {
		if raw, rErr := os.ReadFile(errPath); rErr == nil {
			sshLog = strings.TrimSpace(string(raw))
		}
	}
	if err := auth.finish(runErr, sshLog); err != nil || runErr == nil {
		return err
	}
	if mctx.Err() == context.DeadlineExceeded {
		return errors.New("SSH connection timed out")
	}
	if sshLog != "" {
		return errors.New(sshLog)
	}
	return runErr
}

func (s *Service) runSSH(ctx context.Context, alias string, stdin []byte, remoteCmd string, timeout time.Duration) (string, string, error) {
	if !isValidHostAlias(alias) {
		return "", "", fmt.Errorf("invalid SSH host alias %q", alias)
	}
	// Sign in first: the command's own timeout starts once the connection is up, so time
	// spent typing a password does not count against it.
	if err := s.ensureControlMaster(ctx, alias); err != nil {
		return "", "", err
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	args := append(s.sshBaseArgs(alias), alias, remoteCmd)
	cmd := exec.CommandContext(ctx, "ssh", args...)
	cmd.Env = augmentedRemoteEnv()
	if stdin != nil {
		cmd.Stdin = bytes.NewReader(stdin)
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	err := cmd.Run()
	if err != nil {
		if ctx.Err() == context.DeadlineExceeded {
			return stdout.String(), stderr.String(), errors.New("SSH command timed out")
		}
		errMsg := strings.TrimSpace(stderr.String())
		if errMsg == "" {
			errMsg = strings.TrimSpace(stdout.String())
		}
		if errMsg == "" {
			errMsg = err.Error()
		}
		return stdout.String(), stderr.String(), errors.New(errMsg)
	}
	return stdout.String(), stderr.String(), nil
}

// ConnectHost opens/reuses a ControlMaster SSH session to alias and gathers host metadata + Docker availability.
func (s *Service) ConnectHost(alias string) (*HostConnectionInfo, error) {
	start := time.Now()
	probe := `printf '%s\n%s\n%s\n' "$(hostname)" "$(uname -srm)" "$PWD"; if command -v docker >/dev/null 2>&1; then echo "docker:yes"; else echo "docker:no"; fi`
	out, _, err := s.runSSH(context.Background(), alias, nil, probe, 15*time.Second)
	if err != nil {
		s.mu.Lock()
		delete(s.connected, alias)
		s.mu.Unlock()
		return nil, err
	}

	lines := strings.Split(strings.TrimSpace(out), "\n")
	info := &HostConnectionInfo{
		Alias:     alias,
		Connected: true,
		LatencyMs: time.Since(start).Milliseconds(),
	}
	if len(lines) > 0 {
		info.Hostname = strings.TrimSpace(lines[0])
	}
	if len(lines) > 1 {
		info.OSInfo = strings.TrimSpace(lines[1])
	}
	if len(lines) > 2 {
		info.HomeDir = strings.TrimSpace(lines[2])
	}
	if len(lines) > 3 {
		info.HasDocker = strings.TrimSpace(lines[3]) == "docker:yes"
	}

	s.mu.Lock()
	s.connected[alias] = info
	s.mu.Unlock()
	return info, nil
}

// DisconnectHost closes the ControlMaster socket (and stops any running helper) for alias.
func (s *Service) DisconnectHost(alias string) error {
	if !isValidHostAlias(alias) {
		return nil
	}
	s.stopHostHelper(alias)
	s.mu.Lock()
	delete(s.connected, alias)
	s.mu.Unlock()

	ctl := s.controlPath(alias)
	cmd := exec.Command("ssh", "-S", ctl, "-O", "exit", alias)
	_ = cmd.Run()
	_ = os.Remove(ctl)
	return nil
}

// CloseAll cleans up active Docker log streams, remote helpers, and SSH ControlMaster sockets on shutdown.
func (s *Service) CloseAll() {
	s.closeAllHelpers()
	s.mu.Lock()
	for id, cancel := range s.logStreams {
		cancel()
		delete(s.logStreams, id)
	}
	aliases := make([]string, 0, len(s.connected))
	for a := range s.connected {
		aliases = append(aliases, a)
	}
	s.mu.Unlock()
	for _, a := range aliases {
		_ = s.DisconnectHost(a)
	}
}

// shellQuote wraps s in POSIX single quotes safely so user input can never break out of a remote argument.
func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

func augmentedRemoteEnv() []string {
	env := os.Environ()
	home, _ := os.UserHomeDir()
	extra := strings.Join([]string{
		"/opt/homebrew/bin",
		"/usr/local/bin",
		filepath.Join(home, ".orbstack", "bin"),
		filepath.Join(home, ".docker", "bin"),
		filepath.Join(home, ".local", "bin"),
	}, ":")
	for i, kv := range env {
		if strings.HasPrefix(kv, "PATH=") {
			env[i] = kv + ":" + extra
			return env
		}
	}
	return append(env, "PATH="+extra)
}
