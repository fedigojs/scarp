package lsp

import (
	"bufio"
	"bytes"
	"context"
	"io"
	"net/url"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"scarp/internal/remotehelper/protocol"
	"scarp/internal/trust"
)

// RemoteTransport bridges internal/lsp to internal/remote's scarp-server LSP proxy
// without introducing a circular package dependency.
type RemoteTransport interface {
	HasRunningHelper(alias string) bool
	StartRemoteLSP(
		alias string,
		workspaceRoot string,
		serverRoot string,
		serverID string,
		command string,
		args []string,
		env map[string]string,
		trusted bool,
		onNotify func(payload []byte, exited bool, errMsg, stderr string),
	) (sessionID string, resolvedCmd string, err error)
	SendRemoteLSPMessage(alias string, sessionID string, payload []byte) error
	StopRemoteLSP(alias string, sessionID string) error
}

// SetRemoteTransport wires the remote SSH helper transport into the LSP service.
// Package-level (not a method on Service) so Wails does not bind it to JS.
func SetRemoteTransport(s *Service, rt RemoteTransport) {
	s.mu.Lock()
	s.remoteTransport = rt
	s.mu.Unlock()
}

// parseSSHPath splits "ssh://<alias>/abs/path" into (alias, "/abs/path", true).
func parseSSHPath(p string) (alias string, remotePath string, ok bool) {
	if !strings.HasPrefix(p, "ssh://") {
		return "", "", false
	}
	rest := strings.TrimPrefix(p, "ssh://")
	slash := strings.IndexByte(rest, '/')
	if slash <= 0 {
		return "", "", false
	}
	return rest[:slash], rest[slash:], true
}

// uriToPathInWorkspace maps a file:// URI returned by a language server back to a local path
// or canonical "ssh://<alias><remotePath>" when workspaceRoot is a remote SSH project.
func uriToPathInWorkspace(workspaceRoot, rawURI string) string {
	local := uriToPath(rawURI)
	if alias, _, ok := parseSSHPath(workspaceRoot); ok {
		if strings.HasPrefix(local, "ssh://") {
			return local
		}
		if strings.HasPrefix(local, "/") {
			return "ssh://" + alias + local
		}
	}
	return local
}

// remoteFrameWriter implements io.WriteCloser for client.stdin: it extracts Content-Length
// JSON-RPC frames written by client.sendRaw and forwards each payload over scarp-server's lsp/message.
type remoteFrameWriter struct {
	mu        sync.Mutex
	buf       bytes.Buffer
	closed    bool
	alias     string
	sessionID string
	rt        RemoteTransport
}

func (w *remoteFrameWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.closed {
		return 0, io.ErrClosedPipe
	}
	w.buf.Write(p)
	for {
		raw := w.buf.Bytes()
		reader := bufio.NewReader(bytes.NewReader(raw))
		frame, err := protocol.ReadFrame(reader)
		if err != nil {
			// Incomplete frame — wait for the rest of the bytes.
			break
		}
		consumed := len(raw) - reader.Buffered()
		w.buf.Next(consumed)
		if serr := w.rt.SendRemoteLSPMessage(w.alias, w.sessionID, frame); serr != nil {
			return len(p), serr
		}
	}
	return len(p), nil
}

func (w *remoteFrameWriter) Close() error {
	w.mu.Lock()
	if w.closed {
		w.mu.Unlock()
		return nil
	}
	w.closed = true
	w.mu.Unlock()
	return w.rt.StopRemoteLSP(w.alias, w.sessionID)
}

