package workspace

import (
	"path/filepath"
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
	if cfg.EditorFontSize != 13 || cfg.GitUpdateStrategy != "rebase" || !cfg.GitAutoStash {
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
	if reset.EditorFontSize != 13 || reset.GitUpdateStrategy != "rebase" {
		t.Fatalf("unexpected reset settings: %+v", reset)
	}
}
