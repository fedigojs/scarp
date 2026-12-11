package terminal

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"

	"scarp/internal/trust"

	"github.com/creack/pty"
	"github.com/wailsapp/wails/v3/pkg/application"
)

const (
	EventData = "terminal:data"
	EventExit = "terminal:exit"
)

// DataEvent carries raw ANSI/UTF-8 terminal output bytes for a PTY session.
type DataEvent struct {
	SessionID string `json:"sessionId"`
	Data      string `json:"data"`
}

// ExitEvent notifies the frontend that a PTY session has terminated.
type ExitEvent struct {
	SessionID string `json:"sessionId"`
	ExitCode  int    `json:"exitCode"` // process exit code (-1 when killed / unknown)
}

// SessionInfo describes a running embedded terminal session.
type SessionInfo struct {
	ID    string `json:"id"`
	Cwd   string `json:"cwd"`
	Shell string `json:"shell"`
}

type ptySession struct {
	info SessionInfo
	ptmx *os.File
	cmd  *exec.Cmd
}

// Service manages embedded PTY shell sessions.
type Service struct {
	mu       sync.Mutex
	sessions map[string]*ptySession
	seq      atomic.Int64
	emitData func(DataEvent)
	emitExit func(ExitEvent)
}

// NewService creates a Terminal Service.
func NewService() *Service {
	return &Service{
		sessions: make(map[string]*ptySession),
	}
}

func (s *Service) setEmitters(onData func(DataEvent), onExit func(ExitEvent)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.emitData = onData
	s.emitExit = onExit
}

func safeLocalCwd(cwd string) string {
	trimmed := strings.TrimSpace(cwd)
	if trimmed != "" && !strings.HasPrefix(trimmed, "ssh://") {
		if info, err := os.Stat(trimmed); err == nil && info.IsDir() {
			return trimmed
		}
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		return home
	}
	return "/"
}

// userShell returns the user's login shell ($SHELL, falling back to zsh/bash/sh).
func userShell() string {
	if shell := os.Getenv("SHELL"); shell != "" {
		return shell
	}
	for _, cand := range []string{"/bin/zsh", "/bin/bash", "/bin/sh"} {
		if _, err := os.Stat(cand); err == nil {
			return cand
		}
	}
	return "/bin/sh"
}

// CreateSession spawns an interactive shell inside cwd with the given initial cols/rows.
func (s *Service) CreateSession(cwd string, cols int, rows int) (*SessionInfo, error) {
	shell := userShell()

	cwd = safeLocalCwd(cwd)
	if cols <= 0 {
		cols = 100
	}
	if rows <= 0 {
		rows = 24
	}

	cmd := exec.Command(shell, "-l")
	cmd.Dir = cwd
	cmd.Env = append(os.Environ(),
		"TERM=xterm-256color",
		"COLORTERM=truecolor",
		"TERM_PROGRAM=scarp",
	)

	ptmx, err := pty.StartWithSize(cmd, &pty.Winsize{
		Rows: uint16(rows),
		Cols: uint16(cols),
	})
	if err != nil {
		return nil, fmt.Errorf("start pty: %w", err)
	}

	id := fmt.Sprintf("term-%d", s.seq.Add(1))
	info := SessionInfo{
		ID:    id,
		Cwd:   cwd,
		Shell: shell,
	}

	sess := &ptySession{
		info: info,
		ptmx: ptmx,
		cmd:  cmd,
	}

	s.mu.Lock()
	s.sessions[id] = sess
	s.mu.Unlock()

	go s.readLoop(sess)

	return &info, nil
}

