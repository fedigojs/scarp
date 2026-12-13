package appearance

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func write(t *testing.T, path, data string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}
}

const svg = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24"><path d="M1 1h22"/></svg>`

// A pack downloaded from the internet must not be able to pull other files
// (keys, settings) into the UI through its manifest.
func TestIconPackStaysInsideItsFolder(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "secret.svg"), svg)
	pack := filepath.Join(dir, "icons", "evil")
	write(t, filepath.Join(pack, "ok.svg"), svg)
	if err := os.Symlink(filepath.Join(dir, "secret.svg"), filepath.Join(pack, "link.svg")); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(pack, "manifest.json"), `{
		"name": "Evil", "icons": {
			"project": "ok.svg",
			"search": "../../secret.svg",
			"git": "/etc/passwd.svg",
			"run": "link.svg",
			"debug": "missing.svg"
		}}`)

	got := LoadIconPacks(filepath.Join(dir, "icons"))
	if len(got.Packs) != 1 {
		t.Fatalf("packs = %d, errors = %v", len(got.Packs), got.Errors)
	}
	icons := got.Packs[0].Icons
	if len(icons) != 1 || icons["project"] == "" {
		t.Fatalf("only the icon inside the folder may load, got %v", keys(icons))
	}
	if len(got.Errors) != 4 {
		t.Fatalf("want one error per rejected icon, got %v", got.Errors)
	}
}

func keys(m map[string]string) []string {
	out := []string{}
	for k := range m {
		out = append(out, k)
	}
	return out
}

func TestParseThemeReportsMistakes(t *testing.T) {
	cases := []struct {
		name, json, want string
	}{
		{"typo in key", `{"dark":{"bakground":"#000000","foreground":"#ffffff","accent":"#ff0000"}}`, `unknown field "bakground"`},
		{"bad color", `{"dark":{"background":"black","foreground":"#ffffff","accent":"#ff0000"}}`, `dark.background: "black" is not a #rrggbb color`},
		{"missing base", `{"light":{"background":"#ffffff"}}`, `light.foreground is required`},
		{"no variant", `{"name":"x"}`, `needs a "dark" or a "light" variant`},
		{"syntax error line", "{\n\"dark\": {\n\"background\": \"#000\",,\n}}", `line 3`},
		{"wrong type", `{"dark":{"colors":"red"}}`, `must be an object`},
	}
	for _, c := range cases {
		_, err := ParseTheme("x", []byte(c.json))
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: error = %v, want it to mention %q", c.name, err, c.want)
		}
	}

	th, err := ParseTheme("ocean", []byte(`{"extends":"nord","dark":{"accent":"#ABC"}}`))
	if err != nil {
		t.Fatalf("a partial variant is fine with extends: %v", err)
	}
	if th.Dark.Accent != "#aabbcc" || th.Name != "ocean" {
		t.Fatalf("got %+v", th)
	}
}

// Saving a theme must reach the frontend without a restart, including the
// first theme ever (the folder does not exist yet when watching starts).
func TestWatcherSeesNewThemeFolder(t *testing.T) {
	base := t.TempDir()
	fired := make(chan struct{}, 10)
	s := &Service{base: base, emit: func() { fired <- struct{}{} }}
	defer s.stop()
	s.ensureWatching()

	write(t, filepath.Join(base, "settings.json"), "{}") // unrelated: ignored
	write(t, filepath.Join(base, "themes", "a.json"), "{}")
	wait := func() {
		select {
		case <-fired:
		case <-time.After(3 * time.Second):
			t.Fatal("no change event")
		}
	}
	wait()
	write(t, filepath.Join(base, "themes", "b.json"), "{}")
	wait()
}
