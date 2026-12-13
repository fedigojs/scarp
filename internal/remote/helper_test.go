package remote

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"scarp/internal/remotehelper/client"
	"scarp/internal/remotehelper/protocol"
	"scarp/internal/remotehelper/server"
)

type memPipeRWC struct {
	r *io.PipeReader
	w *io.PipeWriter
}

func (p *memPipeRWC) Read(b []byte) (int, error)  { return p.r.Read(b) }
func (p *memPipeRWC) Write(b []byte) (int, error) { return p.w.Write(b) }
func (p *memPipeRWC) Close() error {
	_ = p.w.Close()
	return p.r.Close()
}

func attachTestHelper(t *testing.T, svc *Service, alias string, root string) *client.Client {
	t.Helper()
	c2sR, c2sW := io.Pipe()
	s2cR, s2cW := io.Pipe()

	ctx, cancel := context.WithCancel(context.Background())
	srv := server.New(server.Options{Version: "1.5.0"})
	go func() {
		_ = srv.Serve(ctx, c2sR, s2cW)
		_ = s2cW.Close()
	}()
	cli := client.New(&memPipeRWC{r: s2cR, w: c2sW}, func() {
		cancel()
		_ = c2sR.Close()
	})
	t.Cleanup(func() {
		cli.Shutdown()
		cancel()
	})

	if _, err := cli.Initialize(ctx, "1.5.0", protocol.ResourceLimits{}); err != nil {
		t.Fatalf("Initialize: %v", err)
	}
	res, err := cli.OpenWorkspace(ctx, root, true)
	if err != nil {
		t.Fatalf("OpenWorkspace: %v", err)
	}

	hh := svc.getHostHelper(alias)
	hh.mu.Lock()
	hh.cli = cli
	hh.status.State = "running"
	hh.status.Version = "1.5.0"
	hh.workspaces[root] = res.WorkspaceID
	hh.wsTrusted[root] = true
	hh.mu.Unlock()
	return cli
}

func TestRemoteServiceUsesHelperAndEnforcesConflicts(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	wsDir := t.TempDir()
	wsReal, err := filepath.EvalSymlinks(wsDir)
	if err != nil {
		t.Fatal(err)
	}
	fileA := filepath.Join(wsReal, "main.go")
	if err := os.WriteFile(fileA, []byte("package main\nfunc helloHelper() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	svc := NewService()
	attachTestHelper(t, svc, "prod1", wsReal)

	// ListRemoteDir served via helper.
	listing, err := svc.ListRemoteDir("prod1", wsReal)
	if err != nil || len(listing.Entries) != 1 || listing.Entries[0].Name != "main.go" {
		t.Fatalf("ListRemoteDir via helper failed: %+v err=%v", listing, err)
	}

	// ReadRemoteFile returns ContentSHA.
	fc, err := svc.ReadRemoteFile("prod1", fileA)
	if err != nil || fc.ContentSHA == "" {
		t.Fatalf("ReadRemoteFile via helper failed: %+v err=%v", fc, err)
	}

	// WriteRemoteFileChecked rejects stale expectedHash as a hard error (no silent plain-SSH overwrite!).
	if _, err := svc.WriteRemoteFileChecked("prod1", fileA, "changed", "0000stale"); err == nil || !strings.Contains(err.Error(), "conflict") {
		t.Fatalf("expected conflict error on stale expectedHash, got %v", err)
	}

	// WriteRemoteFileChecked with matching SHA succeeds.
	wfc, err := svc.WriteRemoteFileChecked("prod1", fileA, "package main\nfunc updatedHelper() {}\n", fc.ContentSHA)
	if err != nil || wfc.ContentSHA == fc.ContentSHA {
		t.Fatalf("WriteRemoteFileChecked matching hash failed: %+v err=%v", wfc, err)
	}

	// QuickOpenRemoteFilesQuery & SearchRemoteInProject use helper index & return canonical ssh:// URIs.
	qo, err := svc.QuickOpenRemoteFilesQuery("prod1", wsReal, "main", 20)
	if err != nil || len(qo) != 1 || qo[0].Path != "ssh://prod1"+fileA {
		t.Fatalf("QuickOpenRemoteFilesQuery failed: %+v err=%v", qo, err)
	}
	sr, err := svc.SearchRemoteInProject("prod1", wsReal, "updatedHelper", false, true, "", 50)
	if err != nil || sr.TotalMatches != 1 || sr.Files[0].Path != "ssh://prod1"+fileA {
		t.Fatalf("SearchRemoteInProject failed: %+v err=%v", sr, err)
	}
}

func TestHelperCrashGuardTransitionsToFailed(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	svc := NewService()
	var statuses []HelperStatus
	svc.helperEmit = func(st HelperStatus) { statuses = append(statuses, st) }

	hh := svc.getHostHelper("badhost")
	// Simulate 2 rapid failures within 60s -> must transition to "failed" without looping.
	svc.handleHelperFailure(hh, errors.New("crash 1"))
	svc.handleHelperFailure(hh, errors.New("crash 2"))

	hh.mu.Lock()
	state := hh.status.State
	hh.mu.Unlock()
	if state != "failed" {
		t.Fatalf("expected failed state after 2 crashes, got %q", state)
	}
	if len(statuses) == 0 || statuses[len(statuses)-1].State != "failed" {
		t.Fatalf("expected emitted failed status, got %+v", statuses)
	}
}
