package lsp

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strconv"
	"strings"
	"testing"
	"time"
)

func writeMockLSP(w io.Writer, msg any) {
	b, _ := json.Marshal(msg)
	_, _ = fmt.Fprintf(w, "Content-Length: %d\r\n\r\n%s", len(b), b)
}

func TestLSPClientProtocolHandshakeHoverCompletionAndDiagnostics(t *testing.T) {
	// Create bidirectional in-memory pipes simulating an LSP server over stdio.
	clientR, serverW := io.Pipe()
	serverR, clientW := io.Pipe()

	diagCh := make(chan DiagnosticsEvent, 4)

	// Minimal mock LSP server goroutine.
	go func() {
		defer serverW.Close()
		br := bufio.NewReader(serverR)
		for {
			clen := -1
			for {
				line, err := br.ReadString('\n')
				if err != nil {
					return
				}
				line = strings.TrimRight(line, "\r\n")
				if line == "" {
					break
				}
				if strings.HasPrefix(strings.ToLower(line), "content-length:") {
					clen, _ = strconv.Atoi(strings.TrimSpace(line[len("content-length:"):]))
				}
			}
			if clen <= 0 {
				continue
			}
			body := make([]byte, clen)
			if _, err := io.ReadFull(br, body); err != nil {
				return
			}
			var req rpcEnvelope
			if json.Unmarshal(body, &req) != nil {
				continue
			}

			var id int64
			_ = json.Unmarshal(req.ID, &id)

			switch req.Method {
			case "initialize":
				writeMockLSP(serverW, map[string]any{
					"jsonrpc": "2.0",
					"id":      id,
					"result":  map[string]any{"capabilities": map[string]any{}},
				})
			case "initialized":
				// Push a diagnostic notification.
				writeMockLSP(serverW, map[string]any{
					"jsonrpc": "2.0",
					"method":  "textDocument/publishDiagnostics",
					"params": map[string]any{
						"uri": "file:///tmp/demo/main.go",
						"diagnostics": []map[string]any{
							{
								"range": map[string]any{
									"start": map[string]any{"line": 4, "character": 2},
									"end":   map[string]any{"line": 4, "character": 10},
								},
								"severity": 1,
								"source":   "gopls",
								"message":  "undefined: foo",
							},
						},
					},
				})
			case "textDocument/hover":
				writeMockLSP(serverW, map[string]any{
					"jsonrpc": "2.0",
					"id":      id,
					"result": map[string]any{
						"contents": map[string]any{
							"kind":  "markdown",
							"value": "func Println(a ...any)",
						},
					},
				})
			case "textDocument/completion":
				writeMockLSP(serverW, map[string]any{
					"jsonrpc": "2.0",
					"id":      id,
					"result": map[string]any{
						"items": []map[string]any{
							{"label": "Println", "kind": 3, "detail": "func(a ...any)"},
						},
					},
				})
			case "textDocument/definition":
				writeMockLSP(serverW, map[string]any{
					"jsonrpc": "2.0",
					"id":      id,
					"result": map[string]any{
						"uri": "file:///tmp/demo/defs.go",
						"range": map[string]any{
							"start": map[string]any{"line": 9, "character": 5},
							"end":   map[string]any{"line": 9, "character": 12},
						},
					},
				})
			}
		}
	}()

	cl := newClient("/tmp/demo", "mock-gopls", clientR, clientW, nil, func(ev DiagnosticsEvent) {
		diagCh <- ev
	})
	defer cl.close()

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	if err := cl.initialize(ctx); err != nil {
		t.Fatalf("initialize failed: %v", err)
	}

	select {
	case ev := <-diagCh:
		if len(ev.Diagnostics) != 1 || ev.Diagnostics[0].Line != 5 || ev.Diagnostics[0].Severity != "error" {
			t.Fatalf("unexpected diagnostic event: %+v", ev)
		}
	case <-time.After(2 * time.Second):
		t.Fatalf("timed out waiting for publishDiagnostics")
	}

	svc := NewService()
	cl.languages = []string{"go"}
	svc.clients["/tmp/demo::go"] = cl

	hover, err := svc.Hover("/tmp/demo", "go", "/tmp/demo/main.go", 1, 1)
	if err != nil || !strings.Contains(hover.Contents, "Println") {
		t.Fatalf("unexpected hover: %+v err=%v", hover, err)
	}

	items, err := svc.Complete("/tmp/demo", "go", "/tmp/demo/main.go", 1, 1)
	if err != nil || len(items) != 1 || items[0].Label != "Println" {
		t.Fatalf("unexpected completions: %+v err=%v", items, err)
	}

	def, err := svc.Definition("/tmp/demo", "go", "/tmp/demo/main.go", 1, 1)
	if err != nil || def == nil || def.FilePath != "/tmp/demo/defs.go" || def.Line != 10 || def.Col != 6 {
		t.Fatalf("unexpected definition: %+v err=%v", def, err)
	}
}
