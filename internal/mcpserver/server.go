package mcpserver

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"

	"scarp/internal/applog"
	"scarp/internal/ci"
)

// EventActivity tells the windows that an AI client asked something (see Activity).
const EventActivity = "mcp:activity"

// maxSocketPath keeps socket paths under the shortest limit of the supported systems (104 bytes
// on macOS, the final NUL included).
const maxSocketPath = 103

// Activity is the last request of an AI client, for the status bar.
type Activity struct {
	Tool    string `json:"tool"`
	Project string `json:"project"`
	At      int64  `json:"at"` // Unix seconds
}

// Status is what Settings shows about the server.
type Status struct {
	Running bool   `json:"running"`
	Error   string `json:"error"`
	// Executable and Args start the bridge; ClaudeCommand adds it to Claude Code.
	Executable    string    `json:"executable"`
	Args          []string  `json:"args"`
	ClaudeCommand string    `json:"claudeCommand"`
	Last          *Activity `json:"last"`
}

// ciReader is the read-only part of the CI service. The tools get no more than this, so nothing
// here can change a pipeline.
type ciReader interface {
	Project(root string) (ci.ProjectCI, error)
	Pipelines(root string, filter ci.PipelineFilter, page int) ([]ci.Pipeline, error)
	Pipeline(root string, number int64) (*ci.Pipeline, error)
	StepLog(root string, number, stepID int64) ([]ci.LogLine, error)
}

// Deps is what the tools read from the rest of Scarp.
type Deps struct {
	// Open returns the open projects and the one in front.
	Open func() (roots []string, active string)
	// Repos returns the repositories of an open project, the one its Git tools work on first.
	Repos func(root string) []string
	CI    ciReader
}

// Service is the app's side: it answers the bridge while the setting is on.
type Service struct {
	dir  string
	deps Deps
	emit func(Activity)

	mu      sync.Mutex
	run     *listener
	lastErr string
	last    *Activity
}

// listener is one period the server is on.
type listener struct {
	ln     net.Listener
	ep     endpoint
	ctx    context.Context
	cancel context.CancelFunc
	tmpDir string // socket folder used when the usual path is too long

	mu    sync.Mutex
	conns map[net.Conn]struct{}
}

// NewService returns the service, off. dir is DefaultDir outside tests.
func NewService(dir string, deps Deps) *Service {
	return &Service{dir: dir, deps: deps, emit: func(a Activity) {
		if app := application.Get(); app != nil {
			app.Event.Emit(EventActivity, a)
		}
	}}
}

