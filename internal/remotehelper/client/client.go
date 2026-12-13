package client

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sync"
	"sync/atomic"
	"time"

	"scarp/internal/remotehelper/protocol"
)

// Client speaks JSON-RPC 2.0 over a stdio stream (SSH process or in-memory pipe) to scarp-server.
type Client struct {
	rwc     io.ReadWriteCloser
	writeMu sync.Mutex

	pendingMu sync.Mutex
	pending   map[int64]chan protocol.Envelope
	nextID    atomic.Int64

	notifyMu      sync.RWMutex
	onWatch       func(protocol.WatchChangesNotification)
	onLSP         func(protocol.LSPNotification)
	initResult    *protocol.InitializeResult
	closedCh      chan struct{}
	closeOnce     sync.Once
	closeErrMu    sync.Mutex
	closeErr      error
	cleanupCloser func()
}

// New attaches a JSON-RPC client to rwc and starts its background reader loop.
func New(rwc io.ReadWriteCloser, cleanup func()) *Client {
	c := &Client{
		rwc:           rwc,
		pending:       make(map[int64]chan protocol.Envelope),
		closedCh:      make(chan struct{}),
		cleanupCloser: cleanup,
	}
	go c.readLoop()
	return c
}

// OnWatchChanges registers a handler for batched remote filesystem notifications.
func (c *Client) OnWatchChanges(fn func(protocol.WatchChangesNotification)) {
	c.notifyMu.Lock()
	c.onWatch = fn
	c.notifyMu.Unlock()
}

// OnLSPNotification registers a handler for remote language server notifications/exits.
func (c *Client) OnLSPNotification(fn func(protocol.LSPNotification)) {
	c.notifyMu.Lock()
	c.onLSP = fn
	c.notifyMu.Unlock()
}

// Closed returns a channel that closes when the underlying helper connection ends.
func (c *Client) Closed() <-chan struct{} {
	return c.closedCh
}

// IsClosed reports whether the client transport has closed.
func (c *Client) IsClosed() bool {
	select {
	case <-c.closedCh:
		return true
	default:
		return false
	}
}

// InitInfo returns the handshake metadata negotiated during Initialize.
func (c *Client) InitInfo() *protocol.InitializeResult {
	c.notifyMu.RLock()
	defer c.notifyMu.RUnlock()
	return c.initResult
}

// Close closes the underlying transport and unblocks all pending calls.
func (c *Client) Close() error {
	c.markClosed(io.EOF)
	err := c.rwc.Close()
	if c.cleanupCloser != nil {
		c.cleanupCloser()
	}
	return err
}

func (c *Client) markClosed(err error) {
	c.closeOnce.Do(func() {
		c.closeErrMu.Lock()
		c.closeErr = err
		c.closeErrMu.Unlock()
		close(c.closedCh)

		c.pendingMu.Lock()
		for id, ch := range c.pending {
			close(ch)
			delete(c.pending, id)
		}
		c.pendingMu.Unlock()
	})
}

func (c *Client) readLoop() {
	reader := bufio.NewReaderSize(c.rwc, 64*1024)
	for {
		frame, err := protocol.ReadFrame(reader)
		if err != nil {
			c.markClosed(err)
			return
		}
		var env protocol.Envelope
		if err := json.Unmarshal(frame, &env); err != nil {
			continue
		}
		if env.ID != nil && env.Method == "" {
			c.pendingMu.Lock()
			ch := c.pending[*env.ID]
			delete(c.pending, *env.ID)
			c.pendingMu.Unlock()
			if ch != nil {
				ch <- env
			}
			continue
		}
		if env.Method != "" {
			c.handleNotification(env)
		}
	}
}

func (c *Client) handleNotification(env protocol.Envelope) {
	c.notifyMu.RLock()
	onWatch := c.onWatch
	onLSP := c.onLSP
	c.notifyMu.RUnlock()

	switch env.Method {
	case protocol.MethodWatchChanges:
		if onWatch != nil {
			var n protocol.WatchChangesNotification
			if json.Unmarshal(env.Params, &n) == nil {
				onWatch(n)
			}
		}
	case protocol.MethodLSPNotification:
		if onLSP != nil {
			var n protocol.LSPNotification
			if json.Unmarshal(env.Params, &n) == nil {
				onLSP(n)
			}
		}
	}
}

