package tools

// Project tools: which languages a project (and its sub-projects, for
// monorepos) uses, and which language servers, formatters and debuggers serve
// them, installed or not.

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

// ProjectTool is a tool for one or more of the project's languages, with its
// install status in Tool.
type ProjectTool struct {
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

// ProjectTools lists the language servers, formatters and debuggers for the
// project's languages, installed (managed or on PATH) or not.
func (s *Service) ProjectTools(root string) []ProjectTool {
	if root == "" || strings.HasPrefix(root, "ssh://") {
		return []ProjectTool{}
	}
	// No versions or pack sizes: only Settings shows them (from ListTools). Starting each
	// tool for its version and walking every pack's node_modules held up each project's open
	// by one to two seconds.
	return projectTools(DetectProjectLanguages(root), func(sp toolSpec) ToolInfo {
		return s.inspectTool(sp, false)
	})
}

func projectTools(langs []ProjectLanguage, inspect func(toolSpec) ToolInfo) []ProjectTool {
	byLang := map[string]ProjectLanguage{}
	for _, l := range langs {
		byLang[l.Language] = l
	}
	out := []ProjectTool{}
	for _, sp := range catalog {
		var pt ProjectTool
		for _, l := range sp.languages {
			if pl, ok := byLang[l]; ok {
				pt.Languages = append(pt.Languages, l)
				for _, f := range pl.Folders {
					if !slices.Contains(pt.Folders, f) {
						pt.Folders = append(pt.Folders, f)
					}
				}
			}
		}
		if len(pt.Languages) == 0 {
			continue
		}
		sort.Strings(pt.Folders)
		pt.Tool = inspect(sp)
		out = append(out, pt)
	}
	return out
}