// CreateCommandSession spawns an interactive PTY for an allowlisted CLI tool ("ssh" or "docker"),
// used for live SSH shells and `docker exec -it` container terminals.
func (s *Service) CreateCommandSession(cwd string, program string, args []string, cols int, rows int) (*SessionInfo, error) {
	if program != "ssh" && program != "docker" {
		return nil, fmt.Errorf("unsupported terminal command %q", program)
	}
	cwd = safeLocalCwd(cwd)
	if cols <= 0 {
		cols = 100
	}
	if rows <= 0 {
		rows = 24
	}

	env := augmentedTermEnv()
	bin := program
	if found, err := lookPathInEnv(program, env); err == nil {
		bin = found
	}

	cmd := exec.Command(bin, args...)
	cmd.Dir = cwd
	cmd.Env = append(env,
		"TERM=xterm-256color",
		"COLORTERM=truecolor",
		"TERM_PROGRAM=scarp",
	)

	ptmx, err := pty.StartWithSize(cmd, &pty.Winsize{
		Rows: uint16(rows),
		Cols: uint16(cols),
	})
	if err != nil {
		return nil, fmt.Errorf("start %s pty: %w", program, err)
	}

	id := fmt.Sprintf("term-%d", s.seq.Add(1))
	info := SessionInfo{
		ID:    id,
		Cwd:   cwd,
		Shell: program,
	}

	sess := &ptySession{
		info: info,
		ptmx: ptmx,
		cmd:  cmd,
	}

	s.mu.Lock()
	s.sessions[id] = sess
	s.mu.Unlock()

	go s.readLoop(sess)

	return &info, nil
}

// CreateRunSession runs a Run Configuration command (`$SHELL -lc <command>`) in a PTY so the
// program gets a real terminal (colors, progress bars, Ctrl+C). env entries override the
// inherited environment. The project must be trusted: Run Configurations can come from the
// repository itself (.scarp/run.json).
func (s *Service) CreateRunSession(cwd string, command string, env map[string]string, cols int, rows int) (*SessionInfo, error) {
	command = strings.TrimSpace(command)
	if command == "" {
		return nil, fmt.Errorf("run configuration has no command")
	}
	if !trust.Shared().IsTrusted(cwd) {
		return nil, fmt.Errorf("project is in Restricted Mode: trust it to run commands")
	}
	cwd = safeLocalCwd(cwd)
	if cols <= 0 {
		cols = 100
	}
	if rows <= 0 {
		rows = 24
	}
	shell := userShell()
	cmd := exec.Command(shell, "-lc", command)
	cmd.Dir = cwd
	cmd.Env = append(augmentedTermEnv(),
		"TERM=xterm-256color",
		"COLORTERM=truecolor",
		"TERM_PROGRAM=scarp",
		"FORCE_COLOR=1",
		"CLICOLOR_FORCE=1",
	)
	for k, v := range env {
		if k = strings.TrimSpace(k); k != "" && !strings.ContainsAny(k, "=\x00") {
			cmd.Env = append(cmd.Env, k+"="+v)
		}
	}

	ptmx, err := pty.StartWithSize(cmd, &pty.Winsize{Rows: uint16(rows), Cols: uint16(cols)})
	if err != nil {
		return nil, fmt.Errorf("start run pty: %w", err)
	}
	id := fmt.Sprintf("term-%d", s.seq.Add(1))
	info := SessionInfo{ID: id, Cwd: cwd, Shell: shell}
	sess := &ptySession{info: info, ptmx: ptmx, cmd: cmd}
	s.mu.Lock()
	s.sessions[id] = sess
	s.mu.Unlock()
	go s.readLoop(sess)
	return &info, nil
}

