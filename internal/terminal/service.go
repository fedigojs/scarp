package terminal

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"scarp/internal/applog"
	"scarp/internal/trust"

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
	// Seq is the session's output byte count after this chunk (see Attach).
	Seq int64 `json:"seq"`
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
	// Warning is set when the shell chosen in Settings could not be used and the
	// session fell back to the system default.
	Warning string `json:"warning,omitempty"`
}

type ptySession struct {
	info    SessionInfo
	proc    ptyProcess
	program string // executable path, for logs
	kind    string // "shell" | "command" (ssh / docker exec) | "run" (Run Configuration)
	label   string // what to show in "still running" warnings for command/run sessions

	histMu  sync.Mutex
	history outputHistory

	// activity follows the shell integration marks of a shell session (nil for others).
	activity *activityScanner
}

// SessionActivity tells the UI whether closing a session would stop something.
type SessionActivity struct {
	ID        string   `json:"id"`
	Kind      string   `json:"kind"`
	Cwd       string   `json:"cwd"`
	Busy      bool     `json:"busy"`      // a command is running (not just an idle shell prompt)
	Processes []string `json:"processes"` // names of what is running
}

// Grace period between SIGTERM and SIGKILL when stopping a session's processes.
const stopGrace = 3 * time.Second

// Service manages embedded PTY shell sessions.
type Service struct {
	mu       sync.Mutex
	sessions map[string]*ptySession
	seq      atomic.Int64
	emitData func(DataEvent)
	emitExit func(ExitEvent)
	// emitActivity replaces the app event in tests.
	emitActivity func(Activity)
	// shellPref returns the shell chosen in Settings ("" = system default).
	shellPref func() string
	// blocksPref says whether new shells load the command-blocks integration (nil = yes).
	blocksPref func() bool
	integMu    sync.Mutex
	integDir   string // folder with the integration scripts ("" = not written yet)

	// finished keeps the output of ended sessions (see Attach), oldest dropped first.
	finished    map[string]*finishedSession
	finishedSeq int64
	// tags maps a session to the project it belongs to, whichever window shows it.
	tags map[string]SessionTag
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

// CreateSession spawns an interactive shell inside cwd with the given initial cols/rows.
func (s *Service) CreateSession(cwd string, cols int, rows int) (*SessionInfo, error) {
	shell, warning := s.resolveShell()

	cwd = safeLocalCwd(cwd)
	if cols <= 0 {
		cols = 100
	}
	if rows <= 0 {
		rows = 24
	}

	cmd := shellCommand(shell, "")
	cmd.Dir = cwd
	cmd.Env = append(os.Environ(),
		"TERM=xterm-256color",
		"COLORTERM=truecolor",
		"TERM_PROGRAM=scarp",
	)
	s.addShellIntegration(shell, cmd)

	proc, err := startPTY(cmd, cols, rows)
	if err != nil {
		return nil, fmt.Errorf("start pty: %w", err)
	}

	id := fmt.Sprintf("term-%d", s.seq.Add(1))
	info := SessionInfo{
		ID:      id,
		Cwd:     cwd,
		Shell:   shell,
		Warning: warning,
	}

	sess := &ptySession{
		info:     info,
		proc:     proc,
		program:  cmd.Path,
		kind:     "shell",
		activity: &activityScanner{},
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

	proc, err := startPTY(cmd, cols, rows)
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
		info:    info,
		proc:    proc,
		program: cmd.Path,
		kind:    "command",
		label:   strings.TrimSpace(program + " " + strings.Join(args, " ")),
	}

	s.mu.Lock()
	s.sessions[id] = sess
	s.mu.Unlock()

	go s.readLoop(sess)

	return &info, nil
}

// CreateRunSession runs a Run Configuration command (`<shell> -lc <command>`, or the
// equivalent for PowerShell, cmd and WSL, with the shell chosen in Settings) in a PTY so the program gets a real terminal (colors, progress bars,
// Ctrl+C). env entries override the inherited environment. The project must be trusted:
// Run Configurations can come from the repository itself (.scarp/run.json).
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
	shell, warning := s.resolveShell()
	cmd := shellCommand(shell, command)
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

	proc, err := startPTY(cmd, cols, rows)
	if err != nil {
		return nil, fmt.Errorf("start run pty: %w", err)
	}
	id := fmt.Sprintf("term-%d", s.seq.Add(1))
	info := SessionInfo{ID: id, Cwd: cwd, Shell: shell, Warning: warning}
	sess := &ptySession{info: info, proc: proc, program: cmd.Path, kind: "run", label: command}
	s.mu.Lock()
	s.sessions[id] = sess
	s.mu.Unlock()
	go s.readLoop(sess)
	return &info, nil
}

func augmentedTermEnv() []string {
	env := os.Environ()
	if runtime.GOOS == "windows" {
		// The extra folders are macOS/Linux package-manager locations.
		return env
	}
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
	_, err := io.WriteString(sess.proc, data)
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
	return sess.proc.Resize(cols, rows)
}

// CloseSession terminates a PTY session together with every process started in it (dev
// servers, watchers, background jobs), not only the shell: SIGTERM first, SIGKILL after a grace
// period. It returns immediately; the escalation runs in the background.
func (s *Service) CloseSession(sessionID string) {
	trees := s.detach([]string{sessionID})
	if len(trees) > 0 {
		go terminateTrees(trees, stopGrace)
	}
}

