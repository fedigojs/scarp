package remote

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strings"
	"sync"
	"time"

	"scarp/internal/remotehelper/bundle"
	"scarp/internal/remotehelper/client"
	"scarp/internal/remotehelper/protocol"
	"scarp/internal/updater"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// Wails event names emitted by the remote helper subsystem.
const (
	EventHelperStatus   = "remote:helper-status"
	EventRemoteFSChange = "remote:fs-change"
)

// Per-server helper installation policy values.
const (
	HelperPolicyAsk   = "ask"
	HelperPolicyAuto  = "auto"
	HelperPolicyNever = "never"
)

// HelperStatus describes the live state of scarp-server on one SSH host.
type HelperStatus struct {
	Host             string `json:"host"`
	State            string `json:"state"`  // not_installed | installing | running | outdated | failed | unsupported
	Policy           string `json:"policy"` // ask | auto | never
	Platform         string `json:"platform"`
	Version          string `json:"version"`
	ExpectedVersion  string `json:"expectedVersion"`
	InstalledVersion string `json:"installedVersion"`
	Progress         int    `json:"progress"`
	ProgressText     string `json:"progressText"`
	Error            string `json:"error"`
	UptimeSeconds    int64  `json:"uptimeSeconds"`
	MemoryBytes      uint64 `json:"memoryBytes"`
	IndexedFiles     int    `json:"indexedFiles"`
	TrigramFiles     int    `json:"trigramFiles"`
	TrigramDropped   bool   `json:"trigramDropped"`
	WatchedDirs      int    `json:"watchedDirs"`
	WatchMode        string `json:"watchMode"` // inotify | polling | off
	WatchHint        string `json:"watchHint"`
	ActiveLSPs       int    `json:"activeLsps"`
}

// RemoteFSChangeItem is one remote filesystem change pushed from scarp-server.
type RemoteFSChangeItem struct {
	Path    string `json:"path"`
	SSHPath string `json:"sshPath"`
	RelPath string `json:"relPath"`
	Kind    string `json:"kind"` // created | changed | deleted | renamed
	IsDir   bool   `json:"isDir"`
}

// RemoteFSChangeEvent carries a debounced batch of live remote file changes for one workspace.
type RemoteFSChangeEvent struct {
	Host      string               `json:"host"`
	Root      string               `json:"root"`
	WatchMode string               `json:"watchMode"`
	WatchHint string               `json:"watchHint"`
	Events    []RemoteFSChangeItem `json:"events"`
}

type hostHelper struct {
	mu           sync.Mutex
	alias        string
	status       HelperStatus
	cli          *client.Client
	cmd          *exec.Cmd
	workspaces   map[string]string // remoteRoot -> workspaceId
	wsTrusted    map[string]bool   // remoteRoot -> trusted
	crashTimes   []time.Time
	stopping     bool
	lspListeners map[string]func(payload []byte, exited bool, errMsg, stderr string)
}

type sshCmdRunner struct {
	svc   *Service
	alias string
}

func (r sshCmdRunner) RunSSH(ctx context.Context, stdin []byte, remoteCmd string, timeout time.Duration) (string, string, error) {
	return r.svc.runSSH(ctx, r.alias, stdin, remoteCmd, timeout)
}

type cmdPipeRWC struct {
	stdout io.ReadCloser
	stdin  io.WriteCloser
	cmd    *exec.Cmd
}

func (p *cmdPipeRWC) Read(b []byte) (int, error)  { return p.stdout.Read(b) }
func (p *cmdPipeRWC) Write(b []byte) (int, error) { return p.stdin.Write(b) }
func (p *cmdPipeRWC) Close() error {
	_ = p.stdin.Close()
	_ = p.stdout.Close()
	if p.cmd != nil && p.cmd.Process != nil {
		_ = p.cmd.Process.Kill()
	}
	return nil
}

func expectedHelperVersion() string {
	v := strings.TrimPrefix(strings.TrimSpace(updater.Version), "v")
	if v == "" {
		return "dev"
	}
	return v
}

func normalizePolicy(p string) string {
	switch strings.ToLower(strings.TrimSpace(p)) {
	case HelperPolicyAuto:
		return HelperPolicyAuto
	case HelperPolicyNever:
		return HelperPolicyNever
	default:
		return HelperPolicyAsk
	}
}