func augmentedTermEnv() []string {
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

func lookPathInEnv(program string, env []string) (string, error) {
	for _, kv := range env {
		if strings.HasPrefix(kv, "PATH=") {
			for _, dir := range filepath.SplitList(strings.TrimPrefix(kv, "PATH=")) {
				cand := filepath.Join(dir, program)
				if fi, err := os.Stat(cand); err == nil && !fi.IsDir() {
					return cand, nil
				}
			}
		}
	}
	return exec.LookPath(program)
}

// Write sends user keystrokes/input into an active PTY session.
func (s *Service) Write(sessionID string, data string) error {
	s.mu.Lock()
	sess, ok := s.sessions[sessionID]
	s.mu.Unlock()
	if !ok {
		return errors.New("terminal session not found")
	}
	_, err := io.WriteString(sess.ptmx, data)
	return err
}

// Resize updates the PTY window dimensions (called by xterm FitAddon).
func (s *Service) Resize(sessionID string, cols int, rows int) error {
	if cols <= 0 || rows <= 0 {
		return nil
	}
	s.mu.Lock()
	sess, ok := s.sessions[sessionID]
	s.mu.Unlock()
	if !ok {
		return nil
	}
	return pty.Setsize(sess.ptmx, &pty.Winsize{
		Rows: uint16(rows),
		Cols: uint16(cols),
	})
}

// CloseSession terminates a single PTY session cleanly.
func (s *Service) CloseSession(sessionID string) {
	s.mu.Lock()
	sess, ok := s.sessions[sessionID]
	if ok {
		delete(s.sessions, sessionID)
	}
	s.mu.Unlock()

	if ok {
		_ = sess.ptmx.Close()
		if sess.cmd.Process != nil {
			_ = sess.cmd.Process.Kill()
		}
	}
}

// CloseAll terminates all running PTY sessions on app shutdown.
func (s *Service) CloseAll() {
	s.mu.Lock()
	all := make([]*ptySession, 0, len(s.sessions))
	for id, sess := range s.sessions {
		all = append(all, sess)
		delete(s.sessions, id)
	}
	s.mu.Unlock()

	for _, sess := range all {
		_ = sess.ptmx.Close()
		if sess.cmd.Process != nil {
			_ = sess.cmd.Process.Kill()
		}
	}
}

func (s *Service) readLoop(sess *ptySession) {
	buf := make([]byte, 8192)
	var carry []byte
	for {
		n, err := sess.ptmx.Read(buf)
		if n > 0 {
			data := append(carry, buf[:n]...)
			// A read can end in the middle of a multi-byte UTF-8 character (Cyrillic, CJK,
			// emoji, box drawing). Sending it as-is turns both halves into U+FFFD, so keep
			// the incomplete tail for the next read.
			cut := completeUTF8Prefix(data)
			carry = append([]byte(nil), data[cut:]...)
			if cut > 0 {
				s.sendData(DataEvent{SessionID: sess.info.ID, Data: string(data[:cut])})
			}
		}
		if err != nil {
			break
		}
	}
	if len(carry) > 0 {
		s.sendData(DataEvent{SessionID: sess.info.ID, Data: string(carry)})
	}

	exitCode := 0
	if err := sess.cmd.Wait(); err != nil {
		exitCode = -1
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			exitCode = exitErr.ExitCode()
		}
	}
	_ = sess.ptmx.Close()

	s.mu.Lock()
	delete(s.sessions, sess.info.ID)
	s.mu.Unlock()

	s.sendExit(ExitEvent{SessionID: sess.info.ID, ExitCode: exitCode})
}

// completeUTF8Prefix returns the length of the longest prefix of b that does not end inside
// an incomplete UTF-8 sequence. Invalid bytes are not held back (they can never complete).
func completeUTF8Prefix(b []byte) int {
	n := len(b)
	// Look at most 3 bytes back for the start of a multi-byte sequence.
	for i := n - 1; i >= 0 && i >= n-3; i-- {
		c := b[i]
		if c < 0x80 {
			return n // ASCII: everything before is complete
		}
		if c >= 0xC0 { // leading byte
			need := 0
			switch {
			case c >= 0xF0:
				need = 4
			case c >= 0xE0:
				need = 3
			default:
				need = 2
			}
			if n-i < need {
				return i
			}
			return n
		}
		// continuation byte: keep scanning backwards
	}
	return n
}

func (s *Service) sendData(ev DataEvent) {
	s.mu.Lock()
	fn := s.emitData
	s.mu.Unlock()
	if fn != nil {
		fn(ev)
		return
	}
	if app := application.Get(); app != nil {
		app.Event.Emit(EventData, ev)
	}
}

func (s *Service) sendExit(ev ExitEvent) {
	s.mu.Lock()
	fn := s.emitExit
	s.mu.Unlock()
	if fn != nil {
		fn(ev)
		return
	}
	if app := application.Get(); app != nil {
		app.Event.Emit(EventExit, ev)
	}
}

// SessionProc describes a live PTY session process for resource diagnostics.
type SessionProc struct {
	ID    string
	Shell string
	Cwd   string
	PID   int
}

// SnapshotRunningSessions returns PIDs and metadata for all currently running PTY sessions.
func (s *Service) SnapshotRunningSessions() []SessionProc {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]SessionProc, 0, len(s.sessions))
	for _, sess := range s.sessions {
		if sess == nil || sess.cmd == nil || sess.cmd.Process == nil {
			continue
		}
		out = append(out, SessionProc{
			ID:    sess.info.ID,
			Shell: sess.info.Shell,
			Cwd:   sess.info.Cwd,
			PID:   sess.cmd.Process.Pid,
		})
	}
	return out
}
