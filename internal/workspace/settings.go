package workspace

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
)

// AppSettings holds persistent user preferences for Scarp (stored in settings.json).
type AppSettings struct {
	// Editor
	EditorFontSize         int     `json:"editorFontSize"`
	EditorFontFamily       string  `json:"editorFontFamily"`
	EditorLineHeight       float64 `json:"editorLineHeight"` // 1.2..2.0 (default 1.5)
	TabSize                int     `json:"tabSize"`
	InsertSpaces           bool    `json:"insertSpaces"`
	WordWrap               bool    `json:"wordWrap"`
	ShowLineNumbers        bool    `json:"showLineNumbers"`
	HighlightActiveLine    bool    `json:"highlightActiveLine"`
	AutoCloseBrackets      bool    `json:"autoCloseBrackets"`
	TrimTrailingWhitespace bool    `json:"trimTrailingWhitespace"`
	EnsureFinalNewline     bool    `json:"ensureFinalNewline"`

	// Autosave
	AutoSaveOnFocusChange bool `json:"autoSaveOnFocusChange"` // save on app blur / minimize / tab, project or terminal switch
	AutoSaveOnIdle        bool `json:"autoSaveOnIdle"`        // save after idle delay without stealing focus
	AutoSaveIdleSeconds   int  `json:"autoSaveIdleSeconds"`   // 1..60 seconds (default 2)
	AutoSaveBeforeGit     bool `json:"autoSaveBeforeGit"`     // save dirty files before Commit / Stage / Stash / Rebase / Update

	// Git
	GitUpdateStrategy string `json:"gitUpdateStrategy"` // "ff-only" | "rebase" | "merge"
	// Set once the user picks a strategy in Settings. Before ff-only became the default every
	// settings file stored "rebase" whether chosen or not, so an unchosen "rebase" is upgraded.
	GitUpdateStrategyChosen bool `json:"gitUpdateStrategyChosen"`
	// Folders inside a remote (origin/feat/...) in the Git Log branch tree start collapsed.
	GitCollapseRemoteFolders bool `json:"gitCollapseRemoteFolders"`
	// Git Log branch tree extras (off by default: the rows stay quiet, the tooltip has it all).
	GitBranchShowAge    bool   `json:"gitBranchShowAge"`    // last-commit age + fresh dot
	GitBranchShowCounts bool   `json:"gitBranchShowCounts"` // merged ✓ / +N vs HEAD, branches per folder
	GitPruneOnFetch     bool   `json:"gitPruneOnFetch"`     // fetch --prune (default on, as before)
	GitSignCommits      string `json:"gitSignCommits"`      // "" (follow git config) | "always" | "never"
	GitSkipHooks        bool   `json:"gitSkipHooks"`        // commit/push --no-verify (default off)
	GitLogFirstParent   bool   `json:"gitLogFirstParent"`   // Git Log: --first-parent
	// Git Log CI column: also read commit statuses that outside CI (Woodpecker…) posts to
	// GitHub. Off by default: it needs a token and a heavier GraphQL request.
	GitCIOutsideStatuses bool `json:"gitCIOutsideStatuses"`
	// CI tool window: allow Approve, Decline, Cancel, Restart and Deploy (off: read only), and
	// notify when one of the user's own pipelines fails (off: no background checks).
	CIAllowActions   bool `json:"ciAllowActions"`
	CINotifyFailures bool `json:"ciNotifyFailures"`
	// CI tool window: Run Workflow for GitHub Actions workflows with a workflow_dispatch
	// trigger. Needs CIAllowActions too; off by default.
	CIRunWorkflows bool `json:"ciRunWorkflows"`
	// Status bar: the state of the current branch's latest pipeline (off by default).
	CIStatusBar         bool `json:"ciStatusBar"`
	GitAutoStash        bool `json:"gitAutoStash"`        // pass --autostash on rebase/pull
	GitAutoFetchMinutes int  `json:"gitAutoFetchMinutes"` // 0 (off), 2, 5, 10
	// After a background fetch: say when the current branch's remote got commits it lacks.
	GitBehindNotify bool `json:"gitBehindNotify"`
	// After a background fetch: say when these branches (comma-separated, e.g. "main, dev")
	// got commits the current branch lacks. Empty turns it off.
	GitWatchedBranches string `json:"gitWatchedBranches"`
	GitLogLimit        int    `json:"gitLogLimit"` // 100, 200, 500, 1000
	GitBlameByDefault  bool   `json:"gitBlameByDefault"`
	// Author, date and commit subject of the caret line, greyed out at the end of that line.
	GitCurrentLineBlame bool `json:"gitCurrentLineBlame"`
	// "Open in Browser" / "Copy Web Link" for lines in the editor menus (on by default).
	GitWebLinks bool `json:"gitWebLinks"`
	// Clean Up Branches dialog: base branches ("main, dev"), days without commits that make a
	// branch stale (0: off), and globs of branches never offered ("release/*").
	GitCleanupBases     string `json:"gitCleanupBases"`
	GitCleanupStaleDays int    `json:"gitCleanupStaleDays"`
	GitCleanupExclude   string `json:"gitCleanupExclude"`
	// Commit panel: completion of types, scopes and the branch's issue key (on by default);
	// the Conventional Commits check: "" (off) | "warn" | "block"; an issue key required in
	// every message, found with GitCommitIssuePattern (a regular expression; "" = KEY-123).
	GitCommitCompletion   bool   `json:"gitCommitCompletion"`
	GitCommitConvention   string `json:"gitCommitConvention"`
	GitCommitRequireIssue bool   `json:"gitCommitRequireIssue"`
	GitCommitIssuePattern string `json:"gitCommitIssuePattern"`
	// Merge window: apply non-conflicting changes as soon as it opens
	GitMergeAutoApply bool `json:"gitMergeAutoApply"`
	// Merge window: also merge simple conflicts (different words changed) as soon as it opens
	GitMergeAutoSimple bool `json:"gitMergeAutoSimple"`
	// Conflicts dialog: resolve files with only simple conflicts in one click, and revert a
	// resolution back to the conflict
	GitConflictWand bool `json:"gitConflictWand"`
	// Conflicts dialog: resolve such files as soon as a merge or rebase step stops (needs GitConflictWand)
	GitConflictAutoResolve bool `json:"gitConflictAutoResolve"`

	// Tests tool window: group the tree by folder (Django apps…) or by status, the tests related
	// to the branch's changes, previous/next failed test, and a per-project run history with
	// new-failure and flaky marks. Off by default: the tree stays sub-project → file → test.
	TestTreeTools bool `json:"testTreeTools"`

	// Scratches: quick files kept in one ordinary folder the user chose, shown under the Project
	// tree of every project. Off by default; the folder is empty until the user picks one.
	ScratchesEnabled bool   `json:"scratchesEnabled"`
	ScratchesFolder  string `json:"scratchesFolder"`
	// The subfolder of the scratch folder that belongs to a project, keyed by the project's
	// folder (the main checkout for a linked worktree). Missing = matched by name.
	ScratchBindings map[string]string `json:"scratchBindings"`

	// Open CSV/TSV files and Excel workbooks as a table instead of text or "Binary file".
	// Off by default.
	TableView bool `json:"tableView"`

	// Interface & Terminal
	ShowHiddenFiles  bool `json:"showHiddenFiles"`
	MultiRowTabs     bool `json:"multiRowTabs"`
	TerminalFontSize int  `json:"terminalFontSize"`
	UIScale          int  `json:"uiScale"` // 90..125 (default 100)

	TerminalFontFamily     string `json:"terminalFontFamily"`     // empty = same as editor font
	TerminalCursorStyle    string `json:"terminalCursorStyle"`    // "bar" | "block" | "underline"
	TerminalScrollback     int    `json:"terminalScrollback"`     // lines kept in history (1000..100000)
	TerminalSmartHighlight bool   `json:"terminalSmartHighlight"` // colorize plain log output (levels, timestamps, URLs...)
	TerminalCopyOnSelect   bool   `json:"terminalCopyOnSelect"`   // copy selection to clipboard automatically
	TerminalShell          string `json:"terminalShell"`          // path of the shell for new terminals; empty = system default
	TerminalCommandBlocks  bool   `json:"terminalCommandBlocks"`  // zsh/bash mark commands so output can be copied per command

	// Editor keymap: "default" | "vim"
	EditorKeymap string `json:"editorKeymap"`

	// Privacy: send PlantUML/Graphviz sources to plantuml.com / kroki.io when no local renderer is installed.
	AllowOnlineDiagramRendering bool `json:"allowOnlineDiagramRendering"`

	// Diagnostics: write scarp.log, git.log and crash.log (~/Library/Logs/Scarp). On by default.
	DiagnosticLogging bool `json:"diagnosticLogging"`

	// Updates: when a release changed only the interface, apply it by reloading the windows
	// instead of restarting Scarp. Off by default.
	LiveFrontendUpdates bool `json:"liveFrontendUpdates"`

	// The Scarp icon in the macOS menu bar. Shown unless turned off: macOS redraws a copy of it
	// on every display, on the app's main thread, whenever displays or Spaces change.
	HideMenuBarIcon bool `json:"hideMenuBarIcon"`

	// Soft memory limit for Scarp's own process, in MB: 0 keeps the built-in default, -1 sets
	// none, -2 (Adaptive) starts at the default and goes up a step at a time while the process
	// is short of room. A higher limit lets the garbage collector run less often. GOMEMLIMIT
	// overrides it.
	MemoryLimitMB int `json:"memoryLimitMB"`
	// Notify when the process has been short of room under its memory limit for a minute,
	// offering a higher limit. Off by default.
	MemoryPressureNotify bool `json:"memoryPressureNotify"`

	// Appearance
	ThemeMode        string      `json:"themeMode"`        // "system" | "light" | "dark"
	LightTheme       string      `json:"lightTheme"`       // preset id used in light mode
	DarkTheme        string      `json:"darkTheme"`        // preset id used in dark mode
	LightThemeColors ThemeColors `json:"lightThemeColors"` // per-color overrides on top of LightTheme
	DarkThemeColors  ThemeColors `json:"darkThemeColors"`  // per-color overrides on top of DarkTheme
	IconPack         string      `json:"iconPack"`         // icon pack id; "" = the color theme's own pack

	// Tool window stripes: which button sits on which stripe, in order
	ToolWindowLayout ToolWindowLayout `json:"toolWindowLayout"`

	// Button order of panel toolbars the user rearranged by dragging, keyed by
	// toolbar id (e.g. "gitLogRail"). Ids not listed keep their default place.
	ToolbarOrders map[string][]string `json:"toolbarOrders"`

	// ToolbarCustomize lets the user hide toolbar and tool window buttons (right
	// click) and move the title bar Git buttons to its center. Off by default;
	// while off, ToolbarHidden and TitleGitPlacement are kept but not applied.
	ToolbarCustomize bool `json:"toolbarCustomize"`
	// Buttons the user hid, keyed by toolbar id like ToolbarOrders. The tool
	// window stripes use the toolbar id "toolStripe" and tool window ids.
	ToolbarHidden map[string][]string `json:"toolbarHidden"`
	// Where the title bar Git buttons sit: "left" (after the branch) or "center".
	TitleGitPlacement string `json:"titleGitPlacement"`

	// Project tab bar: the order the user dragged the tabs into and the pinned
	// projects, by project root (ssh://host/path for remote projects). Projects
	// not listed go after the listed ones.
	ProjectTabOrder []string `json:"projectTabOrder"`
	PinnedProjects  []string `json:"pinnedProjects"`

	// Branches pinned to the top of the Git Log branch list, as full ref names
	// (refs/heads/x, refs/remotes/origin/x), keyed by the repository's main
	// working tree so every worktree of one repository shares them.
	PinnedBranches map[string][]string `json:"pinnedBranches"`

	// Git settings that differ for one project (auto-fetch, behind notices, commit message
	// rules, branch cleanup), keyed by the project's root folder.
	ProjectGit map[string]ProjectGitSettings `json:"projectGit"`

	// Project folders (no Git yet) for which "Never for This Project" was chosen on the
	// Initialize Git suggestion.
	GitInitDismissed []string `json:"gitInitDismissed"`
	// The repository the Git tools work on, keyed by project folder: for a monorepo whose
	// sub-projects have their own repositories ("" or missing = the project folder's own).
	GitActiveRepo map[string]string `json:"gitActiveRepo"`

	// Where each bottom tool window is shown (bottom, left, right or a
	// floating window) and its sizes, keyed by tool id.
	ToolWindowDocks map[string]ToolWindowDock `json:"toolWindowDocks"`
}

