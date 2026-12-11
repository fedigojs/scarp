package runconfig

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSaveListResolve(t *testing.T) {
	root := t.TempDir()
	_ = os.MkdirAll(filepath.Join(root, "backend"), 0o755)
	_ = os.WriteFile(filepath.Join(root, ".env"), []byte("# c\nexport A=1\nB=\"x\\ny\"\nC='raw $x'\nD=plain # comment\n"), 0o644)
	s := NewService()
	if got, _ := s.List(root); len(got) != 0 {
		t.Fatalf("expected empty list, got %v", got)
	}
	err := s.Save(root, []RunConfig{{Name: "API", Command: "go run .", Cwd: "backend", EnvFile: ".env", Env: map[string]string{"A": "override"}}})
	if err != nil {
		t.Fatal(err)
	}
	list, err := s.List(root)
	if err != nil || len(list) != 1 || list[0].ID == "" {
		t.Fatalf("list: %v %v", list, err)
	}
	r, err := s.Resolve(root, list[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	if r.Cwd != filepath.Join(root, "backend") {
		t.Fatalf("cwd %s", r.Cwd)
	}
	want := map[string]string{"A": "override", "B": "x\ny", "C": "raw $x", "D": "plain"}
	for k, v := range want {
		if r.Env[k] != v {
			t.Errorf("env %s = %q, want %q", k, r.Env[k], v)
		}
	}
}

func TestSaveRejectsEscapingPaths(t *testing.T) {
	s := NewService()
	if err := s.Save(t.TempDir(), []RunConfig{{Name: "x", Command: "ls", Cwd: "../../etc"}}); err == nil {
		t.Fatal("cwd outside project must be rejected")
	}
	if err := s.Save(t.TempDir(), []RunConfig{{Name: "", Command: "ls"}}); err == nil {
		t.Fatal("empty name must be rejected")
	}
}
