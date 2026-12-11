package workspace

import (
	"os"
	"path/filepath"
	"testing"
)

func TestEditorConfigGlobs(t *testing.T) {
	cases := []struct {
		glob, path string
		want       bool
	}{
		{"*", "a/b/c.go", true},
		{"*.go", "cmd/main.go", true},
		{"*.go", "main.ts", false},
		{"*.{js,ts}", "src/x.ts", true},
		{"*.{js,ts}", "src/x.go", false},
		{"Makefile", "sub/Makefile", true},
		{"lib/**.js", "lib/a/b.js", true},
		{"/lib/*.js", "lib/a.js", true},
		{"/lib/*.js", "lib/a/b.js", false},
		{"file{1..3}.txt", "file2.txt", true},
		{"file{1..3}.txt", "file4.txt", false},
		{"[Mm]akefile", "makefile", true},
	}
	for _, c := range cases {
		re, err := editorConfigGlobToRegexp(c.glob)
		if err != nil {
			t.Fatalf("%s: %v", c.glob, err)
		}
		if got := re.MatchString(c.path); got != c.want {
			t.Errorf("glob %q path %q: got %v want %v (re %s)", c.glob, c.path, got, c.want, re)
		}
	}
}

func TestResolveEditorConfig(t *testing.T) {
	root := t.TempDir()
	_ = os.WriteFile(filepath.Join(root, ".editorconfig"), []byte(`root = true

[*]
indent_style = space
indent_size = 2
insert_final_newline = true
trim_trailing_whitespace = true

[*.go]
indent_style = tab
tab_width = 4

[Makefile]
indent_style = tab
`), 0o644)
	_ = os.MkdirAll(filepath.Join(root, "pkg"), 0o755)
	_ = os.WriteFile(filepath.Join(root, "pkg", ".editorconfig"), []byte("[*.md]\ntrim_trailing_whitespace = false\n"), 0o644)

	s := &Service{}
	goCfg, _ := s.ResolveEditorConfig(root, filepath.Join(root, "pkg", "x.go"))
	if goCfg.IndentStyle != "tab" || goCfg.TabWidth != 4 || !goCfg.Found {
		t.Fatalf("go: %+v", goCfg)
	}
	md, _ := s.ResolveEditorConfig(root, filepath.Join(root, "pkg", "README.md"))
	if md.TrimTrailingWhitespace == nil || *md.TrimTrailingWhitespace {
		t.Fatalf("closer .editorconfig must override: %+v", md)
	}
	if md.IndentSize != 2 || md.InsertFinalNewline == nil || !*md.InsertFinalNewline {
		t.Fatalf("md: %+v", md)
	}
	none, _ := s.ResolveEditorConfig(t.TempDir(), filepath.Join(t.TempDir(), "a.txt"))
	if none.Found {
		t.Fatal("no editorconfig expected")
	}
}
