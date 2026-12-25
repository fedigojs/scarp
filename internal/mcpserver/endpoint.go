// Package mcpserver lets an AI client the user connects (over the Model Context Protocol) read
// what Scarp shows. It is off by default and read only.
//
// Two processes take part. The AI client starts `scarp --mcp`, a bridge without a window that
// speaks MCP on stdin and stdout (bridge.go). For every tool call the bridge connects to the
// running Scarp over a local socket and passes its text answer on (server.go). The socket exists
// only while the setting is on, sits in a folder only this user can open and accepts only the
// random token written beside it, so neither a web page nor another user can reach it.
package mcpserver

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"time"

	"scarp/internal/fsutil"
)

// endpoint is where one running Scarp listens. Two can run at once (an installed one and a
// development build), so each writes its own file.
type endpoint struct {
	PID     int    `json:"pid"`
	Socket  string `json:"socket"`
	Token   string `json:"token"`
	Started int64  `json:"started"` // Unix nanoseconds, newest is asked first
}

// request is one tool call; response its answer.
type request struct {
	Token string          `json:"token"`
	Tool  string          `json:"tool"`
	Args  json.RawMessage `json:"args,omitempty"`
	// Project is a folder (or the name of an open project). Without AllowActive a project that
	// is not open is refused with codeNotOpen, so that the bridge can ask another Scarp.
	Project     string `json:"project"`
	AllowActive bool   `json:"allowActive"`
}

type response struct {
	Code string `json:"code"`
	Text string `json:"text"`
}

const (
	codeOK      = "ok"
	codeError   = "error"
	codeNotOpen = "not-open"
)

// DefaultDir is the folder of the endpoint files and sockets.
func DefaultDir() string {
	dir, err := os.UserConfigDir()
	if err != nil {
		return ""
	}
	return filepath.Join(dir, "scarp", "mcp")
}

func randomHex(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic(err) // crypto/rand never fails on supported platforms
	}
	return hex.EncodeToString(b)
}

func endpointFile(dir string, pid int) string {
	return filepath.Join(dir, strconv.Itoa(pid)+".json")
}

func writeEndpoint(dir string, ep endpoint) error {
	data, err := json.Marshal(ep)
	if err != nil {
		return err
	}
	return fsutil.WriteFileAtomic(endpointFile(dir, ep.PID), data, 0o600)
}

// readEndpoints lists the endpoints written in dir, newest first. A Scarp that crashed leaves
// its file behind, so an entry says only where to try.
func readEndpoints(dir string) []endpoint {
	files, _ := filepath.Glob(filepath.Join(dir, "*.json"))
	var out []endpoint
	for _, f := range files {
		data, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		var ep endpoint
		if json.Unmarshal(data, &ep) == nil && ep.Socket != "" {
			out = append(out, ep)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Started > out[j].Started })
	return out
}

// removeStale deletes what crashed runs left in dir: endpoints nobody listens on any more.
func removeStale(dir string) {
	for _, ep := range readEndpoints(dir) {
		conn, err := dial(ep.Socket, time.Second)
		if err == nil {
			_ = conn.Close()
			continue
		}
		_ = os.Remove(ep.Socket)
		_ = os.Remove(endpointFile(dir, ep.PID))
	}
}
