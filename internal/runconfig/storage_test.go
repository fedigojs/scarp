package runconfig

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Tests never touch the user's real settings folder.
func TestMain(m *testing.M) {
	home, err := os.MkdirTemp("", "runconfig-home")
	if err != nil {
		panic(err)
	}
	os.Setenv("HOME", home)
	os.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	code := m.Run()
	os.RemoveAll(home)
	os.Exit(code)
}

// A new configuration must not appear in the project's Git status: it is kept by Scarp.
func TestNewConfigurationStaysOutOfTheProject(t *testing.T) {
	root := t.TempDir()
	s := NewService()
	if err := s.Save(root, []RunConfig{{Name: "Dev", Command: "task dev"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, ".scarp")); !os.IsNotExist(err) {
		t.Fatalf("the project got a .scarp folder: %v", err)
	}
	list, err := s.List(root)
	if err != nil || len(list) != 1 || list[0].Shared || list[0].Name != "Dev" {
		t.Fatalf("list: %+v %v", list, err)
	}
	if r, err := s.Resolve(root, list[0].ID); err != nil || r.Cwd != root {
		t.Fatalf("resolve: %+v %v", r, err)
	}
}

func TestSharedConfigurationGoesToTheProjectFileAndBack(t *testing.T) {
	root := t.TempDir()
	s := NewService()
	configs := []RunConfig{
		{ID: "run-1", Name: "Mine", Command: "make dev"},
		{ID: "run-2", Name: "Team", Command: "task dev", Shared: true},
	}
	if err := s.Save(root, configs); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(root, ".scarp", "run.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `"Team"`) || strings.Contains(string(data), `"Mine"`) ||
		strings.Contains(string(data), `"shared"`) {
		t.Fatalf("project file holds exactly the shared configuration:\n%s", data)
	}
	list, _ := s.List(root)
	if len(list) != 2 || list[0].Name != "Mine" || list[0].Shared || list[1].Name != "Team" || !list[1].Shared {
		t.Fatalf("order and sharing kept: %+v", list)
	}

	// Unshare it: the project file goes away, the configuration stays.
	list[1].Shared = false
	if err := s.Save(root, list); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, ".scarp")); !os.IsNotExist(err) {
		t.Fatalf("an empty .scarp/run.json was left behind: %v", err)
	}
	if list, _ := s.List(root); len(list) != 2 {
		t.Fatalf("configurations lost on unshare: %+v", list)
	}
}

// Projects are kept apart (monorepo sub-projects opened as their own projects included).
func TestProjectsKeepTheirOwnConfigurations(t *testing.T) {
	mono := t.TempDir()
	backend := filepath.Join(mono, "backend")
	_ = os.MkdirAll(backend, 0o755)
	s := NewService()
	if err := s.Save(mono, []RunConfig{{ID: "run-1", Name: "All", Command: "task up"}}); err != nil {
		t.Fatal(err)
	}
	if err := s.Save(backend, []RunConfig{{ID: "run-1", Name: "API", Command: "go run ."}}); err != nil {
		t.Fatal(err)
	}
	a, _ := s.List(mono)
	b, _ := s.List(backend)
	if len(a) != 1 || a[0].Name != "All" || len(b) != 1 || b[0].Name != "API" {
		t.Fatalf("mono %+v, backend %+v", a, b)
	}
}

// A run.json a teammate committed keeps working, and a configuration added to it later by
// someone else shows up after the local ones.
func TestExistingProjectFileIsReadAsShared(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, ".scarp", "run.json"),
		`{"version":1,"configurations":[{"id":"run-1","name":"Dev","command":"npm run dev","cwd":"","env":{},"envFile":""}]}`, 0o644)
	s := NewService()
	list, err := s.List(root)
	if err != nil || len(list) != 1 || !list[0].Shared {
		t.Fatalf("%+v %v", list, err)
	}
	list = append([]RunConfig{{ID: "run-2", Name: "Mine", Command: "ls"}}, list...)
	if err := s.Save(root, list); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(root, ".scarp", "run.json"),
		`{"version":1,"configurations":[{"id":"run-1","name":"Dev","command":"npm run dev"},{"id":"run-9","name":"Pulled","command":"x"}]}`, 0o644)
	list, _ = s.List(root)
	if len(list) != 3 || list[0].Name != "Mine" || list[1].Name != "Dev" || list[2].Name != "Pulled" {
		t.Fatalf("order: %+v", list)
	}
}
