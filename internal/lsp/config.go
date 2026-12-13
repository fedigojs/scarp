package lsp

// Language server configuration: the built-in servers, the user's global list
// (<UserConfigDir>/scarp/language-servers.json) and a project's own list
// (<root>/.scarp/lsp.json). Layers are merged by server id in that order, so a
// later layer overrides single fields of an earlier one or adds new servers.

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"scarp/internal/fsutil"
	"scarp/internal/trust"
)

// Where a server definition comes from.
const (
	SourceBuiltIn = "built-in"
	SourceGlobal  = "global"
	SourceProject = "project"
)

// ProjectConfigRel is the project config path relative to the project root.
const ProjectConfigRel = ".scarp/lsp.json"

// ServerConfig is one language server definition as stored in a config file.
// In an override entry every empty field keeps the value of the layer below.
type ServerConfig struct {
	ID         string            `json:"id"`
	Name       string            `json:"name,omitempty"`
	Languages  []string          `json:"languages,omitempty"`  // editor language ids, e.g. "zig"
	Extensions []string          `json:"extensions,omitempty"` // file extensions with the dot, e.g. ".zig"
	Command    string            `json:"command,omitempty"`    // binary name (searched on PATH) or path
	Args       []string          `json:"args,omitempty"`
	Env        map[string]string `json:"env,omitempty"`
	// Sent as initializationOptions in the initialize request.
	InitializationOptions any `json:"initializationOptions,omitempty"`
	// Answers workspace/configuration requests and is sent once after start.
	Settings    any    `json:"settings,omitempty"`
	Syntax      string `json:"syntax,omitempty"` // editor highlighting mode for languages Scarp does not know
	Enabled     *bool  `json:"enabled,omitempty"`
	InstallHint string `json:"installHint,omitempty"`
	// Files that mark a sub-project: the server runs once per nearest folder
	// holding one (e.g. pyproject.toml), instead of once for the whole project.
	RootMarkers []string `json:"rootMarkers,omitempty"`
}

// ServerInfo is a merged server definition plus where it came from, for the UI.
type ServerInfo struct {
	Config    ServerConfig `json:"config"` // merged definition
	Enabled   bool         `json:"enabled"`
	Source    string       `json:"source"`    // layer that defines the server: built-in, global or project
	BuiltIn   bool         `json:"builtIn"`   // a built-in server exists with this id
	HasGlobal bool         `json:"hasGlobal"` // the global list has an entry with this id (custom or override)
	// Set when this server lost one of its languages to another server.
	ShadowedBy string `json:"shadowedBy"`
	// The global entry alone, for the edit form. Nil when there is none.
	Global  *ServerConfig `json:"global"`
	Runtime ServerRuntime `json:"runtime"`
}

// ServerList is everything Settings → Language Servers shows for one project.
type ServerList struct {
	Servers           []ServerInfo `json:"servers"`
	GlobalConfigPath  string       `json:"globalConfigPath"`
	GlobalError       string       `json:"globalError"`
	ProjectConfigPath string       `json:"projectConfigPath"` // "" without a local project
	ProjectConfigured bool         `json:"projectConfigured"` // the project file exists
	ProjectTrusted    bool         `json:"projectTrusted"`
	ProjectError      string       `json:"projectError"`
	// Highlighting modes the editor offers for unknown languages.
	SyntaxModes []string `json:"syntaxModes"`
}

type configFile struct {
	Servers []ServerConfig `json:"servers"`
}

// resolvedServer is a merged, enabled-or-not server ready to start.
type resolvedServer struct {
	ServerConfig
	enabled   bool
	source    string
	builtIn   bool
	fallbacks []fallbackServer // built-in alternatives, used only while the command is the built-in one
}

type fallbackServer struct {
	command string
	args    []string
}

type builtInServer struct {
	cfg       ServerConfig
	fallbacks []fallbackServer
}

