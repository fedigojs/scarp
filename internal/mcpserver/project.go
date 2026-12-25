package mcpserver

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
)

// target is the open project a request is about and the repository in it.
type target struct {
	project string
	repo    string
	others  []string // other repositories of the project, when none was asked for
	note    string   // why this project, when it is not the one asked for
}

func (t target) header() string {
	h := "Project: " + t.project
	if t.repo != t.project {
		h += "\nRepository: " + t.repo
	}
	if len(t.others) > 0 {
		h += "\nOther repositories in it (pass one as project): " + strings.Join(t.others, ", ")
	}
	if t.note != "" {
		h += "\nNote: " + t.note
	}
	return h
}

// realPath resolves links, so that /tmp and /private/tmp are one folder.
func realPath(p string) string {
	if r, err := filepath.EvalSymlinks(p); err == nil {
		return r
	}
	return filepath.Clean(p)
}

func inside(root, path string) bool {
	rel, err := filepath.Rel(root, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// resolve finds the open project that want (a folder in it, or its name) is about. Folders
// outside the open projects are refused: a client sees only what the user has open. With
// allowActive the project in front answers instead.
func (s *Service) resolve(want string, allowActive bool) (target, string, error) {
	roots, active := s.deps.Open()
	if len(roots) == 0 {
		return target{}, codeNotOpen, errors.New("no project is open in Scarp")
	}
	if filepath.IsAbs(want) {
		path := realPath(want)
		best := ""
		for _, r := range roots {
			if inside(realPath(r), path) && len(r) > len(best) {
				best = r
			}
		}
		if best != "" {
			return s.targetIn(best, path), "", nil
		}
	} else if want != "" {
		var named []string
		for _, r := range roots {
			if strings.EqualFold(filepath.Base(r), want) {
				named = append(named, r)
			}
		}
		if len(named) == 1 {
			return s.targetIn(named[0], realPath(named[0])), "", nil
		}
		if len(named) > 1 {
			return target{}, codeError, errors.New("several open projects have that name, pass the folder: " + strings.Join(named, ", "))
		}
	}
	if allowActive && active != "" {
		t := s.targetIn(active, realPath(active))
		t.note = "this is the project in front in Scarp; " + want + " is not open there. Open projects: " + strings.Join(roots, ", ")
		return t, "", nil
	}
	return target{}, codeNotOpen, errors.New(want + " is not open in Scarp. Open projects: " + strings.Join(roots, ", "))
}

// targetIn picks the repository: the closest one around path inside the project, else the one
// the project's Git tools work on. A monorepo can hold several.
func (s *Service) targetIn(root, path string) target {
	t := target{project: root, repo: root}
	real := realPath(root)
	if path != real {
		for dir := path; inside(real, dir); dir = filepath.Dir(dir) {
			if _, err := os.Stat(filepath.Join(dir, ".git")); err == nil {
				t.repo = dir
				if dir == real {
					t.repo = root
				}
				return t
			}
			if dir == real {
				break
			}
		}
	}
	if repos := s.deps.Repos(root); len(repos) > 0 {
		t.repo, t.others = repos[0], repos[1:]
	}
	return t
}