func (s *Service) getHostHelper(alias string) *hostHelper {
	s.helperMu.Lock()
	defer s.helperMu.Unlock()
	if s.helpers == nil {
		s.helpers = make(map[string]*hostHelper)
	}
	hh := s.helpers[alias]
	if hh == nil {
		policy := s.getHelperPolicy(alias)
		hh = &hostHelper{
			alias: alias,
			status: HelperStatus{
				Host:            alias,
				State:           "not_installed",
				Policy:          policy,
				ExpectedVersion: expectedHelperVersion(),
			},
			workspaces:   make(map[string]string),
			wsTrusted:    make(map[string]bool),
			lspListeners: make(map[string]func([]byte, bool, string, string)),
		}
		s.helpers[alias] = hh
	}
	return hh
}

func (s *Service) getHelperPolicy(alias string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := s.loadRemoteStateLocked()
	return normalizePolicy(st.HelperPolicyByHost[alias])
}

func (s *Service) saveHelperPolicy(alias, policy string) error {
	norm := normalizePolicy(policy)
	s.mu.Lock()
	st := s.loadRemoteStateLocked()
	st.HelperPolicyByHost[alias] = norm
	err := s.saveRemoteStateLocked(st)
	s.mu.Unlock()
	if err != nil {
		return err
	}
	hh := s.getHostHelper(alias)
	hh.mu.Lock()
	hh.status.Policy = norm
	snap := hh.status
	hh.mu.Unlock()
	s.emitHelperStatus(snap)
	return nil
}

func (s *Service) emitHelperStatus(st HelperStatus) {
	if s.helperEmit != nil {
		s.helperEmit(st)
		return
	}
	if app := application.Get(); app != nil {
		app.Event.Emit(EventHelperStatus, st)
	}
}

func (s *Service) emitRemoteFSChange(ev RemoteFSChangeEvent) {
	if s.fsChangeEmit != nil {
		s.fsChangeEmit(ev)
		return
	}
	if app := application.Get(); app != nil {
		app.Event.Emit(EventRemoteFSChange, ev)
	}
}

// GetHelperStatus returns live status and metrics for scarp-server on alias.
func (s *Service) GetHelperStatus(alias string) (*HelperStatus, error) {
	if !isValidHostAlias(alias) {
		return nil, fmt.Errorf("invalid SSH host alias %q", alias)
	}
	hh := s.getHostHelper(alias)
	hh.mu.Lock()
	cli := hh.cli
	hh.status.Policy = s.getHelperPolicy(alias)
	hh.status.ExpectedVersion = expectedHelperVersion()
	snap := hh.status
	hh.mu.Unlock()

	if cli != nil && !cli.IsClosed() {
		if st, err := cli.Ping(10 * time.Second); err == nil {
			hh.mu.Lock()
			hh.applyMetricsLocked(st)
			snap = hh.status
			hh.mu.Unlock()
		} else {
			// Helper hung (>10s) — kill it and record as a crash.
			s.handleHelperFailure(hh, fmt.Errorf("helper did not respond within 10s: %w", err))
			hh.mu.Lock()
			snap = hh.status
			hh.mu.Unlock()
		}
	}
	return &snap, nil
}

// SetHelperPolicy updates the per-server preference ("ask" | "auto" | "never").
func (s *Service) SetHelperPolicy(alias string, policy string) (*HelperStatus, error) {
	if !isValidHostAlias(alias) {
		return nil, fmt.Errorf("invalid SSH host alias %q", alias)
	}
	if err := s.saveHelperPolicy(alias, policy); err != nil {
		return nil, err
	}
	if normalizePolicy(policy) == HelperPolicyNever {
		s.stopHostHelper(alias)
	}
	return s.GetHelperStatus(alias)
}

