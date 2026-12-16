package workspace

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func TestProjectPanelsSurviveRestartPerProject(t *testing.T) {
	dir := t.TempDir()
	state := filepath.Join(dir, "projects.json")
	svc := newServiceWithStatePath(state)
	a := filepath.Join(dir, "a")
	remote := "ssh://box/srv/app" // filepath.Clean would turn this into ssh:/box/srv/app
	if err := svc.SaveProjectPanel(a, `{"focusTab":"git"}`); err != nil {
		t.Fatal(err)
	}
	if err := svc.SaveProjectPanel(remote, `{"focusTab":"terminal"}`); err != nil {
		t.Fatal(err)
	}
	// Saving one project again must not touch the other.
	if err := svc.SaveProjectPanel(a, `{"focusTab":"run"}`); err != nil {
		t.Fatal(err)
	}
	svc.Close()

	again := newServiceWithStatePath(state)
	defer again.Close()
	got, err := again.GetProjectPanels()
	if err != nil {
		t.Fatal(err)
	}
	if got[a] != `{"focusTab":"run"}` || got[remote] != `{"focusTab":"terminal"}` || len(got) != 2 {
		t.Fatalf("panels after restart: %v", got)
	}
}

func TestProjectPanelsRejectGarbageAndRecoverFromDamagedFile(t *testing.T) {
	dir := t.TempDir()
	svc := newServiceWithStatePath(filepath.Join(dir, "projects.json"))
	defer svc.Close()
	if err := os.WriteFile(filepath.Join(dir, "panels.json"), []byte("{broken"), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := svc.GetProjectPanels()
	if err != nil || len(got) != 0 {
		t.Fatalf("damaged file: %v %v", got, err)
	}
	_ = svc.SaveProjectPanel("/p", "not json")
	_ = svc.SaveProjectPanel("", `{}`)
	if err := svc.SaveProjectPanel("/q", `{"focusTab":"git"}`); err != nil {
		t.Fatal(err)
	}
	got, _ = svc.GetProjectPanels()
	if len(got) != 1 || got["/q"] == "" {
		t.Fatalf("want only /q, got %v", got)
	}
}

func TestProjectPanelsDropTheOldestWhenFull(t *testing.T) {
	dir := t.TempDir()
	svc := newServiceWithStatePath(filepath.Join(dir, "projects.json"))
	defer svc.Close()
	for i := 0; i < maxProjectPanels; i++ {
		if err := svc.SaveProjectPanel(fmt.Sprintf("/p%d", i), `{}`); err != nil {
			t.Fatal(err)
		}
	}
	// /p0 is used again, so /p1 is now the one used longest ago.
	if err := svc.SaveProjectPanel("/p0", `{}`); err != nil {
		t.Fatal(err)
	}
	if err := svc.SaveProjectPanel("/new", `{}`); err != nil {
		t.Fatal(err)
	}
	got, _ := svc.GetProjectPanels()
	if len(got) != maxProjectPanels {
		t.Fatalf("want %d panels, got %d", maxProjectPanels, len(got))
	}
	if _, ok := got["/p1"]; ok {
		t.Fatal("the panel used longest ago should be dropped")
	}
	for _, keep := range []string{"/p0", "/new", "/p2"} {
		if _, ok := got[keep]; !ok {
			t.Fatalf("%s should be kept", keep)
		}
	}
}
