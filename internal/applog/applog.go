// Package applog is Scarp's diagnostic log: one plain text file (scarp.log) with what went wrong
// and when the app was slow, so a report like "a click shows up five seconds later" can be
// answered from a file the user sends instead of a debug build.
//
// What goes in: startup facts about the machine, errors returned to the UI, panics, frontend
// errors, UI freezes and slow clicks (reported by the frontend), language server / terminal /
// run process lifecycle and slow git commands. Everything is passed through Redact first.
//
// Writing never blocks the caller: lines go through a buffered channel to one writer goroutine,
// and when the disk can't keep up, lines are dropped and counted instead.
package applog

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Level of a log line.
type Level int

// Levels, lowest first.
const (
	LevelInfo Level = iota
	LevelWarn
	LevelError
)

func (l Level) String() string {
	switch l {
	case LevelWarn:
		return "WARN"
	case LevelError:
		return "ERROR"
	default:
		return "INFO"
	}
}

const (
	// FileName is the current log file; rotated files get .1, .2 appended.
	FileName = "scarp.log"
	// CrashFileName receives the Go runtime's own report of a fatal crash.
	CrashFileName = "crash.log"

	defaultMaxBytes = 5 << 20 // per file
	defaultKeep     = 3       // scarp.log + .1 + .2: at most ~15 MB on disk
	queueSize       = 2048
	maxValueLen     = 4000 // one value (a stack, an error) is cut past this
)

// Options configures a Logger. Zero values mean the defaults.
type Options struct {
	MaxBytes int64 // rotate past this size
	Keep     int   // files kept, the current one included
	// sink replaces the file writer (tests: a slow disk).
	sink func(line []byte)
}

// Logger writes log lines to <dir>/scarp.log with rotation.
type Logger struct {
	dir      string
	maxBytes int64
	keep     int
	sink     func([]byte)

	enabled atomic.Bool
	dropped atomic.Int64
	queue   chan []byte
	flushes chan chan struct{}
	ctl     chan func()
	now     func() time.Time

	// writer goroutine state
	f    *os.File
	size int64
}

// New starts a logger writing to dir. It is enabled; nothing is created on disk until the
// first line is written.
func New(dir string, opts Options) *Logger {
	l := &Logger{
		dir:      dir,
		maxBytes: opts.MaxBytes,
		keep:     opts.Keep,
		sink:     opts.sink,
		queue:    make(chan []byte, queueSize),
		flushes:  make(chan chan struct{}),
		ctl:      make(chan func()),
		now:      time.Now,
	}
	if l.maxBytes <= 0 {
		l.maxBytes = defaultMaxBytes
	}
	if l.keep <= 0 {
		l.keep = defaultKeep
	}
	l.enabled.Store(true)
	go l.run()
	return l
}

// Dir is the folder that holds the log files.
func (l *Logger) Dir() string { return l.dir }

// Path is the current log file.
func (l *Logger) Path() string { return filepath.Join(l.dir, FileName) }

// SetEnabled turns writing on or off. Lines logged while off are discarded.
func (l *Logger) SetEnabled(on bool) { l.enabled.Store(on) }

// Enabled reports whether lines are written.
func (l *Logger) Enabled() bool { return l.enabled.Load() }

// Log formats one line and queues it. It never blocks: when the queue is full the line is
// dropped and counted, and the count is written once the writer catches up.
// kv are key/value pairs; values are redacted and multi-line values are indented below the line.
func (l *Logger) Log(level Level, component, msg string, kv ...any) {
	if l == nil || !l.enabled.Load() {
		return
	}
	line := l.format(level, component, msg, kv)
	select {
	case l.queue <- line:
	default:
		l.dropped.Add(1)
	}
}

// Flush waits until every line queued so far is on disk.
func (l *Logger) Flush() {
	if l == nil {
		return
	}
	done := make(chan struct{})
	l.flushes <- done
	<-done
}

// RemoveFiles deletes every log file in the folder (see Export for which) once the lines queued
// so far are written. It runs on the writer goroutine, so no write races the delete.
func (l *Logger) RemoveFiles() error {
	l.Flush()
	errc := make(chan error, 1)
	l.ctl <- func() {
		if l.f != nil {
			_ = l.f.Close()
			l.f = nil
		}
		errc <- removeLogFiles(l.dir)
	}
	return <-errc
}

func removeLogFiles(dir string) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	var first error
	for _, e := range entries {
		if e.Type().IsRegular() && exportable.MatchString(e.Name()) {
			if err := os.Remove(filepath.Join(dir, e.Name())); err != nil && first == nil {
				first = err
			}
		}
	}
	return first
}

