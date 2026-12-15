package testrunner

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"scarp/internal/fsutil"
)

// TestCommand is a user-defined test command for a sub-project Scarp has no adapter for
// (make test, mix test, dotnet test…). It shows as one node in the test tree and is run whole.
// Stored in <project>/.scarp/tests.json so a team can commit it.
type TestCommand struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Dir     string `json:"dir"` // relative to the project root ("" = root)
	Command string `json:"command"`
}

type testCommandsFile struct {
	Version  int           `json:"version"`
	Commands []TestCommand `json:"commands"`
}

func testCommandsPath(root string) (string, error) {
	root = strings.TrimSpace(root)
	if root == "" || strings.Contains(root, "://") {
		return "", errors.New("test commands are only supported for local projects")
	}
	return filepath.Join(root, ".scarp", "tests.json"), nil
}

// ListTestCommands returns the project's user-defined test commands.
func (s *Service) ListTestCommands(root string) ([]TestCommand, error) {
	p, err := testCommandsPath(root)
	if err != nil {
		return []TestCommand{}, nil
	}
	data, err := os.ReadFile(p)
	if err != nil {
		if os.IsNotExist(err) {
			return []TestCommand{}, nil
		}
		return nil, err
	}
	var f testCommandsFile
	if err := json.Unmarshal(data, &f); err != nil {
		return nil, fmt.Errorf("parse %s: %w", p, err)
	}
	if f.Commands == nil {
		f.Commands = []TestCommand{}
	}
	return f.Commands, nil
}

// SaveTestCommands replaces the project's user-defined test commands.
func (s *Service) SaveTestCommands(root string, cmds []TestCommand) error {
	p, err := testCommandsPath(root)
	if err != nil {
		return err
	}
	seen := map[string]bool{}
	clean := make([]TestCommand, 0, len(cmds))
	for i, c := range cmds {
		c.Name = strings.TrimSpace(c.Name)
		c.Command = strings.TrimSpace(c.Command)
		c.Dir = strings.Trim(strings.TrimSpace(filepath.ToSlash(c.Dir)), "/")
		if c.Dir == "." {
			c.Dir = ""
		}
		if c.Name == "" || c.Command == "" {
			return fmt.Errorf("test command #%d needs a name and a command", i+1)
		}
		if _, err := customProject(root, c); err != nil {
			return fmt.Errorf("%s: %w", c.Name, err)
		}
		if c.ID == "" || seen[c.ID] || strings.ContainsAny(c.ID, ":/") {
			c.ID = fmt.Sprintf("cmd-%d", i+1)
			for seen[c.ID] {
				c.ID += "x"
			}
		}
		seen[c.ID] = true
		clean = append(clean, c)
	}
	data, err := json.MarshalIndent(testCommandsFile{Version: 1, Commands: clean}, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	return fsutil.WriteFileAtomic(p, append(data, '\n'), 0o644)
}

// customProject is the tree node of a user-defined test command; its folder must stay inside
// the project (tests.json is committed and may come from someone else).
func customProject(root string, c TestCommand) (TestProject, error) {
	root = filepath.Clean(root)
	dir := filepath.Join(root, filepath.FromSlash(c.Dir))
	if filepath.IsAbs(c.Dir) || !within(dir, root) {
		return TestProject{}, fmt.Errorf("folder %q is outside the project", c.Dir)
	}
	st, err := os.Stat(dir)
	if err != nil || !st.IsDir() {
		return TestProject{}, fmt.Errorf("folder %q does not exist", c.Dir)
	}
	return TestProject{
		ID:      KindCustom + ":" + c.ID,
		Kind:    KindCustom,
		Dir:     dir,
		RelDir:  relDir(root, dir),
		Name:    c.Name,
		Runner:  "custom",
		Command: c.Command,
	}, nil
}