// ProbeHelper checks the remote OS/arch and existing scarp-server installation.
// If policy is "auto", installs/updates and starts automatically.
// If already installed & matching and policy != "never", starts it automatically.
func (s *Service) ProbeHelper(alias string) (*HelperStatus, error) {
	if !isValidHostAlias(alias) {
		return nil, fmt.Errorf("invalid SSH host alias %q", alias)
	}
	hh := s.getHostHelper(alias)
	hh.mu.Lock()
	if hh.cli != nil && !hh.cli.IsClosed() && hh.status.State == "running" {
		snap := hh.status
		hh.mu.Unlock()
		return &snap, nil
	}
	policy := s.getHelperPolicy(alias)
	hh.status.Policy = policy
	hh.mu.Unlock()

	expected := expectedHelperVersion()
	info, err := client.ProbeHost(context.Background(), sshCmdRunner{svc: s, alias: alias}, expected)
	if err != nil {
		return nil, err
	}

	hh.mu.Lock()
	hh.status.Platform = strings.TrimSpace(info.OS + " " + info.Arch)
	hh.status.InstalledVersion = info.InstalledVersion
	hh.status.ExpectedVersion = expected
	hh.status.Error = ""
	if !info.Supported {
		hh.status.State = "unsupported"
		hh.status.Error = info.Reason
		snap := hh.status
		hh.mu.Unlock()
		s.emitHelperStatus(snap)
		return &snap, nil
	}
	if info.HasMatchingBinary {
		if policy == HelperPolicyNever {
			hh.status.State = "not_installed"
			snap := hh.status
			hh.mu.Unlock()
			s.emitHelperStatus(snap)
			return &snap, nil
		}
		hh.mu.Unlock()
		return s.StartHelper(alias)
	}
	if info.InstalledVersion != "" {
		if policy == HelperPolicyAuto {
			hh.mu.Unlock()
			return s.InstallHelper(alias)
		}
		hh.status.State = "outdated"
		snap := hh.status
		hh.mu.Unlock()
		s.emitHelperStatus(snap)
		return &snap, nil
	}
	if policy == HelperPolicyAuto {
		hh.mu.Unlock()
		return s.InstallHelper(alias)
	}
	hh.status.State = "not_installed"
	snap := hh.status
	hh.mu.Unlock()
	s.emitHelperStatus(snap)
	return &snap, nil
}

// InstallHelper uploads, verifies (SHA-256), activates, and starts scarp-server on alias,
// remembering "auto" for this server.
func (s *Service) InstallHelper(alias string) (*HelperStatus, error) {
	if !isValidHostAlias(alias) {
		return nil, fmt.Errorf("invalid SSH host alias %q", alias)
	}
	expected := expectedHelperVersion()
	hh := s.getHostHelper(alias)

	// Remember Install choice for this server per Section 3.1/3.2.
	_ = s.saveHelperPolicy(alias, HelperPolicyAuto)

	hh.mu.Lock()
	hh.status.State = "installing"
	hh.status.Progress = 5
	hh.status.ProgressText = "Probing server platform…"
	hh.status.Error = ""
	snap := hh.status
	hh.mu.Unlock()
	s.emitHelperStatus(snap)

	runner := sshCmdRunner{svc: s, alias: alias}
	info, err := client.ProbeHost(context.Background(), runner, expected)
	if err != nil {
		return s.failHelperStatus(hh, err), err
	}
	if !info.Supported {
		hh.mu.Lock()
		hh.status.State = "unsupported"
		hh.status.Platform = strings.TrimSpace(info.OS + " " + info.Arch)
		hh.status.Error = info.Reason
		hh.status.Progress = 0
		snap = hh.status
		hh.mu.Unlock()
		s.emitHelperStatus(snap)
		return &snap, errors.New(info.Reason)
	}

	hh.mu.Lock()
	hh.status.Platform = strings.TrimSpace(info.OS + " " + info.Arch)
	hh.status.Progress = 12
	hh.status.ProgressText = fmt.Sprintf("Preparing linux/%s helper binary…", info.GoArch)
	snap = hh.status
	hh.mu.Unlock()
	s.emitHelperStatus(snap)

	bin, err := bundle.Load(info.GoArch, expected)
	if err != nil {
		return s.failHelperStatus(hh, err), err
	}

	// Stop any older running helper before swapping.
	s.stopHostHelper(alias)

	_, err = client.Install(context.Background(), runner, bin, func(pct int, msg string) {
		hh.mu.Lock()
		hh.status.State = "installing"
		hh.status.Progress = pct
		hh.status.ProgressText = msg
		sCopy := hh.status
		hh.mu.Unlock()
		s.emitHelperStatus(sCopy)
	})
	if err != nil {
		return s.failHelperStatus(hh, err), err
	}

	hh.mu.Lock()
	hh.crashTimes = nil
	hh.status.InstalledVersion = bin.Version
	hh.mu.Unlock()
	return s.StartHelper(alias)
}

