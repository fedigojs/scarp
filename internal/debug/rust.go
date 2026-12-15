package debug

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"

	"scarp/internal/testrunner"
	"scarp/internal/tools"
)

// errNoLLDBDAP explains how to get the Rust debug adapter.
var errNoLLDBDAP = errors.New("rust debugging needs lldb-dap: it comes with Xcode 16 Command Line Tools (xcode-select --install) or LLVM (brew install llvm, apt install lldb)")

// findLLDBDAP finds the LLDB debug adapter (lldb-dap, called lldb-vscode before LLVM 18).
func findLLDBDAP() string {
	for _, name := range []string{"lldb-dap", "lldb-vscode"} {
		if p := tools.FindBinary(name); p != "" {
			return p
		}
	}
	// Versioned names from distribution packages (lldb-dap-18).
	for _, dir := range filepath.SplitList(os.Getenv("PATH")) {
		matches, _ := filepath.Glob(filepath.Join(dir, "lldb-dap-[0-9]*"))
		sort.Sort(sort.Reverse(sort.StringSlice(matches)))
		for _, m := range matches {
			if isExecutable(m) {
				return m
			}
		}
	}
	if runtime.GOOS == "darwin" {
		if out, err := exec.Command("xcrun", "--find", "lldb-dap").Output(); err == nil {
			if p := strings.TrimSpace(string(out)); isExecutable(p) {
				return p
			}
		}
		for _, p := range []string{"/opt/homebrew/opt/llvm/bin/lldb-dap", "/usr/local/opt/llvm/bin/lldb-dap"} {
			if isExecutable(p) {
				return p
			}
		}
	}
	return ""
}

func isExecutable(p string) bool {
	st, err := os.Stat(p)
	return err == nil && !st.IsDir() && st.Mode()&0o111 != 0
}

// startRustLLDB builds the test binary with cargo and starts it under lldb-dap. Only tests
// can be debugged: a Rust file has no single entry point to launch.
func (s *Service) startRustLLDB(req DebugLaunchRequest) (*dapSession, map[string]any, error) {
	if req.Mode != "test" || req.TestName == "" {
		return nil, nil, errors.New("rust debugging starts from a test (the ▶ next to it, or the Tests panel)")
	}
	adapter := findLLDBDAP()
	if adapter == "" {
		return nil, nil, errNoLLDBDAP
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
	defer cancel()
	s.emit(DebugEvent{Type: "output", Category: "console", Output: "Building the test binary (cargo test --no-run)...\n"})
	bin, err := testrunner.BuildRustTest(ctx, req.WorkspaceRoot, req.FilePath, req.TestName, req.SuiteName, func(line string) {
		s.emit(DebugEvent{Type: "output", Category: "stderr", Output: line + "\n"})
	})
	if err != nil {
		return nil, nil, err
	}

	cmd := exec.Command(adapter)
	cmd.Dir = bin.Dir
	cmd.Env = tools.AugmentedEnv()
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, nil, err
	}
	cmd.Stderr = io.Discard
	if err := cmd.Start(); err != nil {
		return nil, nil, fmt.Errorf("start lldb-dap: %w", err)
	}
	launchArgs := map[string]any{
		"request":     "launch",
		"program":     bin.Executable,
		"args":        bin.Args,
		"cwd":         bin.Dir,
		"stopOnEntry": false,
	}
	sess := newDAPSession("rust", "lldb-dap", req.FilePath, stdout, stdin, stdin, cmd, s.handleSessionEvent)
	sess.realPaths = true
	return sess, launchArgs, nil
}
