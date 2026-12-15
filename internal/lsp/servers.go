package lsp

// Settings → Language Servers: listing, editing and restarting servers, plus
// crash tracking for running ones.

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"scarp/internal/applog"
	"scarp/internal/trust"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// Events about language servers.
const (
	EventServerStatus  = "lsp:status"        // a server stopped on its own
	EventConfigChanged = "lsp:configChanged" // server definitions changed; re-start what is needed
)

// ServerStatusEvent reports a status change of a server that was running.
type ServerStatusEvent struct {
	WorkspaceRoot string       `json:"workspaceRoot"`
	ServerID      string       `json:"serverId"`
	Languages     []string     `json:"languages"`
	Status        ServerStatus `json:"status"`
}

// ConfigChangedEvent tells the editor that servers were stopped because their
// definitions changed. WorkspaceRoot "" means every project.
type ConfigChangedEvent struct {
	WorkspaceRoot string `json:"workspaceRoot"`
}

// ServerRuntime is the live state of one server in one project, for the list.
type ServerRuntime struct {
	Running         bool   `json:"running"`
	ResolvedCommand string `json:"resolvedCommand"` // "" = not found
	LastError       string `json:"lastError"`
	Crashed         bool   `json:"crashed"` // automatic restarts are off until Restart
	// Folders it runs in: the project, or each sub-project of a monorepo.
	Roots []string `json:"roots"`
}

// keyMatches reports whether a client key belongs to server id ("" = any) in
// root or one of its sub-projects (root "" = anywhere).
func keyMatches(key, root, id string) bool {
	i := strings.LastIndex(key, "::")
	if i < 0 {
		return false
	}
	r, sid := key[:i], key[i+2:]
	if root != "" && !isWithin(r, root) {
		return false
	}
	return id == "" || sid == id
}

const (
	crashLimit  = 3
	crashWindow = time.Minute
)

// ---------- process helpers ----------

// tailBuffer keeps the last n bytes written to it (a server's stderr).
type tailBuffer struct {
	mu  sync.Mutex
	n   int
	buf []byte
}

func newTailBuffer(n int) *tailBuffer { return &tailBuffer{n: n} }

func (t *tailBuffer) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.buf = append(t.buf, p...)
	if len(t.buf) > t.n {
		t.buf = append([]byte(nil), t.buf[len(t.buf)-t.n:]...)
	}
	return len(p), nil
}

func (t *tailBuffer) String() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return strings.TrimSpace(string(t.buf))
}

// withStderr appends the last lines the server printed, when there are any.
func withStderr(msg string, tail *tailBuffer) string {
	if tail == nil {
		return msg
	}
	out := tail.String()
	if out == "" {
		return msg
	}
	lines := strings.Split(out, "\n")
	if len(lines) > 12 {
		lines = lines[len(lines)-12:]
	}
	return msg + "\n" + strings.Join(lines, "\n")
}

func commandNotFound(command string) string {
	if strings.ContainsRune(command, '/') {
		return fmt.Sprintf("%s does not exist or is not executable.", command)
	}
	return fmt.Sprintf("%s was not found on PATH or in Scarp's tools folder.", command)
}

func expandHome(p string) string {
	if p == "~" || strings.HasPrefix(p, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, p[1:])
		}
	}
	return p
}

func isExecutable(p string) bool {
	fi, err := os.Stat(p)
	return err == nil && !fi.IsDir() && fi.Mode()&0o111 != 0
}

// resolveCommand finds the binary of srv and the arguments to run it with.
func resolveCommand(workspaceRoot string, srv resolvedServer) (string, []string) {
	return resolveCommandIn(workspaceRoot, workspaceRoot, srv)
}