// ToolWindowDock is the placement of one tool window. Size is the width of a
// left/right dock; X, Y, W, H are the floating window's rectangle in CSS pixels.
type ToolWindowDock struct {
	Mode string  `json:"mode"`
	Size float64 `json:"size"`
	X    float64 `json:"x"`
	Y    float64 `json:"y"`
	W    float64 `json:"w"`
	H    float64 `json:"h"`
	// Shared: in "window" mode, the tool is a tab of the shared Tools Window.
	Shared bool `json:"shared,omitempty"`
}

var dockModes = map[string]bool{"bottom": true, "left": true, "right": true, "float": true, "window": true}

// normalizeToolWindowDocks drops unknown modes and malformed ids and keeps
// sizes in a sane range.
func normalizeToolWindowDocks(in map[string]ToolWindowDock) map[string]ToolWindowDock {
	out := map[string]ToolWindowDock{}
	clamp := func(v, lo, hi float64) float64 { return math.Max(lo, math.Min(hi, v)) }
	for id, d := range in {
		if len(out) >= maxToolbars || len(id) > maxToolbarIDLen || !toolbarIDRe.MatchString(id) || !dockModes[d.Mode] {
			continue
		}
		d.Size = clamp(d.Size, 0, 4000)
		d.X = clamp(d.X, -4000, 8000)
		d.Y = clamp(d.Y, -4000, 8000)
		d.W = clamp(d.W, 0, 8000)
		d.H = clamp(d.H, 0, 8000)
		out[id] = d
	}
	return out
}