// StartHelper launches scarp-server --stdio over the existing SSH ControlMaster connection.
func (s *Service) StartHelper(alias string) (*HelperStatus, error) {
	if !isValidHostAlias(alias) {
		return nil, fmt.Errorf("invalid SSH host alias %q", alias)
	}
	hh := s.getHostHelper(alias)
	hh.mu.Lock()
	if hh.cli != nil && !hh.cli.IsClosed() && hh.status.State == "running" {
		snap := hh.status
		hh.mu.Unlock()
		return &snap, nil
	}
	hh.stopping = false
	hh.mu.Unlock()

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if err := s.ensureControlMaster(ctx, alias); err != nil {
		return s.failHelperStatus(hh, err), err
	}

	ver := expectedHelperVersion()
	remoteCmd := fmt.Sprintf(`exec %s --stdio`, client.RemoteBinaryPath(ver))
	args := append(s.sshBaseArgs(alias), alias, remoteCmd)
	cmd := exec.Command("ssh", args...)
	cmd.Env = augmentedRemoteEnv()

	stdin, err := cmd.StdinPipe()
	if err != nil {
		return s.failHelperStatus(hh, err), err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		_ = stdin.Close()
		return s.failHelperStatus(hh, err), err
	}
	if err := cmd.Start(); err != nil {
		_ = stdin.Close()
		_ = stdout.Close()
		return s.failHelperStatus(hh, err), err
	}

	rwc := &cmdPipeRWC{stdout: stdout, stdin: stdin, cmd: cmd}
	cli := client.New(rwc, func() { _ = cmd.Wait() })
	cli.OnWatchChanges(func(n protocol.WatchChangesNotification) {
		s.forwardWatchChanges(alias, n)
	})
	cli.OnLSPNotification(func(n protocol.LSPNotification) {
		s.forwardLSPNotification(hh, n)
	})

	initRes, err := cli.Initialize(ctx, ver, protocol.ResourceLimits{
		MaxMemoryMB:    256,
		MaxWatchedDirs: 50000,
		MaxFileBytes:   maxRemoteFileBytes,
		MaxCacheMB:     200,
		IdleMinutes:    30,
	})
	if err != nil {
		_ = cli.Close()
		return s.failHelperStatus(hh, err), err
	}

	hh.mu.Lock()
	hh.cli = cli
	hh.cmd = cmd
	hh.status.State = "running"
	hh.status.Version = initRes.HelperVersion
	hh.status.InstalledVersion = initRes.HelperVersion
	hh.status.Platform = initRes.Platform
	hh.status.Progress = 0
	hh.status.ProgressText = ""
	hh.status.Error = ""
	// Re-open any previously registered workspaces on this server.
	toOpen := make(map[string]bool, len(hh.wsTrusted))
	for root, trusted := range hh.wsTrusted {
		toOpen[root] = trusted
	}
	hh.workspaces = make(map[string]string)
	hh.mu.Unlock()

	for root, trusted := range toOpen {
		if res, oerr := cli.OpenWorkspace(context.Background(), root, trusted); oerr == nil {
			hh.mu.Lock()
			hh.workspaces[root] = res.WorkspaceID
			hh.status.WatchMode = res.WatchMode
			hh.status.WatchHint = res.WatchHint
			hh.mu.Unlock()
		}
	}

	if st, perr := cli.Ping(10 * time.Second); perr == nil {
		hh.mu.Lock()
		hh.applyMetricsLocked(st)
		hh.mu.Unlock()
	}

	hh.mu.Lock()
	snap := hh.status
	hh.mu.Unlock()
	s.emitHelperStatus(snap)

	go s.watchHelperExit(hh, cli)
	return &snap, nil
}

func (s *Service) watchHelperExit(hh *hostHelper, cli *client.Client) {
	<-cli.Closed()
	hh.mu.Lock()
	intentional := hh.stopping || hh.cli != cli
	hh.mu.Unlock()
	if intentional {
		return
	}
	s.handleHelperFailure(hh, errors.New("remote helper exited unexpectedly"))
}

