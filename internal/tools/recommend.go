package tools

// Recommended tools: which languages a project (and its sub-projects, for
// monorepos) uses, and which managed tools for them are not installed yet.

import (
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
)

// ProjectLanguage is one language found in a project and the folders that use it.
type ProjectLanguage struct {
	Language string   `json:"language"`
	Folders  []string `json:"folders"` // relative to the project root; "." = the root
}

// Recommendation is a tool the project would benefit from that is not installed.
type Recommendation struct {
	Tool      ToolInfo `json:"tool"`
	Languages []string `json:"languages"` // project languages the tool serves
	Folders   []string `json:"folders"`   // where those languages were found
}

// markers maps a file in a folder to the languages it signals.
var languageMarkers = []struct {
	file  string
	langs []string
}{
	{"pyproject.toml", []string{"python"}},
	{"requirements.txt", []string{"python"}},
	{"setup.py", []string{"python"}},
	{"Pipfile", []string{"python"}},
	{"go.mod", []string{"go"}},
	{"Cargo.toml", []string{"rust"}},
	{"tsconfig.json", []string{"typescript"}},
	{"svelte.config.js", []string{"svelte"}},
	{"package.json", []string{"javascript"}},
}

var skipScanDirs = map[string]bool{
	"node_modules": true, ".git": true, "vendor": true, ".venv": true, "venv": true,
	"dist": true, "build": true, "target": true, "__pycache__": true, ".idea": true,
}

// scanDepth is how deep sub-projects are looked for (root = 0).
const scanDepth = 2

// DetectProjectLanguages finds languages by their project files in root and
// sub-folders up to two levels deep.
func DetectProjectLanguages(root string) []ProjectLanguage {
	found := map[string][]string{}
	var walk func(dir, rel string, depth int)
	walk = func(dir, rel string, depth int) {
		entries, err := os.ReadDir(dir)
		if err != nil {
			return
		}
		names := map[string]bool{}
		for _, e := range entries {
			names[e.Name()] = true
		}
		for _, m := range languageMarkers {
			if !names[m.file] {
				continue
			}
			for _, l := range m.langs {
				if !slices.Contains(found[l], rel) {
					found[l] = append(found[l], rel)
				}
			}
		}
		if depth >= scanDepth {
			return
		}
		for _, e := range entries {
			name := e.Name()
			if !e.IsDir() || skipScanDirs[name] || strings.HasPrefix(name, ".") {
				continue
			}
			walk(filepath.Join(dir, name), filepath.ToSlash(filepath.Join(rel, name)), depth+1)
		}
	}
	walk(root, ".", 0)

	out := make([]ProjectLanguage, 0, len(found))
	for l, folders := range found {
		sort.Strings(folders)
		out = append(out, ProjectLanguage{Language: l, Folders: folders})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Language < out[j].Language })
	return out
}

// ProjectRecommendations lists language servers and formatters for the
// project's languages that are not installed (managed or on PATH).
func (s *Service) ProjectRecommendations(root string) []Recommendation {
	if root == "" || strings.HasPrefix(root, "ssh://") {
		return []Recommendation{}
	}
	return recommend(DetectProjectLanguages(root), s.inspectTool)
}

func recommend(langs []ProjectLanguage, inspect func(toolSpec) ToolInfo) []Recommendation {
	byLang := map[string]ProjectLanguage{}
	for _, l := range langs {
		byLang[l.Language] = l
	}
	out := []Recommendation{}
	for _, sp := range catalog {
		if sp.category != "lsp" && sp.category != "formatter" {
			continue
		}
		var rec Recommendation
		for _, l := range sp.languages {
			if pl, ok := byLang[l]; ok {
				rec.Languages = append(rec.Languages, l)
				for _, f := range pl.Folders {
					if !slices.Contains(rec.Folders, f) {
						rec.Folders = append(rec.Folders, f)
					}
				}
			}
		}
		if len(rec.Languages) == 0 {
			continue
		}
		info := inspect(sp)
		if info.Installed || info.Installing {
			continue
		}
		sort.Strings(rec.Folders)
		rec.Tool = info
		out = append(out, rec)
	}
	return out
}