// ToolWindowLayout lists the tool window ids on each of the four stripes, top
// to bottom. The frontend owns the set of tools: it adds any tool missing here
// to its default stripe.
type ToolWindowLayout struct {
	LeftTop     []string `json:"leftTop"`
	LeftBottom  []string `json:"leftBottom"`
	RightTop    []string `json:"rightTop"`
	RightBottom []string `json:"rightBottom"`
}

var knownToolWindows = map[string]bool{
	"project": true, "search": true, "commit": true, "remote": true,
	"terminal": true, "run": true, "debug": true, "gitLog": true,
	"docker": true, "database": true, "problems": true, "activity": true, "ports": true,
}

func defaultToolWindowLayout() ToolWindowLayout {
	return ToolWindowLayout{
		LeftTop:     []string{"project", "search", "commit", "remote"},
		LeftBottom:  []string{"terminal", "run", "debug", "gitLog", "docker", "database", "problems", "ports"},
		RightTop:    []string{},
		RightBottom: []string{},
	}
}

// normalize drops unknown and repeated ids, and falls back to the default
// layout when nothing valid is left.
func (l *ToolWindowLayout) normalize() {
	seen := map[string]bool{}
	clean := func(ids []string) []string {
		out := []string{}
		for _, id := range ids {
			if knownToolWindows[id] && !seen[id] {
				seen[id] = true
				out = append(out, id)
			}
		}
		return out
	}
	l.LeftTop = clean(l.LeftTop)
	l.LeftBottom = clean(l.LeftBottom)
	l.RightTop = clean(l.RightTop)
	l.RightBottom = clean(l.RightBottom)
	if len(seen) == 0 {
		*l = defaultToolWindowLayout()
	}
}

