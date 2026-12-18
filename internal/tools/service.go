package tools

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
)

const EventProgress = "tools:progress"

// ToolProgressEvent is emitted to the frontend during install/update/uninstall.
type ToolProgressEvent struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Stage   string `json:"stage"` // "starting" | "installing" | "linking" | "done" | "error" | "uninstalled"
	Message string `json:"message"`
	Done    bool   `json:"done"`
	Error   string `json:"error,omitempty"`
}

// ToolInfo describes one managed or system-detected language tool (LSP, formatter or debugger).
type ToolInfo struct {
	ID           string   `json:"id"`
	Name         string   `json:"name"`
	Category     string   `json:"category"` // "lsp" | "formatter" | "debugger"
	Languages    []string `json:"languages"`
	Description  string   `json:"description"`
	Binary       string   `json:"binary"`
	Installed    bool     `json:"installed"`
	Source       string   `json:"source"` // "managed" | "system" | ""
	Path         string   `json:"path"`
	Version      string   `json:"version"`
	SizeBytes    int64    `json:"sizeBytes"`
	Installing   bool     `json:"installing"`
	CanUninstall bool     `json:"canUninstall"`
	CanUpdate    bool     `json:"canUpdate"`
	Requires     string   `json:"requires"`
	PrereqReady  bool     `json:"prereqReady"`
	PrereqHint   string   `json:"prereqHint"`
}

type installKind string

const (
	kindNPM    installKind = "npm"
	kindGo     installKind = "go"
	kindPython installKind = "python"
	kindRustup installKind = "rustup"
)

type toolSpec struct {
	id          string
	name        string
	category    string
	languages   []string
	description string
	binary      string
	fallbacks   []string
	kind        installKind
	packages    []string // npm packages, go module paths, pip packages, or rustup component
	versionArgs []string
	requires    string
	prereqHint  string
}

