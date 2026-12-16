package debug

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"scarp/internal/tools"
)

// jsTestPackage makes a package whose node_modules is a link to dir's node_modules (a real
// vitest/jest install), with one TypeScript test file.
// linkedTempDir is an empty project folder reached through a symlink, the way every
// temp folder on macOS is (/var -> /private/var) and projects opened through a link are:
// runtimes and debug info report real paths, the editor uses the linked one.
func linkedTempDir(t *testing.T) string {
	t.Helper()
	link := filepath.Join(t.TempDir(), "linked")
	if err := os.Symlink(t.TempDir(), link); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	return link
}

func jsTestPackage(t *testing.T, modules, pkgJSON, name, src string) (root, file string) {
	t.Helper()
	root = linkedTempDir(t)
	web := filepath.Join(root, "web")
	file = filepath.Join(web, "src", name)
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(web, "package.json"), []byte(pkgJSON), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(modules, filepath.Join(web, "node_modules")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	return root, file
}

// Debugging a vitest test: vitest runs a transformed copy of the file in a worker, so a
// breakpoint on the user's line must land on the right generated line (source map), and the
// paused frame must point back at the .ts file and line the user sees.
func TestDebugVitestTestStopsOnSourceLine(t *testing.T) {
	modules, _ := filepath.Abs("../../frontend/node_modules")
	if tools.FindBinary("node") == "" {
		t.Skip("node not installed")
	}
	if _, err := os.Stat(filepath.Join(modules, "vitest", "vitest.mjs")); err != nil {
		t.Skip("frontend/node_modules has no vitest (run npm ci in frontend)")
	}
	src := `import { describe, expect, it } from "vitest";

type N = number;

describe("calc", () => {
  it("doubles", () => {
    const input: N = 21;
    const doubled: N = input * 2;
    expect(doubled).toBe(42);
  });
  it("other", () => {
    expect(1).toBe(1);
  });
});
`
	root, file := jsTestPackage(t, modules, `{"devDependencies":{"vitest":"*"}}`, "calc.test.ts", src)
	stopped := make(chan DebugEvent, 4)
	ended := make(chan struct{}, 1)
	svc := NewService()
	svc.emitEvt = func(ev DebugEvent) {
		switch ev.Type {
		case "stopped":
			stopped <- ev
		case "terminated":
			ended <- struct{}{}
		}
	}
	defer svc.StopDebug()
	if _, err := svc.StartDebug(DebugLaunchRequest{
		WorkspaceRoot: root,
		FilePath:      file,
		Language:      "typescript",
		Mode:          "test",
		TestName:      "doubles",
		SuiteName:     "calc",
		Breakpoints:   map[string][]int{file: {9}},
	}); err != nil {
		t.Fatal(err)
	}
	sess := nodeSession(t, svc)
	select {
	case <-stopped:
	case <-time.After(60 * time.Second):
		t.Fatal("never stopped at the breakpoint")
	}
	frames, err := svc.GetStackFrames()
	if err != nil || len(frames) == 0 {
		t.Fatalf("frames %+v err %v", frames, err)
	}
	if frames[0].File != file || frames[0].Line != 9 {
		t.Fatalf("paused at %s:%d, want %s:9", frames[0].File, frames[0].Line, file)
	}
	ev, err := svc.Evaluate(frames[0].ID, "doubled")
	if err != nil || ev.Result != "42" {
		t.Fatalf("doubled = %+v, %v", ev, err)
	}
	// When the run is over the session must end: node waits for the inspector to disconnect,
	// and the debugger used to stay "running" forever.
	if err := svc.Continue(); err != nil {
		t.Fatal(err)
	}
	select {
	case <-ended:
	case <-time.After(30 * time.Second):
		t.Fatal("debug session did not end after the test run finished")
	}
	// The session ends with the process, not with the inspector connection: vitest kept
	// running (reporting, writing its cache into the project) after "terminated", and
	// cleaning the project up then failed with "directory not empty".
	if sess.cmd.ProcessState == nil {
		t.Fatal(`"terminated" was sent while vitest was still running`)
	}
}

func nodeSession(t *testing.T, svc *Service) *cdpSession {
	t.Helper()
	svc.mu.Lock()
	defer svc.mu.Unlock()
	sess, ok := svc.session.(*cdpSession)
	if !ok {
		t.Fatalf("session is %T, want a Node.js inspector session", svc.session)
	}
	return sess
}