// ThemeColors overrides a theme preset's base colors. An empty field keeps the
// preset's own value.
type ThemeColors struct {
	Background string `json:"background"`
	Foreground string `json:"foreground"`
	Accent     string `json:"accent"`
}

// DefaultSettings returns sensible editor & IDE defaults.
func DefaultSettings() AppSettings {
	return AppSettings{
		EditorFontSize:         13,
		EditorFontFamily:       "SF Mono, Menlo, Monaco, Consolas, monospace",
		EditorLineHeight:       1.5,
		TabSize:                2,
		InsertSpaces:           true,
		WordWrap:               false,
		ShowLineNumbers:        true,
		HighlightActiveLine:    true,
		AutoCloseBrackets:      true,
		TrimTrailingWhitespace: false,
		EnsureFinalNewline:     true,
		AutoSaveOnFocusChange:  true,
		AutoSaveOnIdle:         true,
		AutoSaveIdleSeconds:    2,
		AutoSaveBeforeGit:      true,

		GitUpdateStrategy:   "ff-only",
		GitAutoStash:        true,
		GitAutoFetchMinutes: 0,
		GitBehindNotify:     false,
		GitWatchedBranches:  "",
		GitLogLimit:         200,
		GitBlameByDefault:   false,
		GitCurrentLineBlame: false,
		GitWebLinks:         true,
		GitCleanupBases:     "main, master, develop, dev",
		GitCleanupStaleDays: 90,
		GitCleanupExclude:   "",
		GitCommitCompletion: true,
		GitMergeAutoApply:   true,

		GitCollapseRemoteFolders: true,
		GitPruneOnFetch:          true,

		ShowHiddenFiles:  true,
		MultiRowTabs:     true,
		TerminalFontSize: 12,
		UIScale:          100,

		TerminalCursorStyle:    "bar",
		TerminalScrollback:     10000,
		TerminalSmartHighlight: true,
		TerminalCopyOnSelect:   false,
		TerminalCommandBlocks:  true,

		EditorKeymap: "default",

		AllowOnlineDiagramRendering: false,

		DiagnosticLogging: true,

		ThemeMode:  "dark",
		LightTheme: "default-light",
		DarkTheme:  "default-dark",

		ToolWindowLayout:  defaultToolWindowLayout(),
		ToolbarOrders:     map[string][]string{},
		ToolbarHidden:     map[string][]string{},
		TitleGitPlacement: "left",
		ToolWindowDocks:   map[string]ToolWindowDock{},
		ProjectTabOrder:   []string{},
		PinnedProjects:    []string{},
		PinnedBranches:    map[string][]string{},
		ProjectGit:        map[string]ProjectGitSettings{},
		GitInitDismissed:  []string{},
		GitActiveRepo:     map[string]string{},
		ScratchBindings:   map[string]string{},
	}
}