var catalog = []toolSpec{
	{
		id:          "python-lsp",
		name:        "Python LSP (Pyright)",
		category:    "lsp",
		languages:   []string{"python"},
		description: "Type checking, hover docs, auto-completion & Problems diagnostics for Python.",
		binary:      "pyright-langserver",
		fallbacks:   []string{"pylsp"},
		kind:        kindNPM,
		packages:    []string{"pyright"},
		versionArgs: []string{"--version"},
		requires:    "Node.js (npm)",
		prereqHint:  "Install Node.js (e.g. brew install node or nvm)",
	},
	{
		id:          "go-lsp",
		name:        "Go LSP (gopls)",
		category:    "lsp",
		languages:   []string{"go"},
		description: "Official Go language server: completions, diagnostics, types & go-to-definition.",
		binary:      "gopls",
		kind:        kindGo,
		packages:    []string{"golang.org/x/tools/gopls@latest"},
		versionArgs: []string{"version"},
		requires:    "Go toolchain",
		prereqHint:  "Install Go (brew install go)",
	},
	{
		id:          "ts-lsp",
		name:        "TypeScript & JS LSP",
		category:    "lsp",
		languages:   []string{"typescript", "tsx", "javascript", "jsx"},
		description: "TypeScript & JavaScript IntelliSense, diagnostics & hover types.",
		binary:      "typescript-language-server",
		kind:        kindNPM,
		packages:    []string{"typescript", "typescript-language-server"},
		versionArgs: []string{"--version"},
		requires:    "Node.js (npm)",
		prereqHint:  "Install Node.js (e.g. brew install node or nvm)",
	},
	{
		id:          "svelte-lsp",
		name:        "Svelte LSP",
		category:    "lsp",
		languages:   []string{"svelte"},
		description: "Svelte 5 component diagnostics, prop completions & template type-checking.",
		binary:      "svelteserver",
		kind:        kindNPM,
		packages:    []string{"svelte-language-server"},
		versionArgs: []string{"--version"},
		requires:    "Node.js (npm)",
		prereqHint:  "Install Node.js (e.g. brew install node or nvm)",
	},
	{
		id:          "rust-lsp",
		name:        "Rust LSP (rust-analyzer)",
		category:    "lsp",
		languages:   []string{"rust"},
		description: "Rust compiler diagnostics, trait completions & inline type info via rustup.",
		binary:      "rust-analyzer",
		kind:        kindRustup,
		packages:    []string{"rust-analyzer"},
		versionArgs: []string{"--version"},
		requires:    "Rustup",
		prereqHint:  "Install Rust via https://rustup.rs",
	},
	{
		id:          "python-format",
		name:        "Python Formatter (Ruff)",
		category:    "formatter",
		languages:   []string{"python"},
		description: "Ultra-fast Black-compatible Python code formatter for ⌥⌘L.",
		binary:      "ruff",
		kind:        kindPython,
		packages:    []string{"ruff"},
		versionArgs: []string{"--version"},
		requires:    "uv or Python 3",
		prereqHint:  "Install uv (brew install uv) or Python 3",
	},
	{
		id:          "prettier",
		name:        "Prettier Formatter",
		category:    "formatter",
		languages:   []string{"typescript", "tsx", "javascript", "jsx", "css", "html", "yaml", "markdown", "svelte"},
		description: "Code formatting (⌥⌘L) for TS, JS, Svelte, CSS, HTML, YAML & Markdown.",
		binary:      "prettier",
		kind:        kindNPM,
		packages:    []string{"prettier"},
		versionArgs: []string{"--version"},
		requires:    "Node.js (npm)",
		prereqHint:  "Install Node.js (e.g. brew install node or nvm)",
	},
	{
		id:          "go-format",
		name:        "Go Imports (goimports)",
		category:    "formatter",
		languages:   []string{"go"},
		description: "Formats Go code & automatically adds/removes missing imports on ⌥⌘L.",
		binary:      "goimports",
		kind:        kindGo,
		packages:    []string{"golang.org/x/tools/cmd/goimports@latest"},
		requires:    "Go toolchain",
		prereqHint:  "Install Go (brew install go)",
	},
	{
		id:          "go-debug",
		name:        "Go Debugger (Delve / dlv)",
		category:    "debugger",
		languages:   []string{"go"},
		description: "DAP visual debugger for Go apps & tests (breakpoints, stepping, variables).",
		binary:      "dlv",
		kind:        kindGo,
		packages:    []string{"github.com/go-delve/delve/cmd/dlv@latest"},
		versionArgs: []string{"version"},
		requires:    "Go toolchain",
		prereqHint:  "Install Go (brew install go)",
	},
	{
		id:          "python-debug",
		name:        "Python Debugger (debugpy)",
		category:    "debugger",
		languages:   []string{"python"},
		description: "DAP visual debugger for Python scripts & pytest (breakpoints, stepping, variables).",
		binary:      "debugpy",
		kind:        kindPython,
		packages:    []string{"debugpy"},
		versionArgs: []string{"--version"},
		requires:    "uv or Python 3",
		prereqHint:  "Install uv (brew install uv) or Python 3",
	},
}

// BaseDir returns the Scarp managed tools root directory:
// ~/Library/Application Support/scarp/tools on macOS.
func BaseDir() string {
	if base, err := os.UserConfigDir(); err == nil && base != "" {
		return filepath.Join(base, "scarp", "tools")
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".scarp", "tools")
}

// BinDir returns the managed tools bin directory where Scarp places executable symlinks.
func BinDir() string {
	return filepath.Join(BaseDir(), "bin")
}

// PacksDir returns the isolated per-tool packages directory.
func PacksDir() string {
	return filepath.Join(BaseDir(), "packs")
}

