package debug

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Debugging a Rust test: cargo builds the test binary of the file's own crate (a workspace
// member here), lldb-dap runs only the chosen test and stops on the user's breakpoint.
func TestDebugRustTestStopsAtBreakpoint(t *testing.T) {
	if _, err := exec.LookPath("cargo"); err != nil {
		t.Skip("cargo not installed")
	}
	if findLLDBDAP() == "" {
		t.Skip("lldb-dap not installed")
	}
	root := linkedTempDir(t)
	files := map[string]string{
		"Cargo.toml":             "[workspace]\nmembers = [\"crates/core\"]\nresolver = \"2\"\n",
		"crates/core/Cargo.toml": "[package]\nname = \"core_dbg\"\nversion = \"0.1.0\"\nedition = \"2021\"\n",
		"crates/core/src/lib.rs": `pub fn add(a: i32, b: i32) -> i32 {
    a + b
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn adds() {
        let sum = add(40, 2);
        let doubled = sum * 2;
        assert_eq!(doubled, 84);
    }

    #[test]
    fn other() {
        panic!("must not run");
    }
}
`,
	}
	for rel, c := range files {
		p := filepath.Join(root, rel)
		_ = os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(c), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	lib := filepath.Join(root, "crates/core/src/lib.rs")
	stopped := make(chan DebugEvent, 4)
	ended := make(chan struct{}, 1)
	var out strings.Builder
	svc := NewService()
	svc.emitEvt = func(ev DebugEvent) {
		switch ev.Type {
		case "stopped":
			stopped <- ev
		case "terminated", "exited":
			select {
			case ended <- struct{}{}:
			default:
			}
		case "output":
			out.WriteString(ev.Output)
		}
	}
	defer svc.StopDebug()
	if _, err := svc.StartDebug(DebugLaunchRequest{
		WorkspaceRoot: root,
		FilePath:      lib,
		Language:      "rust",
		Mode:          "test",
		TestName:      "adds",
		SuiteName:     "tests",
		Breakpoints:   map[string][]int{lib: {12}},
	}); err != nil {
		t.Fatalf("StartDebug: %v\n%s", err, out.String())
	}
	select {
	case <-stopped:
	case <-time.After(120 * time.Second):
		t.Fatalf("never stopped\n%s", out.String())
	}
	frames, err := svc.GetStackFrames()
	if err != nil || len(frames) == 0 {
		t.Fatalf("frames %+v %v", frames, err)
	}
	if frames[0].File != lib || frames[0].Line != 12 {
		t.Fatalf("paused at %s:%d, want %s:12", frames[0].File, frames[0].Line, lib)
	}
	vars, err := svc.GetVariables(frames[0].ID, 0)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, v := range vars {
		if v.Name == "sum" && v.Value == "42" {
			found = true
		}
	}
	if !found {
		t.Fatalf("local sum=42 not shown: %+v", vars)
	}
	// A line can map to several code locations (lldb stops on each): continue until the end.
	for done := false; !done; {
		if err := svc.Continue(); err != nil {
			t.Fatal(err)
		}
		select {
		case <-ended:
			done = true
		case <-stopped:
		case <-time.After(30 * time.Second):
			t.Fatal("session did not end")
		}
	}
	if strings.Contains(out.String(), "must not run") {
		t.Fatal("another test ran")
	}
}
