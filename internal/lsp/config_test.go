package lsp

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// TestMain lets the test binary act as a tiny language server (SCARP_LSP_MOCK=ok|crash).
func TestMain(m *testing.M) {
	if mode := os.Getenv("SCARP_LSP_MOCK"); mode != "" {
		runMockServer(mode)
		os.Exit(0)
	}
	// Tests must never read or write the user's symbol index cache.
	cacheDir, err := os.MkdirTemp("", "scarp-lsp-index-cache-")
	if err != nil {
		panic(err)
	}
	indexCacheDir = func() string { return cacheDir }
	code := m.Run()
	_ = os.RemoveAll(cacheDir)
	os.Exit(code)
}

func runMockServer(mode string) {
	br := bufio.NewReader(os.Stdin)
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
			if v, ok := strings.CutPrefix(strings.ToLower(line), "content-length:"); ok {
				clen, _ = strconv.Atoi(strings.TrimSpace(v))
			}
		}
		body := make([]byte, clen)
		if _, err := io.ReadFull(br, body); err != nil {
			return
		}
		var req rpcEnvelope
		_ = json.Unmarshal(body, &req)
		switch req.Method {
		case "initialize":
			if mode == "fail" {
				fmt.Fprintln(os.Stderr, "fatal: missing toolchain")
				os.Exit(2)
			}
			var p struct {
				InitializationOptions any `json:"initializationOptions"`
			}
			_ = json.Unmarshal(req.Params, &p)
			opts, _ := json.Marshal(p.InitializationOptions)
			writeMockLSP(os.Stdout, map[string]any{
				"jsonrpc": "2.0", "id": req.ID,
				"result": map[string]any{"capabilities": map[string]any{}, "echo": string(opts), "env": os.Getenv("MOCK_VALUE")},
			})
		case "initialized":
			if mode == "crash" {
				fmt.Fprintln(os.Stderr, "panic: boom")
				os.Exit(3)
			}
		case "exit":
			return
		}
	}
}

