package database

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"os/user"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/agent"
	"golang.org/x/crypto/ssh/knownhosts"
)

// sshTarget is an SSH tunnel with ~/.ssh/config applied.
type sshTarget struct {
	alias    string // what the user typed
	host     string
	port     int
	user     string
	auth     string
	keyFiles []string
	secret   string
}

// sshConfigEntry is the subset of ~/.ssh/config Scarp understands.
type sshConfigEntry struct {
	HostName      string
	User          string
	Port          int
	IdentityFiles []string
}

// readSSHConfig returns the settings ~/.ssh/config gives an alias. First value wins, as in
// OpenSSH. Include, Match and ProxyJump are not supported.
func readSSHConfig(file, alias string) sshConfigEntry {
	var e sshConfigEntry
	f, err := os.Open(file)
	if err != nil {
		return e
	}
	defer f.Close()
	matching := true // settings before the first Host line apply to every host
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, val, ok := strings.Cut(line, " ")
		if !ok {
			key, val, ok = strings.Cut(line, "=")
			if !ok {
				continue
			}
		}
		key = strings.ToLower(strings.TrimSpace(strings.TrimSuffix(key, "=")))
		val = strings.Trim(strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(val), "=")), `"`)
		switch key {
		case "host":
			matching = hostMatches(alias, strings.Fields(val))
		case "match":
			matching = false
		case "hostname":
			if matching && e.HostName == "" {
				e.HostName = val
			}
		case "user":
			if matching && e.User == "" {
				e.User = val
			}
		case "port":
			if matching && e.Port == 0 {
				e.Port, _ = strconv.Atoi(val)
			}
		case "identityfile":
			if matching {
				e.IdentityFiles = append(e.IdentityFiles, val)
			}
		}
	}
	return e
}

func hostMatches(alias string, patterns []string) bool {
	matched := false
	for _, p := range patterns {
		neg := strings.HasPrefix(p, "!")
		p = strings.TrimPrefix(p, "!")
		if ok, _ := path.Match(p, alias); ok {
			if neg {
				return false
			}
			matched = true
		}
	}
	return matched
}

func resolveSSH(t SSHTunnel, secret string) sshTarget {
	home, _ := os.UserHomeDir()
	cfg := readSSHConfig(filepath.Join(home, ".ssh", "config"), t.Host)
	r := sshTarget{alias: t.Host, host: t.Host, port: t.Port, user: t.User, auth: t.Auth, secret: secret}
	if cfg.HostName != "" {
		r.host = strings.ReplaceAll(cfg.HostName, "%h", t.Host)
	}
	if r.port == 0 {
		r.port = cfg.Port
	}
	if r.port == 0 {
		r.port = 22
	}
	if r.user == "" {
		r.user = cfg.User
	}
	if r.user == "" {
		if u, err := user.Current(); err == nil {
			r.user = u.Username
		}
	}
	if t.KeyFile != "" {
		r.keyFiles = []string{expandHome(t.KeyFile)}
	} else {
		for _, f := range cfg.IdentityFiles {
			r.keyFiles = append(r.keyFiles, expandHome(f))
		}
		if len(r.keyFiles) == 0 {
			for _, n := range []string{"id_ed25519", "id_ecdsa", "id_rsa"} {
				r.keyFiles = append(r.keyFiles, filepath.Join(home, ".ssh", n))
			}
		}
	}
	return r
}

func (r sshTarget) addr() string { return net.JoinHostPort(r.host, strconv.Itoa(r.port)) }

func (r sshTarget) authMethods() ([]ssh.AuthMethod, func(), error) {
	switch r.auth {
	case SSHAuthPassword:
		if r.secret == "" {
			return nil, nil, errors.New("enter the SSH password")
		}
		pw := r.secret
		return []ssh.AuthMethod{
			ssh.Password(pw),
			ssh.KeyboardInteractive(func(_, _ string, qs []string, _ []bool) ([]string, error) {
				ans := make([]string, len(qs))
				for i := range ans {
					ans[i] = pw
				}
				return ans, nil
			}),
		}, func() {}, nil
	case SSHAuthKey:
		var lastErr error
		for _, f := range r.keyFiles {
			b, err := os.ReadFile(f)
			if err != nil {
				lastErr = fmt.Errorf("SSH key %s: %w", f, err)
				continue
			}
			signer, err := ssh.ParsePrivateKey(b)
			var missing *ssh.PassphraseMissingError
			if errors.As(err, &missing) {
				if r.secret == "" {
					return nil, nil, fmt.Errorf("the SSH key %s is encrypted: enter its passphrase", f)
				}
				signer, err = ssh.ParsePrivateKeyWithPassphrase(b, []byte(r.secret))
			}
			if err != nil {
				return nil, nil, fmt.Errorf("SSH key %s: %w", f, err)
			}
			return []ssh.AuthMethod{ssh.PublicKeys(signer)}, func() {}, nil
		}
		if lastErr == nil {
			lastErr = errors.New("choose an SSH private key")
		}
		return nil, nil, lastErr
	default: // agent
		sock := os.Getenv("SSH_AUTH_SOCK")
		if sock == "" {
			return nil, nil, errors.New("ssh-agent is not available (SSH_AUTH_SOCK is not set): use a key file instead")
		}
		conn, err := net.Dial("unix", sock) //nolint:gosec // SSH_AUTH_SOCK is the user's own agent socket
		if err != nil {
			return nil, nil, fmt.Errorf("ssh-agent: %w", err)
		}
		return []ssh.AuthMethod{ssh.PublicKeysCallback(agent.NewClient(conn).Signers)}, func() { _ = conn.Close() }, nil
	}
}

