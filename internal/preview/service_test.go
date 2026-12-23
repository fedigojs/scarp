package preview

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"scarp/internal/tools"

	"github.com/xuri/excelize/v2"
)

type stubValidator struct {
	roots map[string]bool
}

func (v stubValidator) HasOpenWorkspace(root string) bool {
	if v.roots[root] {
		return true
	}
	if real, err := filepath.EvalSymlinks(root); err == nil && v.roots[real] {
		return true
	}
	return false
}

func TestEncodePlantUML(t *testing.T) {
	enc := encodePlantUML("@startuml\nAlice -> Bob: Hello\n@enduml")
	if len(enc) < 10 {
		t.Fatalf("expected non-empty encoded PlantUML string, got %q", enc)
	}
	for _, ch := range enc {
		if !strings.ContainsRune(pumlAlphabet, ch) {
			t.Fatalf("unexpected char %q in encoded PlantUML", ch)
		}
	}
}

func TestExpandLocalIncludes(t *testing.T) {
	dir := t.TempDir()
	inc := filepath.Join(dir, "common.puml")
	if err := os.WriteFile(inc, []byte("@startuml\nskinparam shadowing false\n@enduml\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	src := "@startuml\n!include common.puml\nA -> B\n@enduml"
	got := expandLocalIncludes(src, dir, 0)
	if !strings.Contains(got, "skinparam shadowing false") || strings.Contains(got, "!include common.puml") {
		t.Fatalf("unexpected expanded output:\n%s", got)
	}
}

func TestRenderPlantUMLLocalAndCache(t *testing.T) {
	svc := NewService(nil)
	st := svc.CheckPlantUMLStatus()
	if !st.LocalAvailable {
		t.Skip("local plantuml binary not installed")
	}

	dir := t.TempDir()
	pumlPath := filepath.Join(dir, "sample.puml")
	src := "@startuml\nAlice -> Bob : Ping\nBob --> Alice : Pong\n@enduml\n"
	if err := os.WriteFile(pumlPath, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}

	// Render in dark mode
	res, err := svc.RenderPlantUML(dir, pumlPath, src, true)
	if err != nil {
		t.Fatalf("RenderPlantUML error: %v", err)
	}
	if res.Error != "" || !strings.Contains(res.SVG, "<svg") || res.Engine != "local" {
		t.Fatalf("unexpected render result: engine=%s err=%q svgLen=%d", res.Engine, res.Error, len(res.SVG))
	}
	if res.Cached {
		t.Fatalf("expected first render not cached")
	}

	// Second call should hit cache instantly
	res2, err := svc.RenderPlantUML(dir, pumlPath, src, true)
	if err != nil {
		t.Fatalf("second RenderPlantUML error: %v", err)
	}
	if !res2.Cached || res2.SVG != res.SVG {
		t.Fatalf("expected cached identical SVG")
	}
}

func TestRenderStartDotViaGraphviz(t *testing.T) {
	svc := NewService(nil)
	if svc.CheckPlantUMLStatus().GraphvizPath == "" {
		t.Skip("local graphviz dot binary not installed")
	}
	dir := t.TempDir()
	dotPuml := filepath.Join(dir, "01-overview.puml")
	src := "@startdot 01-overview\ndigraph map {\n  layout=neato;\n  A -> B;\n}\n@enddot\n"
	res, err := svc.RenderPlantUML(dir, dotPuml, src, true)
	if err != nil {
		t.Fatalf("RenderPlantUML @startdot error: %v", err)
	}
	if res.Error != "" || res.Engine != "graphviz" || !strings.Contains(res.SVG, "<svg") || strings.Contains(res.SVG, "suppressed") {
		t.Fatalf("unexpected @startdot render result: engine=%s err=%q svgLen=%d", res.Engine, res.Error, len(res.SVG))
	}
}

func TestServeMediaHTTPSecurity(t *testing.T) {
	dir := t.TempDir()
	realDir, _ := filepath.EvalSymlinks(dir)
	imgPath := filepath.Join(dir, "pic.svg")
	if err := os.WriteFile(imgPath, []byte(`<svg xmlns="http://www.w3.org/2000/svg"></svg>`), 0o644); err != nil {
		t.Fatal(err)
	}

	svc := NewService(stubValidator{roots: map[string]bool{dir: true, realDir: true}})
	handler := MediaHandler(svc)

	// Valid request inside workspace
	req := httptest.NewRequest(http.MethodGet, "/__scarp_media__?root="+url.QueryEscape(dir)+"&path="+url.QueryEscape("pic.svg"), nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Header().Get("Content-Type"), "image/svg+xml") {
		t.Fatalf("expected 200 svg, got %d %q", rec.Code, rec.Header().Get("Content-Type"))
	}

	// Path traversal must be rejected
	reqBad := httptest.NewRequest(http.MethodGet, "/__scarp_media__?root="+url.QueryEscape(dir)+"&path="+url.QueryEscape("../../../etc/passwd"), nil)
	recBad := httptest.NewRecorder()
	handler.ServeHTTP(recBad, reqBad)
	if recBad.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for traversal, got %d", recBad.Code)
	}
}

type offlineValidator struct{}

func (offlineValidator) HasOpenWorkspace(string) bool { return true }

func TestOnlineRenderingIsOptIn(t *testing.T) {
	s := NewService(offlineValidator{})
	if s.onlineAllowed() {
		t.Fatal("online rendering must be disabled unless the user opts in")
	}
	if tools.FindBinary("plantuml") != "" {
		t.Skip("local plantuml installed; server fallback not exercised")
	}
	res, err := s.RenderPlantUML(t.TempDir(), "a.puml", "@startuml\nA -> B\n@enduml", false)
	if err != nil {
		t.Fatal(err)
	}
	if res.Engine == "server" || res.SVG != "" || res.Hint == "" {
		t.Fatalf("expected disabled-online result, got %+v", res)
	}
}

// looseValidator allows one file of the "Files" tab, like the workspace service.
type looseValidator struct {
	stubValidator
	file string
}

func (v looseValidator) ResolveLooseFile(root string, path string) (string, bool, error) {
	if root != "__files__" {
		return "", false, nil
	}
	if path != v.file {
		return "", true, errors.New("file was not opened in Scarp")
	}
	return path, true, nil
}

func TestReadSpreadsheetOnlyWhereAllowed(t *testing.T) {
	project, outside := t.TempDir(), t.TempDir()
	save := func(path string) string {
		f := excelize.NewFile()
		defer func() { _ = f.Close() }()
		if err := f.SetCellValue("Sheet1", "A1", "hello"); err != nil {
			t.Fatal(err)
		}
		if err := f.SaveAs(path); err != nil {
			t.Fatal(err)
		}
		return path
	}
	inside := save(filepath.Join(project, "in.xlsx"))
	opened := save(filepath.Join(outside, "opened.xlsx"))
	neighbour := save(filepath.Join(outside, "neighbour.xlsx"))
	link := filepath.Join(project, "link.xlsx")
	if err := os.Symlink(neighbour, link); err != nil {
		t.Skipf("no symlinks: %v", err)
	}

	svc := NewService(looseValidator{stubValidator{roots: map[string]bool{project: true}}, opened})
	for _, tc := range []struct {
		root, path string
		ok         bool
	}{
		{project, inside, true},
		{project, neighbour, false},
		{project, link, false},
		{outside, neighbour, false},
		{"__files__", opened, true},
		{"__files__", neighbour, false},
	} {
		got, err := svc.ReadSpreadsheet(tc.root, tc.path, "")
		if (err == nil) != tc.ok {
			t.Errorf("ReadSpreadsheet(%s, %s): %v, want ok=%v", tc.root, tc.path, err, tc.ok)
		}
		if tc.ok && err == nil && (len(got.Rows) != 1 || got.Rows[0][0] != "hello") {
			t.Errorf("rows = %q", got.Rows)
		}
	}
}
