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

	inspectFlag := fmt.Sprintf("--inspect-brk=127.0.0.1:%d", port)
	args := []string{inspectFlag}
	if isTS {
		args = append(args, "--experimental-strip-types")
	}
	if req.Mode == "test" {
		args = append(args, "--test")
		if req.TestName != "" {
			args = append(args, "--test-name-pattern", req.TestName)
		}
	}
	args = append(args, req.FilePath)
	if len(req.Args) > 0 {
		args = append(args, req.Args...)
	}

	cmd := exec.Command(nodeBin, args...)
	cmd.Dir = req.WorkspaceRoot
	cmd.Env = tools.AugmentedEnv()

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
	wsURL, err := waitForNodeInspectorWS(port, 5*time.Second)
	if err != nil {
		_ = cmd.Process.Kill()
		return nil, fmt.Errorf("connect to Node.js inspector: %w", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	dialCtx, dialCancel := context.WithTimeout(ctx, 4*time.Second)
	ws, _, err := websocket.Dial(dialCtx, wsURL, nil)
	dialCancel()
	if err != nil {
		cancel()
		_ = cmd.Process.Kill()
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
	}

	go sess.streamPipe(stdout, "stdout")
	go sess.streamPipe(stderr, "stderr")
	go sess.readLoop()
	go func() {
		_ = cmd.Wait()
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
		if strings.HasPrefix(line, "Debugger listening on ws://") ||
			strings.HasPrefix(line, "For help, see: https://nodejs.org/en/docs/inspector") ||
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

func (c *cdpSession) readLoop() {
	defer c.markTerminated()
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
			ScriptID string `json:"scriptId"`
			URL      string `json:"url"`
		}
		if json.Unmarshal(params, &p) == nil && p.ScriptID != "" && p.URL != "" {
			c.stateMu.Lock()
			c.scripts[p.ScriptID] = cdpURLToPath(p.URL)
			c.stateMu.Unlock()
		}

	case "Debugger.paused":
		var p struct {
			CallFrames []cdpCallFrame `json:"callFrames"`
			Reason     string         `json:"reason"`
		}
		if json.Unmarshal(params, &p) != nil {
			return
		}
		c.stateMu.Lock()
		// Skip the initial --inspect-brk entry pause if user explicitly placed breakpoints elsewhere
		if c.initialBreak && c.hasUserBPs {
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

func (c *cdpSession) markTerminated() {
	if c.closed.Swap(true) {
		return
	}
	c.pendingMu.Lock()
	for k, ch := range c.pending {
		close(ch)
		delete(c.pending, k)
	}
	c.pendingMu.Unlock()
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
	// Match both file:///abs/path and /abs/path URLs in Node V8
	urlRegex := ".*" + regexp.QuoteMeta(filepath.ToSlash(absPath)) + "$"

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
		out = append(out, StackFrame{
			ID:   i,
			Name: name,
			File: fp,
			Line: f.Location.LineNumber + 1,
			Col:  f.Location.ColumnNumber + 1,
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
	if c.cmd != nil && c.cmd.Process != nil {
		_ = c.cmd.Process.Kill()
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
