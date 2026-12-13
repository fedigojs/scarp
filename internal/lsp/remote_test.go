package lsp

import (
	"encoding/json"
	"testing"
)

type mockRemoteLSPTransport struct {
	running   bool
	onNotify  func(payload []byte, exited bool, errMsg, stderr string)
	sent      []json.RawMessage
	started   bool
	stopped   bool
	sessionID string
}

func (m *mockRemoteLSPTransport) HasRunningHelper(_ string) bool { return m.running }

func (m *mockRemoteLSPTransport) StartRemoteLSP(
	_ string, _ string, _ string, _ string, command string, _ []string, _ map[string]string, _ bool,
	onNotify func(payload []byte, exited bool, errMsg, stderr string),
) (string, string, error) {
	m.started = true
	m.sessionID = "remote-lsp-1"
	m.onNotify = onNotify
	return m.sessionID, "/usr/local/bin/" + command, nil
}

func (m *mockRemoteLSPTransport) SendRemoteLSPMessage(_ string, _ string, payload []byte) error {
	cp := append([]byte(nil), payload...)
	m.sent = append(m.sent, json.RawMessage(cp))

	var req struct {
		ID     json.RawMessage `json:"id"`
		Method string          `json:"method"`
	}
	_ = json.Unmarshal(payload, &req)
	switch req.Method {
	case "initialize":
		resp, _ := json.Marshal(map[string]any{
			"jsonrpc": "2.0",
			"id":      req.ID,
			"result":  map[string]any{"capabilities": map[string]any{}},
		})
		go m.onNotify(resp, false, "", "")
	case "textDocument/definition":
		resp, _ := json.Marshal(map[string]any{
			"jsonrpc": "2.0",
			"id":      req.ID,
			"result": map[string]any{
				"uri": "file:///srv/app/target.go",
				"range": map[string]any{
					"start": map[string]int{"line": 9, "character": 4},
					"end":   map[string]int{"line": 9, "character": 12},
				},
			},
		})
		go m.onNotify(resp, false, "", "")
	}
	return nil
}

func (m *mockRemoteLSPTransport) StopRemoteLSP(_ string, _ string) error {
	m.stopped = true
	if m.onNotify != nil {
		m.onNotify(nil, true, "", "")
	}
	return nil
}

func TestRemoteLSPProxyAndURIRewriting(t *testing.T) {
	if got := pathToURI("ssh://prod-1/srv/app/main.go"); got != "file:///srv/app/main.go" {
		t.Fatalf("pathToURI(ssh://...) = %q, want file:///srv/app/main.go", got)
	}
	if got := uriToPathInWorkspace("ssh://prod-1/srv/app", "file:///srv/app/main.go"); got != "ssh://prod-1/srv/app/main.go" {
		t.Fatalf("uriToPathInWorkspace = %q, want ssh://prod-1/srv/app/main.go", got)
	}

	svc := NewService()
	mt := &mockRemoteLSPTransport{running: true}
	SetRemoteTransport(svc, mt)

	wsRoot := "ssh://prod-1/srv/app"
	filePath := "ssh://prod-1/srv/app/main.go"

	st := svc.EnsureServer(wsRoot, "go", filePath)
	if !st.Running || !mt.started {
		t.Fatalf("expected remote go LSP running, got %+v", st)
	}
	defer svc.CloseAll()

	// Go to Definition must rewrite server's file:///srv/app/target.go -> ssh://prod-1/srv/app/target.go!
	loc, err := svc.Definition(wsRoot, "go", filePath, 1, 1)
	if err != nil {
		t.Fatalf("Definition: %v", err)
	}
	if loc == nil || loc.FilePath != "ssh://prod-1/srv/app/target.go" || loc.Line != 10 || loc.Col != 5 {
		t.Fatalf("unexpected rewritten DefinitionLocation: %+v", loc)
	}
}