// resolveCommandIn also looks in the sub-project serverRoot's own virtualenv and node_modules.
func resolveCommandIn(workspaceRoot, serverRoot string, srv resolvedServer) (string, []string) {
	command := expandHome(srv.Command)
	if command == "" {
		return "", nil
	}
	if strings.ContainsRune(command, '/') {
		if !filepath.IsAbs(command) {
			// A relative path names a file inside the project, and only a trusted one.
			if workspaceRoot == "" || strings.HasPrefix(workspaceRoot, "ssh://") || !trust.Shared().IsTrusted(workspaceRoot) {
				return "", nil
			}
			command = filepath.Join(workspaceRoot, command)
		}
		if isExecutable(command) {
			return command, srv.Args
		}
		return "", nil
	}
	names := []string{command}
	for _, f := range srv.fallbacks {
		names = append(names, f.command)
	}
	path, name := findServerBinaryIn(workspaceRoot, serverRoot, names)
	if path == "" {
		return "", nil
	}
	for _, f := range srv.fallbacks {
		if name == f.command && name != command {
			return path, f.args
		}
	}
	return path, srv.Args
}

// serverEnv is Scarp's environment plus the server's own variables; values may use $VAR.
func serverEnv(extra map[string]string) []string {
	env := augmentedEnv()
	if len(extra) == 0 {
		return env
	}
	vals := map[string]string{}
	for _, kv := range env {
		if k, v, ok := strings.Cut(kv, "="); ok {
			vals[k] = v
		}
	}
	keys := make([]string, 0, len(extra))
	for k := range extra {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	for _, k := range keys {
		vals[k] = os.Expand(extra[k], func(name string) string { return vals[name] })
	}
	out := make([]string, 0, len(vals))
	for k, v := range vals {
		out = append(out, k+"="+v)
	}
	slices.Sort(out)
	return out
}

// configurationResult answers workspace/configuration from the server's settings.
func configurationResult(settings any, raw json.RawMessage) []any {
	var p struct {
		Items []struct {
			Section string `json:"section"`
		} `json:"items"`
	}
	_ = json.Unmarshal(raw, &p)
	out := make([]any, len(p.Items))
	for i, it := range p.Items {
		out[i] = lookupSection(settings, it.Section)
	}
	return out
}

func lookupSection(settings any, section string) any {
	if section == "" {
		return settings
	}
	cur := settings
	for _, part := range strings.Split(section, ".") {
		m, ok := cur.(map[string]any)
		if !ok {
			return nil
		}
		if cur, ok = m[part]; !ok {
			return nil
		}
	}
	return cur
}

// ---------- crash tracking ----------

func (s *Service) crashLoopLocked(key string) bool {
	recent := s.crashes[key][:0]
	for _, t := range s.crashes[key] {
		if time.Since(t) < crashWindow {
			recent = append(recent, t)
		}
	}
	s.crashes[key] = recent
	return len(recent) >= crashLimit
}

func (s *Service) recordFailureLocked(key, msg string) bool {
	s.crashes[key] = append(s.crashes[key], time.Now())
	s.lastErr[key] = msg
	return s.crashLoopLocked(key)
}

// watchExit waits for the server process. An exit that Scarp did not ask for
// is a crash: the client is dropped and the editor is told why.
func (s *Service) watchExit(key string, cl *client, done chan<- struct{}) {
	err := cl.cmd.Wait()
	close(done)
	if cl.closed.Load() {
		applog.Info("lsp", "language server stopped", "server", cl.serverName, "root", cl.serverRoot)
		return
	}
	why := "Exited unexpectedly"
	if err != nil {
		why += ": " + err.Error()
	}
	msg := withStderr(why, cl.stderr)

	s.mu.Lock()
	if s.clients[key] != cl {
		s.mu.Unlock()
		return // still initializing: EnsureServer reports the failure itself
	}
	delete(s.clients, key)
	loop := s.recordFailureLocked(key, msg)
	s.mu.Unlock()
	cl.closed.Store(true)
	level := applog.LevelWarn
	if loop {
		level = applog.LevelError
	}
	applog.Default().Log(level, "lsp", "language server crashed", "server", cl.serverName, "root", cl.serverRoot,
		"crashLoop", loop, "error", msg)

	st := ServerStatus{
		ServerID: cl.serverID, ServerName: cl.serverName, Command: cl.commandPath(),
		Installed: true, Error: msg, Crashed: loop,
	}
	ev := ServerStatusEvent{WorkspaceRoot: cl.workspaceRoot, ServerID: cl.serverID, Languages: cl.languages, Status: st}
	s.dispatchStatus(ev)
}

func (s *Service) dispatchStatus(ev ServerStatusEvent) {
	s.mu.Lock()
	fn := s.emitStat
	s.mu.Unlock()
	if fn != nil {
		fn(ev)
		return
	}
	if app := application.Get(); app != nil {
		app.Event.Emit(EventServerStatus, ev)
	}
}

func (s *Service) dispatchConfigChanged(root string) {
	if app := application.Get(); app != nil {
		app.Event.Emit(EventConfigChanged, ConfigChangedEvent{WorkspaceRoot: root})
	}
}

// ---------- bound methods ----------

// ListServers returns every server definition merged for workspaceRoot ("" = global view).
func (s *Service) ListServers(workspaceRoot string) *ServerList {
	cs := s.config
	gf := cs.global()
	list := &ServerList{GlobalConfigPath: cs.globalPath, SyntaxModes: SyntaxModes}
	if gf.err != nil {
		list.GlobalError = gf.err.Error()
	}
	if p := projectConfigPath(workspaceRoot); p != "" {
		pf, trusted := cs.project(workspaceRoot)
		list.ProjectConfigPath = p
		list.ProjectConfigured = pf.exists
		list.ProjectTrusted = trusted
		if pf.err != nil {
			list.ProjectError = pf.err.Error()
		}
	}

	globals := map[string]ServerConfig{}
	for _, c := range gf.servers {
		globals[c.ID] = c
	}
	all := cs.resolve(workspaceRoot)
	own := owners(all)

	s.mu.Lock()
	defer s.mu.Unlock()
	for i, srv := range all {
		e := ServerInfo{Config: srv.ServerConfig, Enabled: srv.enabled, Source: srv.source, BuiltIn: srv.builtIn}
		if g, ok := globals[srv.ID]; ok {
			gc := g
			e.Global = &gc
			e.HasGlobal = true
		}
		if srv.enabled {
			for _, l := range srv.Languages {
				if j, ok := own[l]; ok && j != i {
					e.ShadowedBy = all[j].Name
					break
				}
			}
		}
		for _, cl := range s.clients {
			if cl.workspaceRoot == workspaceRoot && cl.serverID == srv.ID {
				e.Runtime.Running = true
				e.Runtime.ResolvedCommand = cl.commandPath()
				e.Runtime.Roots = append(e.Runtime.Roots, cl.serverRoot)
			}
		}
		slices.Sort(e.Runtime.Roots)
		if !e.Runtime.Running && (workspaceRoot == "" || !strings.HasPrefix(workspaceRoot, "ssh://")) {
			e.Runtime.ResolvedCommand, _ = resolveCommand(workspaceRoot, srv)
		}
		for key, msg := range s.lastErr {
			if keyMatches(key, workspaceRoot, srv.ID) {
				e.Runtime.LastError = msg
				if s.crashLoopLocked(key) {
					e.Runtime.Crashed = true
				}
			}
		}
		list.Servers = append(list.Servers, e)
	}
	return list
}

// SaveServer adds (isNew) or updates a server in the global list. For a
// built-in id the entry is an override of the built-in definition.
func (s *Service) SaveServer(cfg ServerConfig, isNew bool) error {
	cfg = normalizeConfig(cfg)
	builtIn := slices.ContainsFunc(builtInServers(), func(b builtInServer) bool { return b.cfg.ID == cfg.ID })
	if err := validateConfig(cfg, !builtIn); err != nil {
		return err
	}
	gf := s.config.global()
	if gf.err != nil {
		return fmt.Errorf("cannot read %s: %w", s.config.globalPath, gf.err)
	}
	servers := slices.Clone(gf.servers)
	idx := slices.IndexFunc(servers, func(c ServerConfig) bool { return c.ID == cfg.ID })
	if isNew && (idx >= 0 || builtIn) {
		return fmt.Errorf("a server with id %q already exists", cfg.ID)
	}
	if idx >= 0 {
		if cfg.Enabled == nil {
			cfg.Enabled = servers[idx].Enabled
		}
		servers[idx] = cfg
	} else {
		servers = append(servers, cfg)
	}
	if err := s.config.writeGlobal(servers); err != nil {
		return err
	}
	s.restartServer("", cfg.ID)
	return nil
}

// DeleteServer removes a server from the global list. For a built-in server it
// drops the override and the built-in definition applies again.
func (s *Service) DeleteServer(id string) error {
	gf := s.config.global()
	if gf.err != nil {
		return fmt.Errorf("cannot read %s: %w", s.config.globalPath, gf.err)
	}
	servers := slices.DeleteFunc(slices.Clone(gf.servers), func(c ServerConfig) bool { return c.ID == id })
	if len(servers) == len(gf.servers) {
		return fmt.Errorf("server %q is not in the global list", id)
	}
	if err := s.config.writeGlobal(servers); err != nil {
		return err
	}
	s.restartServer("", id)
	return nil
}

// SetServerEnabled turns a server on or off globally.
func (s *Service) SetServerEnabled(id string, enabled bool) error {
	gf := s.config.global()
	if gf.err != nil {
		return fmt.Errorf("cannot read %s: %w", s.config.globalPath, gf.err)
	}
	known := slices.ContainsFunc(s.config.resolve(""), func(r resolvedServer) bool { return r.ID == id })
	if !known {
		return fmt.Errorf("unknown server %q", id)
	}
	servers := slices.Clone(gf.servers)
	idx := slices.IndexFunc(servers, func(c ServerConfig) bool { return c.ID == id })
	if idx < 0 {
		servers = append(servers, ServerConfig{ID: id})
		idx = len(servers) - 1
	}
	servers[idx].Enabled = &enabled
	if err := s.config.writeGlobal(servers); err != nil {
		return err
	}
	s.restartServer("", id)
	return nil
}

// RestartServer stops a server in one project and clears its crash history, so
// the next file that needs it starts it again. id "" = every server of the project.
func (s *Service) RestartServer(workspaceRoot string, id string) {
	s.restartServer(workspaceRoot, id)
}

// ReloadProject applies an edited .scarp/lsp.json: the project's servers restart.
func (s *Service) ReloadProject(workspaceRoot string) {
	s.restartServer(workspaceRoot, "")
}

func (s *Service) restartServer(root, id string) {
	match := func(key string) bool { return keyMatches(key, root, id) }
	s.stopWhere(func(key string, _ *client) bool { return match(key) })
	s.mu.Lock()
	for k := range s.crashes {
		if match(k) {
			delete(s.crashes, k)
		}
	}
	for k := range s.lastErr {
		if match(k) {
			delete(s.lastErr, k)
		}
	}
	s.mu.Unlock()
	s.dispatchConfigChanged(root)
}

// CheckCommand returns where command resolves for workspaceRoot, or "" when it is not found.
func (s *Service) CheckCommand(workspaceRoot string, command string) string {
	p, _ := resolveCommand(workspaceRoot, resolvedServer{ServerConfig: ServerConfig{Command: strings.TrimSpace(command)}})
	return p
}

// CreateProjectConfig creates <root>/.scarp/lsp.json when missing and returns its path.
func (s *Service) CreateProjectConfig(workspaceRoot string) (string, error) {
	p := projectConfigPath(workspaceRoot)
	if p == "" {
		return "", errors.New("project config needs a local project")
	}
	if _, err := os.Stat(p); err == nil {
		return p, nil
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return "", err
	}
	const template = `{
  "servers": []
}
`
	if err := os.WriteFile(p, []byte(template), 0o644); err != nil {
		return "", err
	}
	return p, nil
}

// NewLanguageResolver returns the hook workspace.DetectLanguage uses for files it
// does not know: the language of a server that lists the file's extension.
// A package function rather than a method so it is not exposed to the frontend.
func NewLanguageResolver(s *Service) func(path string) string {
	return func(path string) string {
		root := ""
		if filepath.IsAbs(path) {
			root = findProjectRoot(filepath.Dir(path))
		}
		return s.config.languageForExtension(root, filepath.Ext(path))
	}
}

// LanguageForFile returns the language a user-defined server gives path, or ""
// (for files the editor itself does not recognize).
func (s *Service) LanguageForFile(path string) string {
	return NewLanguageResolver(s)(path)
}
