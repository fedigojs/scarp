package terminal

import (
	"bytes"
	"unicode/utf8"
)

const (
	// historyLimit is how much recent output each session keeps, so a terminal can be shown
	// again in another window (or after its pane was re-created) with its scrollback.
	historyLimit = 1 << 20
	// historySlack lets the buffer grow past the limit before it is trimmed, so trimming
	// (a copy of the whole buffer) happens once per historySlack bytes, not on every chunk.
	historySlack = historyLimit / 4
	// historyLineSearch is how far past the cut a line start is looked for: starting the
	// replay at a line start keeps it from beginning inside an escape sequence.
	historyLineSearch = 8 * 1024
	// maxFinished is how many ended sessions keep their output for a later attach.
	maxFinished = 32
)

// outputHistory is the recent output of a session and the total number of bytes it has ever
// produced. The total is the sequence number of the output: an event that carries Seq <= the
// total returned by an attach is already part of the attached history.
type outputHistory struct {
	buf   []byte
	total int64
}

// add records a chunk of output and returns the new total.
func (h *outputHistory) add(chunk string) int64 {
	h.buf = append(h.buf, chunk...)
	h.total += int64(len(chunk))
	if len(h.buf) > historyLimit+historySlack {
		h.buf = append([]byte(nil), h.buf[historyCut(h.buf, len(h.buf)-historyLimit):]...)
	}
	return h.total
}

// historyCut moves a cut position forward to a safe place to start a replay: just after the
// next newline when one is near, otherwise to the next UTF-8 character start.
func historyCut(b []byte, cut int) int {
	if cut <= 0 {
		return 0
	}
	end := min(len(b), cut+historyLineSearch)
	if i := bytes.IndexByte(b[cut:end], '\n'); i >= 0 {
		return cut + i + 1
	}
	for cut < len(b) && !utf8.RuneStart(b[cut]) {
		cut++
	}
	return cut
}

// AttachResult is what a window needs to show an existing session: its recent output, the
// sequence number of the last byte in it, and whether the session has already ended.
type AttachResult struct {
	Found    bool   `json:"found"`
	Data     string `json:"data"`
	Seq      int64  `json:"seq"`
	Exited   bool   `json:"exited"`
	ExitCode int    `json:"exitCode"`
}

// finishedSession keeps the output of an ended session until its pane is closed.
type finishedSession struct {
	history  outputHistory
	exitCode int
	order    int64
}

// Attach returns the recent output of a running or recently ended session. The caller must
// listen to terminal:data before calling it and drop events with Seq <= the returned Seq:
// those are already in Data. Later events continue the output without a gap.
func (s *Service) Attach(sessionID string) AttachResult {
	s.mu.Lock()
	sess, live := s.sessions[sessionID]
	fin := s.finished[sessionID]
	s.mu.Unlock()
	if live {
		sess.histMu.Lock()
		defer sess.histMu.Unlock()
		return AttachResult{Found: true, Data: string(sess.history.buf), Seq: sess.history.total}
	}
	if fin != nil {
		return AttachResult{
			Found: true, Data: string(fin.history.buf), Seq: fin.history.total,
			Exited: true, ExitCode: fin.exitCode,
		}
	}
	return AttachResult{}
}

// record adds a chunk to the session's history and returns its sequence number.
func (sess *ptySession) record(chunk string) int64 {
	sess.histMu.Lock()
	defer sess.histMu.Unlock()
	return sess.history.add(chunk)
}

// keepFinished moves an ended session's output to the finished list (s.mu held).
func (s *Service) keepFinishedLocked(sess *ptySession, exitCode int) {
	if s.finished == nil {
		s.finished = map[string]*finishedSession{}
	}
	sess.histMu.Lock()
	h := sess.history
	sess.histMu.Unlock()
	s.finishedSeq++
	s.finished[sess.info.ID] = &finishedSession{history: h, exitCode: exitCode, order: s.finishedSeq}
	for len(s.finished) > maxFinished {
		oldest, at := "", int64(-1)
		for id, f := range s.finished {
			if at < 0 || f.order < at {
				oldest, at = id, f.order
			}
		}
		delete(s.finished, oldest)
	}
}

// stoppedExitCode is the exit code shown for a session stopped by the user (as for Ctrl+C).
const stoppedExitCode = 130

// StopSession stops a session's processes like CloseSession, but keeps its output (see Attach)
// until CloseSession: a stopped run configuration still shows what it printed when the Run tool
// moves to another window.
func (s *Service) StopSession(sessionID string) {
	s.mu.Lock()
	sess, ok := s.sessions[sessionID]
	if ok {
		delete(s.sessions, sessionID)
		delete(s.tags, sessionID)
		s.keepFinishedLocked(sess, stoppedExitCode)
	}
	s.mu.Unlock()
	if !ok {
		return
	}
	tree := sess.proc.snapshot()
	_ = sess.proc.Close()
	go terminateTrees([]processTree{tree}, stopGrace)
}
