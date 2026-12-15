package workspace

import (
	"path/filepath"
	"testing"
)

func TestProjectGitOverridesPersistAndDropBadValues(t *testing.T) {
	dir := t.TempDir()
	svc := newServiceWithStatePath(filepath.Join(dir, "projects.json"))
	defer svc.Close()
	cfg, err := svc.GetSettings()
	if err != nil {
		t.Fatal(err)
	}
	ten, bad, off := 10, 999, false
	dev, block, junk := "  dev, main ", "block", "strict"
	multi := "a\nb"
	cfg.ProjectGit = map[string]ProjectGitSettings{
		"/work/scarp": {AutoFetchMinutes: &ten, WatchedBranches: &dev, CommitConvention: &block, BehindNotify: &off},
		"/work/other": {AutoFetchMinutes: &bad, CommitConvention: &junk, CleanupExclude: &multi},
		"":            {AutoFetchMinutes: &ten},
	}
	saved, err := svc.SaveSettings(*cfg)
	if err != nil {
		t.Fatal(err)
	}
	p, ok := saved.ProjectGit["/work/scarp"]
	if !ok || *p.AutoFetchMinutes != 10 || *p.WatchedBranches != "dev, main" || *p.CommitConvention != "block" || p.BehindNotify == nil || *p.BehindNotify {
		t.Fatalf("override not kept: %+v", p)
	}
	if p.CleanupBases != nil {
		t.Fatal("an unset field must stay unset so the global value applies")
	}
	if _, ok := saved.ProjectGit["/work/other"]; ok {
		t.Fatalf("an entry with only invalid values must be dropped: %+v", saved.ProjectGit["/work/other"])
	}
	if len(saved.ProjectGit) != 1 {
		t.Fatalf("unexpected entries: %+v", saved.ProjectGit)
	}

	svc2 := newServiceWithStatePath(filepath.Join(dir, "projects.json"))
	defer svc2.Close()
	loaded, err := svc2.GetSettings()
	if err != nil || loaded.ProjectGit["/work/scarp"].AutoFetchMinutes == nil {
		t.Fatalf("override lost on reload: %+v, %v", loaded.ProjectGit, err)
	}
}