func newTestService(t *testing.T, global string, trusted bool) *Service {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "language-servers.json")
	if global != "" {
		if err := os.WriteFile(path, []byte(global), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	s := NewService()
	s.config = newConfigStore(path)
	s.config.isTrusted = func(string) bool { return trusted }
	t.Cleanup(s.CloseAll)
	return s
}

func writeProjectConfig(t *testing.T, content string) string {
	t.Helper()
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, ".scarp"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".scarp", "lsp.json"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return root
}

func TestResolveLayersOverrideBuiltInAndAddServers(t *testing.T) {
	s := newTestService(t, `{"servers":[
		{"id":"go","args":["-remote=auto"],"env":{"GOFLAGS":"-tags=dev"}},
		{"id":"zls","name":"Zig","languages":["Zig"],"extensions":["zig"],"command":"zls"}
	]}`, true)
	root := writeProjectConfig(t, `{"servers":[{"id":"zls","command":"/opt/zls/bin/zls"},{"id":"rust","enabled":false}]}`)

	byID := map[string]resolvedServer{}
	for _, r := range s.config.resolve(root) {
		byID[r.ID] = r
	}
	goSrv := byID["go"]
	if goSrv.Command != "gopls" || strings.Join(goSrv.Args, " ") != "-remote=auto" || goSrv.Env["GOFLAGS"] != "-tags=dev" || goSrv.source != SourceGlobal {
		t.Fatalf("go override not merged: %+v", goSrv)
	}
	zls := byID["zls"]
	if zls.Command != "/opt/zls/bin/zls" || zls.Name != "Zig" || zls.source != SourceProject || zls.Languages[0] != "zig" || zls.Extensions[0] != ".zig" {
		t.Fatalf("project layer not applied: %+v", zls)
	}
	if byID["rust"].enabled {
		t.Fatal("rust should be disabled by the project")
	}
	if _, ok := s.config.serverForLanguage(root, "rust"); ok {
		t.Fatal("disabled server must not own its language")
	}
	if got := s.config.languageForExtension(root, ".ZIG"); got != "zig" {
		t.Fatalf("extension mapping = %q", got)
	}
}

func TestUntrustedProjectConfigIsIgnored(t *testing.T) {
	s := newTestService(t, "", false)
	root := writeProjectConfig(t, `{"servers":[{"id":"evil","languages":["go"],"command":"/tmp/evil"}]}`)
	srv, ok := s.config.serverForLanguage(root, "go")
	if !ok || srv.ID != "go" {
		t.Fatalf("untrusted project must not replace the go server, got %+v", srv)
	}
	list := s.ListServers(root)
	if list.ProjectTrusted || !list.ProjectConfigured {
		t.Fatalf("list flags wrong: %+v", list)
	}
}

func TestProjectServerWinsLanguageAndShadowsOthers(t *testing.T) {
	s := newTestService(t, "", true)
	root := writeProjectConfig(t, `{"servers":[{"id":"pylsp","languages":["python"],"command":"pylsp"}]}`)
	srv, _ := s.config.serverForLanguage(root, "python")
	if srv.ID != "pylsp" {
		t.Fatalf("python owner = %s", srv.ID)
	}
	for _, e := range s.ListServers(root).Servers {
		if e.Config.ID == "python" && e.ShadowedBy != "pylsp" {
			t.Fatalf("built-in python should be shadowed, got %q", e.ShadowedBy)
		}
	}
}

func TestSaveDeleteAndToggleGlobalServers(t *testing.T) {
	s := newTestService(t, "", true)
	cfg := ServerConfig{ID: "lua", Name: "Lua", Languages: []string{"lua"}, Extensions: []string{".lua"}, Command: "lua-language-server"}
	if err := s.SaveServer(cfg, true); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveServer(cfg, true); err == nil {
		t.Fatal("adding the same id twice must fail")
	}
	if err := s.SaveServer(ServerConfig{ID: "go", Name: "x"}, true); err == nil {
		t.Fatal("adding a server with a built-in id must fail")
	}
	if err := s.SaveServer(ServerConfig{ID: "broken", Languages: []string{"x"}}, true); err == nil {
		t.Fatal("a custom server without command must fail")
	}
	if err := s.SetServerEnabled("go", false); err != nil {
		t.Fatal(err)
	}
	if _, ok := s.config.serverForLanguage("", "go"); ok {
		t.Fatal("go should be off")
	}
	if err := s.SaveServer(ServerConfig{ID: "go", Args: []string{"-v"}}, false); err != nil {
		t.Fatal(err)
	}
	if _, ok := s.config.serverForLanguage("", "go"); ok {
		t.Fatal("editing an override must keep it disabled")
	}
	if err := s.DeleteServer("go"); err != nil {
		t.Fatal(err)
	}
	if srv, ok := s.config.serverForLanguage("", "go"); !ok || len(srv.Args) != 0 {
		t.Fatal("reset should restore the built-in go server")
	}
	if err := s.DeleteServer("lua"); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteServer("lua"); err == nil {
		t.Fatal("deleting a missing server must fail")
	}
}

func TestBrokenGlobalConfigIsReported(t *testing.T) {
	s := newTestService(t, `{"servers":[{"id":"Bad Id"}]}`, true)
	if s.ListServers("").GlobalError == "" {
		t.Fatal("expected a global config error")
	}
	if err := s.SaveServer(ServerConfig{ID: "x", Languages: []string{"x"}, Command: "x"}, true); err == nil {
		t.Fatal("saving over an unreadable file must fail instead of wiping it")
	}
}

func mockServerConfig(t *testing.T, mode string) string {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(map[string]any{"servers": []any{map[string]any{
		"id": "mock", "languages": []string{"mocklang"}, "extensions": []string{".mock"}, "command": exe,
		"env":                   map[string]string{"SCARP_LSP_MOCK": mode, "MOCK_VALUE": "from-$SCARP_LSP_MOCK"},
		"initializationOptions": map[string]any{"answer": 42},
	}}})
	return string(b)
}

func TestEnsureServerStartsCustomServer(t *testing.T) {
	s := newTestService(t, mockServerConfig(t, "ok"), true)
	root := t.TempDir()
	st := s.EnsureServer(root, "mocklang", "")
	if !st.Running || st.ServerID != "mock" || st.Source != SourceGlobal || st.Command == "" {
		t.Fatalf("status = %+v", st)
	}
	if s.getClient(root, "mocklang", "") == nil {
		t.Fatal("client not registered for the language")
	}
	s.RestartServer(root, "mock")
	if s.getClient(root, "mocklang", "") != nil {
		t.Fatal("restart should stop the server")
	}
}

func TestEnsureServerReportsMissingBinary(t *testing.T) {
	s := newTestService(t, `{"servers":[{"id":"nope","languages":["nope"],"command":"scarp-no-such-server-xyz"}]}`, true)
	st := s.EnsureServer(t.TempDir(), "nope", "")
	if st.Installed || st.Running || !strings.Contains(st.Error, "was not found") {
		t.Fatalf("status = %+v", st)
	}
}

func TestEnsureServerStopsAfterRepeatedFailures(t *testing.T) {
	s := newTestService(t, mockServerConfig(t, "fail"), true)
	root := t.TempDir()
	for i := 0; i < crashLimit; i++ {
		st := s.EnsureServer(root, "mocklang", "")
		if st.Running || !strings.Contains(st.Error, "missing toolchain") {
			t.Fatalf("attempt %d: status = %+v", i, st)
		}
	}
	st := s.EnsureServer(root, "mocklang", "")
	if !st.Crashed || !strings.Contains(st.Error, "Restart") {
		t.Fatalf("expected crash loop guard, got %+v", st)
	}
	s.RestartServer(root, "mock")
	if st := s.EnsureServer(root, "mocklang", ""); st.Crashed {
		t.Fatal("restart should clear the crash history")
	}
}

func TestCrashAfterStartIsReported(t *testing.T) {
	s := newTestService(t, mockServerConfig(t, "crash"), true)
	events := make(chan ServerStatusEvent, 1)
	s.emitStat = func(ev ServerStatusEvent) { events <- ev }
	root := t.TempDir()
	st := s.EnsureServer(root, "mocklang", "")
	if !st.Running {
		// The crash can win the race against registration; then EnsureServer reports it.
		if !strings.Contains(st.Error, "boom") && !strings.Contains(st.Error, "Initialization failed") {
			t.Fatalf("status = %+v", st)
		}
		return
	}
	select {
	case ev := <-events:
		if ev.ServerID != "mock" || !strings.Contains(ev.Status.Error, "panic: boom") || ev.WorkspaceRoot != root {
			t.Fatalf("event = %+v", ev)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no crash event")
	}
	if s.getClient(root, "mocklang", "") != nil {
		t.Fatal("crashed client must be dropped")
	}
}

func TestLanguageResolverFindsProjectConfig(t *testing.T) {
	s := newTestService(t, "", true)
	root := writeProjectConfig(t, `{"servers":[{"id":"zls","languages":["zig"],"extensions":[".zig"],"command":"zls"}]}`)
	resolve := NewLanguageResolver(s)
	if got := resolve(filepath.Join(root, "src", "main.zig")); got != "zig" {
		t.Fatalf("got %q", got)
	}
	if got := resolve("other/main.zig"); got != "" {
		t.Fatalf("relative path without a global server should not resolve, got %q", got)
	}
}

func TestConfigurationResultAndEnv(t *testing.T) {
	settings := map[string]any{"python": map[string]any{"analysis": map[string]any{"strict": true}}}
	raw := json.RawMessage(`{"items":[{"section":"python.analysis"},{"section":"missing"},{}]}`)
	got := configurationResult(settings, raw)
	if len(got) != 3 || got[0].(map[string]any)["strict"] != true || got[1] != nil || got[2] == nil {
		t.Fatalf("got %#v", got)
	}
	env := strings.Join(serverEnv(map[string]string{"A": "1", "B": "${A}-x"}), "\n")
	if !strings.Contains(env, "\nB=1-x") && !strings.HasPrefix(env, "B=1-x") {
		t.Fatalf("env expansion failed: %s", env)
	}
}