// AugmentedPATHDirs returns ordered PATH directories suitable for macOS GUI apps:
// Scarp managed tools bin first, then common Homebrew / nvm / Go / Cargo / local dirs.
func AugmentedPATHDirs() []string {
	home, _ := os.UserHomeDir()
	var dirs []string
	seen := make(map[string]bool)
	add := func(d string) {
		if d == "" || seen[d] {
			return
		}
		seen[d] = true
		dirs = append(dirs, d)
	}

	// 1. Scarp's own managed tools bin directory takes priority over stale global tools.
	add(BinDir())

	// 2. Existing process PATH entries.
	for _, d := range filepath.SplitList(os.Getenv("PATH")) {
		add(d)
	}

	// 3. Common macOS developer toolchains (LaunchServices GUI apps don't source ~/.zshrc).
	add("/opt/homebrew/bin")
	add("/opt/homebrew/sbin")
	add("/usr/local/bin")
	if home != "" {
		// Detect newest nvm Node.js version if present (needed for #!/usr/bin/env node in npm LSPs).
		if nvmBin := latestNvmNodeBin(home); nvmBin != "" {
			add(nvmBin)
		}
		add(filepath.Join(home, ".volta", "bin"))
		add(filepath.Join(home, ".fnm", "current", "bin"))
		add(filepath.Join(home, ".asdf", "shims"))
		add(filepath.Join(home, ".local", "share", "mise", "shims"))
		add(filepath.Join(home, ".mise", "shims"))
		add(filepath.Join(home, "go", "bin"))
		add(filepath.Join(home, ".cargo", "bin"))
		add(filepath.Join(home, ".local", "bin"))
		add(filepath.Join(home, ".npm-global", "bin"))
	}

	return dirs
}

// AugmentedEnv returns os.Environ() with PATH enriched for macOS GUI apps and Scarp managed tools.
func AugmentedEnv() []string {
	env := os.Environ()
	joined := strings.Join(AugmentedPATHDirs(), string(os.PathListSeparator))
	for i, kv := range env {
		if strings.HasPrefix(kv, "PATH=") {
			env[i] = "PATH=" + joined
			return env
		}
	}
	return append(env, "PATH="+joined)
}

// FindBinary locates an executable in Scarp managed tools or augmented system PATH.
func FindBinary(name string) string {
	for _, dir := range AugmentedPATHDirs() {
		full := filepath.Join(dir, name)
		if fi, err := os.Stat(full); err == nil && !fi.IsDir() && (fi.Mode()&0o111) != 0 {
			return full
		}
	}
	return ""
}

// latestNvmNodeBin scans ~/.nvm/versions/node/*/bin and picks the highest version containing node.
func latestNvmNodeBin(home string) string {
	nvmRoot := filepath.Join(home, ".nvm", "versions", "node")
	entries, err := os.ReadDir(nvmRoot)
	if err != nil || len(entries) == 0 {
		return ""
	}
	type verDir struct {
		parts [3]int
		bin   string
	}
	var found []verDir
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		binDir := filepath.Join(nvmRoot, e.Name(), "bin")
		nodePath := filepath.Join(binDir, "node")
		if fi, err := os.Stat(nodePath); err != nil || fi.IsDir() {
			continue
		}
		found = append(found, verDir{
			parts: parseSemver(e.Name()),
			bin:   binDir,
		})
	}
	if len(found) == 0 {
		return ""
	}
	sort.Slice(found, func(i, j int) bool {
		for k := 0; k < 3; k++ {
			if found[i].parts[k] != found[j].parts[k] {
				return found[i].parts[k] > found[j].parts[k]
			}
		}
		return found[i].bin > found[j].bin
	})
	return found[0].bin
}

func parseSemver(v string) [3]int {
	v = strings.TrimPrefix(strings.TrimSpace(v), "v")
	if idx := strings.IndexAny(v, "-+"); idx >= 0 {
		v = v[:idx]
	}
	parts := strings.Split(v, ".")
	var out [3]int
	for i := 0; i < 3 && i < len(parts); i++ {
		if n, err := strconv.Atoi(parts[i]); err == nil {
			out[i] = n
		}
	}
	return out
}