func (l *Logger) format(level Level, component, msg string, kv []any) []byte {
	var b strings.Builder
	var tail strings.Builder
	fmt.Fprintf(&b, "%s %-5s %-6s %s", l.now().Format("2006-01-02 15:04:05.000"), level, component,
		Redact(oneLine(msg)))
	for i := 0; i < len(kv); i += 2 {
		key := fmt.Sprint(kv[i])
		var val string
		if i+1 < len(kv) {
			val = valueString(kv[i+1])
		}
		val = Redact(val)
		if len(val) > maxValueLen {
			val = val[:maxValueLen] + " … (cut)"
		}
		if strings.Contains(val, "\n") {
			fmt.Fprintf(&tail, "    %s:\n", key)
			for _, ln := range strings.Split(strings.TrimRight(val, "\n"), "\n") {
				tail.WriteString("      " + ln + "\n")
			}
			continue
		}
		if val == "" || strings.ContainsAny(val, " \t\"=") {
			val = fmt.Sprintf("%q", val)
		}
		fmt.Fprintf(&b, " %s=%s", key, val)
	}
	b.WriteByte('\n')
	b.WriteString(tail.String())
	return []byte(b.String())
}

func valueString(v any) string {
	switch t := v.(type) {
	case nil:
		return ""
	case string:
		return t
	case error:
		return t.Error()
	case time.Duration:
		return t.Round(time.Millisecond).String()
	case []string:
		return strings.Join(t, ",")
	case map[string]int:
		keys := make([]string, 0, len(t))
		for k := range t {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		parts := make([]string, 0, len(keys))
		for _, k := range keys {
			parts = append(parts, fmt.Sprintf("%s×%d", k, t[k]))
		}
		return strings.Join(parts, ",")
	default:
		return fmt.Sprint(v)
	}
}

func oneLine(s string) string {
	s = strings.TrimSpace(s)
	if !strings.ContainsAny(s, "\r\n") {
		return s
	}
	return strings.Join(strings.Fields(s), " ")
}

func (l *Logger) run() {
	for {
		select {
		case line := <-l.queue:
			l.write(line)
		case fn := <-l.ctl:
			fn()
		case done := <-l.flushes:
			for {
				select {
				case line := <-l.queue:
					l.write(line)
					continue
				default:
				}
				break
			}
			l.noteDropped()
			if l.f != nil {
				_ = l.f.Sync()
			}
			close(done)
		}
	}
}

func (l *Logger) write(line []byte) {
	l.noteDropped()
	if line != nil {
		l.writeRaw(line)
	}
}

func (l *Logger) noteDropped() {
	if n := l.dropped.Swap(0); n > 0 {
		note := l.format(LevelWarn, "log", fmt.Sprintf("%d log lines dropped: the disk did not keep up", n), nil)
		l.writeRaw(note)
	}
}

func (l *Logger) writeRaw(line []byte) {
	if l.sink != nil {
		l.sink(line)
		return
	}
	if l.f != nil && l.size+int64(len(line)) > l.maxBytes {
		_ = l.f.Close()
		l.f = nil
		l.rotate()
	}
	if l.f == nil {
		if err := os.MkdirAll(l.dir, 0o700); err != nil {
			return
		}
		f, err := os.OpenFile(l.Path(), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
		if err != nil {
			return
		}
		l.f = f
		l.size = 0
		if st, err := f.Stat(); err == nil {
			l.size = st.Size()
		}
		if l.size > 0 && l.size+int64(len(line)) > l.maxBytes {
			_ = l.f.Close()
			l.f = nil
			l.rotate()
			l.writeRaw(line)
			return
		}
	}
	n, _ := l.f.Write(line)
	l.size += int64(n)
}

// rotate shifts scarp.log -> .1 -> .2 ..., dropping the oldest.
func (l *Logger) rotate() {
	base := l.Path()
	_ = os.Remove(fmt.Sprintf("%s.%d", base, l.keep-1))
	for i := l.keep - 2; i >= 1; i-- {
		_ = os.Rename(fmt.Sprintf("%s.%d", base, i), fmt.Sprintf("%s.%d", base, i+1))
	}
	if l.keep > 1 {
		_ = os.Rename(base, base+".1")
	} else {
		_ = os.Remove(base)
	}
}

// ---- process-wide logger ----

var (
	stdMu sync.RWMutex
	std   *Logger
)

// DefaultDir is ~/Library/Logs/Scarp on macOS and <user cache>/scarp/logs elsewhere (the
// folder git.log already lives in); "" when neither is known.
func DefaultDir() string {
	if runtime.GOOS == "darwin" {
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			return filepath.Join(home, "Library", "Logs", "Scarp")
		}
	}
	if dir, err := os.UserCacheDir(); err == nil && dir != "" {
		return filepath.Join(dir, "scarp", "logs")
	}
	return ""
}

// Init installs the process-wide logger. Until it is called, Info/Warn/Error do nothing.
func Init(l *Logger) {
	stdMu.Lock()
	std = l
	stdMu.Unlock()
}

// Default is the process-wide logger (nil before Init).
func Default() *Logger {
	stdMu.RLock()
	defer stdMu.RUnlock()
	return std
}

// Info logs through the process-wide logger.
func Info(component, msg string, kv ...any) { Default().Log(LevelInfo, component, msg, kv...) }

// Warn logs through the process-wide logger.
func Warn(component, msg string, kv ...any) { Default().Log(LevelWarn, component, msg, kv...) }

// Error logs through the process-wide logger.
func Error(component, msg string, kv ...any) { Default().Log(LevelError, component, msg, kv...) }
