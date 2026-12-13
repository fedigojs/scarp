package git

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
)

// EventProgress carries the progress of push, pull and fetch to the frontend.
const EventProgress = "git:progress"

// Progress phases. PhaseHook is the repository's pre-push hook, which runs before git sends
// anything and reports no percentages of its own.
const (
	PhaseHook        = "hook"
	PhaseEnumerating = "enumerating"
	PhaseCounting    = "counting"
	PhaseCompressing = "compressing"
	PhaseWriting     = "writing"
	PhaseReceiving   = "receiving"
	PhaseResolving   = "resolving"
	PhaseUnpacking   = "unpacking"
	PhaseCheckout    = "checkout"
)

// ProgressEvent is one progress update of a running push, pull or fetch.
type ProgressEvent struct {
	Root string `json:"root"`
	// Op is the git subcommand: push, pull or fetch.
	Op string `json:"op"`
	// Phase is one of the Phase* constants.
	Phase string `json:"phase"`
	// Remote is true when the remote reported the phase ("remote: Counting objects").
	Remote bool `json:"remote"`
	// Percent is 0..100, or -1 when the phase has no percentage.
	Percent int `json:"percent"`
	// Detail is the hook's latest output line (PhaseHook only).
	Detail string `json:"detail"`
}

var (
	progressMu   sync.RWMutex
	progressEmit func(ProgressEvent)
)

// SetProgressEmitter sets where progress events go (the Wails event bus in the app). Without an
// emitter, push, pull and fetch run exactly as before.
func SetProgressEmitter(fn func(ProgressEvent)) {
	progressMu.Lock()
	progressEmit = fn
	progressMu.Unlock()
}

func currentProgressEmitter() func(ProgressEvent) {
	progressMu.RLock()
	defer progressMu.RUnlock()
	return progressEmit
}

// progressSubcommands accept --progress, which makes git report progress although its stderr
// is not a terminal.
var progressSubcommands = map[string]bool{"push": true, "pull": true, "fetch": true}

// withProgressFlag adds --progress right after the subcommand.
func withProgressFlag(args []string) []string {
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "-c" || a == "-C" {
			i++
			continue
		}
		if strings.HasPrefix(a, "-") {
			continue
		}
		out := make([]string, 0, len(args)+1)
		out = append(out, args[:i+1]...)
		out = append(out, "--progress")
		return append(out, args[i+1:]...)
	}
	return args
}

// progressLineRe matches git's progress lines, such as "Writing objects:  45% (9/20), 1.2 MiB"
// or "remote: Counting objects: 100% (3/3), done.". The percentage is missing in lines such as
// "Enumerating objects: 5, done.".
var progressLineRe = regexp.MustCompile(
	`^(remote: )?(Enumerating objects|Counting objects|Compressing objects|Writing objects|` +
		`Receiving objects|Resolving deltas|Unpacking objects|Updating files|Checking out files|` +
		`Checking connectivity): +(?:(\d{1,3})% )?`)

var progressPhases = map[string]string{
	"Enumerating objects":   PhaseEnumerating,
	"Counting objects":      PhaseCounting,
	"Compressing objects":   PhaseCompressing,
	"Writing objects":       PhaseWriting,
	"Receiving objects":     PhaseReceiving,
	"Resolving deltas":      PhaseResolving,
	"Unpacking objects":     PhaseUnpacking,
	"Updating files":        PhaseCheckout,
	"Checking out files":    PhaseCheckout,
	"Checking connectivity": PhaseResolving,
}

// parseProgressLine recognizes one of git's progress lines.
func parseProgressLine(line string) (ev ProgressEvent, ok bool) {
	m := progressLineRe.FindStringSubmatch(strings.TrimSpace(line))
	if m == nil {
		return ProgressEvent{}, false
	}
	ev.Remote = m[1] != ""
	ev.Phase = progressPhases[m[2]]
	ev.Percent = -1
	if m[3] != "" {
		if p, err := strconv.Atoi(m[3]); err == nil && p <= 100 {
			ev.Percent = p
		}
	} else if strings.HasSuffix(strings.TrimSpace(line), "done.") {
		ev.Percent = 100
	}
	return ev, true
}

