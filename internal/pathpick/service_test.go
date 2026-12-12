package pathpick

import (
	"os"
	"path/filepath"
	"testing"
)

func newTestService(t *testing.T) (*Service, string, string) {
	t.Helper()
	base := t.TempDir()
	home := filepath.Join(base, "home")
	root := filepath.Join(home, "proj")
	for _, d := range []string{filepath.Join(root, "cmd", "api"), filepath.Join(home, ".ssh")} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(root, ".env"), []byte("A=1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return &Service{home: func() (string, error) { return home, nil }}, home, root
}

func TestFormat(t *testing.T) {
	s, home, root := newTestService(t)
	other := filepath.Join(filepath.Dir(home), "elsewhere", "app.db")
	cases := []struct {
		name string
		sel  string
		opts Options
		want string
	}{
		{"inside root", filepath.Join(root, "cmd", "api"), Options{Root: root}, "cmd/api"},
		{"root itself", root, Options{Root: root}, "."},
		{"dotfile in root", filepath.Join(root, ".env"), Options{Root: root}, ".env"},
		{"outside root stays absolute", other, Options{Root: root}, other},
		{"sibling with root prefix", root + "-old/x", Options{Root: root}, root + "-old/x"},
		{"no root: absolute", filepath.Join(root, ".env"), Options{}, filepath.Join(root, ".env")},
		{"home shortened", filepath.Join(home, ".ssh", "id_ed25519"), Options{Home: true}, "~/.ssh/id_ed25519"},
		{"root wins over home", filepath.Join(root, ".env"), Options{Root: root, Home: true}, ".env"},
		{"outside home", other, Options{Home: true}, other},
	}
	for _, c := range cases {
		if got := s.format(c.sel, c.opts); got != c.want {
			t.Errorf("%s: format(%q) = %q, want %q", c.name, c.sel, got, c.want)
		}
	}
}

func TestStartDir(t *testing.T) {
	s, home, root := newTestService(t)
	cases := []struct {
		name string
		opts Options
		want string
	}{
		{"relative dir value", Options{Value: "cmd/api", Root: root}, filepath.Join(root, "cmd", "api")},
		{"file value opens its folder", Options{Value: ".env", Root: root}, root},
		{"missing path climbs to parent", Options{Value: "cmd/nope/deeper", Root: root}, filepath.Join(root, "cmd")},
		{"empty value uses start dir", Options{StartDir: "~/.ssh", Root: root}, filepath.Join(home, ".ssh")},
		{"empty value, no start dir: root", Options{Root: root}, root},
		{"tilde value", Options{Value: "~/.ssh/id_rsa"}, filepath.Join(home, ".ssh")},
		{"relative value without root is ignored", Options{Value: "x/y"}, ""},
	}
	for _, c := range cases {
		if got := s.startDir(c.opts); got != c.want {
			t.Errorf("%s: startDir = %q, want %q", c.name, got, c.want)
		}
	}
}