// Service manages Scarp's built-in language servers and formatters catalog.
type Service struct {
	mu           sync.Mutex
	inFlight     map[string]bool
	versionCache map[string]string // key: path -> cached version string
	// versionFailed: when a binary's version probe last failed (see detectVersion).
	versionFailed map[string]time.Time
	onChanged     func(toolID string, languages []string, installed bool)
	emitProgress  func(ToolProgressEvent)
}

// NewService creates a new Tools manager service.
// Optional onChanged is called after a tool is installed or uninstalled.
func NewService(onChanged ...func(toolID string, languages []string, installed bool)) *Service {
	var hook func(string, []string, bool)
	if len(onChanged) > 0 {
		hook = onChanged[0]
	}
	return &Service{
		inFlight:      make(map[string]bool),
		versionCache:  make(map[string]string),
		versionFailed: make(map[string]time.Time),
		onChanged:     hook,
	}
}

func (s *Service) emit(ev ToolProgressEvent) {
	s.mu.Lock()
	custom := s.emitProgress
	s.mu.Unlock()
	if custom != nil {
		custom(ev)
		return
	}
	if app := application.Get(); app != nil {
		app.Event.Emit(EventProgress, ev)
	}
}

func specByID(id string) (toolSpec, bool) {
	for _, sp := range catalog {
		if sp.id == id {
			return sp, true
		}
	}
	return toolSpec{}, false
}

// ListTools returns the full language server & formatter catalog with live installed status & disk size.
func (s *Service) ListTools() []ToolInfo {
	out := make([]ToolInfo, 0, len(catalog))
	for _, sp := range catalog {
		out = append(out, s.inspectTool(sp, true))
	}
	return out
}

// inspectTool reports a tool's install state. details adds its version, which starts the
// tool, and the disk size of a managed pack, which walks the pack: thousands of files for a
// Node-based language server.
func (s *Service) inspectTool(sp toolSpec, details bool) ToolInfo {
	s.mu.Lock()
	installing := s.inFlight[sp.id]
	s.mu.Unlock()

	info := ToolInfo{
		ID:          sp.id,
		Name:        sp.name,
		Category:    sp.category,
		Languages:   append([]string(nil), sp.languages...),
		Description: sp.description,
		Binary:      sp.binary,
		Installing:  installing,
		Requires:    sp.requires,
		PrereqReady: s.checkPrereq(sp.kind),
		PrereqHint:  sp.prereqHint,
	}

	// Check managed install first (tools/bin/<binary> + tools/packs/<id>).
	managedBin := filepath.Join(BinDir(), sp.binary)
	packDir := filepath.Join(PacksDir(), sp.id)
	if isExecutable(managedBin) && dirExists(packDir) {
		info.Installed = true
		info.Source = "managed"
		info.Path = managedBin
		info.CanUninstall = true
		info.CanUpdate = true
		if details {
			info.SizeBytes, _ = dirSize(packDir)
			info.Version = s.detectVersion(sp, managedBin)
		}
		return info
	}

	// Fallback: check system PATH (including Homebrew, nvm, Cargo, Go bin).
	candidates := append([]string{sp.binary}, sp.fallbacks...)
	for _, binName := range candidates {
		if p := findSystemBinary(binName); p != "" {
			info.Installed = true
			info.Source = "system"
			info.Path = p
			info.CanUninstall = false
			info.CanUpdate = sp.kind != kindRustup
			if details {
				info.Version = s.detectVersion(sp, p)
			}
			return info
		}
	}

	return info
}

func (s *Service) checkPrereq(kind installKind) bool {
	switch kind {
	case kindNPM:
		return FindBinary("npm") != "" && FindBinary("node") != ""
	case kindGo:
		return FindBinary("go") != ""
	case kindPython:
		return FindBinary("uv") != "" || FindBinary("python3") != ""
	case kindRustup:
		return FindBinary("rustup") != ""
	default:
		return false
	}
}

