package debug

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"scarp/internal/tools"
)

func writeDAP(w io.Writer, msg any) {
	b, _ := json.Marshal(msg)
	_, _ = fmt.Fprintf(w, "Content-Length: %d\r\n\r\n%s", len(b), b)
}

func readDAP(br *bufio.Reader) (dapEnvelope, error) {
	cl := -1
	for {
		line, err := br.ReadString('\n')
		if err != nil {
			return dapEnvelope{}, err
		}
		line = strings.TrimRight(line, "\r\n")
		if line == "" {
			break
		}
		if strings.HasPrefix(strings.ToLower(line), "content-length:") {
			cl, _ = strconv.Atoi(strings.TrimSpace(line[len("content-length:"):]))
		}
	}
	buf := make([]byte, cl)
	if _, err := io.ReadFull(br, buf); err != nil {
		return dapEnvelope{}, err
	}
	var env dapEnvelope
	return env, json.Unmarshal(buf, &env)
}

func TestDAPHandshakeStackVariablesEvaluateAndStep(t *testing.T) {
	clientConn, serverConn := net.Pipe()
	defer clientConn.Close()
	defer serverConn.Close()

	// Mock DAP adapter goroutine implementing initialize -> launch -> initialized -> setBreakpoints -> configurationDone -> stopped -> stackTrace -> scopes -> variables -> evaluate -> next
	go func() {
		br := bufio.NewReader(serverConn)
		var seq int64 = 1
		send := func(m map[string]any) {
			m["seq"] = seq
			seq++
			writeDAP(serverConn, m)
		}
		var pendingLaunchSeq int64
		for {
			req, err := readDAP(br)
			if err != nil {
				return
			}
			switch req.Command {
			case "initialize":
				send(map[string]any{"type": "response", "request_seq": req.Seq, "command": "initialize", "success": true, "body": map[string]any{}})
			case "launch":
				pendingLaunchSeq = req.Seq
				send(map[string]any{"type": "event", "event": "initialized"})
			case "setBreakpoints":
				send(map[string]any{"type": "response", "request_seq": req.Seq, "command": "setBreakpoints", "success": true, "body": map[string]any{
					"breakpoints": []map[string]any{{"line": 12, "verified": true}},
				}})
			case "configurationDone":
				send(map[string]any{"type": "response", "request_seq": req.Seq, "command": "configurationDone", "success": true})
				if pendingLaunchSeq != 0 {
					send(map[string]any{"type": "response", "request_seq": pendingLaunchSeq, "command": "launch", "success": true})
				}
				send(map[string]any{"type": "event", "event": "stopped", "body": map[string]any{"reason": "breakpoint", "threadId": 1}})
			case "stackTrace":
				send(map[string]any{"type": "response", "request_seq": req.Seq, "command": "stackTrace", "success": true, "body": map[string]any{
					"stackFrames": []map[string]any{
						{"id": 10, "name": "main.run", "line": 12, "column": 1, "source": map[string]any{"path": "/app/main.go"}},
					},
				}})
			case "scopes":
				send(map[string]any{"type": "response", "request_seq": req.Seq, "command": "scopes", "success": true, "body": map[string]any{
					"scopes": []map[string]any{{"name": "Locals", "variablesReference": 100}},
				}})
			case "variables":
				send(map[string]any{"type": "response", "request_seq": req.Seq, "command": "variables", "success": true, "body": map[string]any{
					"variables": []map[string]any{{"name": "count", "value": "42", "type": "int", "variablesReference": 0}},
				}})
			case "evaluate":
				send(map[string]any{"type": "response", "request_seq": req.Seq, "command": "evaluate", "success": true, "body": map[string]any{
					"result": "84", "type": "int", "variablesReference": 0,
				}})
			case "next", "disconnect":
				send(map[string]any{"type": "response", "request_seq": req.Seq, "command": req.Command, "success": true})
				if req.Command == "disconnect" {
					return
				}
			}
		}
	}()

	stoppedCh := make(chan DebugEvent, 2)
	svc := NewService()
	svc.emitEvt = func(ev DebugEvent) {
		if ev.Type == "stopped" {
			stoppedCh <- ev
		}
	}

	sess := newDAPSession("go", "dlv", "/app/main.go", clientConn, clientConn, clientConn, nil, svc.handleSessionEvent)
	if err := svc.runDAPHandshake(sess, map[string]any{"program": "/app"}, map[string][]int{"/app/main.go": {12}}); err != nil {
		t.Fatalf("DAP handshake failed: %v", err)
	}
	svc.mu.Lock()
	svc.session = sess
	svc.mu.Unlock()

	select {
	case ev := <-stoppedCh:
		if ev.Reason != "breakpoint" || ev.ThreadID != 1 {
			t.Fatalf("unexpected stopped event: %+v", ev)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for stopped event")
	}

	frames, err := svc.GetStackFrames()
	if err != nil || len(frames) != 1 || frames[0].Line != 12 {
		t.Fatalf("GetStackFrames = %+v, err=%v", frames, err)
	}
	vars, err := svc.GetVariables(frames[0].ID, 0)
	if err != nil || len(vars) != 1 || vars[0].Name != "count" || vars[0].Value != "42" {
		t.Fatalf("GetVariables = %+v, err=%v", vars, err)
	}
	evalRes, err := svc.Evaluate(frames[0].ID, "count * 2")
	if err != nil || evalRes.Result != "84" {
		t.Fatalf("Evaluate = %+v, err=%v", evalRes, err)
	}
	if err := svc.StepOver(); err != nil {
		t.Fatalf("StepOver failed: %v", err)
	}
	svc.StopDebug()
}

func TestNodeCDPTypeScriptEndToEnd(t *testing.T) {
	if tools.FindBinary("node") == "" {
		t.Skip("node not installed")
	}
	tmp := t.TempDir()
	tsFile := filepath.Join(tmp, "demo.ts")
	src := "function compute(x: number): number {\n  const doubled: number = x * 2;\n  return doubled + 5;\n}\nconst res = compute(21);\nconsole.log(res);\n"
	if err := os.WriteFile(tsFile, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}

	stoppedCh := make(chan DebugEvent, 4)
	ended := make(chan struct{}, 1)
	svc := NewService()
	svc.emitEvt = func(ev DebugEvent) {
		switch ev.Type {
		case "stopped":
			stoppedCh <- ev
		case "terminated":
			ended <- struct{}{}
		}
	}
	defer svc.StopDebug()

	// Set breakpoint on line 3 (`return doubled + 5;`)
	if _, err := svc.StartDebug(DebugLaunchRequest{
		WorkspaceRoot: tmp,
		FilePath:      tsFile,
		Language:      "typescript",
		Mode:          "debug",
		Breakpoints:   map[string][]int{tsFile: {3}},
	}); err != nil {
		t.Fatalf("StartDebug TypeScript failed: %v", err)
	}

	select {
	case <-stoppedCh:
	case <-time.After(6 * time.Second):
		t.Fatal("timed out waiting for Node V8 breakpoint pause")
	}

	frames, err := svc.GetStackFrames()
	if err != nil || len(frames) == 0 {
		t.Fatalf("GetStackFrames = %+v, err=%v", frames, err)
	}
	if frames[0].Name != "compute" || frames[0].Line != 3 {
		t.Fatalf("expected pause at compute:3, got %+v", frames[0])
	}

	vars, err := svc.GetVariables(frames[0].ID, 0)
	if err != nil {
		t.Fatalf("GetVariables failed: %v", err)
	}
	foundDoubled := false
	for _, v := range vars {
		if v.Name == "doubled" && v.Value == "42" {
			foundDoubled = true
		}
	}
	if !foundDoubled {
		t.Fatalf("expected local variable doubled=42, got %+v", vars)
	}

	ev, err := svc.Evaluate(frames[0].ID, "doubled + 5")
	if err != nil || ev.Result != "47" {
		t.Fatalf("Evaluate(doubled + 5) = %+v, err=%v", ev, err)
	}

	// Regression: after the program finished, node waited for the inspector to disconnect
	// and the session stayed "running" forever.
	if err := svc.Continue(); err != nil {
		t.Fatal(err)
	}
	select {
	case <-ended:
	case <-time.After(15 * time.Second):
		t.Fatal("debug session did not end after the program finished")
	}
}

// In a monorepo, a file of a sub-project must be debugged with that sub-project's .venv.
func TestFindProjectPythonSubprojectVenv(t *testing.T) {
	root := t.TempDir()
	py := filepath.Join(root, "worker", ".venv", "bin", "python")
	_ = os.MkdirAll(filepath.Dir(py), 0o755)
	if err := os.WriteFile(py, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if got := findProjectPython(root, filepath.Join(root, "worker", "jobs")); got != py {
		t.Fatalf("got %q", got)
	}
}

// Regression: dlv ran in the repository root, so debugging a test of a nested Go module failed
// to build ("directory outside main module"), and the test ran outside its package folder.
// Python tests ran from the root instead of their sub-project (pytest.ini, Django settings).
func TestDebugTestsRunFromTheirSubproject(t *testing.T) {
	root := t.TempDir()
	for _, f := range []string{"svc/go.mod", "svc/calc/calc_test.go", "backend/pytest.ini", "backend/shop/tests/test_a.py"} {
		p := filepath.Join(root, f)
		_ = os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(""), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	buildDir, args := goLaunch(DebugLaunchRequest{
		WorkspaceRoot: root, FilePath: filepath.Join(root, "svc/calc/calc_test.go"), Mode: "test", TestName: "TestAdd",
	})
	if buildDir != filepath.Join(root, "svc") {
		t.Fatalf("dlv runs in %s, want the module folder", buildDir)
	}
	if args["cwd"] != filepath.Join(root, "svc/calc") {
		t.Fatalf("test cwd %v, want the package folder", args["cwd"])
	}
	if got := pythonCwd(DebugLaunchRequest{
		WorkspaceRoot: root, FilePath: filepath.Join(root, "backend/shop/tests/test_a.py"), Mode: "test",
	}); got != filepath.Join(root, "backend") {
		t.Fatalf("pytest cwd %s, want backend/", got)
	}
}

// Regression: adapters like lldb-dap answer launch before sending initialized. The handshake
// returned right there, so breakpoints and configurationDone were never sent and the program
// never started.
func TestDAPHandshakeWhenLaunchIsAnsweredFirst(t *testing.T) {
	clientConn, serverConn := net.Pipe()
	defer clientConn.Close()
	defer serverConn.Close()
	gotBreakpoints := make(chan bool, 1)
	configured := make(chan bool, 1)
	go func() {
		br := bufio.NewReader(serverConn)
		var seq int64 = 1
		send := func(m map[string]any) {
			m["seq"] = seq
			seq++
			writeDAP(serverConn, m)
		}
		for {
			req, err := readDAP(br)
			if err != nil {
				return
			}
			switch req.Command {
			case "initialize":
				send(map[string]any{"type": "response", "request_seq": req.Seq, "command": "initialize", "success": true, "body": map[string]any{}})
			case "launch":
				send(map[string]any{"type": "response", "request_seq": req.Seq, "command": "launch", "success": true})
				send(map[string]any{"type": "event", "event": "initialized"})
			case "setBreakpoints":
				gotBreakpoints <- true
				send(map[string]any{"type": "response", "request_seq": req.Seq, "command": "setBreakpoints", "success": true, "body": map[string]any{
					"breakpoints": []map[string]any{{"line": 3, "verified": true}},
				}})
			case "configurationDone":
				configured <- true
				send(map[string]any{"type": "response", "request_seq": req.Seq, "command": "configurationDone", "success": true})
			case "disconnect":
				send(map[string]any{"type": "response", "request_seq": req.Seq, "command": req.Command, "success": true})
				return
			}
		}
	}()
	svc := NewService()
	svc.emitEvt = func(DebugEvent) {}
	sess := newDAPSession("rust", "lldb-dap", "/app/src/lib.rs", clientConn, clientConn, clientConn, nil, svc.handleSessionEvent)
	if err := svc.runDAPHandshake(sess, map[string]any{"program": "/app/t"}, map[string][]int{"/app/src/lib.rs": {3}}); err != nil {
		t.Fatalf("handshake: %v", err)
	}
	for name, ch := range map[string]chan bool{"setBreakpoints": gotBreakpoints, "configurationDone": configured} {
		select {
		case <-ch:
		default:
			t.Fatalf("%s was never sent", name)
		}
	}
	sess.close()
}
