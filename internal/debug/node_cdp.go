package debug

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"scarp/internal/fsutil"
	"scarp/internal/procgroup"

	"scarp/internal/testrunner"
	"scarp/internal/tools"

	"github.com/coder/websocket"
)

type cdpEnvelope struct {
	ID     int64           `json:"id,omitempty"`
	Method string          `json:"method,omitempty"`
	Params json.RawMessage `json:"params,omitempty"`
	Result json.RawMessage `json:"result,omitempty"`
	Error  *struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"error,omitempty"`
}

type cdpCallFrame struct {
	CallFrameID  string `json:"callFrameId"`
	FunctionName string `json:"functionName"`
	Location     struct {
		ScriptID     string `json:"scriptId"`
		LineNumber   int    `json:"lineNumber"`   // 0-based
		ColumnNumber int    `json:"columnNumber"` // 0-based
	} `json:"location"`
	URL        string `json:"url"`
	ScopeChain []struct {
		Type   string `json:"type"`
		Object struct {
			ObjectID string `json:"objectId"`
		} `json:"object"`
	} `json:"scopeChain"`
}

type cdpSession struct {
	language string
	adapter  string
	filePath string
	cmd      *exec.Cmd
	exited   chan struct{} // closed once cmd has exited and its process group is gone
	ws       *websocket.Conn
	ctx      context.Context
	cancel   context.CancelFunc

	writeMu   sync.Mutex
	pendingMu sync.Mutex
	pending   map[int64]chan cdpEnvelope
	nextID    atomic.Int64

	stateMu       sync.Mutex
	state         string // "running" | "paused"
	closed        atomic.Bool
	frames        []cdpCallFrame
	scripts       map[string]string   // scriptId -> local file path
	bpIDsByFile   map[string][]string // filePath -> CDP breakpointIds
	varRefToObjID map[int]string
	nextVarRef    int
	initialBreak  bool
	hasUserBPs    bool
	onEvent       func(DebugEvent)

	// Source-mapped mode (vitest/jest): breakpoints are kept per original file and set on
	// each transformed script whose source map covers that file.
	mapped    bool
	maps      map[string]*sourceMap        // scriptId -> source map
	scriptURL map[string]string            // scriptId -> generated script path (mapped mode)
	userBPs   map[string][]int             // original file -> 1-based lines
	applied   map[string]chan struct{}     // scriptId -> closed once its breakpoints are set
	mappedBPs map[string]map[string]string // file -> breakpointId -> scriptId
}

func (s *Service) startNodeCDP(req DebugLaunchRequest) (*cdpSession, error) {
	nodeBin := tools.FindBinary("node")
	if nodeBin == "" {
		return nil, errors.New("Node.js not found in PATH — install Node.js to debug TypeScript/JavaScript")
	}

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	port := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()

	isTS := req.Language == "typescript" || req.Language == "tsx" ||
		strings.HasSuffix(strings.ToLower(req.FilePath), ".ts") ||
		strings.HasSuffix(strings.ToLower(req.FilePath), ".mts") ||
		strings.HasSuffix(strings.ToLower(req.FilePath), ".tsx")

	inspect := fmt.Sprintf("127.0.0.1:%d", port)
	args := []string{"--inspect-brk=" + inspect}
	dir := req.WorkspaceRoot
	mapped := false
	waitInspector := 5 * time.Second
	var plan *testrunner.JSDebugLaunch
	if req.Mode == "test" && filepath.IsAbs(req.FilePath) {
		p, err := testrunner.JSTestDebug(req.WorkspaceRoot, req.FilePath, req.TestName, req.SuiteName, inspect)
		if err != nil {
			return nil, err
		}
		plan = p
		dir = p.Dir
	}
	if plan != nil && plan.Args != nil {
		// vitest / jest: the runner transforms the test file and runs it with source maps.
		args = plan.Args
		mapped = plan.SourceMapped
		waitInspector = 60 * time.Second // the runner starts (and vitest its worker) first
	} else {
		if isTS {
			args = append(args, "--experimental-strip-types")
		}
		if req.Mode == "test" {
			args = append(args, "--test")
			if req.TestName != "" {
				args = append(args, "--test-name-pattern", "^"+regexp.QuoteMeta(req.TestName)+"$")
			}
		}
		args = append(args, req.FilePath)
		if len(req.Args) > 0 {
			args = append(args, req.Args...)
		}
	}

	cmd := exec.Command(nodeBin, args...)
	cmd.Dir = dir
	cmd.Env = append(tools.AugmentedEnv(), "NO_COLOR=1", "FORCE_COLOR=0")
	// Its own process group: the runner's workers and whatever the debugged program starts
	// are stopped with it.
	procgroup.Own(cmd)

	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("start node inspector: %w", err)
	}

	// Wait for Node inspector HTTP endpoint /json/list to expose the WebSocket URL.
	wsURL, err := waitForNodeInspectorWS(port, waitInspector)
	if err != nil {
		_ = procgroup.Kill(cmd)
		_ = cmd.Wait()
		return nil, fmt.Errorf("connect to Node.js inspector: %w", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	dialCtx, dialCancel := context.WithTimeout(ctx, 4*time.Second)
	ws, _, err := websocket.Dial(dialCtx, wsURL, nil)
	dialCancel()
	if err != nil {
		cancel()
		_ = procgroup.Kill(cmd)
		_ = cmd.Wait()
		return nil, fmt.Errorf("dial Node.js inspector websocket: %w", err)
	}
	ws.SetReadLimit(16 << 20)

	hasUserBPs := false
	for _, lines := range req.Breakpoints {
		if len(lines) > 0 {
			hasUserBPs = true
			break
		}
	}

	sess := &cdpSession{
		language:      req.Language,
		adapter:       "Node.js V8 Inspector",
		filePath:      req.FilePath,
		cmd:           cmd,
		exited:        make(chan struct{}),
		ws:            ws,
		ctx:           ctx,
		cancel:        cancel,
		pending:       make(map[int64]chan cdpEnvelope),
		state:         "running",
		scripts:       make(map[string]string),
		bpIDsByFile:   make(map[string][]string),
		varRefToObjID: make(map[int]string),
		nextVarRef:    100,
		initialBreak:  true,
		hasUserBPs:    hasUserBPs,
		onEvent:       s.handleSessionEvent,
		mapped:        mapped,
		maps:          make(map[string]*sourceMap),
		scriptURL:     make(map[string]string),
		userBPs:       make(map[string][]int),
		applied:       make(map[string]chan struct{}),
		mappedBPs:     make(map[string]map[string]string),
	}

	go sess.streamPipe(stdout, "stdout")
	go sess.streamPipe(stderr, "stderr")
	go sess.readLoop()
	go func() {
		_ = cmd.Wait()
		// Whatever the program started and left running goes with it.
		_ = procgroup.Kill(cmd)
		close(sess.exited)
		sess.markTerminated()
	}()

	initCtx, initCancel := context.WithTimeout(ctx, 8*time.Second)
	defer initCancel()
	if _, err := sess.call(initCtx, "Runtime.enable", nil); err != nil {
		sess.close()
		return nil, err
	}
	if _, err := sess.call(initCtx, "Debugger.enable", nil); err != nil {
		sess.close()
		return nil, err
	}

	if mapped {
		// Pause before each script with a source map runs, to set breakpoints in it first.
		if _, err := sess.call(initCtx, "Debugger.setInstrumentationBreakpoint", map[string]any{
			"instrumentation": "beforeScriptWithSourceMapExecution",
		}); err != nil {
			sess.close()
			return nil, err
		}
	}
	for fp, lines := range req.Breakpoints {
		if len(lines) > 0 {
			_, _ = sess.setBreakpoints(initCtx, fp, lines)
		}
	}

	if _, err := sess.call(initCtx, "Runtime.runIfWaitingForDebugger", nil); err != nil {
		sess.close()
		return nil, err
	}

	return sess, nil
}

func waitForNodeInspectorWS(port int, timeout time.Duration) (string, error) {
	client := &http.Client{Timeout: 400 * time.Millisecond}
	endpoint := fmt.Sprintf("http://127.0.0.1:%d/json/list", port)
	deadline := time.Now().Add(timeout)

	for time.Now().Before(deadline) {
		resp, err := client.Get(endpoint)
		if err == nil {
			var targets []struct {
				WebSocketDebuggerURL string `json:"webSocketDebuggerUrl"`
			}
			_ = json.NewDecoder(resp.Body).Decode(&targets)
			_ = resp.Body.Close()
			if len(targets) > 0 && targets[0].WebSocketDebuggerURL != "" {
				return targets[0].WebSocketDebuggerURL, nil
			}
		}
		time.Sleep(60 * time.Millisecond)
	}
	return "", errors.New("timed out waiting for Node.js inspector port")
}

func (c *cdpSession) streamPipe(r io.Reader, category string) {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 32*1024), 1024*1024)
	for sc.Scan() {
		line := sc.Text()
		// Filter noisy Node inspector banner lines
		if strings.HasPrefix(line, "Waiting for the debugger to disconnect") {
			// The program finished; node keeps running until the inspector disconnects.
			// Closing the socket ends the read loop, which reports the session terminated.
			go func() { _ = c.ws.Close(websocket.StatusNormalClosure, "finished") }()
			continue
		}
		if strings.HasPrefix(line, "Debugger listening on ws://") ||
			strings.HasPrefix(line, "For help, see: https://nodejs.org/") ||
			strings.HasPrefix(line, "Debugger attached.") {
			continue
		}
		if c.onEvent != nil {
			c.onEvent(DebugEvent{Type: "output", Category: category, Output: line + "\n"})
		}
	}
}

func (c *cdpSession) call(ctx context.Context, method string, params any) (json.RawMessage, error) {
	id := c.nextID.Add(1)
	ch := make(chan cdpEnvelope, 1)
	c.pendingMu.Lock()
	c.pending[id] = ch
	c.pendingMu.Unlock()

	payload := map[string]any{"id": id, "method": method}
	if params != nil {
		payload["params"] = params
	}
	data, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}

	c.writeMu.Lock()
	wErr := c.ws.Write(ctx, websocket.MessageText, data)
	c.writeMu.Unlock()
	if wErr != nil {
		c.pendingMu.Lock()
		delete(c.pending, id)
		c.pendingMu.Unlock()
		return nil, wErr
	}

	select {
	case resp, ok := <-ch:
		if !ok {
			return nil, errors.New("inspector connection closed")
		}
		if resp.Error != nil {
			return nil, errors.New(resp.Error.Message)
		}
		return resp.Result, nil
	case <-ctx.Done():
		c.pendingMu.Lock()
		delete(c.pending, id)
		c.pendingMu.Unlock()
		return nil, ctx.Err()
	}
}

// disconnectGrace is how long node may keep running after the inspector connection closed
// before its process group is killed (vitest still reports and writes its cache then).
var disconnectGrace = 5 * time.Second

func (c *cdpSession) readLoop() {
	defer c.inspectorGone()
	for {
		_, data, err := c.ws.Read(c.ctx)
		if err != nil {
			return
		}
		var env cdpEnvelope
		if json.Unmarshal(data, &env) != nil {
			continue
		}
		if env.ID > 0 {
			c.pendingMu.Lock()
			ch, ok := c.pending[env.ID]
			if ok {
				delete(c.pending, env.ID)
			}
			c.pendingMu.Unlock()
			if ok {
				ch <- env
			}
			continue
		}
		c.handleCDPEvent(env.Method, env.Params)
	}
}

func (c *cdpSession) handleCDPEvent(method string, params json.RawMessage) {
	switch method {
	case "Debugger.scriptParsed":
		var p struct {
			ScriptID     string `json:"scriptId"`
			URL          string `json:"url"`
			SourceMapURL string `json:"sourceMapURL"`
		}
		if json.Unmarshal(params, &p) == nil && p.ScriptID != "" && p.URL != "" {
			path := cdpURLToPath(p.URL)
			c.stateMu.Lock()
			c.scripts[p.ScriptID] = path
			relevant := false
			if c.mapped && path != "" {
				c.scriptURL[p.ScriptID] = path
				if strings.HasPrefix(p.SourceMapURL, "data:") {
					if m, err := parseInlineSourceMap(p.SourceMapURL, path); err == nil {
						c.maps[p.ScriptID] = m
					}
				}
				relevant = c.scriptHasUserBPsLocked(p.ScriptID)
			}
			c.stateMu.Unlock()
			if relevant {
				// jest evaluates test files without an instrumentation pause: set the
				// breakpoints now (test bodies run later than the file's top level).
				go c.applyScriptBPs(p.ScriptID)
			}
		}

	case "Debugger.paused":
		var p struct {
			CallFrames []cdpCallFrame `json:"callFrames"`
			Reason     string         `json:"reason"`
			Data       struct {
				ScriptID string `json:"scriptId"`
			} `json:"data"`
		}
		if json.Unmarshal(params, &p) != nil {
			return
		}
		if p.Reason == "instrumentation" {
			go func() {
				c.applyScriptBPs(p.Data.ScriptID)
				ctx, cancel := context.WithTimeout(c.ctx, 3*time.Second)
				defer cancel()
				_, _ = c.call(ctx, "Debugger.resume", nil)
			}()
			return
		}
		c.stateMu.Lock()
		// Skip the initial --inspect-brk entry pause if user explicitly placed breakpoints
		// elsewhere; a test runner's entry pause is in its own code, never the user's.
		if c.initialBreak && (c.hasUserBPs || c.mapped) {
			c.initialBreak = false
			c.stateMu.Unlock()
			go func() {
				ctx, cancel := context.WithTimeout(c.ctx, 3*time.Second)
				defer cancel()
				_, _ = c.call(ctx, "Debugger.resume", nil)
			}()
			return
		}
		c.initialBreak = false
		c.frames = p.CallFrames
		c.varRefToObjID = make(map[int]string)
		c.nextVarRef = 100
		c.state = "paused"
		c.stateMu.Unlock()

		if c.onEvent != nil {
			c.onEvent(DebugEvent{
				Type:     "stopped",
				Reason:   p.Reason,
				ThreadID: 1,
			})
		}

	case "Debugger.resumed":
		c.stateMu.Lock()
		c.state = "running"
		c.frames = nil
		c.stateMu.Unlock()
		if c.onEvent != nil {
			c.onEvent(DebugEvent{Type: "continued", ThreadID: 1})
		}
	}
}

// inspectorGone runs when the inspector connection closed. The session is over only once the
// process is: "terminated" used to be sent while the test runner was still running and
// writing into the project, and nothing stopped it afterwards.
func (c *cdpSession) inspectorGone() {
	c.failPending()
	if c.exited == nil {
		c.markTerminated()
		return
	}
	select {
	case <-c.exited:
	case <-time.After(disconnectGrace):
		_ = procgroup.Kill(c.cmd)
	}
}

func (c *cdpSession) failPending() {
	c.pendingMu.Lock()
	for k, ch := range c.pending {
		close(ch)
		delete(c.pending, k)
	}
	c.pendingMu.Unlock()
}

func (c *cdpSession) markTerminated() {
	if c.closed.Swap(true) {
		return
	}
	c.failPending()
	if c.onEvent != nil {
		c.onEvent(DebugEvent{Type: "terminated"})
	}
}

func (c *cdpSession) isClosed() bool { return c.closed.Load() }

func (c *cdpSession) info() DebugSessionInfo {
	c.stateMu.Lock()
	st := c.state
	c.stateMu.Unlock()
	return DebugSessionInfo{
		Active:   !c.closed.Load(),
		State:    st,
		Language: c.language,
		Adapter:  c.adapter,
		FilePath: c.filePath,
		ThreadID: 1,
	}
}

func (c *cdpSession) setBreakpoints(ctx context.Context, filePath string, lines []int) ([]BreakpointStatus, error) {
	if c.mapped {
		return c.setMappedBreakpoints(ctx, filePath, lines)
	}
	c.stateMu.Lock()
	oldIDs := append([]string(nil), c.bpIDsByFile[filePath]...)
	c.bpIDsByFile[filePath] = nil
	c.stateMu.Unlock()

	for _, id := range oldIDs {
		_, _ = c.call(ctx, "Debugger.removeBreakpoint", map[string]any{"breakpointId": id})
	}

	absPath, err := filepath.Abs(filePath)
	if err != nil {
		absPath = filePath
	}
	// Match both file:///abs/path and /abs/path URLs in Node V8, and the real path
	// when the file was opened through a symlink (Node reports real paths).
	urlRegex := ".*" + regexp.QuoteMeta(filepath.ToSlash(absPath)) + "$"
	if real := fsutil.Canonical(absPath); real != absPath {
		urlRegex = ".*(?:" + regexp.QuoteMeta(filepath.ToSlash(absPath)) + "|" + regexp.QuoteMeta(filepath.ToSlash(real)) + ")$"
	}

	var newIDs []string
	out := make([]BreakpointStatus, 0, len(lines))
	for _, ln := range lines {
		raw, err := c.call(ctx, "Debugger.setBreakpointByUrl", map[string]any{
			"lineNumber": ln - 1,
			"urlRegex":   urlRegex,
		})
		if err != nil {
			out = append(out, BreakpointStatus{File: filePath, Line: ln, Verified: false, Message: err.Error()})
			continue
		}
		var res struct {
			BreakpointID string `json:"breakpointId"`
		}
		_ = json.Unmarshal(raw, &res)
		if res.BreakpointID != "" {
			newIDs = append(newIDs, res.BreakpointID)
		}
		out = append(out, BreakpointStatus{File: filePath, Line: ln, Verified: res.BreakpointID != ""})
	}

	c.stateMu.Lock()
	c.bpIDsByFile[filePath] = newIDs
	c.stateMu.Unlock()
	return out, nil
}

// scriptHasUserBPsLocked reports whether script carries code of a file with breakpoints:
// through its source map, or as the file itself when it has none.
func (c *cdpSession) scriptHasUserBPsLocked(scriptID string) bool {
	if m := c.maps[scriptID]; m != nil {
		for f, lines := range c.userBPs {
			if len(lines) > 0 && m.sourceIndex(f) >= 0 {
				return true
			}
		}
		return false
	}
	path := c.scriptURL[scriptID]
	for f, lines := range c.userBPs {
		if len(lines) > 0 && fsutil.SamePath(f, path) {
			return true
		}
	}
	return false
}

// userPathLocked spells p as the user's breakpoint file when both name the same file
// (the runtime reports real paths, the editor may use a symlinked one).
func (c *cdpSession) userPathLocked(p string) string {
	if p == "" {
		return p
	}
	if _, ok := c.userBPs[p]; ok {
		return p
	}
	for f := range c.userBPs {
		if fsutil.SamePath(f, p) {
			return f
		}
	}
	for f := range c.bpIDsByFile {
		if fsutil.SamePath(f, p) {
			return f
		}
	}
	if c.filePath != "" && fsutil.SamePath(c.filePath, p) {
		return c.filePath
	}
	return p
}

// applyScriptBPs sets the user's breakpoints in one script, once; later callers wait until
// that is done (an instrumentation pause must not resume before).
func (c *cdpSession) applyScriptBPs(scriptID string) {
	c.stateMu.Lock()
	if ch, ok := c.applied[scriptID]; ok {
		c.stateMu.Unlock()
		select {
		case <-ch:
		case <-time.After(3 * time.Second):
		}
		return
	}
	ch := make(chan struct{})
	c.applied[scriptID] = ch
	files := map[string][]int{}
	for f, lines := range c.userBPs {
		files[f] = append([]int(nil), lines...)
	}
	c.stateMu.Unlock()
	defer close(ch)

	ctx, cancel := context.WithTimeout(c.ctx, 3*time.Second)
	defer cancel()
	for f, lines := range files {
		c.setInScript(ctx, scriptID, f, lines)
	}
}

// setInScript sets breakpoints on lines of original file inside one script.
func (c *cdpSession) setInScript(ctx context.Context, scriptID, file string, lines []int) []BreakpointStatus {
	c.stateMu.Lock()
	m := c.maps[scriptID]
	path := c.scriptURL[scriptID]
	c.stateMu.Unlock()
	src := -1
	if m != nil {
		if src = m.sourceIndex(file); src < 0 {
			return nil
		}
	} else if !fsutil.SamePath(path, file) {
		return nil
	}
	var out []BreakpointStatus
	for _, ln := range lines {
		genLine, genCol, actual := ln-1, 0, ln-1
		if m != nil {
			gl, gc, al, ok := m.generatedFor(src, ln-1)
			if !ok {
				out = append(out, BreakpointStatus{File: file, Line: ln, Message: "no code on this line"})
				continue
			}
			genLine, genCol, actual = gl, gc, al
		}
		raw, err := c.call(ctx, "Debugger.setBreakpoint", map[string]any{
			"location": map[string]any{"scriptId": scriptID, "lineNumber": genLine, "columnNumber": genCol},
		})
		if err != nil {
			out = append(out, BreakpointStatus{File: file, Line: ln, Message: err.Error()})
			continue
		}
		var res struct {
			BreakpointID string `json:"breakpointId"`
		}
		_ = json.Unmarshal(raw, &res)
		if res.BreakpointID != "" {
			c.stateMu.Lock()
			if c.mappedBPs[file] == nil {
				c.mappedBPs[file] = map[string]string{}
			}
			c.mappedBPs[file][res.BreakpointID] = scriptID
			c.stateMu.Unlock()
		}
		out = append(out, BreakpointStatus{File: file, Line: actual + 1, Verified: res.BreakpointID != ""})
	}
	return out
}

// setMappedBreakpoints replaces file's breakpoints in every loaded script that carries it;
// scripts loaded later get them when they are parsed.
func (c *cdpSession) setMappedBreakpoints(ctx context.Context, filePath string, lines []int) ([]BreakpointStatus, error) {
	file := filepath.Clean(filePath)
	c.stateMu.Lock()
	old := c.mappedBPs[file]
	delete(c.mappedBPs, file)
	c.userBPs[file] = append([]int(nil), lines...)
	var scripts []string
	for id := range c.scriptURL {
		scripts = append(scripts, id)
	}
	c.stateMu.Unlock()
	for bp := range old {
		_, _ = c.call(ctx, "Debugger.removeBreakpoint", map[string]any{"breakpointId": bp})
	}
	var out []BreakpointStatus
	for _, id := range scripts {
		out = append(out, c.setInScript(ctx, id, file, lines)...)
	}
	if len(out) == 0 {
		// Not loaded yet: the breakpoints are set when the test file is.
		for _, ln := range lines {
			out = append(out, BreakpointStatus{File: filePath, Line: ln, Verified: true})
		}
	}
	return out, nil
}

func (c *cdpSession) step(ctx context.Context, action string) error {
	method := "Debugger.resume"
	switch action {
	case "next":
		method = "Debugger.stepOver"
	case "stepIn":
		method = "Debugger.stepInto"
	case "stepOut":
		method = "Debugger.stepOut"
	case "pause":
		method = "Debugger.pause"
	}
	_, err := c.call(ctx, method, nil)
	return err
}

func (c *cdpSession) stackFrames(_ context.Context) ([]StackFrame, error) {
	c.stateMu.Lock()
	defer c.stateMu.Unlock()
	out := make([]StackFrame, 0, len(c.frames))
	for i, f := range c.frames {
		fp := cdpURLToPath(f.URL)
		if fp == "" {
			fp = c.scripts[f.Location.ScriptID]
		}
		name := f.FunctionName
		if name == "" {
			name = "(anonymous)"
		}
		line, col := f.Location.LineNumber+1, f.Location.ColumnNumber+1
		if m := c.maps[f.Location.ScriptID]; m != nil {
			if of, ol, ok := m.originalFor(f.Location.LineNumber, f.Location.ColumnNumber); ok {
				fp, line, col = of, ol+1, 1
			}
		}
		fp = c.userPathLocked(fp)
		out = append(out, StackFrame{
			ID:   i,
			Name: name,
			File: fp,
			Line: line,
			Col:  col,
		})
	}
	return out, nil
}

func (c *cdpSession) variables(ctx context.Context, frameID int, varRef int) ([]DebugVariable, error) {
	var objID string
	c.stateMu.Lock()
	if varRef == 0 {
		if frameID >= 0 && frameID < len(c.frames) {
			for _, sc := range c.frames[frameID].ScopeChain {
				if sc.Type == "local" || sc.Type == "block" || sc.Type == "closure" {
					objID = sc.Object.ObjectID
					break
				}
			}
			if objID == "" && len(c.frames[frameID].ScopeChain) > 0 {
				objID = c.frames[frameID].ScopeChain[0].Object.ObjectID
			}
		}
	} else {
		objID = c.varRefToObjID[varRef]
	}
	c.stateMu.Unlock()

	if objID == "" {
		return nil, nil
	}

	raw, err := c.call(ctx, "Runtime.getProperties", map[string]any{
		"objectId":               objID,
		"ownProperties":          true,
		"accessorPropertiesOnly": false,
	})
	if err != nil {
		return nil, err
	}

	var res struct {
		Result []struct {
			Name  string `json:"name"`
			Value *struct {
				Type        string `json:"type"`
				Subtype     string `json:"subtype"`
				Description string `json:"description"`
				Value       any    `json:"value"`
				ObjectID    string `json:"objectId"`
			} `json:"value"`
		} `json:"result"`
	}
	_ = json.Unmarshal(raw, &res)

	out := make([]DebugVariable, 0, len(res.Result))
	c.stateMu.Lock()
	for _, prop := range res.Result {
		if prop.Value == nil || prop.Name == "__proto__" {
			continue
		}
		valStr := prop.Value.Description
		if valStr == "" {
			if prop.Value.Type == "undefined" {
				valStr = "undefined"
			} else if prop.Value.Value != nil {
				b, _ := json.Marshal(prop.Value.Value)
				valStr = string(b)
			}
		}
		ref := 0
		if prop.Value.ObjectID != "" && prop.Value.Type == "object" {
			c.nextVarRef++
			ref = c.nextVarRef
			c.varRefToObjID[ref] = prop.Value.ObjectID
		}
		typ := prop.Value.Subtype
		if typ == "" {
			typ = prop.Value.Type
		}
		out = append(out, DebugVariable{
			Name:               prop.Name,
			Value:              valStr,
			Type:               typ,
			VariablesReference: ref,
		})
	}
	c.stateMu.Unlock()
	return out, nil
}

func (c *cdpSession) evaluate(ctx context.Context, frameID int, expression string) (*EvalResult, error) {
	c.stateMu.Lock()
	callFrameID := ""
	if frameID >= 0 && frameID < len(c.frames) {
		callFrameID = c.frames[frameID].CallFrameID
	}
	c.stateMu.Unlock()
	if callFrameID == "" {
		return nil, errors.New("debugger is not paused on a stack frame")
	}

	raw, err := c.call(ctx, "Debugger.evaluateOnCallFrame", map[string]any{
		"callFrameId":           callFrameID,
		"expression":            expression,
		"returnByValue":         false,
		"generatePreview":       true,
		"includeCommandLineAPI": true,
	})
	if err != nil {
		return nil, err
	}
	var res struct {
		Result struct {
			Type        string `json:"type"`
			Subtype     string `json:"subtype"`
			Description string `json:"description"`
			Value       any    `json:"value"`
		} `json:"result"`
		ExceptionDetails *struct {
			Text string `json:"text"`
		} `json:"exceptionDetails"`
	}
	_ = json.Unmarshal(raw, &res)
	if res.ExceptionDetails != nil {
		return nil, errors.New(res.ExceptionDetails.Text)
	}
	val := res.Result.Description
	if val == "" && res.Result.Value != nil {
		b, _ := json.Marshal(res.Result.Value)
		val = string(b)
	}
	if val == "" {
		val = res.Result.Type
	}
	return &EvalResult{Result: val, Type: res.Result.Type}, nil
}

func (c *cdpSession) close() {
	c.closed.Store(true)
	c.cancel()
	if c.ws != nil {
		_ = c.ws.Close(websocket.StatusNormalClosure, "stop")
	}
	if c.cmd != nil {
		_ = procgroup.Kill(c.cmd)
	}
}

func cdpURLToPath(raw string) string {
	if raw == "" {
		return ""
	}
	if strings.HasPrefix(raw, "file://") {
		if u, err := url.Parse(raw); err == nil {
			p := filepath.FromSlash(u.Path)
			if _, err := os.Stat(p); err == nil {
				return p
			}
			return p
		}
	}
	if strings.HasPrefix(raw, "/") {
		return raw
	}
	return ""
}