func (cfg *AppSettings) normalize() {
	def := DefaultSettings()
	if cfg.EditorFontSize < 10 || cfg.EditorFontSize > 28 {
		cfg.EditorFontSize = def.EditorFontSize
	}
	if cfg.EditorFontFamily == "" {
		cfg.EditorFontFamily = def.EditorFontFamily
	}
	if cfg.EditorLineHeight < 1.15 || cfg.EditorLineHeight > 2.2 {
		cfg.EditorLineHeight = def.EditorLineHeight
	}
	if cfg.TabSize != 2 && cfg.TabSize != 4 && cfg.TabSize != 8 {
		cfg.TabSize = def.TabSize
	}
	switch cfg.GitUpdateStrategy {
	case "ff-only", "merge":
	case "rebase":
		if !cfg.GitUpdateStrategyChosen {
			cfg.GitUpdateStrategy = def.GitUpdateStrategy
		}
	default:
		cfg.GitUpdateStrategy = def.GitUpdateStrategy
	}
	if cfg.GitSignCommits != "always" && cfg.GitSignCommits != "never" {
		cfg.GitSignCommits = ""
	}
	switch cfg.MemoryLimitMB {
	case 0, -1, -2, 256, 512, 1024:
	default:
		cfg.MemoryLimitMB = 0
	}
	if cfg.GitAutoFetchMinutes < 0 || cfg.GitAutoFetchMinutes > 60 {
		cfg.GitAutoFetchMinutes = 0
	}
	cfg.GitWatchedBranches = strings.TrimSpace(cfg.GitWatchedBranches)
	if len(cfg.GitWatchedBranches) > maxWatchedBranchesLen || strings.ContainsAny(cfg.GitWatchedBranches, "\x00\r\n") {
		cfg.GitWatchedBranches = ""
	}
	cfg.GitCleanupBases = boundedListSetting(cfg.GitCleanupBases)
	cfg.GitCleanupExclude = boundedListSetting(cfg.GitCleanupExclude)
	if cfg.GitCommitConvention != "warn" && cfg.GitCommitConvention != "block" {
		cfg.GitCommitConvention = ""
	}
	cfg.GitCommitIssuePattern = boundedListSetting(cfg.GitCommitIssuePattern)
	if cfg.GitCleanupStaleDays < 0 || cfg.GitCleanupStaleDays > 3650 {
		cfg.GitCleanupStaleDays = def.GitCleanupStaleDays
	}
	if cfg.GitLogLimit < 50 || cfg.GitLogLimit > 2000 {
		cfg.GitLogLimit = def.GitLogLimit
	}
	if cfg.TerminalFontSize < 10 || cfg.TerminalFontSize > 24 {
		cfg.TerminalFontSize = def.TerminalFontSize
	}
	if cfg.TerminalCursorStyle != "bar" && cfg.TerminalCursorStyle != "block" && cfg.TerminalCursorStyle != "underline" {
		cfg.TerminalCursorStyle = def.TerminalCursorStyle
	}
	if cfg.TerminalScrollback < 1000 || cfg.TerminalScrollback > 100000 {
		cfg.TerminalScrollback = def.TerminalScrollback
	}
	cfg.TerminalShell = strings.TrimSpace(cfg.TerminalShell)
	if len(cfg.TerminalShell) > maxShellPathLen || strings.ContainsAny(cfg.TerminalShell, "\x00\r\n") {
		cfg.TerminalShell = ""
	}
	if cfg.EditorKeymap != "default" && cfg.EditorKeymap != "vim" {
		cfg.EditorKeymap = def.EditorKeymap
	}
	if cfg.AutoSaveIdleSeconds < 1 || cfg.AutoSaveIdleSeconds > 60 {
		cfg.AutoSaveIdleSeconds = def.AutoSaveIdleSeconds
	}
	if cfg.UIScale < 90 || cfg.UIScale > 125 {
		cfg.UIScale = def.UIScale
	}
	if cfg.ThemeMode != "system" && cfg.ThemeMode != "light" && cfg.ThemeMode != "dark" {
		cfg.ThemeMode = def.ThemeMode
	}
	if cfg.LightTheme == "" {
		cfg.LightTheme = def.LightTheme
	}
	if cfg.DarkTheme == "" {
		cfg.DarkTheme = def.DarkTheme
	}
	cfg.LightThemeColors.normalize()
	cfg.DarkThemeColors.normalize()
	cfg.ToolWindowLayout.normalize()
	cfg.ToolbarOrders = normalizeToolbarOrders(cfg.ToolbarOrders)
	cfg.ToolbarHidden = normalizeToolbarOrders(cfg.ToolbarHidden)
	if cfg.TitleGitPlacement != "center" {
		cfg.TitleGitPlacement = "left"
	}
	cfg.ToolWindowDocks = normalizeToolWindowDocks(cfg.ToolWindowDocks)
	cfg.ProjectTabOrder = normalizeProjectRoots(cfg.ProjectTabOrder)
	cfg.PinnedProjects = normalizeProjectRoots(cfg.PinnedProjects)
	cfg.PinnedBranches = normalizePinnedBranches(cfg.PinnedBranches)
	cfg.ProjectGit = normalizeProjectGit(cfg.ProjectGit)
	cfg.GitInitDismissed = normalizeProjectRoots(cfg.GitInitDismissed)
	cfg.GitActiveRepo = normalizeActiveRepos(cfg.GitActiveRepo)
	cfg.ScratchesFolder = strings.TrimSpace(cfg.ScratchesFolder)
	if len(cfg.ScratchesFolder) > maxProjectRootLen || strings.ContainsAny(cfg.ScratchesFolder, "\x00\r\n") {
		cfg.ScratchesFolder = ""
	}
	cfg.ScratchBindings = normalizeScratchBindings(cfg.ScratchBindings)
}

