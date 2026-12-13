package server_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"scarp/internal/remotehelper/client"
	"scarp/internal/remotehelper/protocol"
	"scarp/internal/remotehelper/server"
)

type pipeRWC struct {
	r *io.PipeReader
	w *io.PipeWriter
}

func (p *pipeRWC) Read(b []byte) (int, error)  { return p.r.Read(b) }
func (p *pipeRWC) Write(b []byte) (int, error) { return p.w.Write(b) }
func (p *pipeRWC) Close() error {
	_ = p.w.Close()
	return p.r.Close()
}

func startInMemoryHelper(t *testing.T, opts server.Options) (*client.Client, func()) {
	t.Helper()
	c2sR, c2sW := io.Pipe()
	s2cR, s2cW := io.Pipe()

	ctx, cancel := context.WithCancel(context.Background())
	srv := server.New(opts)
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = srv.Serve(ctx, c2sR, s2cW)
		_ = s2cW.Close()
	}()

	cli := client.New(&pipeRWC{r: s2cR, w: c2sW}, func() {
		cancel()
		_ = c2sR.Close()
	})
	cleanup := func() {
		cli.Shutdown()
		cancel()
		<-done
	}
	t.Cleanup(cleanup)
	return cli, cleanup
}

func TestPathConfinement(t *testing.T) {
	cli, _ := startInMemoryHelper(t, server.Options{Version: "1.4.0"})
	ctx := context.Background()
	if _, err := cli.Initialize(ctx, "1.4.0", protocol.ResourceLimits{}); err != nil {
		t.Fatalf("Initialize: %v", err)
	}

	outside := t.TempDir()
	outsideSecret := filepath.Join(outside, "secret.txt")
	if err := os.WriteFile(outsideSecret, []byte("top-secret"), 0o600); err != nil {
		t.Fatal(err)
	}

	wsDir := t.TempDir()
	wsReal, err := filepath.EvalSymlinks(wsDir)
	if err != nil {
		t.Fatal(err)
	}
	insideFile := filepath.Join(wsReal, "hello world.txt")
	if err := os.WriteFile(insideFile, []byte("safe"), 0o644); err != nil {
		t.Fatal(err)
	}
	newlineFile := filepath.Join(wsReal, "line\nname.txt")
	if err := os.WriteFile(newlineFile, []byte("newline-ok"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Symlink escaping root and symlink loop.
	escapeLink := filepath.Join(wsReal, "escape.txt")
	if err := os.Symlink(outsideSecret, escapeLink); err != nil {
		t.Fatal(err)
	}
	loopA := filepath.Join(wsReal, "loopA")
	loopB := filepath.Join(wsReal, "loopB")
	_ = os.Symlink(loopB, loopA)
	_ = os.Symlink(loopA, loopB)

	if _, err := cli.OpenWorkspace(ctx, wsReal, true); err != nil {
		t.Fatalf("OpenWorkspace: %v", err)
	}

	// Paths that MUST be rejected with outside_workspace.
	forbidden := []struct {
		name string
		path string
	}{
		{"dotdot escape", filepath.Join(wsReal, "..", filepath.Base(outside), "secret.txt")},
		{"absolute outside", outsideSecret},
		{"relative path", "hello world.txt"},
		{"symlink to outside", escapeLink},
		{"symlink loop", loopA},
	}
	for _, tc := range forbidden {
		t.Run("read_"+tc.name, func(t *testing.T) {
			_, err := cli.ReadFile(ctx, tc.path, 0)
			var rpcErr *protocol.RPCError
			if !errors.As(err, &rpcErr) || rpcErr.StringCode() != protocol.ErrOutsideWorkspace {
				t.Fatalf("expected outside_workspace for %s (%q), got %v", tc.name, tc.path, err)
			}
		})
		t.Run("write_"+tc.name, func(t *testing.T) {
			_, err := cli.WriteFile(ctx, protocol.FSWriteParams{Path: tc.path, Content: "pwned"})
			var rpcErr *protocol.RPCError
			if !errors.As(err, &rpcErr) || rpcErr.StringCode() != protocol.ErrOutsideWorkspace {
				t.Fatalf("expected outside_workspace write for %s (%q), got %v", tc.name, tc.path, err)
			}
		})
	}

	// Deleting workspace root itself must be refused.
	if err := cli.Delete(ctx, wsReal); err == nil {
		t.Fatal("expected deleting workspace root to fail")
	}

	// Spaces & newlines inside root work fine.
	if res, err := cli.ReadFile(ctx, insideFile, 0); err != nil || res.Content != "safe" {
		t.Fatalf("ReadFile space filename failed: %v %+v", err, res)
	}
	if res, err := cli.ReadFile(ctx, newlineFile, 0); err != nil || res.Content != "newline-ok" {
		t.Fatalf("ReadFile newline filename failed: %v %+v", err, res)
	}

	// External symlink is listed in fs/list (for visibility) without exposing its target.
	list, err := cli.ListDir(ctx, wsReal, false)
	if err != nil {
		t.Fatalf("ListDir: %v", err)
	}
	foundLink := false
	for _, e := range list.Entries {
		if e.Name == "escape.txt" && e.IsSymlink {
			foundLink = true
		}
	}
	if !foundLink {
		t.Fatalf("expected escape.txt symlink entry in ListDir: %+v", list.Entries)
	}
}

func TestAtomicWriteConflictAndSymlink(t *testing.T) {
	cli, _ := startInMemoryHelper(t, server.Options{Version: "1.4.0"})
	ctx := context.Background()
	_, _ = cli.Initialize(ctx, "1.4.0", protocol.ResourceLimits{})

	wsDir := t.TempDir()
	wsReal, _ := filepath.EvalSymlinks(wsDir)
	_, err := cli.OpenWorkspace(ctx, wsReal, true)
	if err != nil {
		t.Fatal(err)
	}

	// 1. Mode preserved + conflict detection.
	target := filepath.Join(wsReal, "config.env")
	if err := os.WriteFile(target, []byte("A=1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	readRes, err := cli.ReadFile(ctx, target, 0)
	if err != nil {
		t.Fatal(err)
	}

	// Modify file behind client's back -> expectedHash must trigger ErrConflict.
	if err := os.WriteFile(target, []byte("A=2\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err = cli.WriteFile(ctx, protocol.FSWriteParams{
		Path:         target,
		Content:      "A=3\n",
		ExpectedHash: readRes.ContentSHA,
	})
	var rpcErr *protocol.RPCError
	if !errors.As(err, &rpcErr) || rpcErr.StringCode() != protocol.ErrConflict {
		t.Fatalf("expected conflict error, got %v", err)
	}

	// Write with up-to-date hash succeeds and preserves 0600 mode.
	sum2 := sha256.Sum256([]byte("A=2\n"))
	wres, err := cli.WriteFile(ctx, protocol.FSWriteParams{
		Path:         target,
		Content:      "A=3\n",
		ExpectedHash: hex.EncodeToString(sum2[:]),
	})
	if err != nil {
		t.Fatalf("WriteFile with matching hash: %v", err)
	}
	if wres.Size != 4 {
		t.Fatalf("expected size 4, got %d", wres.Size)
	}
	st, err := os.Stat(target)
	if err != nil {
		t.Fatal(err)
	}
	if st.Mode().Perm() != 0o600 {
		t.Fatalf("expected 0600 mode preserved, got %o", st.Mode().Perm())
	}

	// 2. Writing through an in-workspace symlink keeps the symlink intact.
	realFile := filepath.Join(wsReal, "real.txt")
	linkFile := filepath.Join(wsReal, "link.txt")
	if err := os.WriteFile(realFile, []byte("orig"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(realFile, linkFile); err != nil {
		t.Fatal(err)
	}
	if _, err := cli.WriteFile(ctx, protocol.FSWriteParams{Path: linkFile, Content: "updated"}); err != nil {
		t.Fatalf("WriteFile through symlink: %v", err)
	}
	linfo, err := os.Lstat(linkFile)
	if err != nil || linfo.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("expected link.txt to remain a symlink, got err=%v mode=%v", err, linfo)
	}
	got, _ := os.ReadFile(realFile)
	if string(got) != "updated" {
		t.Fatalf("expected real.txt updated, got %q", string(got))
	}

	// No temp files left behind.
	entries, _ := os.ReadDir(wsReal)
	for _, e := range entries {
		if strings.Contains(e.Name(), ".scarp-") && strings.HasSuffix(e.Name(), ".tmp") {
			t.Fatalf("leftover temp file found: %s", e.Name())
		}
	}
}

func TestProtocolCompatibilityAndUnknownMethod(t *testing.T) {
	cli, _ := startInMemoryHelper(t, server.Options{Version: "1.4.0"})
	ctx := context.Background()

	// Major version mismatch rejected.
	var badInit protocol.InitializeResult
	err := cli.Call(ctx, protocol.MethodInitialize, protocol.InitializeParams{
		ProtocolVersion: 99,
		ClientVersion:   "99.0.0",
	}, &badInit)
	if !client.IsUnsupported(err) {
		t.Fatalf("expected unsupported error on major mismatch, got %v", err)
	}

	// Normal init with different minor succeeds.
	var okInit protocol.InitializeResult
	err = cli.Call(ctx, protocol.MethodInitialize, protocol.InitializeParams{
		ProtocolVersion: protocol.ProtocolMajor,
		ProtocolMinor:   7,
		ClientVersion:   "1.5.0",
	}, &okInit)
	if err != nil || okInit.HelperVersion != "1.4.0" {
		t.Fatalf("expected handshake success, got res=%+v err=%v", okInit, err)
	}

	// Unknown method returns unsupported so client can fall back.
	err = cli.Call(ctx, "future/nonexistent", map[string]any{}, nil)
	if !client.IsUnsupported(err) {
		t.Fatalf("expected unsupported for unknown method, got %v", err)
	}
}

func TestIndexFuzzySearchAndToolsDetect(t *testing.T) {
	cacheDir := t.TempDir()
	cli, _ := startInMemoryHelper(t, server.Options{Version: "1.4.0", CacheDir: cacheDir})
	ctx := context.Background()
	_, _ = cli.Initialize(ctx, "1.4.0", protocol.ResourceLimits{})

	wsDir := t.TempDir()
	wsReal, _ := filepath.EvalSymlinks(wsDir)

	// Build fixture tree with ignored folders + monorepo sub-projects.
	mustWrite := func(rel, content string) {
		p := filepath.Join(wsReal, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	mustWrite(".gitignore", "*.log\nsecret_dir/\n")
	mustWrite("backend/pyproject.toml", "[project]\nname = 'api'\n")
	mustWrite("backend/.venv/bin/python", "#!/bin/sh\n")
	mustWrite("backend/app/auth_service.py", "def verify_token(tok):\n    return tok == 'needle_value'\n")
	mustWrite("frontend/package.json", `{"name":"web"}`)
	mustWrite("frontend/src/LoginForm.svelte", "<script>const token = 'needle_value';</script>\n")
	mustWrite("node_modules/pkg/index.js", "needle_value should be ignored\n")
	mustWrite("debug.log", "needle_value ignored by gitignore\n")
	mustWrite("secret_dir/hidden.txt", "needle_value ignored dir\n")

	wsRes, err := cli.OpenWorkspace(ctx, wsReal, true)
	if err != nil {
		t.Fatalf("OpenWorkspace: %v", err)
	}

	// Fuzzy Go to File finds auth_service.py and skips ignored files.
	filesRes, err := cli.IndexFiles(ctx, wsRes.WorkspaceID, "authsvc", 20)
	if err != nil {
		t.Fatalf("IndexFiles: %v", err)
	}
	if len(filesRes.Files) == 0 || filesRes.Files[0].RelPath != "backend/app/auth_service.py" {
		t.Fatalf("expected auth_service.py top fuzzy match, got %+v", filesRes.Files)
	}

	// Trigram search finds exactly the 2 non-ignored files.
	searchRes, err := cli.SearchText(ctx, protocol.SearchTextParams{
		WorkspaceID: wsRes.WorkspaceID,
		Query:       "needle_value",
	})
	if err != nil {
		t.Fatalf("SearchText: %v", err)
	}
	if !searchRes.UsedTrigrams {
		t.Fatal("expected trigram index to be used for literal query >= 3 bytes")
	}
	if searchRes.TotalMatches != 2 || len(searchRes.Files) != 2 {
		t.Fatalf("expected 2 matches in 2 files (ignoring node_modules & .gitignore), got %+v", searchRes)
	}

	// Include glob filters cleanly.
	pyOnly, err := cli.SearchText(ctx, protocol.SearchTextParams{
		WorkspaceID: wsRes.WorkspaceID,
		Query:       "needle_value",
		Include:     "*.py",
	})
	if err != nil || pyOnly.TotalMatches != 1 {
		t.Fatalf("expected 1 match with *.py include, got %+v err=%v", pyOnly, err)
	}

	// Stage 3 tools/detect discovers both monorepo sub-projects and .venv.
	toolsRes, err := cli.ToolsDetect(ctx, wsRes.WorkspaceID)
	if err != nil {
		t.Fatalf("ToolsDetect: %v", err)
	}
	if len(toolsRes.SubProjects) < 2 {
		t.Fatalf("expected at least 2 monorepo sub-projects, got %+v", toolsRes.SubProjects)
	}
	foundVenv := false
	for _, sp := range toolsRes.SubProjects {
		if sp.RelRoot == "backend" && sp.PythonVenv != "" {
			foundVenv = true
		}
	}
	if !foundVenv {
		t.Fatalf("expected backend sub-project with PythonVenv, got %+v", toolsRes.SubProjects)
	}
}

func TestWatchPollingFallback(t *testing.T) {
	cli, _ := startInMemoryHelper(t, server.Options{
		Version:      "1.4.0",
		PollInterval: 80 * time.Millisecond,
	})
	ctx := context.Background()
	// Force MaxWatchedDirs=1 on a workspace with >1 dirs to trigger polling fallback deterministically.
	_, err := cli.Initialize(ctx, "1.4.0", protocol.ResourceLimits{MaxWatchedDirs: 1})
	if err != nil {
		t.Fatal(err)
	}

	wsDir := t.TempDir()
	wsReal, _ := filepath.EvalSymlinks(wsDir)
	_ = os.MkdirAll(filepath.Join(wsReal, "sub1"), 0o755)
	_ = os.MkdirAll(filepath.Join(wsReal, "sub2"), 0o755)

	var mu sync.Mutex
	var gotEvents []protocol.WatchChangeEvent
	gotCh := make(chan struct{}, 1)
	cli.OnWatchChanges(func(n protocol.WatchChangesNotification) {
		mu.Lock()
		gotEvents = append(gotEvents, n.Events...)
		mu.Unlock()
		select {
		case gotCh <- struct{}{}:
		default:
		}
	})

	wsRes, err := cli.OpenWorkspace(ctx, wsReal, true)
	if err != nil {
		t.Fatal(err)
	}
	if wsRes.WatchMode != "polling" || wsRes.WatchHint == "" {
		t.Fatalf("expected polling fallback with hint, got mode=%q hint=%q", wsRes.WatchMode, wsRes.WatchHint)
	}

	// Create a new file on disk -> polling fallback must emit watch/changes.
	newFile := filepath.Join(wsReal, "sub1", "created.txt")
	if err := os.WriteFile(newFile, []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}

	select {
	case <-gotCh:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for polling watch/changes event")
	}

	mu.Lock()
	defer mu.Unlock()
	found := false
	for _, ev := range gotEvents {
		if ev.RelPath == "sub1/created.txt" && ev.Kind == "created" {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected created event for sub1/created.txt, got %+v", gotEvents)
	}
}

func TestLSPProxyRoundTrip(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX sh mock LSP server")
	}
	cli, _ := startInMemoryHelper(t, server.Options{Version: "1.4.0"})
	ctx := context.Background()
	_, _ = cli.Initialize(ctx, "1.4.0", protocol.ResourceLimits{})

	wsDir := t.TempDir()
	wsReal, _ := filepath.EvalSymlinks(wsDir)
	wsRes, err := cli.OpenWorkspace(ctx, wsReal, true)
	if err != nil {
		t.Fatal(err)
	}

	// Tiny echo LSP server written in POSIX sh/python3 (or cat, which echoes Content-Length frames verbatim!).
	gotCh := make(chan protocol.LSPNotification, 4)
	cli.OnLSPNotification(func(n protocol.LSPNotification) {
		gotCh <- n
	})

	startRes, err := cli.LSPStart(ctx, protocol.LSPStartParams{
		WorkspaceID: wsRes.WorkspaceID,
		ServerID:    "mock",
		Root:        wsReal,
		Command:     "cat",
		Trusted:     true,
	})
	if err != nil {
		t.Fatalf("LSPStart: %v", err)
	}

	payload := json.RawMessage(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}`)
	if err := cli.LSPMessage(ctx, startRes.SessionID, payload); err != nil {
		t.Fatalf("LSPMessage: %v", err)
	}

	select {
	case note := <-gotCh:
		if note.SessionID != startRes.SessionID || string(note.Payload) != string(payload) {
			t.Fatalf("unexpected LSP notification: %+v", note)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for proxied LSP frame")
	}

	if err := cli.LSPStop(ctx, startRes.SessionID); err != nil {
		t.Fatalf("LSPStop: %v", err)
	}
}