func builtInServers() []builtInServer {
	return []builtInServer{
		{cfg: ServerConfig{
			ID: "go", Name: "Go (gopls)", Languages: []string{"go"}, Extensions: []string{".go"},
			Command: "gopls", RootMarkers: []string{"go.mod"}, InstallHint: "go install golang.org/x/tools/gopls@latest",
		}},
		{cfg: ServerConfig{
			ID: "ts", Name: "TypeScript / JavaScript",
			Languages:  []string{"typescript", "tsx", "javascript", "jsx"},
			Extensions: []string{".ts", ".mts", ".cts", ".tsx", ".js", ".mjs", ".cjs", ".jsx"},
			Command:    "typescript-language-server", Args: []string{"--stdio"},
			InstallHint: "npm i -g typescript-language-server typescript",
			RootMarkers: []string{"package.json", "tsconfig.json", "jsconfig.json"},
		}},
		{cfg: ServerConfig{
			ID: "svelte", Name: "Svelte", Languages: []string{"svelte"}, Extensions: []string{".svelte"},
			Command: "svelteserver", Args: []string{"--stdio"}, InstallHint: "npm i -g svelte-language-server",
			RootMarkers: []string{"package.json", "svelte.config.js"},
		}},
		{cfg: ServerConfig{
			ID: "python", Name: "Python (Pyright)", Languages: []string{"python"},
			Extensions: []string{".py", ".pyi"}, Command: "pyright-langserver", Args: []string{"--stdio"},
			InstallHint: "npm i -g pyright", RootMarkers: pythonRootMarkers,
		}, fallbacks: []fallbackServer{{command: "pylsp"}}},
		{cfg: ServerConfig{
			ID: "rust", Name: "Rust (rust-analyzer)", Languages: []string{"rust"}, Extensions: []string{".rs"},
			Command: "rust-analyzer", RootMarkers: []string{"Cargo.toml"}, InstallHint: "rustup component add rust-analyzer",
		}},
	}
}

// SyntaxModes lists the highlighting modes the editor can apply to a custom language.
// Keep in sync with CUSTOM_SYNTAX in frontend/src/lib/editor/languages.ts.
var SyntaxModes = []string{
	"c", "clojure", "cmake", "commonlisp", "cpp", "crystal", "csharp", "css", "d", "dart", "elm",
	"erlang", "fortran", "fsharp", "go", "groovy", "haskell", "html", "java", "javascript", "json",
	"julia", "kotlin", "lua", "markdown", "objectivec", "ocaml", "pascal", "perl", "powershell",
	"protobuf", "python", "r", "ruby", "rust", "scala", "scheme", "shell", "sql", "swift", "tcl",
	"toml", "typescript", "verilog", "vhdl", "yaml",
}

var (
	idPattern   = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,63}$`)
	langPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_+.-]{0,63}$`)
	extPattern  = regexp.MustCompile(`^\.[A-Za-z0-9_+.-]{1,32}$`)
)

// normalizeConfig trims and lower-cases list fields so lookups are stable.
func normalizeConfig(c ServerConfig) ServerConfig {
	c.ID = strings.ToLower(strings.TrimSpace(c.ID))
	c.Name = strings.TrimSpace(c.Name)
	c.Command = strings.TrimSpace(c.Command)
	c.Syntax = strings.ToLower(strings.TrimSpace(c.Syntax))
	c.Languages = cleanList(c.Languages, func(s string) string { return strings.ToLower(s) })
	c.Extensions = cleanList(c.Extensions, func(s string) string {
		s = strings.ToLower(s)
		if !strings.HasPrefix(s, ".") {
			s = "." + s
		}
		return s
	})
	return c
}

func cleanList(in []string, norm func(string) string) []string {
	var out []string
	for _, v := range in {
		v = strings.TrimSpace(v)
		if v == "" {
			continue
		}
		v = norm(v)
		if !slices.Contains(out, v) {
			out = append(out, v)
		}
	}
	return out
}

// validateConfig checks one entry. full = the entry must stand on its own (a new custom server).
func validateConfig(c ServerConfig, full bool) error {
	if !idPattern.MatchString(c.ID) {
		return fmt.Errorf("server id %q must be lowercase letters, digits, '.', '_' or '-'", c.ID)
	}
	for _, l := range c.Languages {
		if !langPattern.MatchString(l) {
			return fmt.Errorf("server %q: invalid language id %q", c.ID, l)
		}
	}
	for _, e := range c.Extensions {
		if !extPattern.MatchString(e) {
			return fmt.Errorf("server %q: invalid file extension %q", c.ID, e)
		}
	}
	for k := range c.Env {
		if k == "" || strings.ContainsAny(k, "= \t") {
			return fmt.Errorf("server %q: invalid environment variable name %q", c.ID, k)
		}
	}
	if c.Syntax != "" && !slices.Contains(SyntaxModes, c.Syntax) {
		return fmt.Errorf("server %q: unknown syntax mode %q", c.ID, c.Syntax)
	}
	if full {
		if c.Command == "" {
			return fmt.Errorf("server %q: command is required", c.ID)
		}
		if len(c.Languages) == 0 {
			return fmt.Errorf("server %q: at least one language id is required", c.ID)
		}
	}
	return nil
}