// normalizeActiveRepos keeps sane project -> repository folder pairs ("" values are dropped:
// they mean the project's own repository).
func normalizeActiveRepos(in map[string]string) map[string]string {
	out := map[string]string{}
	for k, v := range in {
		if len(out) >= maxPinnedRepos {
			break
		}
		if k == "" || v == "" || len(k) > maxProjectRootLen || len(v) > maxProjectRootLen ||
			strings.ContainsAny(k+v, "\x00\r\n") {
			continue
		}
		out[k] = v
	}
	return out
}

// Limits for the stored project tab order and pins.
const (
	maxProjectTabs    = 200
	maxProjectRootLen = 4096
)

// normalizeProjectRoots drops empty, oversized and repeated roots. The result
// is never nil, so the UI always gets a list.
func normalizeProjectRoots(in []string) []string {
	out := []string{}
	seen := map[string]bool{}
	for _, r := range in {
		if len(out) >= maxProjectTabs {
			break
		}
		if r == "" || len(r) > maxProjectRootLen || strings.ContainsAny(r, "\x00\r\n") || seen[r] {
			continue
		}
		seen[r] = true
		out = append(out, r)
	}
	return out
}

// Limits for stored branch pins.
const (
	maxPinnedRepos  = 200
	maxPinsPerRepo  = 100
	maxPinnedRefLen = 1024
)

// normalizePinnedBranches keeps only full branch ref names under a sane repo
// key, without repeats, and drops repositories left with no pins.
func normalizePinnedBranches(in map[string][]string) map[string][]string {
	out := map[string][]string{}
	for repo, refs := range in {
		if len(out) >= maxPinnedRepos {
			break
		}
		if repo == "" || len(repo) > maxProjectRootLen || strings.ContainsAny(repo, "\x00\r\n") {
			continue
		}
		kept := []string{}
		seen := map[string]bool{}
		for _, r := range refs {
			if len(kept) >= maxPinsPerRepo {
				break
			}
			if len(r) > maxPinnedRefLen || seen[r] || strings.ContainsAny(r, "\x00\r\n") ||
				(!strings.HasPrefix(r, "refs/heads/") && !strings.HasPrefix(r, "refs/remotes/")) {
				continue
			}
			seen[r] = true
			kept = append(kept, r)
		}
		if len(kept) > 0 {
			out[repo] = kept
		}
	}
	return out
}

