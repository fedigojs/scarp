package terminal

import (
	"bytes"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// EventActivity reports a change in what a shell session is doing (see Activity).
const EventActivity = "terminal:activity"

// Activity is what a shell session is doing, read from its own output: the shell integration
// marks when a command starts and ends (OSC 133 C / D), and programs that report progress
// do it with OSC 9;4. The project tab shows it, whichever window the terminal is in.
type Activity struct {
	SessionID  string `json:"sessionId"`
	ProjectKey string `json:"projectKey"`
	// Running is true between a command's start and its end.
	Running   bool   `json:"running"`
	Command   string `json:"command"`
	StartedAt int64  `json:"startedAt"` // unix ms
	// ProgressState: 0 none, 1 normal, 2 error, 3 indeterminate, 4 paused (OSC 9;4).
	ProgressState int `json:"progressState"`
	Progress      int `json:"progress"` // 0..100
	// The last command that ended, so a tab in the background can say how it went.
	LastCommand    string `json:"lastCommand"`
	LastExitCode   int    `json:"lastExitCode"`
	LastDurationMs int64  `json:"lastDurationMs"`
	LastEndedAt    int64  `json:"lastEndedAt"` // unix ms, 0 = nothing ended yet
}

// An OSC longer than this is not one of ours: it is dropped rather than buffered.
const maxPendingOSC = 4096

// activityScanner follows the marks in a session's output. Sequences can be split between
// reads, so the unfinished tail of an OSC is kept for the next chunk.
type activityScanner struct {
	mu      sync.Mutex
	state   Activity
	pending []byte
}

// feed reads one chunk of output and reports whether the activity changed.
func (a *activityScanner) feed(chunk []byte, now time.Time) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	data := chunk
	if len(a.pending) > 0 {
		data = append(a.pending, chunk...)
		a.pending = nil
	}
	changed := false
	for {
		i := bytes.Index(data, []byte("\x1b]"))
		if i < 0 {
			// A lone ESC at the very end may be the start of the next OSC.
			if n := len(data); n > 0 && data[n-1] == 0x1b {
				a.pending = []byte{0x1b}
			}
			return changed
		}
		body := data[i+2:]
		end, termLen := oscEnd(body)
		if end < 0 {
			if len(body) <= maxPendingOSC {
				a.pending = append([]byte(nil), data[i:]...)
			}
			return changed
		}
		if a.apply(string(body[:end]), now) {
			changed = true
		}
		data = body[end+termLen:]
	}
}

// oscEnd finds the terminator of an OSC body: BEL or ESC \. It returns -1 when it is not there.
func oscEnd(b []byte) (int, int) {
	for i, c := range b {
		switch c {
		case 0x07:
			return i, 1
		case 0x1b:
			if i+1 < len(b) {
				if b[i+1] == '\\' {
					return i, 2
				}
				// Another escape starts: this OSC was never terminated.
				return i, 0
			}
			return -1, 0
		}
	}
	return -1, 0
}

func (a *activityScanner) apply(osc string, now time.Time) bool {
	st := &a.state
	switch {
	case osc == "133;C" || strings.HasPrefix(osc, "133;C;"):
		st.Running = true
		st.Command = ""
		for _, p := range strings.Split(osc, ";")[2:] {
			if v, ok := strings.CutPrefix(p, "cmdline_url="); ok {
				st.Command = decodeCommandLine(v)
			}
		}
		st.StartedAt = now.UnixMilli()
		st.ProgressState, st.Progress = 0, 0
		return true
	case osc == "133;D" || strings.HasPrefix(osc, "133;D;"):
		if !st.Running {
			return false
		}
		code := -1
		if rest, ok := strings.CutPrefix(osc, "133;D;"); ok {
			if n, err := strconv.Atoi(strings.TrimSpace(strings.SplitN(rest, ";", 2)[0])); err == nil {
				code = n
			}
		}
		st.LastCommand = st.Command
		st.LastExitCode = code
		st.LastDurationMs = now.UnixMilli() - st.StartedAt
		st.LastEndedAt = now.UnixMilli()
		st.Running = false
		st.Command = ""
		st.StartedAt = 0
		st.ProgressState, st.Progress = 0, 0
		return true
	case strings.HasPrefix(osc, "9;4"):
		state, value := parseProgress(osc)
		if state == st.ProgressState && value == st.Progress {
			return false
		}
		st.ProgressState, st.Progress = state, value
		return true
	}
	return false
}

// parseProgress reads "9;4;<state>;<percent>". A malformed report clears the progress.
func parseProgress(osc string) (int, int) {
	parts := strings.Split(osc, ";")
	if len(parts) < 3 {
		return 0, 0
	}
	state, err := strconv.Atoi(parts[2])
	if err != nil || state < 0 || state > 4 {
		return 0, 0
	}
	value := 0
	if len(parts) > 3 {
		if n, err := strconv.Atoi(parts[3]); err == nil {
			value = min(max(n, 0), 100)
		}
	}
	if state == 0 {
		value = 0
	}
	return state, value
}

// decodeCommandLine undoes the %XX escapes the integration scripts write; the rest is raw text.
func decodeCommandLine(v string) string {
	if !strings.Contains(v, "%") {
		return v
	}
	var b strings.Builder
	for i := 0; i < len(v); i++ {
		if v[i] == '%' && i+2 < len(v) {
			if n, err := strconv.ParseUint(v[i+1:i+3], 16, 8); err == nil {
				b.WriteByte(byte(n))
				i += 2
				continue
			}
		}
		b.WriteByte(v[i])
	}
	return b.String()
}

func (a *activityScanner) snapshot() Activity {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.state
}

// noteActivity feeds a shell session's output to its scanner and reports a change.
func (s *Service) noteActivity(sess *ptySession, chunk []byte) {
	if sess.activity == nil || !sess.activity.feed(chunk, time.Now()) {
		return
	}
	s.sendActivity(s.activityOf(sess))
}

func (s *Service) activityOf(sess *ptySession) Activity {
	a := sess.activity.snapshot()
	a.SessionID = sess.info.ID
	s.mu.Lock()
	a.ProjectKey = s.tags[sess.info.ID].ProjectKey
	s.mu.Unlock()
	return a
}

// GetActivity lists what every live shell session is doing (for a window that starts late).
func (s *Service) GetActivity() []Activity {
	s.mu.Lock()
	var list []*ptySession
	for _, sess := range s.sessions {
		if sess.activity != nil {
			list = append(list, sess)
		}
	}
	s.mu.Unlock()
	out := make([]Activity, 0, len(list))
	for _, sess := range list {
		out = append(out, s.activityOf(sess))
	}
	return out
}

func (s *Service) sendActivity(a Activity) {
	s.mu.Lock()
	fn := s.emitActivity
	s.mu.Unlock()
	if fn != nil {
		fn(a)
		return
	}
	if app := application.Get(); app != nil {
		app.Event.Emit(EventActivity, a)
	}
}