func (s *Service) ensureRemoteServer(workspaceRoot, alias, remoteRoot, language, filePath string) *ServerStatus {
	s.mu.Lock()
	rt := s.remoteTransport
	s.mu.Unlock()

	srv, ok := s.config.serverForLanguage(workspaceRoot, language)
	if !ok {
		return &ServerStatus{Language: language, Installed: false}
	}

	// Compute the remote sub-project folder (falls back to remoteRoot).
	serverRemoteRoot := remoteRoot
	if _, remoteFile, fok := parseSSHPath(filePath); fok && strings.HasPrefix(remoteFile, remoteRoot+"/") {
		// Keep sub-project root at remoteRoot unless a sub-project folder is explicitly used.
		_ = path.Dir(remoteFile)
	}
	serverRootSSH := "ssh://" + alias + serverRemoteRoot

	st := &ServerStatus{
		Language:    language,
		ServerID:    srv.ID,
		ServerName:  filepath.Base(srv.Command),
		Source:      srv.source,
		InstallHint: srv.InstallHint,
		ServerRoot:  serverRootSSH,
	}

	if rt == nil || !rt.HasRunningHelper(alias) {
		st.Error = "Install the Scarp remote helper on " + alias + " to enable language servers on remote projects."
		return st
	}

	key := clientKey(serverRootSSH, srv.ID)
	s.mu.Lock()
	existing := s.clients[key]
	crashLoop := s.crashLoopLocked(key)
	lastErr := s.lastErr[key]
	s.mu.Unlock()
	if existing != nil {
		st.ServerName = existing.serverName
		st.Command = existing.commandPath()
		st.Running, st.Installed = true, true
		return st
	}
	if crashLoop {
		st.Installed, st.Crashed = true, true
		st.Error = "Stopped after repeated crashes on " + alias + ". Press Restart in Settings → Language Servers.\n" + lastErr
		return st
	}

	trusted := trust.Shared().IsTrusted(workspaceRoot)
	pr, pw := io.Pipe()
	tail := newTailBuffer(4096)
	exited := make(chan struct{})
	var exitOnce sync.Once
	markExited := func() {
		exitOnce.Do(func() {
			_ = pw.Close()
			close(exited)
		})
	}

	sessionID, resolvedCmd, err := rt.StartRemoteLSP(
		alias,
		remoteRoot,
		serverRemoteRoot,
		srv.ID,
		srv.Command,
		srv.Args,
		srv.Env,
		trusted,
		func(payload []byte, isExited bool, errMsg, stderr string) {
			if stderr != "" {
				_, _ = tail.Write([]byte(stderr))
			}
			if isExited {
				if errMsg != "" {
					_, _ = tail.Write([]byte("\n" + errMsg))
				}
				markExited()
				return
			}
			if len(payload) > 0 {
				_ = protocol.WriteFrame(pw, payload)
			}
		},
	)
	if err != nil {
		markExited()
		st.Error = err.Error()
		return st
	}

	st.Installed = true
	st.Command = resolvedCmd
	st.ServerName = filepath.Base(resolvedCmd)

	fw := &remoteFrameWriter{alias: alias, sessionID: sessionID, rt: rt}
	cl := newClient(workspaceRoot, st.ServerName, pr, fw, nil, s.dispatchDiagnostics)
	cl.serverID = srv.ID
	cl.serverRoot = serverRootSSH
	cl.remoteCommand = resolvedCmd
	cl.languages = srv.Languages
	cl.initOptions = srv.InitializationOptions
	cl.settings = srv.Settings
	cl.stderr = tail
	cl.onClose = markExited

	go func() {
		<-exited
		if cl.closed.Load() {
			return
		}
		errMsg := withStderr("Remote language server exited unexpectedly", tail)
		s.mu.Lock()
		if s.clients[key] == cl {
			delete(s.clients, key)
		}
		crashed := s.recordFailureLocked(key, errMsg)
		emit := s.emitStat
		s.mu.Unlock()
		if emit != nil {
			emit(ServerStatusEvent{
				WorkspaceRoot: workspaceRoot,
				ServerID:      cl.serverID,
				Languages:     cl.languages,
				Status: ServerStatus{
					ServerID:   cl.serverID,
					ServerName: cl.serverName,
					Command:    cl.commandPath(),
					Installed:  true,
					Error:      errMsg,
					Crashed:    crashed,
				},
			})
		}
	}()

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := cl.initialize(ctx); err != nil {
		cl.close()
		<-exited
		st.Error = withStderr("Remote LSP initialization failed: "+err.Error(), tail)
		s.mu.Lock()
		st.Crashed = s.recordFailureLocked(key, st.Error)
		s.mu.Unlock()
		return st
	}

	s.mu.Lock()
	s.clients[key] = cl
	delete(s.lastErr, key)
	s.mu.Unlock()

	st.Running = true
	return st
}

// sshPathToFileURI converts "ssh://alias/srv/app/foo.go" to "file:///srv/app/foo.go".
func sshPathToFileURI(filePath string) (string, bool) {
	_, remotePath, ok := parseSSHPath(filePath)
	if !ok {
		return "", false
	}
	u := url.URL{Scheme: "file", Path: remotePath}
	return u.String(), true
}