// versionTimeout bounds a tool's `--version` run. Tests raise it: on a loaded
// machine (the race-enabled suite, macOS scanning a freshly written script on
// first run) a fake tool can take longer than this to start.
var versionTimeout = 2 * time.Second

// versionRetryAfter is how long a failed version probe is not run again.
const versionRetryAfter = 10 * time.Minute

func (s *Service) detectVersion(sp toolSpec, binPath string) string {
	if len(sp.versionArgs) == 0 {
		return ""
	}
	s.mu.Lock()
	if cached, ok := s.versionCache[binPath]; ok {
		s.mu.Unlock()
		return cached
	}
	if at, failed := s.versionFailed[binPath]; failed && time.Since(at) < versionRetryAfter {
		s.mu.Unlock()
		return ""
	}
	s.mu.Unlock()

	ctx, cancel := context.WithTimeout(context.Background(), versionTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, binPath, sp.versionArgs...)
	cmd.Env = AugmentedEnv()
	out, err := cmd.CombinedOutput()
	if err != nil {
		// pyright-langserver has no --version: it starts Node, fails after a second and did
		// so again each time a project opened. A failed probe waits before the next try.
		s.mu.Lock()
		s.versionFailed[binPath] = time.Now()
		s.mu.Unlock()
		return ""
	}
	line := firstNonEmptyLine(string(out))
	if len(line) > 64 {
		line = line[:64]
	}

	s.mu.Lock()
	s.versionCache[binPath] = line
	s.mu.Unlock()
	return line
}

// InstallTool installs (or reinstalls/updates) a language pack into Scarp's isolated tools directory.
func (s *Service) InstallTool(id string) (*ToolInfo, error) {
	sp, ok := specByID(id)
	if !ok {
		return nil, fmt.Errorf("unknown tool: %s", id)
	}

	s.mu.Lock()
	if s.inFlight[id] {
		s.mu.Unlock()
		return nil, fmt.Errorf("%s is already installing", sp.name)
	}
	s.inFlight[id] = true
	s.mu.Unlock()

	defer func() {
		s.mu.Lock()
		delete(s.inFlight, id)
		s.mu.Unlock()
	}()

	if !s.checkPrereq(sp.kind) {
		errMsg := fmt.Sprintf("Missing %s — %s", sp.requires, sp.prereqHint)
		s.emit(ToolProgressEvent{
			ID:      sp.id,
			Name:    sp.name,
			Stage:   "error",
			Message: errMsg,
			Done:    true,
			Error:   errMsg,
		})
		return nil, errors.New(errMsg)
	}

	s.emit(ToolProgressEvent{
		ID:      sp.id,
		Name:    sp.name,
		Stage:   "starting",
		Message: fmt.Sprintf("Preparing %s...", sp.name),
	})

	if err := os.MkdirAll(BinDir(), 0o755); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(PacksDir(), 0o755); err != nil {
		return nil, err
	}

	var installErr error
	switch sp.kind {
	case kindNPM:
		installErr = s.installNPM(sp)
	case kindGo:
		installErr = s.installGo(sp)
	case kindPython:
		installErr = s.installPython(sp)
	case kindRustup:
		installErr = s.installRustup(sp)
	default:
		installErr = fmt.Errorf("unsupported install kind: %s", sp.kind)
	}

	if installErr != nil {
		s.emit(ToolProgressEvent{
			ID:      sp.id,
			Name:    sp.name,
			Stage:   "error",
			Message: installErr.Error(),
			Done:    true,
			Error:   installErr.Error(),
		})
		return nil, installErr
	}

	// Clear cached version so inspectTool picks up the freshly installed version.
	s.mu.Lock()
	delete(s.versionCache, filepath.Join(BinDir(), sp.binary))
	delete(s.versionFailed, filepath.Join(BinDir(), sp.binary))
	hook := s.onChanged
	s.mu.Unlock()

	if hook != nil {
		hook(sp.id, sp.languages, true)
	}

	info := s.inspectTool(sp, true)
	s.emit(ToolProgressEvent{
		ID:      sp.id,
		Name:    sp.name,
		Stage:   "done",
		Message: fmt.Sprintf("%s ready", sp.name),
		Done:    true,
	})
	return &info, nil
}