// handleHelperFailure implements Section 12 crash guard:
// restarts once automatically; a 2nd crash within 60s leaves the host on plain SSH with red chip.
func (s *Service) handleHelperFailure(hh *hostHelper, cause error) {
	now := time.Now()
	hh.mu.Lock()
	if hh.cli != nil {
		_ = hh.cli.Close()
		hh.cli = nil
		hh.cmd = nil
	}
	cutoff := now.Add(-time.Minute)
	recent := hh.crashTimes[:0]
	for _, ts := range hh.crashTimes {
		if ts.After(cutoff) {
			recent = append(recent, ts)
		}
	}
	recent = append(recent, now)
	hh.crashTimes = recent
	shouldRestart := len(recent) == 1 && !hh.stopping
	if !shouldRestart {
		hh.status.State = "failed"
		hh.status.Error = cause.Error()
		hh.status.ActiveLSPs = 0
		snap := hh.status
		hh.mu.Unlock()
		s.emitHelperStatus(snap)
		return
	}
	hh.mu.Unlock()

	// Single automatic restart attempt.
	if _, err := s.StartHelper(hh.alias); err != nil {
		hh.mu.Lock()
		hh.status.State = "failed"
		hh.status.Error = err.Error()
		snap := hh.status
		hh.mu.Unlock()
		s.emitHelperStatus(snap)
	}
}

// RestartHelper resets the crash counter and starts a fresh scarp-server instance.
func (s *Service) RestartHelper(alias string) (*HelperStatus, error) {
	if !isValidHostAlias(alias) {
		return nil, fmt.Errorf("invalid SSH host alias %q", alias)
	}
	s.stopHostHelper(alias)
	hh := s.getHostHelper(alias)
	hh.mu.Lock()
	hh.crashTimes = nil
	hh.mu.Unlock()
	return s.StartHelper(alias)
}

// ReindexRemoteWorkspace triggers a fresh file walk and trigram rebuild on the server.
func (s *Service) ReindexRemoteWorkspace(alias string, remoteRoot string) error {
	cli, wsID := s.helperForWorkspace(alias, remoteRoot)
	if cli == nil || wsID == "" {
		return errors.New("remote helper is not running for this workspace")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	return cli.Reindex(ctx, wsID)
}

// RemoveHelper stops scarp-server, deletes ~/.scarp-server on the server, and sets policy to "never".
func (s *Service) RemoveHelper(alias string) error {
	if !isValidHostAlias(alias) {
		return fmt.Errorf("invalid SSH host alias %q", alias)
	}
	s.stopHostHelper(alias)
	if err := client.Remove(context.Background(), sshCmdRunner{svc: s, alias: alias}); err != nil {
		return err
	}
	_ = s.saveHelperPolicy(alias, HelperPolicyNever)
	hh := s.getHostHelper(alias)
	hh.mu.Lock()
	hh.status.State = "not_installed"
	hh.status.Version = ""
	hh.status.InstalledVersion = ""
	hh.status.Error = ""
	hh.status.IndexedFiles = 0
	hh.status.TrigramFiles = 0
	hh.status.WatchedDirs = 0
	hh.status.WatchMode = "off"
	hh.status.WatchHint = ""
	hh.status.ActiveLSPs = 0
	snap := hh.status
	hh.mu.Unlock()
	s.emitHelperStatus(snap)
	return nil
}

// OpenRemoteWorkspace registers a remote folder with the host's helper (if running) so indexing
// and live file watching start immediately.
func (s *Service) OpenRemoteWorkspace(alias string, remoteRoot string, trusted bool) (*HelperStatus, error) {
	if !isValidHostAlias(alias) {
		return nil, fmt.Errorf("invalid SSH host alias %q", alias)
	}
	hh := s.getHostHelper(alias)
	hh.mu.Lock()
	hh.wsTrusted[remoteRoot] = trusted
	cli := hh.cli
	hh.mu.Unlock()

	if cli != nil && !cli.IsClosed() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		if res, err := cli.OpenWorkspace(ctx, remoteRoot, trusted); err == nil {
			hh.mu.Lock()
			hh.workspaces[remoteRoot] = res.WorkspaceID
			hh.status.WatchMode = res.WatchMode
			hh.status.WatchHint = res.WatchHint
			hh.mu.Unlock()
		}
	}
	return s.GetHelperStatus(alias)
}