// Call invokes method with params and unmarshals the result into out (if non-nil).
// If ctx is cancelled, sends $/cancel to abort server-side work promptly.
func (c *Client) Call(ctx context.Context, method string, params any, out any) error {
	if c.IsClosed() {
		return errors.New("remote helper connection is closed")
	}
	id := c.nextID.Add(1)
	rawParams, err := json.Marshal(params)
	if err != nil {
		return err
	}
	ch := make(chan protocol.Envelope, 1)
	c.pendingMu.Lock()
	if c.IsClosed() {
		c.pendingMu.Unlock()
		return errors.New("remote helper connection is closed")
	}
	c.pending[id] = ch
	c.pendingMu.Unlock()

	c.writeMu.Lock()
	werr := protocol.WriteMessage(c.rwc, protocol.Envelope{
		JSONRPC: "2.0",
		ID:      &id,
		Method:  method,
		Params:  rawParams,
	})
	c.writeMu.Unlock()
	if werr != nil {
		c.pendingMu.Lock()
		delete(c.pending, id)
		c.pendingMu.Unlock()
		c.markClosed(werr)
		return werr
	}

	select {
	case env, ok := <-ch:
		if !ok {
			return errors.New("remote helper exited before responding")
		}
		if env.Error != nil {
			return env.Error
		}
		if out != nil && len(env.Result) > 0 {
			if err := json.Unmarshal(env.Result, out); err != nil {
				return fmt.Errorf("invalid helper response for %s: %w", method, err)
			}
		}
		return nil

	case <-ctx.Done():
		c.pendingMu.Lock()
		delete(c.pending, id)
		c.pendingMu.Unlock()
		_ = c.Notify(protocol.MethodCancel, protocol.CancelParams{ID: id})
		return ctx.Err()

	case <-c.closedCh:
		return errors.New("remote helper connection dropped")
	}
}

// Notify sends a JSON-RPC notification without waiting for a response.
func (c *Client) Notify(method string, params any) error {
	if c.IsClosed() {
		return errors.New("remote helper connection is closed")
	}
	rawParams, err := json.Marshal(params)
	if err != nil {
		return err
	}
	c.writeMu.Lock()
	err = protocol.WriteMessage(c.rwc, protocol.Envelope{
		JSONRPC: "2.0",
		Method:  method,
		Params:  rawParams,
	})
	c.writeMu.Unlock()
	return err
}

// Initialize performs the protocol handshake and checks major version compatibility.
func (c *Client) Initialize(ctx context.Context, clientVersion string, limits protocol.ResourceLimits) (*protocol.InitializeResult, error) {
	var res protocol.InitializeResult
	err := c.Call(ctx, protocol.MethodInitialize, protocol.InitializeParams{
		ProtocolVersion: protocol.ProtocolMajor,
		ProtocolMinor:   protocol.ProtocolMinor,
		ClientVersion:   clientVersion,
		Capabilities:    []string{"fs", "index", "watch", "atomic-write", "lsp"},
		Limits:          limits,
	}, &res)
	if err != nil {
		return nil, err
	}
	if res.ProtocolVersion != protocol.ProtocolMajor {
		return nil, protocol.NewRPCError(
			protocol.CodeServerError,
			protocol.ErrUnsupported,
			fmt.Sprintf("protocol version mismatch: client=%d helper=%d", protocol.ProtocolMajor, res.ProtocolVersion),
		)
	}
	c.notifyMu.Lock()
	c.initResult = &res
	c.notifyMu.Unlock()
	return &res, nil
}

// Ping verifies responsiveness via helper/status within timeout.
func (c *Client) Ping(timeout time.Duration) (*protocol.HelperStatusResult, error) {
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	var res protocol.HelperStatusResult
	if err := c.Call(ctx, protocol.MethodHelperStatus, map[string]any{}, &res); err != nil {
		return nil, err
	}
	return &res, nil
}

// Shutdown requests clean termination and closes the transport.
func (c *Client) Shutdown() {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_ = c.Call(ctx, protocol.MethodHelperShutdown, map[string]any{}, nil)
	_ = c.Close()
}

// Typed convenience wrappers for protocol methods.

func (c *Client) OpenWorkspace(ctx context.Context, root string, trusted bool) (*protocol.WorkspaceOpenResult, error) {
	var res protocol.WorkspaceOpenResult
	err := c.Call(ctx, protocol.MethodWorkspaceOpen, protocol.WorkspaceOpenParams{Root: root, Trusted: trusted}, &res)
	return &res, err
}

