package trust

import (
	"os"
	"path/filepath"
	"testing"
)

func TestTrustPersistsAndIsInherited(t *testing.T) {
	cfg := filepath.Join(t.TempDir(), "trust.json")
	parent := t.TempDir()
	child := filepath.Join(parent, "proj")
	_ = os.Mkdir(child, 0o755)
	sibling := parent + "-other"

	s := NewWithPath(cfg)
	if s.IsTrusted(child) {
		t.Fatal("new project must start untrusted")
	}
	if err := s.SetTrusted(parent, true); err != nil {
		t.Fatal(err)
	}
	if !s.IsTrusted(child) || !s.IsTrusted(parent) {
		t.Fatal("trust must be inherited by subfolders")
	}
	if s.IsTrusted(sibling) {
		t.Fatal("a folder sharing only a name prefix must not inherit trust")
	}

	reloaded := NewWithPath(cfg)
	if !reloaded.IsTrusted(child) {
		t.Fatal("trust must persist across restarts")
	}
	_ = reloaded.SetTrusted(parent, false)
	if reloaded.IsTrusted(child) {
		t.Fatal("revoking trust failed")
	}
}

func TestRemoteRoots(t *testing.T) {
	s := NewWithPath("")
	_ = s.SetTrusted("ssh://prod/srv/app/", true)
	if !s.IsTrusted("ssh://prod/srv/app") || !s.IsTrusted("ssh://prod/srv/app/sub") {
		t.Fatal("remote trust failed")
	}
	if s.IsTrusted("ssh://prod/srv/application") {
		t.Fatal("prefix confusion on remote roots")
	}
}
