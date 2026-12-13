package protocol

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
)

const maxFrameBytes = 32 << 20 // 32 MiB sanity ceiling per JSON-RPC frame

// ReadFrame reads a single Content-Length framed JSON payload from r.
func ReadFrame(r *bufio.Reader) ([]byte, error) {
	contentLength := -1
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			return nil, err
		}
		trimmed := strings.TrimRight(line, "\r\n")
		if trimmed == "" {
			if contentLength < 0 {
				// Ignore stray blank lines before headers.
				continue
			}
			break
		}
		if idx := strings.IndexByte(trimmed, ':'); idx > 0 {
			name := strings.TrimSpace(trimmed[:idx])
			if strings.EqualFold(name, "Content-Length") {
				val := strings.TrimSpace(trimmed[idx+1:])
				n, parseErr := strconv.Atoi(val)
				if parseErr != nil || n < 0 {
					return nil, fmt.Errorf("invalid Content-Length %q", val)
				}
				contentLength = n
			}
		}
	}
	if contentLength > maxFrameBytes {
		return nil, fmt.Errorf("frame size %d exceeds maximum %d", contentLength, maxFrameBytes)
	}
	buf := make([]byte, contentLength)
	if _, err := io.ReadFull(r, buf); err != nil {
		return nil, err
	}
	return buf, nil
}

// WriteFrame writes payload with a Content-Length header to w.
func WriteFrame(w io.Writer, payload []byte) error {
	if len(payload) > maxFrameBytes {
		return errors.New("frame exceeds maximum size")
	}
	header := fmt.Sprintf("Content-Length: %d\r\n\r\n", len(payload))
	if _, err := io.WriteString(w, header); err != nil {
		return err
	}
	_, err := w.Write(payload)
	return err
}

// WriteMessage marshals msg to JSON and writes it as a Content-Length frame.
func WriteMessage(w io.Writer, msg any) error {
	raw, err := json.Marshal(msg)
	if err != nil {
		return err
	}
	return WriteFrame(w, raw)
}
