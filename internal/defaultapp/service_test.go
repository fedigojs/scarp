package defaultapp

import (
	"encoding/xml"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// macOS only lets an app become the default for types it claims. An extension offered in
// Settings but missing from Info.plist makes "Make Default" fail (or silently do nothing).
func TestEveryOfferedExtensionIsClaimedInInfoPlist(t *testing.T) {
	for _, name := range []string{"Info.plist", "Info.dev.plist"} {
		claimed := plistExtensions(t, filepath.Join("..", "..", "build", "darwin", name))
		for _, k := range kinds {
			for _, ext := range k.Exts {
				if !claimed[ext] {
					t.Errorf("%s: .%s (%s) is offered in Settings but not claimed", name, ext, k.Label)
				}
			}
		}
	}
}

// plistExtensions reads every CFBundleTypeExtensions array of the plist.
func plistExtensions(t *testing.T, path string) map[string]bool {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	dec := xml.NewDecoder(strings.NewReader(string(raw)))
	dec.Strict = false
	out := map[string]bool{}
	lastKey, inExts, depth := "", false, 0
	for {
		tok, err := dec.Token()
		if err != nil {
			break
		}
		switch el := tok.(type) {
		case xml.StartElement:
			switch el.Name.Local {
			case "key":
				var k string
				if err := dec.DecodeElement(&k, &el); err != nil {
					t.Fatal(err)
				}
				lastKey = k
			case "array":
				if inExts {
					depth++
				} else if lastKey == "CFBundleTypeExtensions" {
					inExts, depth = true, 1
				}
			case "string":
				var v string
				if err := dec.DecodeElement(&v, &el); err != nil {
					t.Fatal(err)
				}
				if inExts {
					out[v] = true
				}
			}
		case xml.EndElement:
			if el.Name.Local == "array" && inExts {
				depth--
				if depth == 0 {
					inExts = false
				}
			}
		}
	}
	if len(out) == 0 {
		t.Fatalf("%s claims no extensions", path)
	}
	return out
}

type fakeOS struct {
	bundle   string
	types    map[string]string
	defaults map[string]string
	failFor  map[string]bool
	set      []string
}

func (f *fakeOS) supported() bool                 { return true }
func (f *fakeOS) appBundle() string               { return f.bundle }
func (f *fakeOS) typeForExt(ext string) string    { return f.types[ext] }
func (f *fakeOS) defaultAppFor(uti string) string { return f.defaults[uti] }
func (f *fakeOS) setDefault(uti string) error {
	if f.failFor[uti] {
		return errors.New("denied")
	}
	f.set = append(f.set, uti)
	f.defaults[uti] = f.bundle
	return nil
}

func newFake() *fakeOS {
	return &fakeOS{
		bundle: "/Applications/Scarp.app",
		types: map[string]string{
			"json": "public.json", "yaml": "public.yaml", "yml": "public.yaml",
			"txt": "public.plain-text", "md": "net.daringfireball.markdown",
		},
		defaults: map[string]string{
			"public.json":       "/System/Applications/TextEdit.app",
			"public.plain-text": "/System/Applications/TextEdit.app",
		},
		failFor: map[string]bool{},
	}
}

func statusOf(t *testing.T, st State, id string) KindStatus {
	t.Helper()
	for _, k := range st.Kinds {
		if k.ID == id {
			return k
		}
	}
	t.Fatalf("no kind %s", id)
	return KindStatus{}
}

// One failing kind must not stop the others, and the error must name it, so Settings can say
// what is still opened by another app.
func TestMakeDefaultTriesEveryKindAndNamesFailures(t *testing.T) {
	f := newFake()
	f.failFor["public.plain-text"] = true
	s := &Service{os: f}

	st, err := s.MakeDefault([]string{"text", "json", "yaml"})
	if err == nil || !strings.Contains(err.Error(), "Plain Text") || strings.Contains(err.Error(), "JSON") {
		t.Fatalf("err = %v", err)
	}
	if strings.Join(f.set, ",") != "public.json,public.yaml" {
		t.Fatalf("set = %v (.yaml and .yml are one type, set once)", f.set)
	}
	if !statusOf(t, st, "json").IsScarp || statusOf(t, st, "text").IsScarp {
		t.Fatalf("state after: json %+v, text %+v", statusOf(t, st, "json"), statusOf(t, st, "text"))
	}
	if got := statusOf(t, st, "text").App; got != "TextEdit" {
		t.Fatalf("text app = %q", got)
	}
}

// A dev binary outside an .app bundle cannot be registered: macOS would get a path it can't
// launch documents with. Refuse instead of reporting success.
func TestMakeDefaultRefusedOutsideAppBundle(t *testing.T) {
	f := newFake()
	f.bundle = ""
	s := &Service{os: f}
	if _, err := s.MakeDefault([]string{"json"}); err == nil {
		t.Fatal("made default without an app bundle")
	}
	if len(f.set) != 0 {
		t.Fatalf("set = %v", f.set)
	}
	if st := s.GetState(); st.Reason == "" || statusOf(t, st, "json").IsScarp {
		t.Fatalf("state = %+v", st)
	}
}