// Status tells whether the server runs and how to connect a client to it.
func (s *Service) Status() Status {
	exe, err := os.Executable()
	if err != nil {
		exe = "scarp"
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return Status{
		Running: s.run != nil, Error: s.lastErr, Executable: exe, Args: []string{bridgeFlag},
		ClaudeCommand: "claude mcp add --scope user scarp -- " + quoteArg(exe, runtime.GOOS) + " " + bridgeFlag,
		Last:          s.last,
	}
}

// quoteArg quotes a path for the shell the user pastes the command into.
func quoteArg(p, goos string) string {
	if goos == "windows" {
		if strings.ContainsAny(p, " &()") {
			return `"` + p + `"`
		}
		return p
	}
	if !strings.ContainsAny(p, " '\"\\$`&()*?!;<>|[]{}~#\t") {
		return p
	}
	return "'" + strings.ReplaceAll(p, "'", `'\''`) + "'"
}

// SetEnabled starts or stops the server to match the setting. Stopping also cuts requests that
// are being answered. A package function so the frontend bindings don't expose it.
func SetEnabled(s *Service, on bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if on == (s.run != nil) {
		return
	}
	if !on {
		s.run.stop(s.dir)
		s.run, s.lastErr = nil, ""
		return
	}
	run, err := s.start()
	if err != nil {
		s.lastErr = err.Error()
		applog.Warn("mcp", "could not start the MCP server", "error", err)
		return
	}
	s.run, s.lastErr = run, ""
}

func (s *Service) start() (*listener, error) {
	if s.dir == "" {
		return nil, fmt.Errorf("no configuration folder")
	}
	if err := os.MkdirAll(s.dir, 0o700); err != nil {
		return nil, err
	}
	// The folder may exist with wider permissions.
	if err := os.Chmod(s.dir, 0o700); err != nil {
		return nil, err
	}
	removeStale(s.dir)

	l := &listener{conns: map[net.Conn]struct{}{}}
	sock := filepath.Join(s.dir, randomHex(4)+".sock")
	if len(sock) > maxSocketPath {
		tmp, err := os.MkdirTemp("", "scarp-mcp-") // 0700
		if err != nil {
			return nil, err
		}
		l.tmpDir = tmp
		sock = filepath.Join(tmp, "s")
	}
	ln, err := net.Listen("unix", sock)
	if err != nil {
		l.removeTmp()
		return nil, err
	}
	l.ln = ln
	l.ep = endpoint{PID: os.Getpid(), Socket: sock, Token: randomHex(32), Started: time.Now().UnixNano()}
	err = os.Chmod(sock, 0o600)
	if err == nil {
		err = writeEndpoint(s.dir, l.ep)
	}
	if err != nil {
		_ = ln.Close()
		l.removeTmp()
		return nil, err
	}
	l.ctx, l.cancel = context.WithCancel(context.Background())
	go s.accept(l)
	return l, nil
}

func (l *listener) removeTmp() {
	if l.tmpDir != "" {
		_ = os.RemoveAll(l.tmpDir)
	}
}

func (l *listener) stop(dir string) {
	l.cancel()
	_ = os.Remove(endpointFile(dir, l.ep.PID))
	_ = l.ln.Close() // also removes the socket
	l.mu.Lock()
	for c := range l.conns {
		_ = c.Close()
	}
	l.mu.Unlock()
	l.removeTmp()
}

// track registers a connection, or refuses it when the server has been stopped meanwhile.
func (l *listener) track(c net.Conn) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.ctx.Err() != nil {
		return false
	}
	l.conns[c] = struct{}{}
	return true
}

func (l *listener) untrack(c net.Conn) {
	l.mu.Lock()
	delete(l.conns, c)
	l.mu.Unlock()
}

func (s *Service) accept(l *listener) {
	for {
		c, err := l.ln.Accept()
		if err != nil {
			return
		}
		go s.handle(l, c)
	}
}

func (s *Service) handle(l *listener, c net.Conn) {
	defer c.Close()
	if !l.track(c) {
		return
	}
	defer l.untrack(c)
	_ = c.SetReadDeadline(time.Now().Add(5 * time.Second))
	var req request
	if err := json.NewDecoder(io.LimitReader(c, 64<<10)).Decode(&req); err != nil {
		return
	}
	// Nothing is said to a caller without the token, not even why.
	if subtle.ConstantTimeCompare([]byte(req.Token), []byte(l.ep.Token)) != 1 {
		return
	}
	resp := s.answer(req)
	if l.ctx.Err() != nil {
		return // turned off while the answer was being put together
	}
	_ = c.SetWriteDeadline(time.Now().Add(10 * time.Second))
	_ = json.NewEncoder(c).Encode(resp)
}

func (s *Service) answer(req request) (resp response) {
	defer func() {
		if r := recover(); r != nil {
			applog.Warn("mcp", "a tool panicked", "tool", req.Tool, "panic", fmt.Sprint(r))
			resp = response{Code: codeError, Text: "Scarp failed to answer; see its log."}
		}
	}()
	run, ok := handlers[req.Tool]
	if !ok {
		return response{Code: codeError, Text: "This Scarp does not know the tool " + req.Tool + "; update Scarp and restart the AI client."}
	}
	t, code, err := s.resolve(req.Project, req.AllowActive)
	if err != nil {
		return response{Code: code, Text: err.Error()}
	}
	s.note(Activity{Tool: req.Tool, Project: t.project, At: time.Now().Unix()})
	text, err := run(s.deps, t, req.Args)
	if err != nil {
		return response{Code: codeError, Text: t.header() + "\n" + err.Error()}
	}
	return response{Code: codeOK, Text: t.header() + "\n" + text}
}

func (s *Service) note(a Activity) {
	s.mu.Lock()
	s.last = &a
	s.mu.Unlock()
	s.emit(a)
}