// boundedListSetting trims a one-line list setting and drops it when it is not one line or is
// far longer than a handful of names.
func boundedListSetting(v string) string {
	v = strings.TrimSpace(v)
	if len(v) > maxWatchedBranchesLen || strings.ContainsAny(v, "\x00\r\n") {
		return ""
	}
	return v
}

// maxWatchedBranchesLen bounds the watched-branches setting (a handful of branch names).
const maxWatchedBranchesLen = 500

// maxShellPathLen caps the stored terminal shell path.
const maxShellPathLen = 1024

// Limits for stored toolbar orders: they come from the UI, so keep them small.
const (
	maxToolbars       = 32
	maxToolbarButtons = 64
	maxToolbarIDLen   = 64
)

var toolbarIDRe = regexp.MustCompile(`^[A-Za-z0-9_.:-]+$`)

// normalizeToolbarOrders drops malformed toolbar and button ids and repeats.
// It also cleans ToolbarHidden, which has the same shape.
func normalizeToolbarOrders(in map[string][]string) map[string][]string {
	out := map[string][]string{}
	validID := func(id string) bool { return len(id) <= maxToolbarIDLen && toolbarIDRe.MatchString(id) }
	for bar, ids := range in {
		if len(out) >= maxToolbars || !validID(bar) {
			continue
		}
		seen := map[string]bool{}
		clean := []string{}
		for _, id := range ids {
			if len(clean) >= maxToolbarButtons {
				break
			}
			if validID(id) && !seen[id] {
				seen[id] = true
				clean = append(clean, id)
			}
		}
		if len(clean) > 0 {
			out[bar] = clean
		}
	}
	return out
}

var hexColorRe = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

// normalize drops any override that is not a #RRGGBB color.
func (c *ThemeColors) normalize() {
	for _, f := range []*string{&c.Background, &c.Foreground, &c.Accent} {
		if !hexColorRe.MatchString(*f) {
			*f = ""
		}
	}
}

func (s *Service) settingsPath() string {
	if s.statePath == "" {
		return ""
	}
	return filepath.Join(filepath.Dir(s.statePath), "settings.json")
}

// GetSettings loads user settings from disk (falling back to DefaultSettings).
func (s *Service) GetSettings() (*AppSettings, error) {
	cfg := DefaultSettings()
	p := s.settingsPath()
	if p == "" {
		return &cfg, nil
	}
	data, err := os.ReadFile(p)
	if err != nil {
		if os.IsNotExist(err) {
			return &cfg, nil
		}
		return &cfg, nil
	}
	if err := json.Unmarshal(data, &cfg); err != nil {
		def := DefaultSettings()
		return &def, nil
	}
	cfg.normalize()
	return &cfg, nil
}

// settingsMu serializes settings writes: several windows (the main one and detached tool
// windows) save settings, and a read-modify-write must not interleave with another.
var settingsMu sync.Mutex

// SaveSettings normalizes and persists user settings to disk.
func (s *Service) SaveSettings(cfg AppSettings) (*AppSettings, error) {
	settingsMu.Lock()
	defer settingsMu.Unlock()
	return s.saveSettingsLocked(cfg, "")
}

// PatchSettings changes only the settings named in patchJSON (a JSON object with AppSettings
// keys) and keeps every other value as it is on disk. Each window holds its own copy of the
// settings, so saving a whole copy would undo what another window changed in the meantime.
// origin identifies the window that saved, so it can ignore its own settings:changed event.
func (s *Service) PatchSettings(patchJSON string, origin string) (*AppSettings, error) {
	var patch map[string]json.RawMessage
	if err := json.Unmarshal([]byte(patchJSON), &patch); err != nil {
		return nil, fmt.Errorf("settings patch: %w", err)
	}
	settingsMu.Lock()
	defer settingsMu.Unlock()
	cur, err := s.GetSettings()
	if err != nil {
		return nil, err
	}
	data, err := json.Marshal(cur)
	if err != nil {
		return nil, err
	}
	var merged map[string]json.RawMessage
	if err := json.Unmarshal(data, &merged); err != nil {
		return nil, err
	}
	for k, v := range patch {
		merged[k] = v
	}
	if data, err = json.Marshal(merged); err != nil {
		return nil, err
	}
	// Decoded into a zero value: decoding into a copy of cur would merge maps (a removed key
	// would survive) instead of replacing them.
	var next AppSettings
	if err := json.Unmarshal(data, &next); err != nil {
		return nil, fmt.Errorf("settings patch: %w", err)
	}
	return s.saveSettingsLocked(next, origin)
}