// overlay applies the non-empty fields of o on top of base.
func overlay(base ServerConfig, o ServerConfig) ServerConfig {
	if o.Name != "" {
		base.Name = o.Name
	}
	if o.Languages != nil {
		base.Languages = o.Languages
	}
	if o.Extensions != nil {
		base.Extensions = o.Extensions
	}
	if o.Command != "" {
		base.Command = o.Command
	}
	if o.Args != nil {
		base.Args = o.Args
	}
	if o.Env != nil {
		merged := make(map[string]string, len(base.Env)+len(o.Env))
		for k, v := range base.Env {
			merged[k] = v
		}
		for k, v := range o.Env {
			merged[k] = v
		}
		base.Env = merged
	}
	if o.InitializationOptions != nil {
		base.InitializationOptions = o.InitializationOptions
	}
	if o.Settings != nil {
		base.Settings = o.Settings
	}
	if o.Syntax != "" {
		base.Syntax = o.Syntax
	}
	if o.Enabled != nil {
		v := *o.Enabled
		base.Enabled = &v
	}
	if o.InstallHint != "" {
		base.InstallHint = o.InstallHint
	}
	if o.RootMarkers != nil {
		base.RootMarkers = o.RootMarkers
	}
	return base
}

func parseConfigFile(data []byte) ([]ServerConfig, error) {
	var f configFile
	if err := json.Unmarshal(data, &f); err != nil {
		return nil, err
	}
	out := make([]ServerConfig, 0, len(f.Servers))
	seen := map[string]bool{}
	for _, c := range f.Servers {
		c = normalizeConfig(c)
		if err := validateConfig(c, false); err != nil {
			return nil, err
		}
		if seen[c.ID] {
			return nil, fmt.Errorf("server id %q is listed twice", c.ID)
		}
		seen[c.ID] = true
		out = append(out, c)
	}
	return out, nil
}

// cachedFile re-reads a config file only when its mtime or size changes.
type cachedFile struct {
	mod     time.Time
	size    int64
	exists  bool
	servers []ServerConfig
	err     error
}

type configStore struct {
	mu         sync.Mutex
	globalPath string
	files      map[string]*cachedFile // path -> parsed content
	// isTrusted gates project files: they name commands that start on their own.
	isTrusted func(root string) bool
}

func newConfigStore(globalPath string) *configStore {
	return &configStore{
		globalPath: globalPath,
		files:      map[string]*cachedFile{},
		isTrusted:  func(root string) bool { return trust.Shared().IsTrusted(root) },
	}
}

func defaultGlobalConfigPath() string {
	dir, err := os.UserConfigDir()
	if err != nil || dir == "" {
		return ""
	}
	return filepath.Join(dir, "scarp", "language-servers.json")
}

// read returns the parsed servers of path, from cache when unchanged.
func (cs *configStore) read(path string) *cachedFile {
	if path == "" {
		return &cachedFile{}
	}
	fi, err := os.Stat(path)
	cs.mu.Lock()
	defer cs.mu.Unlock()
	if err != nil {
		res := &cachedFile{}
		if !errors.Is(err, os.ErrNotExist) {
			res.err = err
		}
		cs.files[path] = res
		return res
	}
	if c := cs.files[path]; c != nil && c.exists && c.mod.Equal(fi.ModTime()) && c.size == fi.Size() {
		return c
	}
	res := &cachedFile{mod: fi.ModTime(), size: fi.Size(), exists: true}
	data, err := os.ReadFile(path)
	if err != nil {
		res.err = err
	} else if strings.TrimSpace(string(data)) != "" {
		res.servers, res.err = parseConfigFile(data)
	}
	cs.files[path] = res
	return res
}

func (cs *configStore) global() *cachedFile { return cs.read(cs.globalPath) }

