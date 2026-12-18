package workspace

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAppSettingsSaveLoadAndReset(t *testing.T) {
	dir := t.TempDir()
	svc := newServiceWithStatePath(filepath.Join(dir, "projects.json"))
	defer svc.Close()

	cfg, err := svc.GetSettings()
	if err != nil {
		t.Fatalf("GetSettings default failed: %v", err)
	}
	if cfg.EditorFontSize != 13 || cfg.GitUpdateStrategy != "ff-only" || !cfg.GitAutoStash {
		t.Fatalf("unexpected defaults: %+v", cfg)
	}

	cfg.EditorFontSize = 15
	cfg.TabSize = 4
	cfg.WordWrap = true
	cfg.GitUpdateStrategy = "merge"
	cfg.GitAutoFetchMinutes = 5

	saved, err := svc.SaveSettings(*cfg)
	if err != nil {
		t.Fatalf("SaveSettings failed: %v", err)
	}
	if saved.EditorFontSize != 15 || saved.TabSize != 4 || !saved.WordWrap || saved.GitUpdateStrategy != "merge" {
		t.Fatalf("unexpected saved settings: %+v", saved)
	}

	// Reload from disk via a new Service instance
	svc2 := newServiceWithStatePath(filepath.Join(dir, "projects.json"))
	defer svc2.Close()
	loaded, err := svc2.GetSettings()
	if err != nil {
		t.Fatalf("GetSettings reload failed: %v", err)
	}
	if loaded.EditorFontSize != 15 || loaded.TabSize != 4 || loaded.GitAutoFetchMinutes != 5 {
		t.Fatalf("reloaded settings mismatch: %+v", loaded)
	}

	reset, err := svc2.ResetSettings()
	if err != nil {
		t.Fatalf("ResetSettings failed: %v", err)
	}
	if reset.EditorFontSize != 13 || reset.GitUpdateStrategy != "ff-only" {
		t.Fatalf("unexpected reset settings: %+v", reset)
	}
}

func TestToolWindowLayoutPersistsAndNormalizes(t *testing.T) {
	dir := t.TempDir()
	svc := newServiceWithStatePath(filepath.Join(dir, "projects.json"))
	defer svc.Close()

	cfg, err := svc.GetSettings()
	if err != nil {
		t.Fatalf("GetSettings failed: %v", err)
	}
	if len(cfg.ToolWindowLayout.LeftTop) != 4 || len(cfg.ToolWindowLayout.RightTop) != 0 {
		t.Fatalf("unexpected default layout: %+v", cfg.ToolWindowLayout)
	}

	cfg.ToolWindowLayout = ToolWindowLayout{
		LeftTop:     []string{"project", "bogus", "project"},
		RightTop:    []string{"commit", "project"},
		RightBottom: []string{"terminal"},
	}
	if _, err := svc.SaveSettings(*cfg); err != nil {
		t.Fatalf("SaveSettings failed: %v", err)
	}

	svc2 := newServiceWithStatePath(filepath.Join(dir, "projects.json"))
	defer svc2.Close()
	loaded, err := svc2.GetSettings()
	if err != nil {
		t.Fatalf("GetSettings reload failed: %v", err)
	}
	l := loaded.ToolWindowLayout
	if len(l.LeftTop) != 1 || l.LeftTop[0] != "project" {
		t.Fatalf("left top not cleaned: %+v", l.LeftTop)
	}
	if len(l.RightTop) != 1 || l.RightTop[0] != "commit" {
		t.Fatalf("right top not cleaned: %+v", l.RightTop)
	}
	if len(l.RightBottom) != 1 || l.RightBottom[0] != "terminal" || l.LeftBottom == nil {
		t.Fatalf("unexpected bottom stripes: %+v", l)
	}

	cfg.ToolWindowLayout = ToolWindowLayout{LeftTop: []string{"nope"}}
	saved, err := svc2.SaveSettings(*cfg)
	if err != nil {
		t.Fatalf("SaveSettings failed: %v", err)
	}
	if len(saved.ToolWindowLayout.LeftBottom) != len(defaultToolWindowLayout().LeftBottom) {
		t.Fatalf("expected default layout fallback, got %+v", saved.ToolWindowLayout)
	}
}