func (s *Service) saveSettingsLocked(cfg AppSettings, origin string) (*AppSettings, error) {
	cfg.normalize()
	p := s.settingsPath()
	if p != "" {
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			return nil, err
		}
		data, err := json.MarshalIndent(cfg, "", "  ")
		if err != nil {
			return nil, err
		}
		if err := os.WriteFile(p, data, 0o644); err != nil {
			return nil, err
		}
	}
	if fn := settingsObserver.Load(); fn != nil {
		(*fn)(cfg, origin)
	}
	return &cfg, nil
}

var settingsObserver atomic.Pointer[func(AppSettings, string)]

// SetSettingsObserver registers fn to run after settings are saved (the log switch takes effect
// at once; other windows pick up the change). origin is the saving window's id from
// PatchSettings ("" for a whole save). A package function so the frontend bindings don't expose it.
func SetSettingsObserver(fn func(cfg AppSettings, origin string)) {
	settingsObserver.Store(&fn)
}

// ResetSettings restores DefaultSettings and persists them.
func (s *Service) ResetSettings() (*AppSettings, error) {
	return s.SaveSettings(DefaultSettings())
}

// ProjectTabsState persists open editor tabs, the active tab and the pinned
// tabs per project root.
type ProjectTabsState struct {
	OpenPaths   []string `json:"openPaths"`
	ActivePath  string   `json:"activePath"`
	PinnedPaths []string `json:"pinnedPaths"`
}

func (s *Service) tabsPath() string {
	if s.statePath == "" {
		return ""
	}
	return filepath.Join(filepath.Dir(s.statePath), "tabs.json")
}

func (s *Service) readAllTabsLocked() map[string]ProjectTabsState {
	res := make(map[string]ProjectTabsState)
	p := s.tabsPath()
	if p == "" {
		return res
	}
	data, err := os.ReadFile(p)
	if err != nil {
		return res
	}
	_ = json.Unmarshal(data, &res)
	return res
}

// GetProjectTabs returns the persisted open file paths and active file path for workspaceRoot.
func (s *Service) GetProjectTabs(workspaceRoot string) (*ProjectTabsState, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	clean := filepath.Clean(workspaceRoot)
	all := s.readAllTabsLocked()
	st, ok := all[clean]
	if !ok {
		return &ProjectTabsState{OpenPaths: []string{}, PinnedPaths: []string{}}, nil
	}
	// Filter out files that no longer exist on disk.
	existing := make([]string, 0, len(st.OpenPaths))
	open := make(map[string]bool, len(st.OpenPaths))
	for _, fp := range st.OpenPaths {
		if fi, err := os.Stat(fp); err == nil && !fi.IsDir() {
			existing = append(existing, fp)
			open[fp] = true
		}
	}
	pinned := make([]string, 0, len(st.PinnedPaths))
	for _, fp := range st.PinnedPaths {
		if open[fp] {
			pinned = append(pinned, fp)
		}
	}
	active := st.ActivePath
	if active != "" {
		if fi, err := os.Stat(active); err != nil || fi.IsDir() {
			active = ""
		}
	}
	return &ProjectTabsState{OpenPaths: existing, ActivePath: active, PinnedPaths: pinned}, nil
}

// SaveProjectTabs persists open file tabs for workspaceRoot so they are restored on next launch.
func (s *Service) SaveProjectTabs(workspaceRoot string, openPaths []string, activePath string, pinnedPaths []string) error {
	if workspaceRoot == "" {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	p := s.tabsPath()
	if p == "" {
		return nil
	}
	all := s.readAllTabsLocked()
	if openPaths == nil {
		openPaths = []string{}
	}
	if pinnedPaths == nil {
		pinnedPaths = []string{}
	}
	all[filepath.Clean(workspaceRoot)] = ProjectTabsState{
		OpenPaths:   openPaths,
		ActivePath:  activePath,
		PinnedPaths: pinnedPaths,
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(all, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(p, data, 0o644)
}

// AllowOnlineDiagramRendering reports the user's privacy choice for diagram previews
// (used by the preview service before contacting plantuml.com / kroki.io).
func (s *Service) AllowOnlineDiagramRendering() bool {
	cfg, err := s.GetSettings()
	return err == nil && cfg.AllowOnlineDiagramRendering
}