func projectConfigPath(root string) string {
	if root == "" || strings.HasPrefix(root, "ssh://") {
		return ""
	}
	return filepath.Join(root, filepath.FromSlash(ProjectConfigRel))
}

// project returns the project's file and whether it may be used.
func (cs *configStore) project(root string) (*cachedFile, bool) {
	p := projectConfigPath(root)
	if p == "" {
		return &cachedFile{}, false
	}
	return cs.read(p), cs.isTrusted(root)
}

// writeGlobal saves the global list atomically.
func (cs *configStore) writeGlobal(servers []ServerConfig) error {
	if cs.globalPath == "" {
		return errors.New("no config directory")
	}
	sort.SliceStable(servers, func(i, j int) bool { return servers[i].ID < servers[j].ID })
	data, err := json.MarshalIndent(configFile{Servers: servers}, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(cs.globalPath), 0o755); err != nil {
		return err
	}
	return fsutil.WriteFileAtomic(cs.globalPath, append(data, '\n'), 0o600)
}

// resolve merges built-in, global and (trusted) project layers for root.
func (cs *configStore) resolve(root string) []resolvedServer {
	var out []resolvedServer
	index := map[string]int{}
	for _, b := range builtInServers() {
		index[b.cfg.ID] = len(out)
		out = append(out, resolvedServer{ServerConfig: b.cfg, source: SourceBuiltIn, builtIn: true, fallbacks: b.fallbacks})
	}
	apply := func(list []ServerConfig, source string) {
		for _, c := range list {
			if i, ok := index[c.ID]; ok {
				cur := &out[i]
				if c.Command != "" && c.Command != cur.Command {
					cur.fallbacks = nil
				}
				cur.ServerConfig = overlay(cur.ServerConfig, c)
				cur.source = source
				continue
			}
			index[c.ID] = len(out)
			out = append(out, resolvedServer{ServerConfig: overlay(ServerConfig{ID: c.ID}, c), source: source})
		}
	}
	apply(cs.global().servers, SourceGlobal)
	if pf, ok := cs.project(root); ok {
		apply(pf.servers, SourceProject)
	}
	for i := range out {
		out[i].enabled = out[i].ServerConfig.Enabled == nil || *out[i].ServerConfig.Enabled
		if out[i].Name == "" {
			out[i].Name = out[i].ID
		}
	}
	return out
}

func sourceRank(s string) int {
	switch s {
	case SourceProject:
		return 2
	case SourceGlobal:
		return 1
	}
	return 0
}

// owners maps each language id to the enabled server that handles it. When two
// servers claim a language, the one from the closer layer (project, then
// global, then built-in) wins; ties go to the first listed.
func owners(servers []resolvedServer) map[string]int {
	m := map[string]int{}
	for i, s := range servers {
		if !s.enabled || s.Command == "" {
			continue
		}
		for _, l := range s.Languages {
			if j, ok := m[l]; !ok || sourceRank(s.source) > sourceRank(servers[j].source) {
				m[l] = i
			}
		}
	}
	return m
}

// serverForLanguage returns the server that handles language in root.
func (cs *configStore) serverForLanguage(root, language string) (resolvedServer, bool) {
	all := cs.resolve(root)
	if i, ok := owners(all)[strings.ToLower(language)]; ok {
		return all[i], true
	}
	return resolvedServer{}, false
}

// languageForExtension maps a file extension to the first language of an
// enabled server that lists it. Project servers are looked up first.
func (cs *configStore) languageForExtension(root, ext string) string {
	ext = strings.ToLower(ext)
	if ext == "" {
		return ""
	}
	all := cs.resolve(root)
	best, bestRank := "", -1
	for _, s := range all {
		if !s.enabled || len(s.Languages) == 0 || !slices.Contains(s.Extensions, ext) {
			continue
		}
		if r := sourceRank(s.source); r > bestRank {
			best, bestRank = s.Languages[0], r
		}
	}
	return best
}

// findProjectRoot walks up from dir to the nearest folder with .scarp/lsp.json.
func findProjectRoot(dir string) string {
	for i := 0; i < 32 && dir != ""; i++ {
		if fi, err := os.Stat(filepath.Join(dir, filepath.FromSlash(ProjectConfigRel))); err == nil && !fi.IsDir() {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	return ""
}