// stripProgress removes the progress lines that --progress adds to git's stderr, so results,
// error messages and the Git console read the same as without it.
func stripProgress(stderr string) string {
	var b strings.Builder
	for _, line := range strings.Split(stderr, "\n") {
		// A line redrawn with \r keeps only its last state.
		if i := strings.LastIndex(strings.TrimRight(line, "\r"), "\r"); i >= 0 {
			line = line[i+1:]
		}
		line = strings.TrimRight(line, "\r")
		if _, ok := parseProgressLine(line); ok {
			continue
		}
		b.WriteString(line)
		b.WriteByte('\n')
	}
	return strings.TrimSuffix(b.String(), "\n")
}

var ansiRe = regexp.MustCompile(`\x1b\[[0-9;?]*[ -/]*[@-~]`)

// progressWriter receives git's stderr while it runs, splits it into lines (git redraws progress
// with \r) and emits progress events. Events are throttled: a new phase or percentage is sent at
// once, the hook's output at most every 250ms.
type progressWriter struct {
	emit func(ProgressEvent)
	root string
	op   string

	mu       sync.Mutex
	buf      []byte
	inHook   bool
	last     ProgressEvent
	lastSent time.Time
}

func newProgressWriter(emit func(ProgressEvent), root, op string, hook bool) *progressWriter {
	w := &progressWriter{emit: emit, root: root, op: op, inHook: hook}
	if hook {
		w.send(ProgressEvent{Phase: PhaseHook, Percent: -1}, true)
		// The hook's first line must not be throttled by this opening event.
		w.lastSent = time.Time{}
	}
	return w
}

func (w *progressWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.buf = append(w.buf, p...)
	for {
		i := bytes.IndexAny(w.buf, "\r\n")
		if i < 0 {
			break
		}
		w.line(string(w.buf[:i]))
		w.buf = w.buf[i+1:]
	}
	// A hook may print a long line without a newline yet; it is shown once complete.
	if len(w.buf) > 64*1024 {
		w.buf = w.buf[:0]
	}
	return len(p), nil
}

func (w *progressWriter) line(raw string) {
	line := strings.TrimSpace(ansiRe.ReplaceAllString(raw, ""))
	if line == "" {
		return
	}
	if ev, ok := parseProgressLine(line); ok {
		w.inHook = false
		w.send(ev, false)
		return
	}
	if w.inHook {
		if len(line) > 120 {
			line = line[:120] + "…"
		}
		w.send(ProgressEvent{Phase: PhaseHook, Percent: -1, Detail: line}, false)
	}
}

func (w *progressWriter) send(ev ProgressEvent, force bool) {
	ev.Root, ev.Op = w.root, w.op
	if !force && ev == w.last {
		return
	}
	samePhase := ev.Phase == w.last.Phase && ev.Remote == w.last.Remote && ev.Percent == w.last.Percent
	if !force && samePhase && time.Since(w.lastSent) < 250*time.Millisecond {
		return
	}
	w.last, w.lastSent = ev, time.Now()
	w.emit(ev)
}

// hasPrePushHook reports whether git will run a pre-push hook in the repository. It honors
// core.hooksPath, including the one that switches hooks off in untrusted repositories.
func hasPrePushHook(ctx context.Context, root string) bool {
	out, _, err := runGitCtx(ctx, root, "", nil, "rev-parse", "--git-path", "hooks/pre-push")
	if err != nil {
		return false
	}
	p := strings.TrimSpace(out)
	if p == "" {
		return false
	}
	if !filepath.IsAbs(p) {
		p = filepath.Join(root, p)
	}
	st, err := os.Stat(p)
	if err != nil || !st.Mode().IsRegular() {
		return false
	}
	return runtime.GOOS == "windows" || st.Mode().Perm()&0o111 != 0
}