// hostKeys verifies SSH host keys against ~/.ssh/known_hosts and Scarp's own known_hosts.
// A host seen for the first time is trusted and remembered in Scarp's file (like OpenSSH's
// StrictHostKeyChecking=accept-new); a changed key is refused.
type hostKeys struct {
	scarpFile string
	mu        sync.Mutex
	added     string // fingerprint of a key added during this connect
}

func newHostKeys(configDir string) *hostKeys {
	return &hostKeys{scarpFile: filepath.Join(configDir, "known_hosts")}
}

func (h *hostKeys) callback(hostname string, remote net.Addr, key ssh.PublicKey) error {
	home, _ := os.UserHomeDir()
	var files []string
	for _, f := range []string{filepath.Join(home, ".ssh", "known_hosts"), h.scarpFile} {
		if _, err := os.Stat(f); err == nil {
			files = append(files, f)
		}
	}
	if len(files) > 0 {
		cb, err := knownhosts.New(files...)
		if err != nil {
			return fmt.Errorf("known_hosts: %w", err)
		}
		err = cb(hostname, remote, key)
		if err == nil {
			return nil
		}
		var kerr *knownhosts.KeyError
		if !errors.As(err, &kerr) {
			return err
		}
		if len(kerr.Want) > 0 {
			return fmt.Errorf("the SSH host key of %s has CHANGED (now %s). Someone may be intercepting the connection. "+
				"If the server was really reinstalled, remove its old line from %s", hostname, ssh.FingerprintSHA256(key), kerr.Want[0].Filename)
		}
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if err := os.MkdirAll(filepath.Dir(h.scarpFile), 0o700); err != nil {
		return err
	}
	f, err := os.OpenFile(h.scarpFile, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	if _, err := f.WriteString(knownhosts.Line([]string{knownhosts.Normalize(hostname)}, key) + "\n"); err != nil {
		return err
	}
	h.added = ssh.FingerprintSHA256(key)
	return nil
}

// sshTunnel dials database connections through an SSH client, reconnecting it when the
// link drops.
type sshTunnel struct {
	target  sshTarget
	keys    *hostKeys
	timeout time.Duration

	mu     sync.Mutex
	client *ssh.Client
	closed bool
}

func newSSHTunnel(t sshTarget, keys *hostKeys, timeout time.Duration) *sshTunnel {
	return &sshTunnel{target: t, keys: keys, timeout: timeout}
}

func (t *sshTunnel) get(ctx context.Context) (*ssh.Client, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.closed {
		return nil, errors.New("SSH tunnel closed")
	}
	if t.client != nil {
		return t.client, nil
	}
	auth, done, err := t.target.authMethods()
	if err != nil {
		return nil, err
	}
	defer done()
	cfg := &ssh.ClientConfig{
		User:            t.target.user,
		Auth:            auth,
		HostKeyCallback: t.keys.callback,
		Timeout:         t.timeout,
	}
	d := net.Dialer{Timeout: t.timeout}
	raw, err := d.DialContext(ctx, "tcp", t.target.addr())
	if err != nil {
		return nil, fmt.Errorf("SSH %s: %w", t.target.addr(), err)
	}
	deadline := time.Now().Add(t.timeout)
	if dl, ok := ctx.Deadline(); ok && dl.Before(deadline) {
		deadline = dl
	}
	_ = raw.SetDeadline(deadline)
	conn, chans, reqs, err := ssh.NewClientConn(raw, t.target.addr(), cfg)
	if err != nil {
		_ = raw.Close()
		return nil, fmt.Errorf("SSH %s@%s: %w", t.target.user, t.target.addr(), err)
	}
	_ = raw.SetDeadline(time.Time{})
	c := ssh.NewClient(conn, chans, reqs)
	t.client = c
	go t.keepAlive(c)
	return c, nil
}

func (t *sshTunnel) keepAlive(c *ssh.Client) {
	tick := time.NewTicker(30 * time.Second)
	defer tick.Stop()
	done := make(chan struct{})
	go func() { _ = c.Wait(); close(done) }()
	for {
		select {
		case <-done:
			t.drop(c)
			return
		case <-tick.C:
			if _, _, err := c.SendRequest("keepalive@openssh.com", true, nil); err != nil {
				_ = c.Close()
			}
		}
	}
}

func (t *sshTunnel) drop(c *ssh.Client) {
	t.mu.Lock()
	if t.client == c {
		t.client = nil
	}
	t.mu.Unlock()
}

// DialContext opens a TCP connection to addr from the SSH host.
func (t *sshTunnel) DialContext(ctx context.Context, _, addr string) (net.Conn, error) {
	c, err := t.get(ctx)
	if err != nil {
		return nil, err
	}
	conn, err := c.DialContext(ctx, "tcp", addr)
	if err == nil {
		return conn, nil
	}
	if ctx.Err() != nil {
		return nil, err
	}
	// The SSH link may have died while idle: reconnect once.
	_ = c.Close()
	t.drop(c)
	if c, err = t.get(ctx); err != nil {
		return nil, err
	}
	conn, err = c.DialContext(ctx, "tcp", addr)
	if err != nil {
		return nil, fmt.Errorf("SSH tunnel to %s: %w", addr, err)
	}
	return conn, nil
}

func (t *sshTunnel) Close() {
	t.mu.Lock()
	t.closed = true
	c := t.client
	t.client = nil
	t.mu.Unlock()
	if c != nil {
		_ = c.Close()
	}
}