// UninstallTool removes a Scarp-managed language pack cleanly without touching system binaries.
func (s *Service) UninstallTool(id string) (*ToolInfo, error) {
	sp, ok := specByID(id)
	if !ok {
		return nil, fmt.Errorf("unknown tool: %s", id)
	}

	s.mu.Lock()
	if s.inFlight[id] {
		s.mu.Unlock()
		return nil, fmt.Errorf("%s is currently busy", sp.name)
	}
	s.inFlight[id] = true
	hook := s.onChanged
	s.mu.Unlock()

	defer func() {
		s.mu.Lock()
		delete(s.inFlight, id)
		s.mu.Unlock()
	}()

	// Stop any running LSP servers for this language before deleting files.
	if hook != nil {
		hook(sp.id, sp.languages, false)
	}

	managedBin := filepath.Join(BinDir(), sp.binary)
	packDir := filepath.Join(PacksDir(), sp.id)
	_ = os.Remove(managedBin)
	if err := os.RemoveAll(packDir); err != nil {
		return nil, err
	}

	s.mu.Lock()
	delete(s.versionCache, managedBin)
	delete(s.versionFailed, managedBin)
	s.mu.Unlock()

	info := s.inspectTool(sp, true)
	s.emit(ToolProgressEvent{
		ID:      sp.id,
		Name:    sp.name,
		Stage:   "uninstalled",
		Message: fmt.Sprintf("Removed %s", sp.name),
		Done:    true,
	})
	return &info, nil
}

// ClearAllManagedTools removes all Scarp-managed language packs and symlinks.
func (s *Service) ClearAllManagedTools() error {
	s.mu.Lock()
	hook := s.onChanged
	s.mu.Unlock()

	if hook != nil {
		for _, sp := range catalog {
			hook(sp.id, sp.languages, false)
		}
	}

	s.mu.Lock()
	s.versionCache = make(map[string]string)
	s.versionFailed = make(map[string]time.Time)
	s.mu.Unlock()

	return os.RemoveAll(BaseDir())
}

// TotalDiskUsage returns total bytes and file count of Scarp's managed tools directory.
func (s *Service) TotalDiskUsage() (int64, int) {
	return dirSize(BaseDir())
}

func (s *Service) installNPM(sp toolSpec) error {
	npmBin := FindBinary("npm")
	if npmBin == "" {
		return errors.New("npm not found in PATH")
	}

	packDir := filepath.Join(PacksDir(), sp.id)
	tmpDir := packDir + ".tmp"
	_ = os.RemoveAll(tmpDir)
	if err := os.MkdirAll(tmpDir, 0o755); err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(tmpDir) }()

	// Write minimal package.json so npm stays completely scoped inside tmpDir.
	pkgJSON := fmt.Sprintf(`{"name":"scarp-tool-%s","private":true}`, sp.id)
	if err := os.WriteFile(filepath.Join(tmpDir, "package.json"), []byte(pkgJSON), 0o644); err != nil {
		return err
	}

	s.emit(ToolProgressEvent{
		ID:      sp.id,
		Name:    sp.name,
		Stage:   "installing",
		Message: fmt.Sprintf("Downloading %s via npm...", strings.Join(sp.packages, ", ")),
	})

	args := append([]string{"install", "--no-audit", "--no-fund", "--prefer-online"}, sp.packages...)
	if err := runToolCommand(tmpDir, npmBin, args, nil, 3*time.Minute); err != nil {
		return err
	}

	binTarget := filepath.Join(tmpDir, "node_modules", ".bin", sp.binary)
	if !isExecutable(binTarget) {
		return fmt.Errorf("installed package did not produce %s", sp.binary)
	}

	s.emit(ToolProgressEvent{
		ID:      sp.id,
		Name:    sp.name,
		Stage:   "linking",
		Message: fmt.Sprintf("Activating %s...", sp.binary),
	})

	if err := swapDir(tmpDir, packDir); err != nil {
		return err
	}
	return createSymlink(filepath.Join(packDir, "node_modules", ".bin", sp.binary), filepath.Join(BinDir(), sp.binary))
}