func TestProjectTabsKeepPinnedPaths(t *testing.T) {
	dir := t.TempDir()
	svc := newServiceWithStatePath(filepath.Join(dir, "projects.json"))
	defer svc.Close()

	a := filepath.Join(dir, "a.go")
	b := filepath.Join(dir, "b.go")
	gone := filepath.Join(dir, "gone.go")
	for _, fp := range []string{a, b} {
		if err := os.WriteFile(fp, []byte("package x\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	if err := svc.SaveProjectTabs(dir, []string{a, b, gone}, b, []string{a, gone}); err != nil {
		t.Fatalf("SaveProjectTabs failed: %v", err)
	}
	st, err := svc.GetProjectTabs(dir)
	if err != nil {
		t.Fatalf("GetProjectTabs failed: %v", err)
	}
	if len(st.OpenPaths) != 2 || st.ActivePath != b {
		t.Fatalf("unexpected tabs: %+v", st)
	}
	if len(st.PinnedPaths) != 1 || st.PinnedPaths[0] != a {
		t.Fatalf("pinned paths should keep only open files: %+v", st.PinnedPaths)
	}
}

func TestToolbarOrdersNormalize(t *testing.T) {
	got := normalizeToolbarOrders(map[string][]string{
		"gitLogRail": {"newBranch", "update", "newBranch", "bad id", ""},
		"bad key!":   {"a"},
		"empty":      {"<>"},
	})
	if len(got) != 1 {
		t.Fatalf("expected one toolbar, got %v", got)
	}
	if ids := got["gitLogRail"]; len(ids) != 2 || ids[0] != "newBranch" || ids[1] != "update" {
		t.Fatalf("unexpected ids: %v", ids)
	}
}

// Hidden buttons come from the UI like toolbar orders and are cleaned the same way; an
// unknown title bar placement falls back to the left, so the Git buttons never vanish.
func TestToolbarHiddenAndPlacementNormalize(t *testing.T) {
	cfg := DefaultSettings()
	cfg.ToolbarHidden = map[string][]string{"toolStripe": {"docker", "docker", "bad id"}, "x y": {"a"}}
	cfg.TitleGitPlacement = "middle"
	cfg.normalize()
	if ids := cfg.ToolbarHidden["toolStripe"]; len(cfg.ToolbarHidden) != 1 || len(ids) != 1 || ids[0] != "docker" {
		t.Fatalf("unexpected hidden buttons: %v", cfg.ToolbarHidden)
	}
	if cfg.TitleGitPlacement != "left" {
		t.Fatalf("placement should fall back to left, got %q", cfg.TitleGitPlacement)
	}
	if def := DefaultSettings(); def.ToolbarCustomize {
		t.Fatal("toolbar customization must be off by default")
	}
}

func TestToolWindowDocksNormalize(t *testing.T) {
	got := normalizeToolWindowDocks(map[string]ToolWindowDock{
		"terminal": {Mode: "float", X: 10, Y: 20, W: 99999, H: 300},
		"gitLog":   {Mode: "sideways"},
		"bad id":   {Mode: "left"},
	})
	if len(got) != 1 {
		t.Fatalf("expected one dock, got %v", got)
	}
	if d := got["terminal"]; d.Mode != "float" || d.W != 8000 || d.X != 10 {
		t.Fatalf("unexpected dock: %+v", d)
	}
}

// The project tab order and pins come back exactly as dragged (not sorted),
// remote roots included, and settings saved before the feature existed still
// give lists, never null.
func TestProjectTabOrderAndPinsPersist(t *testing.T) {
	dir := t.TempDir()
	statePath := filepath.Join(dir, "projects.json")
	svc := newServiceWithStatePath(statePath)
	defer svc.Close()

	cfg, err := svc.GetSettings()
	if err != nil {
		t.Fatalf("GetSettings failed: %v", err)
	}
	if cfg.ProjectTabOrder == nil || cfg.PinnedProjects == nil {
		t.Fatalf("defaults must be empty lists, got %#v / %#v", cfg.ProjectTabOrder, cfg.PinnedProjects)
	}

	cfg.ProjectTabOrder = []string{"/dev/zeta", "ssh://box/srv/app", "", "/dev/alpha", "/dev/zeta"}
	cfg.PinnedProjects = []string{"ssh://box/srv/app", "bad\nroot"}
	cfg.PinnedBranches = map[string][]string{
		"/dev/mono": {"refs/heads/feat/x", "refs/remotes/origin/main", "refs/heads/feat/x", "main", "refs/tags/v1"},
		"/dev/none": {"HEAD"},
	}
	if _, err := svc.SaveSettings(*cfg); err != nil {
		t.Fatalf("SaveSettings failed: %v", err)
	}

	svc2 := newServiceWithStatePath(statePath)
	defer svc2.Close()
	loaded, err := svc2.GetSettings()
	if err != nil {
		t.Fatalf("GetSettings reload failed: %v", err)
	}
	wantOrder := []string{"/dev/zeta", "ssh://box/srv/app", "/dev/alpha"}
	if len(loaded.ProjectTabOrder) != len(wantOrder) {
		t.Fatalf("order = %v, want %v", loaded.ProjectTabOrder, wantOrder)
	}
	for i := range wantOrder {
		if loaded.ProjectTabOrder[i] != wantOrder[i] {
			t.Fatalf("order = %v, want %v", loaded.ProjectTabOrder, wantOrder)
		}
	}
	if len(loaded.PinnedProjects) != 1 || loaded.PinnedProjects[0] != "ssh://box/srv/app" {
		t.Fatalf("pinned = %v", loaded.PinnedProjects)
	}
	// Branch pins must survive a save: the backend drops fields it doesn't know.
	pins := loaded.PinnedBranches["/dev/mono"]
	if len(loaded.PinnedBranches) != 1 || len(pins) != 2 ||
		pins[0] != "refs/heads/feat/x" || pins[1] != "refs/remotes/origin/main" {
		t.Fatalf("pinned branches = %v", loaded.PinnedBranches)
	}
}

// Users upgrading from a version without the log switch have no "diagnosticLogging" key: they
// must get logging on (the point is to have a log when they report a problem), and turning it
// off in Settings must reach the logger at once.
func TestDiagnosticLoggingDefaultAndSwitch(t *testing.T) {
	dir := t.TempDir()
	svc := newServiceWithStatePath(filepath.Join(dir, "projects.json"))
	defer svc.Close()
	if err := os.MkdirAll(filepath.Dir(svc.settingsPath()), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(svc.settingsPath(), []byte(`{"editorFontSize": 14}`), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := svc.GetSettings()
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.DiagnosticLogging {
		t.Fatal("old settings file without the key: logging is off, want on")
	}

	var seen []bool
	SetSettingsObserver(func(c AppSettings, _ string) { seen = append(seen, c.DiagnosticLogging) })
	t.Cleanup(func() { SetSettingsObserver(func(AppSettings, string) {}) })
	cfg.DiagnosticLogging = false
	if _, err := svc.SaveSettings(*cfg); err != nil {
		t.Fatal(err)
	}
	if len(seen) != 1 || seen[0] {
		t.Fatalf("observer saw %v, want [false]", seen)
	}
	again, _ := svc.GetSettings()
	if again.DiagnosticLogging {
		t.Error("turning logging off did not persist")
	}
}

// Fast-forward Only became the default Update strategy. Older settings files stored "rebase"
// whether the user chose it or not: that unchosen value moves to the new default, but a
// strategy picked in Settings (marked chosen) and an old "merge" are kept.
func TestUpdateStrategyDefaultUpgrade(t *testing.T) {
	for _, tc := range []struct{ file, want string }{
		{`{"editorFontSize": 14}`, "ff-only"},
		{`{"gitUpdateStrategy": "rebase"}`, "ff-only"},
		{`{"gitUpdateStrategy": "rebase", "gitUpdateStrategyChosen": true}`, "rebase"},
		{`{"gitUpdateStrategy": "merge"}`, "merge"},
		{`{"gitUpdateStrategy": "bogus"}`, "ff-only"},
	} {
		dir := t.TempDir()
		svc := newServiceWithStatePath(filepath.Join(dir, "projects.json"))
		if err := os.MkdirAll(filepath.Dir(svc.settingsPath()), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(svc.settingsPath(), []byte(tc.file), 0o644); err != nil {
			t.Fatal(err)
		}
		cfg, _ := svc.GetSettings()
		if cfg.GitUpdateStrategy != tc.want {
			t.Errorf("%s: got %q, want %q", tc.file, cfg.GitUpdateStrategy, tc.want)
		}
		// The chosen value survives a save and reload.
		cfg.GitUpdateStrategy, cfg.GitUpdateStrategyChosen = "rebase", true
		if _, err := svc.SaveSettings(*cfg); err != nil {
			t.Fatal(err)
		}
		if again, _ := svc.GetSettings(); again.GitUpdateStrategy != "rebase" {
			t.Errorf("%s: chosen rebase not kept, got %q", tc.file, again.GitUpdateStrategy)
		}
		svc.Close()
	}
}

func TestGitBehindNoticeSettingsPersistAndRejectJunk(t *testing.T) {
	dir := t.TempDir()
	svc := newServiceWithStatePath(filepath.Join(dir, "projects.json"))
	defer svc.Close()

	cfg, err := svc.GetSettings()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.GitBehindNotify || cfg.GitWatchedBranches != "" || cfg.GitCurrentLineBlame {
		t.Fatalf("new git notices must start off: %+v", cfg)
	}
	cfg.GitBehindNotify = true
	cfg.GitCurrentLineBlame = true
	cfg.GitWatchedBranches = "  main, dev  "
	saved, err := svc.SaveSettings(*cfg)
	if err != nil {
		t.Fatal(err)
	}
	if !saved.GitBehindNotify || !saved.GitCurrentLineBlame || saved.GitWatchedBranches != "main, dev" {
		t.Fatalf("unexpected saved settings: %+v", saved)
	}

	cfg.GitWatchedBranches = "main\ndev"
	if saved, err = svc.SaveSettings(*cfg); err != nil || saved.GitWatchedBranches != "" {
		t.Fatalf("a multi-line value must be dropped, got %q (%v)", saved.GitWatchedBranches, err)
	}
	cfg.GitWatchedBranches = strings.Repeat("b,", 400)
	if saved, err = svc.SaveSettings(*cfg); err != nil || saved.GitWatchedBranches != "" {
		t.Fatalf("an oversized value must be dropped, got %d bytes (%v)", len(saved.GitWatchedBranches), err)
	}
}

func TestBranchCleanupSettingsDefaultsAndBounds(t *testing.T) {
	svc := newServiceWithStatePath(filepath.Join(t.TempDir(), "projects.json"))
	defer svc.Close()
	cfg, err := svc.GetSettings()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.GitCleanupStaleDays != 90 || cfg.GitCleanupBases == "" || !cfg.GitWebLinks {
		t.Fatalf("unexpected defaults: %+v", cfg)
	}
	cfg.GitCleanupStaleDays = -5
	cfg.GitCleanupExclude = "release/*\nhotfix/*"
	saved, err := svc.SaveSettings(*cfg)
	if err != nil {
		t.Fatal(err)
	}
	if saved.GitCleanupStaleDays != 90 || saved.GitCleanupExclude != "" {
		t.Fatalf("bad values must fall back: %+v", saved)
	}
}

func TestCommitMessageSettingsNormalize(t *testing.T) {
	svc := newServiceWithStatePath(filepath.Join(t.TempDir(), "projects.json"))
	defer svc.Close()
	cfg, err := svc.GetSettings()
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.GitCommitCompletion || cfg.GitCommitConvention != "" || cfg.GitCommitRequireIssue {
		t.Fatalf("unexpected defaults: %+v", cfg)
	}
	cfg.GitCommitConvention = "strict"
	saved, err := svc.SaveSettings(*cfg)
	if err != nil || saved.GitCommitConvention != "" {
		t.Fatalf("unknown mode must fall back to off: %q (%v)", saved.GitCommitConvention, err)
	}
	cfg.GitCommitConvention = "block"
	if saved, err = svc.SaveSettings(*cfg); err != nil || saved.GitCommitConvention != "block" {
		t.Fatalf("block must be kept: %q (%v)", saved.GitCommitConvention, err)
	}
}

// Two windows each hold a copy of the settings. A save from one must not undo what the other
// saved a moment earlier: a patch touches only its own keys.
func TestPatchSettingsKeepsOtherWindowsChanges(t *testing.T) {
	dir := t.TempDir()
	svc := newServiceWithStatePath(filepath.Join(dir, "projects.json"))
	stale, err := svc.GetSettings() // the tool window's copy, read before the main window saves
	if err != nil {
		t.Fatal(err)
	}

	mainCopy, _ := svc.GetSettings()
	mainCopy.ToolWindowDocks = map[string]ToolWindowDock{"terminal": {Mode: "window"}}
	mainCopy.PinnedBranches = map[string][]string{"/repo": {"refs/heads/main"}}
	if _, err := svc.SaveSettings(*mainCopy); err != nil {
		t.Fatal(err)
	}

	if _, err := svc.PatchSettings(fmt.Sprintf(`{"terminalFontSize": %d}`, stale.TerminalFontSize+3), "tw"); err != nil {
		t.Fatal(err)
	}
	got, _ := svc.GetSettings()
	if got.TerminalFontSize != stale.TerminalFontSize+3 {
		t.Fatalf("patched value not saved: %d", got.TerminalFontSize)
	}
	if got.ToolWindowDocks["terminal"].Mode != "window" || len(got.PinnedBranches["/repo"]) != 1 {
		t.Fatalf("patch undid the other window's change: %+v %+v", got.ToolWindowDocks, got.PinnedBranches)
	}

	// A patched map replaces the old one: a removed entry stays removed.
	if _, err := svc.PatchSettings(`{"pinnedBranches": {}}`, "main"); err != nil {
		t.Fatal(err)
	}
	if got, _ = svc.GetSettings(); len(got.PinnedBranches) != 0 {
		t.Fatalf("removed pin came back: %+v", got.PinnedBranches)
	}
	if _, err := svc.PatchSettings(`not json`, "main"); err == nil {
		t.Fatal("bad patch accepted")
	}
}

func TestMemoryLimitSettingKeepsOnlyOfferedValues(t *testing.T) {
	for in, want := range map[int]int{0: 0, -1: -1, 256: 256, 512: 512, 1024: 1024, 64: 0, 300: 0, -5: 0} {
		cfg := DefaultSettings()
		cfg.MemoryLimitMB = in
		cfg.normalize()
		if cfg.MemoryLimitMB != want {
			t.Errorf("MemoryLimitMB %d normalized to %d, want %d", in, cfg.MemoryLimitMB, want)
		}
	}
	if DefaultSettings().MemoryLimitMB != 0 {
		t.Error("the default must keep the built-in limit")
	}
}
