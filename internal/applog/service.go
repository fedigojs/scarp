package applog

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strings"
	"sync"
)

// FrontendField is one key/value of a frontend log entry, in the order it should appear.
type FrontendField struct {
	Key   string `json:"key"`
	Value string `json:"value"`
}

// FrontendEntry is a line the UI reports: a freeze, a slow click, a JavaScript error.
type FrontendEntry struct {
	Level     string          `json:"level"` // "info" | "warn" | "error"
	Component string          `json:"component"`
	Message   string          `json:"message"`
	Fields    []FrontendField `json:"fields"`
}

const (
	maxFrontendBatch     = 200
	maxFrontendComponent = 12
)

// Service is exposed to the frontend as LogService.
type Service struct {
	log     *Logger
	version func() string
}

// NewService serves l to the frontend; version is Scarp's version for system.txt.
func NewService(l *Logger, version func() string) *Service {
	return &Service{log: l, version: version}
}

// WriteFrontend appends entries reported by the UI. Only the first entries of an oversized
// batch are kept so a runaway loop in the UI can't flood the file.
func (s *Service) WriteFrontend(entries []FrontendEntry) {
	if len(entries) > maxFrontendBatch {
		dropped := len(entries) - maxFrontendBatch
		entries = entries[:maxFrontendBatch]
		defer s.log.Log(LevelWarn, "ui", "frontend log batch cut", "dropped", dropped)
	}
	for _, e := range entries {
		level := LevelInfo
		switch e.Level {
		case "warn":
			level = LevelWarn
		case "error":
			level = LevelError
		}
		comp := strings.Map(func(r rune) rune {
			if r == ' ' || r == '\n' || r == '\t' {
				return '-'
			}
			return r
		}, strings.TrimSpace(e.Component))
		if comp == "" {
			comp = "ui"
		}
		if len(comp) > maxFrontendComponent {
			comp = comp[:maxFrontendComponent]
		}
		kv := make([]any, 0, 2*len(e.Fields))
		for _, f := range e.Fields {
			kv = append(kv, f.Key, f.Value)
		}
		s.log.Log(level, comp, e.Message, kv...)
	}
}

// LogFilePath is the current log file.
func (s *Service) LogFilePath() string { return s.log.Path() }

// RevealLogFile shows the log folder's scarp.log in the file manager.
func (s *Service) RevealLogFile() error {
	s.log.Flush()
	path := s.log.Path()
	if _, err := os.Stat(path); err != nil {
		path = s.log.Dir()
		if _, err := os.Stat(path); err != nil {
			return errors.New("nothing has been logged yet")
		}
	}
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", "-R", path)
	case "windows":
		cmd = exec.Command("explorer", "/select,", path)
	default:
		cmd = exec.Command("xdg-open", filepath.Dir(path))
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() { _ = cmd.Wait() }()
	return nil
}

// ExportLogs writes all log files and a short machine description into one zip at dest and
// returns the path written. It works with logging turned off too (older files are still sent).
func (s *Service) ExportLogs(dest string) (string, error) {
	s.log.Flush()
	version := ""
	if s.version != nil {
		version = s.version()
	}
	return Export(s.log.Dir(), dest, FactsText(SystemFacts(version)))
}

// ReadLog returns log file `name` (scarp.log, git.log or crash.log) for the Logs view: the tail
// when ident is "", else what was appended after offset.
func (s *Service) ReadLog(name, ident string, offset int64) (LogChunk, error) {
	if name == FileName {
		s.log.Flush()
	}
	return ReadLogFile(s.log.Dir(), name, ident, offset)
}

// ClearLogs deletes scarp.log, git.log and crash.log with their rotated copies.
// The UI confirms first.
func (s *Service) ClearLogs() error {
	if err := s.log.RemoveFiles(); err != nil {
		return err
	}
	reopenCrashFile()
	s.log.Log(LevelInfo, "log", "logs cleared")
	return nil
}

// ---- crash output ----

var crash struct {
	mu   sync.Mutex
	f    *os.File
	path string
}

// reopenCrashFile points crash output at a fresh crash.log after the old one was deleted.
func reopenCrashFile() {
	crash.mu.Lock()
	path := crash.path
	crash.mu.Unlock()
	if path != "" {
		SetCrashFile(path)
	}
}

// SetCrashFile makes the Go runtime write the report of a fatal crash (an unrecovered panic in
// any goroutine, a concurrent map write, out of memory) to path, which a GUI app would otherwise
// lose with its stderr. "" turns it off.
func SetCrashFile(path string) {
	crash.mu.Lock()
	defer crash.mu.Unlock()
	if crash.f != nil {
		_ = debug.SetCrashOutput(nil, debug.CrashOptions{})
		_ = crash.f.Close()
		crash.f = nil
	}
	crash.path = path
	if path == "" {
		return
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return
	}
	flags := os.O_CREATE | os.O_WRONLY | os.O_APPEND
	if st, err := os.Stat(path); err == nil && st.Size() > 1<<20 {
		flags |= os.O_TRUNC // old crashes only; keep the file small
	}
	f, err := os.OpenFile(path, flags, 0o600)
	if err != nil {
		return
	}
	if err := debug.SetCrashOutput(f, debug.CrashOptions{}); err != nil {
		_ = f.Close()
		return
	}
	crash.f = f
}