// CloseSessions stops several sessions (e.g. all terminals of a project being closed) and waits
// until their processes are gone or were killed.
func (s *Service) CloseSessions(sessionIDs []string) {
	terminateTrees(s.detach(sessionIDs), stopGrace)
}

// CloseAll terminates all running PTY sessions and their processes (app shutdown).
func (s *Service) CloseAll() {
	s.mu.Lock()
	ids := make([]string, 0, len(s.sessions))
	for id := range s.sessions {
		ids = append(ids, id)
	}
	s.mu.Unlock()
	terminateTrees(s.detach(ids), 2*time.Second)
	s.removeIntegrationFiles()
}

// detach removes sessions from the table, snapshots their process trees (before the shell dies
// and its children get reparented) and closes the PTYs.
func (s *Service) detach(ids []string) []processTree {
	s.mu.Lock()
	var list []*ptySession
	for _, id := range ids {
		if sess, ok := s.sessions[id]; ok {
			list = append(list, sess)
			delete(s.sessions, id)
		}
		delete(s.finished, id)
		delete(s.tags, id)
	}
	s.mu.Unlock()
	trees := make([]processTree, 0, len(list))
	for _, sess := range list {
		trees = append(trees, sess.proc.snapshot())
	}
	for _, sess := range list {
		_ = sess.proc.Close()
	}
	return trees
}

// GetSessionActivity reports, for each requested session (all sessions when ids is empty),
// whether something is running in it.
func (s *Service) GetSessionActivity(sessionIDs []string) []SessionActivity {
	s.mu.Lock()
	var list []*ptySession
	if len(sessionIDs) == 0 {
		for _, sess := range s.sessions {
			list = append(list, sess)
		}
	} else {
		for _, id := range sessionIDs {
			if sess, ok := s.sessions[id]; ok {
				list = append(list, sess)
			}
		}
	}
	s.mu.Unlock()

	out := make([]SessionActivity, 0, len(list))
	for _, sess := range list {
		a := SessionActivity{ID: sess.info.ID, Kind: sess.kind, Cwd: sess.info.Cwd, Processes: []string{}}
		switch sess.kind {
		case "run", "command":
			// The session itself is the running program.
			a.Busy = true
			a.Processes = []string{sess.label}
		default:
			if names := runningChildren(sess.proc.Pid()); len(names) > 0 {
				a.Busy = true
				a.Processes = names
			}
		}
		out = append(out, a)
	}
	return out
}

// BusySessions returns only the sessions where something is running.
func (s *Service) BusySessions() []SessionActivity {
	var busy []SessionActivity
	for _, a := range s.GetSessionActivity(nil) {
		if a.Busy {
			busy = append(busy, a)
		}
	}
	return busy
}

func (s *Service) readLoop(sess *ptySession) {
	started := time.Now()
	program := filepath.Base(sess.program)
	if sess.kind == "run" {
		// The command line can carry tokens; its first word is enough to tell runs apart.
		if f := strings.Fields(sess.label); len(f) > 0 {
			program = filepath.Base(f[0])
		}
	}
	pid := sess.proc.Pid()
	applog.Info("term", "process started", "id", sess.info.ID, "kind", sess.kind, "program", program, "pid", pid)
	out := newOutputBatcher(func(chunk string) {
		seq := sess.record(chunk)
		s.sendData(DataEvent{SessionID: sess.info.ID, Data: chunk, Seq: seq})
	})
	buf := make([]byte, 32*1024)
	var carry []byte
	for {
		n, err := sess.proc.Read(buf)
		if n > 0 {
			data := buf[:n]
			if len(carry) > 0 {
				data = append(carry, data...)
			}
			// A read can end in the middle of a multi-byte UTF-8 character (Cyrillic, CJK,
			// emoji, box drawing). Sending it as-is turns both halves into U+FFFD, so keep
			// the incomplete tail for the next read.
			cut := completeUTF8Prefix(data)
			s.noteActivity(sess, data[:cut])
			out.write(data[:cut])
			carry = append([]byte(nil), data[cut:]...)
		}
		if err != nil {
			break
		}
	}
	out.write(carry)
	out.close()

	exitCode := sess.proc.Wait()
	_ = sess.proc.Close()
	applog.Info("term", "process exited", "id", sess.info.ID, "kind", sess.kind, "program", program,
		"exit", exitCode, "ran", time.Since(started))

	s.mu.Lock()
	// A session closed by the user (CloseSession) is no longer in the table: nobody will
	// attach to it, so its output is not kept.
	if s.sessions[sess.info.ID] == sess {
		delete(s.sessions, sess.info.ID)
		delete(s.tags, sess.info.ID)
		s.keepFinishedLocked(sess, exitCode)
	}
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
	Kind  string // "shell" | "command" | "run"
	Label string // the command of a run / command session
}

// SnapshotRunningSessions returns PIDs and metadata for all currently running PTY sessions.
func (s *Service) SnapshotRunningSessions() []SessionProc {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]SessionProc, 0, len(s.sessions))
	for _, sess := range s.sessions {
		if sess == nil || sess.proc == nil {
			continue
		}
		out = append(out, SessionProc{
			ID:    sess.info.ID,
			Shell: sess.info.Shell,
			Cwd:   sess.info.Cwd,
			PID:   sess.proc.Pid(),
			Kind:  sess.kind,
			Label: sess.label,
		})
	}
	return out
}