// CloseRemoteWorkspace unregisters a remote folder from the helper and drops its index from memory.
func (s *Service) CloseRemoteWorkspace(alias string, remoteRoot string) error {
	hh := s.getHostHelper(alias)
	hh.mu.Lock()
	wsID := hh.workspaces[remoteRoot]
	delete(hh.workspaces, remoteRoot)
	delete(hh.wsTrusted, remoteRoot)
	cli := hh.cli
	hh.mu.Unlock()

	if cli != nil && !cli.IsClosed() && wsID != "" {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = cli.CloseWorkspace(ctx, wsID)
	}
	return nil
}

// DetectRemoteTools reports monorepo sub-projects and available language servers on the remote host.
func (s *Service) DetectRemoteTools(alias string, remoteRoot string) (*protocol.ToolsDetectResult, error) {
	cli, wsID := s.helperForWorkspace(alias, remoteRoot)
	if cli == nil || wsID == "" {
		return nil, errors.New("remote helper is not running for this workspace")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	return cli.ToolsDetect(ctx, wsID)
}

func (s *Service) stopHostHelper(alias string) {
	s.helperMu.Lock()
	hh := s.helpers[alias]
	s.helperMu.Unlock()
	if hh == nil {
		return
	}
	hh.mu.Lock()
	hh.stopping = true
	cli := hh.cli
	hh.cli = nil
	hh.cmd = nil
	hh.workspaces = make(map[string]string)
	hh.lspListeners = make(map[string]func([]byte, bool, string, string))
	if hh.status.State == "running" {
		hh.status.State = "not_installed"
	}
	hh.status.ActiveLSPs = 0
	hh.mu.Unlock()
	if cli != nil {
		cli.Shutdown()
	}
}

func (s *Service) closeAllHelpers() {
	s.helperMu.Lock()
	aliases := make([]string, 0, len(s.helpers))
	for a := range s.helpers {
		aliases = append(aliases, a)
	}
	s.helperMu.Unlock()
	for _, a := range aliases {
		s.stopHostHelper(a)
	}
}

func (s *Service) failHelperStatus(hh *hostHelper, err error) *HelperStatus {
	hh.mu.Lock()
	hh.status.State = "failed"
	hh.status.Progress = 0
	hh.status.ProgressText = ""
	if err != nil {
		hh.status.Error = err.Error()
	}
	snap := hh.status
	hh.mu.Unlock()
	s.emitHelperStatus(snap)
	return &snap
}

func (hh *hostHelper) applyMetricsLocked(st *protocol.HelperStatusResult) {
	if st == nil {
		return
	}
	hh.status.Version = st.Version
	hh.status.Platform = st.Platform
	hh.status.UptimeSeconds = st.UptimeSeconds
	hh.status.MemoryBytes = st.MemoryBytes
	hh.status.IndexedFiles = st.IndexedFiles
	hh.status.TrigramFiles = st.TrigramFiles
	hh.status.TrigramDropped = st.TrigramDropped
	hh.status.WatchedDirs = st.WatchedDirs
	hh.status.WatchMode = st.WatchMode
	hh.status.WatchHint = st.WatchHint
	hh.status.ActiveLSPs = st.ActiveLSPs
}

func (s *Service) activeHelper(alias string) *client.Client {
	s.helperMu.Lock()
	hh := s.helpers[alias]
	s.helperMu.Unlock()
	if hh == nil {
		return nil
	}
	hh.mu.Lock()
	cli := hh.cli
	hh.mu.Unlock()
	if cli == nil || cli.IsClosed() {
		return nil
	}
	return cli
}

func (s *Service) helperForWorkspace(alias, remoteRoot string) (*client.Client, string) {
	s.helperMu.Lock()
	hh := s.helpers[alias]
	s.helperMu.Unlock()
	if hh == nil {
		return nil, ""
	}
	hh.mu.Lock()
	cli := hh.cli
	wsID := hh.workspaces[remoteRoot]
	hh.mu.Unlock()
	if cli == nil || cli.IsClosed() {
		return nil, ""
	}
	if wsID == "" && remoteRoot != "" {
		// Lazily register workspace if helper is running.
		if res, err := cli.OpenWorkspace(context.Background(), remoteRoot, false); err == nil {
			hh.mu.Lock()
			hh.workspaces[remoteRoot] = res.WorkspaceID
			wsID = res.WorkspaceID
			hh.mu.Unlock()
		}
	}
	return cli, wsID
}

func (s *Service) forwardWatchChanges(alias string, n protocol.WatchChangesNotification) {
	items := make([]RemoteFSChangeItem, 0, len(n.Events))
	for _, ev := range n.Events {
		items = append(items, RemoteFSChangeItem{
			Path:    ev.Path,
			SSHPath: fmt.Sprintf("ssh://%s%s", alias, ev.Path),
			RelPath: ev.RelPath,
			Kind:    ev.Kind,
			IsDir:   ev.IsDir,
		})
	}
	if len(items) == 0 {
		return
	}
	s.emitRemoteFSChange(RemoteFSChangeEvent{
		Host:      alias,
		Root:      n.Root,
		WatchMode: n.WatchMode,
		WatchHint: n.WatchHint,
		Events:    items,
	})
}

func (s *Service) forwardLSPNotification(hh *hostHelper, n protocol.LSPNotification) {
	hh.mu.Lock()
	fn := hh.lspListeners[n.SessionID]
	if n.Exited {
		delete(hh.lspListeners, n.SessionID)
	}
	hh.mu.Unlock()
	if fn != nil {
		fn([]byte(n.Payload), n.Exited, n.Error, n.Stderr)
	}
}

// ---- Stage 3: lsp.RemoteTransport adapter ----

// LSPTransport adapts Service to lsp.RemoteTransport without exposing Go callback methods to Wails JS bindings.
type LSPTransport struct {
	svc *Service
}

// NewLSPTransport returns an adapter suitable for lsp.SetRemoteTransport.
func NewLSPTransport(s *Service) *LSPTransport {
	return &LSPTransport{svc: s}
}

// HasRunningHelper reports whether scarp-server is currently healthy on alias.
func (t *LSPTransport) HasRunningHelper(alias string) bool {
	return t.svc.activeHelper(alias) != nil
}

// StartRemoteLSP starts a language server inside scarp-server on alias.
func (t *LSPTransport) StartRemoteLSP(
	alias string,
	workspaceRoot string,
	serverRoot string,
	serverID string,
	command string,
	args []string,
	env map[string]string,
	trusted bool,
	onNotify func(payload []byte, exited bool, errMsg, stderr string),
) (string, string, error) {
	cli, wsID := t.svc.helperForWorkspace(alias, workspaceRoot)
	if cli == nil || wsID == "" {
		return "", "", errors.New("remote helper is not running on " + alias)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	res, err := cli.LSPStart(ctx, protocol.LSPStartParams{
		WorkspaceID: wsID,
		ServerID:    serverID,
		Root:        serverRoot,
		Command:     command,
		Args:        args,
		Env:         env,
		Trusted:     trusted,
	})
	if err != nil {
		return "", "", err
	}
	hh := t.svc.getHostHelper(alias)
	hh.mu.Lock()
	hh.lspListeners[res.SessionID] = onNotify
	hh.mu.Unlock()
	return res.SessionID, res.Command, nil
}

// SendRemoteLSPMessage forwards a raw JSON-RPC LSP payload to a running remote LSP session.
func (t *LSPTransport) SendRemoteLSPMessage(alias string, sessionID string, payload []byte) error {
	cli := t.svc.activeHelper(alias)
	if cli == nil {
		return errors.New("remote helper is not running")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	return cli.LSPMessage(ctx, sessionID, json.RawMessage(payload))
}

// StopRemoteLSP stops a running remote LSP session.
func (t *LSPTransport) StopRemoteLSP(alias string, sessionID string) error {
	hh := t.svc.getHostHelper(alias)
	hh.mu.Lock()
	delete(hh.lspListeners, sessionID)
	cli := hh.cli
	hh.mu.Unlock()
	if cli == nil || cli.IsClosed() {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return cli.LSPStop(ctx, sessionID)
}

// isHelperHardError distinguishes security/conflict errors from transport failures so
// conflict or outside_workspace errors are surfaced instead of silently falling back.
func isHelperHardError(err error) bool {
	var rpcErr *protocol.RPCError
	if !errors.As(err, &rpcErr) {
		return false
	}
	switch rpcErr.StringCode() {
	case protocol.ErrConflict, protocol.ErrOutsideWorkspace, protocol.ErrTooLarge, protocol.ErrPermissionDenied:
		return true
	}
	return false
}