func (s *Service) installGo(sp toolSpec) error {
	goBin := FindBinary("go")
	if goBin == "" {
		return errors.New("go not found in PATH")
	}

	packDir := filepath.Join(PacksDir(), sp.id)
	tmpDir := packDir + ".tmp"
	tmpBin := filepath.Join(tmpDir, "bin")
	_ = os.RemoveAll(tmpDir)
	if err := os.MkdirAll(tmpBin, 0o755); err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(tmpDir) }()

	s.emit(ToolProgressEvent{
		ID:      sp.id,
		Name:    sp.name,
		Stage:   "installing",
		Message: fmt.Sprintf("Building %s via go install...", sp.binary),
	})

	for _, pkg := range sp.packages {
		extraEnv := []string{"GOBIN=" + tmpBin}
		if err := runToolCommand(tmpDir, goBin, []string{"install", pkg}, extraEnv, 4*time.Minute); err != nil {
			return err
		}
	}

	binTarget := filepath.Join(tmpBin, sp.binary)
	if !isExecutable(binTarget) {
		return fmt.Errorf("go install did not produce %s", sp.binary)
	}

	s.emit(ToolProgressEvent{
		ID:      sp.id,
		Name:    sp.name,
		Stage:   "linking",
		Message: fmt.Sprintf("Activating %s...", sp.binary),
	})

	if err := swapDir(tmpDir, packDir); err != nil {
		return err
	}
	return createSymlink(filepath.Join(packDir, "bin", sp.binary), filepath.Join(BinDir(), sp.binary))
}

func (s *Service) installPython(sp toolSpec) error {
	packDir := filepath.Join(PacksDir(), sp.id)
	tmpDir := packDir + ".tmp"
	venvDir := filepath.Join(tmpDir, "venv")
	_ = os.RemoveAll(tmpDir)
	if err := os.MkdirAll(tmpDir, 0o755); err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(tmpDir) }()

	uvBin := FindBinary("uv")
	pyBin := FindBinary("python3")
	if uvBin == "" && pyBin == "" {
		return errors.New("neither uv nor python3 found in PATH")
	}

	s.emit(ToolProgressEvent{
		ID:      sp.id,
		Name:    sp.name,
		Stage:   "installing",
		Message: fmt.Sprintf("Installing %s into isolated venv...", strings.Join(sp.packages, ", ")),
	})

	if uvBin != "" {
		if err := runToolCommand(tmpDir, uvBin, []string{"venv", venvDir}, nil, 1*time.Minute); err != nil {
			return err
		}
		args := append([]string{"pip", "install", "--python", filepath.Join(venvDir, "bin", "python")}, sp.packages...)
		if err := runToolCommand(tmpDir, uvBin, args, nil, 3*time.Minute); err != nil {
			return err
		}
	} else {
		if err := runToolCommand(tmpDir, pyBin, []string{"-m", "venv", venvDir}, nil, 1*time.Minute); err != nil {
			return err
		}
		pipBin := filepath.Join(venvDir, "bin", "pip")
		args := append([]string{"install", "--quiet", "--disable-pip-version-check"}, sp.packages...)
		if err := runToolCommand(tmpDir, pipBin, args, nil, 3*time.Minute); err != nil {
			return err
		}
	}

	binTarget := filepath.Join(venvDir, "bin", sp.binary)
	if !isExecutable(binTarget) {
		// Python module-only packages (like debugpy) don't emit a console_script; create a thin wrapper.
		pyExe := filepath.Join(venvDir, "bin", "python")
		if isExecutable(pyExe) && len(sp.packages) > 0 {
			wrapper := fmt.Sprintf("#!/bin/sh\nDIR=\"$(cd \"$(dirname \"$0\")\" && pwd)\"\nexec \"$DIR/python\" -m %s \"$@\"\n", sp.packages[0])
			if err := os.WriteFile(binTarget, []byte(wrapper), 0o755); err != nil {
				return err
			}
		}
	}
	if !isExecutable(binTarget) {
		return fmt.Errorf("installed package did not produce %s", sp.binary)
	}

	s.emit(ToolProgressEvent{
		ID:      sp.id,
		Name:    sp.name,
		Stage:   "linking",
		Message: fmt.Sprintf("Activating %s...", sp.binary),
	})

	if err := swapDir(tmpDir, packDir); err != nil {
		return err
	}
	return createSymlink(filepath.Join(packDir, "venv", "bin", sp.binary), filepath.Join(BinDir(), sp.binary))
}

