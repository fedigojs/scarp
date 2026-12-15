package applog

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
)

// LogChunk is a piece of a log file for the Logs view: the whole tail on the first read, then
// only what was appended since.
type LogChunk struct {
	// Text holds complete lines only; a line still being written comes with the next read.
	Text string `json:"text"`
	// Offset is where the next read continues.
	Offset int64 `json:"offset"`
	// Ident tells files apart: it changes when the file is rotated or deleted and recreated.
	Ident string `json:"ident"`
	// Reset: Text replaces what the view shows (first read, rotation, or too much to catch up).
	Reset bool `json:"reset"`
	// Missing: the file does not exist (nothing logged yet, or logging is off).
	Missing bool `json:"missing"`
}

// readCap is the most a single read returns: the view never loads more than the newest 2 MB.
const readCap = 2 << 20

// viewable are the files the Logs view may read.
var viewable = map[string]bool{FileName: true, "git.log": true, CrashFileName: true}

// ReadLogFile reads log `name` in dir from offset. Pass ident and offset from the previous
// chunk; ident "" (or offset < 0) asks for the tail.
func ReadLogFile(dir, name, ident string, offset int64) (LogChunk, error) {
	if !viewable[name] {
		return LogChunk{}, errors.New("unknown log file")
	}
	f, err := os.Open(filepath.Join(dir, name))
	if err != nil {
		if os.IsNotExist(err) {
			return LogChunk{Missing: true, Reset: true}, nil
		}
		return LogChunk{}, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return LogChunk{}, err
	}
	size := st.Size()
	id := fileIdent(st)
	reset := ident == "" || ident != id || offset < 0 || offset > size
	start := offset
	if reset {
		start = max(0, size-readCap)
	} else if size-offset > readCap {
		start, reset = size-readCap, true
	}
	buf := make([]byte, size-start)
	n, err := f.ReadAt(buf, start)
	if err != nil && !errors.Is(err, io.EOF) {
		return LogChunk{}, err
	}
	buf = buf[:n]
	skip := 0
	if reset && start > 0 { // began mid-line: drop the partial first line
		if i := bytes.IndexByte(buf, '\n'); i >= 0 {
			skip = i + 1
		} else {
			skip = len(buf)
		}
	}
	end := skip
	if i := bytes.LastIndexByte(buf, '\n'); i >= skip {
		end = i + 1
	}
	return LogChunk{
		Text:   string(buf[skip:end]),
		Offset: start + int64(end),
		Ident:  id,
		Reset:  reset,
	}, nil
}