func (c *Client) CloseWorkspace(ctx context.Context, workspaceID string) error {
	return c.Call(ctx, protocol.MethodWorkspaceClose, protocol.WorkspaceCloseParams{WorkspaceID: workspaceID}, nil)
}

func (c *Client) ListDir(ctx context.Context, path string, allowBrowse bool) (*protocol.FSListResult, error) {
	var res protocol.FSListResult
	err := c.Call(ctx, protocol.MethodFSList, protocol.FSListParams{Path: path, AllowBrowse: allowBrowse}, &res)
	return &res, err
}

func (c *Client) ReadFile(ctx context.Context, path string, maxBytes int64) (*protocol.FSReadResult, error) {
	var res protocol.FSReadResult
	err := c.Call(ctx, protocol.MethodFSRead, protocol.FSReadParams{Path: path, MaxBytes: maxBytes}, &res)
	return &res, err
}

func (c *Client) Stat(ctx context.Context, paths []string) (*protocol.FSStatResult, error) {
	var res protocol.FSStatResult
	err := c.Call(ctx, protocol.MethodFSStat, protocol.FSStatParams{Paths: paths}, &res)
	return &res, err
}

func (c *Client) WriteFile(ctx context.Context, p protocol.FSWriteParams) (*protocol.FSWriteResult, error) {
	var res protocol.FSWriteResult
	err := c.Call(ctx, protocol.MethodFSWrite, p, &res)
	return &res, err
}

func (c *Client) Create(ctx context.Context, path string, isDir bool) error {
	return c.Call(ctx, protocol.MethodFSCreate, protocol.FSCreateParams{Path: path, IsDir: isDir}, nil)
}

func (c *Client) Rename(ctx context.Context, oldPath, newPath string) error {
	return c.Call(ctx, protocol.MethodFSRename, protocol.FSRenameParams{OldPath: oldPath, NewPath: newPath}, nil)
}

func (c *Client) Delete(ctx context.Context, path string) error {
	return c.Call(ctx, protocol.MethodFSDelete, protocol.FSDeleteParams{Path: path}, nil)
}

func (c *Client) IndexFiles(ctx context.Context, workspaceID, query string, limit int) (*protocol.IndexFilesResult, error) {
	var res protocol.IndexFilesResult
	err := c.Call(ctx, protocol.MethodIndexFiles, protocol.IndexFilesParams{WorkspaceID: workspaceID, Query: query, Limit: limit}, &res)
	return &res, err
}

func (c *Client) Reindex(ctx context.Context, workspaceID string) error {
	return c.Call(ctx, protocol.MethodIndexReindex, protocol.IndexReindexParams{WorkspaceID: workspaceID}, nil)
}

func (c *Client) SearchText(ctx context.Context, p protocol.SearchTextParams) (*protocol.SearchTextResult, error) {
	var res protocol.SearchTextResult
	err := c.Call(ctx, protocol.MethodSearchText, p, &res)
	return &res, err
}

func (c *Client) ToolsDetect(ctx context.Context, workspaceID string) (*protocol.ToolsDetectResult, error) {
	var res protocol.ToolsDetectResult
	err := c.Call(ctx, protocol.MethodToolsDetect, protocol.ToolsDetectParams{WorkspaceID: workspaceID}, &res)
	return &res, err
}

func (c *Client) LSPStart(ctx context.Context, p protocol.LSPStartParams) (*protocol.LSPStartResult, error) {
	var res protocol.LSPStartResult
	err := c.Call(ctx, protocol.MethodLSPStart, p, &res)
	return &res, err
}

func (c *Client) LSPMessage(ctx context.Context, sessionID string, payload json.RawMessage) error {
	return c.Call(ctx, protocol.MethodLSPMessage, protocol.LSPMessageParams{SessionID: sessionID, Payload: payload}, nil)
}

func (c *Client) LSPStop(ctx context.Context, sessionID string) error {
	return c.Call(ctx, protocol.MethodLSPStop, protocol.LSPStopParams{SessionID: sessionID}, nil)
}

// IsUnsupported reports whether err is a protocol "unsupported" RPCError.
func IsUnsupported(err error) bool {
	var rpcErr *protocol.RPCError
	return errors.As(err, &rpcErr) && rpcErr.StringCode() == protocol.ErrUnsupported
}