func (s *Service) installRustup(sp toolSpec) error {
	rustupBin := FindBinary("rustup")
	if rustupBin == "" {
		return errors.New("rustup not found in PATH")
	}

	s.emit(ToolProgressEvent{
		ID:      sp.id,
		Name:    sp.name,
		Stage:   "installing",
		Message: fmt.Sprintf("Installing %s via rustup...", strings.Join(sp.packages, ", ")),
	})

	args := append([]string{"component", "add"}, sp.packages...)
	return runToolCommand("", rustupBin, args, nil, 3*time.Minute)
}

func runToolCommand(dir string, bin string, args []string, extraEnv []string, timeout time.Duration) error {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, args...)
	if dir != "" {
		cmd.Dir = dir
	}
	cmd.Env = append(AugmentedEnv(), extraEnv...)
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &out
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(out.String())
		if msg != "" {
			lines := strings.Split(msg, "\n")
			if len(lines) > 6 {
				lines = lines[len(lines)-6:]
			}
			return fmt.Errorf("%s: %s", err.Error(), strings.Join(lines, " | "))
		}
		return err
	}
	return nil
}

func swapDir(tmpDir string, finalDir string) error {
	_ = os.RemoveAll(finalDir)
	return os.Rename(tmpDir, finalDir)
}

func createSymlink(target string, linkPath string) error {
	_ = os.Remove(linkPath)
	return os.Symlink(target, linkPath)
}

func findSystemBinary(name string) string {
	managedBinDir := filepath.Clean(BinDir())
	for _, dir := range AugmentedPATHDirs() {
		if filepath.Clean(dir) == managedBinDir {
			continue
		}
		full := filepath.Join(dir, name)
		if isExecutable(full) {
			return full
		}
	}
	return ""
}

func isExecutable(path string) bool {
	fi, err := os.Stat(path)
	return err == nil && !fi.IsDir() && (fi.Mode()&0o111) != 0
}

func dirExists(path string) bool {
	fi, err := os.Stat(path)
	return err == nil && fi.IsDir()
}

func dirSize(root string) (int64, int) {
	if root == "" {
		return 0, 0
	}
	var total int64
	var files int
	_ = filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		if fi, err := d.Info(); err == nil && fi.Mode().IsRegular() {
			total += fi.Size()
			files++
		}
		return nil
	})
	return total, files
}

func firstNonEmptyLine(s string) string {
	for _, line := range strings.Split(s, "\n") {
		line = strings.TrimSpace(line)
		if line != "" {
			return line
		}
	}
	return ""
}
