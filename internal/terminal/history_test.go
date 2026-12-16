package terminal

import (
	"strings"
	"testing"
	"unicode/utf8"
)

// A trimmed history must start at a line start, so the replay in a new window does not begin
// inside an escape sequence or a half line, and the byte count must keep counting everything.
func TestHistoryTrimStartsAtLineStart(t *testing.T) {
	var h outputHistory
	line := "\x1b[32mline\x1b[0m " + strings.Repeat("x", 90) + "\n"
	var total int64
	for total < 3*historyLimit {
		total = h.add(line)
	}
	if h.total != total {
		t.Fatalf("total %d, want %d", h.total, total)
	}
	if len(h.buf) > historyLimit+historySlack || len(h.buf) < historyLimit-len(line) {
		t.Fatalf("kept %d bytes, want about %d", len(h.buf), historyLimit)
	}
	if !strings.HasPrefix(string(h.buf), "\x1b[32mline") {
		t.Fatalf("history starts mid-line: %q", h.buf[:20])
	}
}

// Output without newlines (a progress bar, a minified file) is cut at a character start.
func TestHistoryTrimKeepsUTF8Whole(t *testing.T) {
	var h outputHistory
	chunk := strings.Repeat("щ", 10000) // 2 bytes each, no newline
	for h.total < 2*historyLimit {
		h.add(chunk)
	}
	if !utf8.Valid(h.buf) {
		t.Fatal("trimmed history starts inside a UTF-8 character")
	}
}
