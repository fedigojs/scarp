package testrunner

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// BuildRustTest must hand every progress line over before it returns: the debugger emits
// them as events, and a line delivered later raced with the caller (CI's -race run of
// TestDebugRustTestStopsAtBreakpoint). A fake cargo makes this run without a toolchain.
func TestBuildRustTestDeliversProgressBeforeReturning(t *testing.T) {
	root := t.TempDir()
	if r, err := filepath.EvalSymlinks(root); err == nil {
		root = r
	}
	lib := filepath.Join(root, "src", "lib.rs")
	writeFiles(t, root, map[string]string{
		"Cargo.toml": "[package]\nname = \"x\"\nversion = \"0.1.0\"\nedition = \"2021\"\n",
		"src/lib.rs": "#[cfg(test)]\nmod tests {\n    #[test]\n    fn adds() {}\n}\n",
		"bin/cargo": "#!/bin/sh\n" +
			"i=0; while [ $i -lt 200 ]; do echo \"   Compiling step $i\" >&2; i=$((i+1)); done\n" +
			"echo '{\"reason\":\"compiler-artifact\",\"target\":{\"src_path\":\"" + lib + "\"},\"profile\":{\"test\":true},\"executable\":\"/tmp/x-test\"}'\n",
	})
	t.Setenv("PATH", filepath.Join(root, "bin")+string(os.PathListSeparator)+os.Getenv("PATH"))

	// The callback is slow (as emitting an event can be): cargo has long exited while lines
	// are still being handed over.
	var lines []string // written by the progress callback, read here without a lock
	bin, err := BuildRustTest(context.Background(), root, lib, "adds", "tests", func(l string) {
		time.Sleep(time.Millisecond)
		lines = append(lines, l)
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(lines) != 200 {
		t.Fatalf("got %d progress lines before return, want 200", len(lines))
	}
	if bin.Executable != "/tmp/x-test" || bin.Args[0] != "tests::adds" {
		t.Fatalf("unexpected build %+v", bin)
	}
}
