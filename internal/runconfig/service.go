// Package runconfig stores named Run Configurations per project: a shell command, a working
// directory, environment variables and an optional .env file. Scarp keeps them in its own
// settings folder, so nothing new shows up in the project's Git status; a configuration marked
// Shared lives in <project>/.scarp/run.json instead, for the team to commit.
package runconfig

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"scarp/internal/fsutil"
	"scarp/internal/pyenv"
)

// RunConfig is one named launch command.
type RunConfig struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Type is "" or "shell" for a free-form Command, "python" for a configuration whose
	// command line is built from Python (interpreter, script/module, parameters).
	Type    string            `json:"type,omitempty"`
	Command string            `json:"command"`
	Python  *PythonOptions    `json:"python,omitempty"`
	Cwd     string            `json:"cwd"`     // relative to the project root ("" = root)
	Env     map[string]string `json:"env"`     // extra environment variables
	EnvFile string            `json:"envFile"` // optional .env file, relative to the project root
	// Shared configurations are kept in the project's .scarp/run.json (never written to a file:
	// where a configuration is read from says whether it is shared).
	Shared bool `json:"shared,omitempty"`
}

// ResolvedRun is what the terminal needs to start a configuration.
type ResolvedRun struct {
	Name    string            `json:"name"`
	Command string            `json:"command"`
	Cwd     string            `json:"cwd"` // absolute
	Env     map[string]string `json:"env"`
}

type fileFormat struct {
	Version        int         `json:"version"`
	Configurations []RunConfig `json:"configurations"`
}

// Service is exposed to the frontend as RunConfigService.
type Service struct {
	mu sync.Mutex // one Save at a time: it writes two files
}

// NewService creates the Run Configurations service.
func NewService() *Service { return &Service{} }

func configPath(root string) (string, error) {
	root = strings.TrimSpace(root)
	if root == "" || strings.Contains(root, "://") {
		return "", errors.New("run configurations are only supported for local projects")
	}
	return filepath.Join(root, ".scarp", "run.json"), nil
}

// List returns the project's Run Configurations, the shared ones (from .scarp/run.json) marked,
// in the order they were last saved. Empty when none are defined.
func (s *Service) List(root string) ([]RunConfig, error) {
	p, err := configPath(root)
	if err != nil {
		return []RunConfig{}, nil
	}
	shared, err := readConfigFile(p)
	if err != nil {
		return nil, err
	}
	local := localFile{}
	if lp := localPath(root); lp != "" {
		if data, err := os.ReadFile(lp); err == nil {
			if err := json.Unmarshal(data, &local); err != nil {
				return nil, fmt.Errorf("parse %s: %w", lp, err)
			}
		} else if !os.IsNotExist(err) {
			return nil, err
		}
	}
	out := make([]RunConfig, 0, len(shared.Configurations)+len(local.Configurations))
	ids := map[string]bool{}
	for _, c := range shared.Configurations {
		c.Shared = true
		ids[c.ID] = true
		out = append(out, c)
	}
	for _, c := range local.Configurations {
		if ids[c.ID] {
			continue // the shared copy wins (both files edited by hand)
		}
		c.Shared = false
		out = append(out, c)
	}
	if len(local.Order) > 0 {
		pos := map[string]int{}
		for i, id := range local.Order {
			pos[id] = i
		}
		sort.SliceStable(out, func(i, j int) bool { return orderOf(pos, out[i].ID) < orderOf(pos, out[j].ID) })
	}
	return out, nil
}

func orderOf(pos map[string]int, id string) int {
	if i, ok := pos[id]; ok {
		return i
	}
	return len(pos) // not saved here yet (added to run.json by someone else): last
}

func readConfigFile(p string) (fileFormat, error) {
	f := fileFormat{}
	data, err := os.ReadFile(p)
	if err != nil {
		if os.IsNotExist(err) {
			return f, nil
		}
		return f, err
	}
	if err := json.Unmarshal(data, &f); err != nil {
		return f, fmt.Errorf("parse %s: %w", p, err)
	}
	return f, nil
}

// localFile is a project's own configurations in Scarp's settings folder, plus the order of
// all its configurations (shared ones included) as the dialog last saved them.
type localFile struct {
	Version        int         `json:"version"`
	Root           string      `json:"root"`
	Order          []string    `json:"order,omitempty"`
	Configurations []RunConfig `json:"configurations"`
}

// localPath is where Scarp keeps a project's own configurations ("" without a settings folder).
func localPath(root string) string {
	dir, err := os.UserConfigDir()
	if err != nil || dir == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(filepath.Clean(root)))
	return filepath.Join(dir, "scarp", "runconfigs", hex.EncodeToString(sum[:8])+".json")
}

// Save replaces the project's Run Configurations: shared ones go to .scarp/run.json, the rest
// to Scarp's settings folder. When none is shared any more, the project file is removed.
func (s *Service) Save(root string, configs []RunConfig) error {
	p, err := configPath(root)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	seen := map[string]bool{}
	clean := make([]RunConfig, 0, len(configs))
	for i, c := range configs {
		c.Name = strings.TrimSpace(c.Name)
		c.Command = strings.TrimSpace(c.Command)
		c.Cwd = strings.TrimSpace(c.Cwd)
		c.EnvFile = strings.TrimSpace(c.EnvFile)
		switch c.Type {
		case "", TypeShell:
			c.Type, c.Python = "", nil
			if c.Name == "" || c.Command == "" {
				return fmt.Errorf("configuration #%d needs a name and a command", i+1)
			}
		case TypePython:
			c.Command = ""
			if c.Name == "" {
				return fmt.Errorf("configuration #%d needs a name", i+1)
			}
			if c.Python != nil {
				p := *c.Python
				p.Interpreter = strings.TrimSpace(p.Interpreter)
				p.Script = strings.TrimSpace(p.Script)
				p.Module = strings.TrimSpace(p.Module)
				p.Args = strings.TrimSpace(p.Args)
				c.Python = &p
			}
			if err := validatePython(root, c); err != nil {
				return fmt.Errorf("%s: %w", c.Name, err)
			}
		default:
			return fmt.Errorf("%s: unknown configuration type %q", c.Name, c.Type)
		}
		if c.ID == "" || seen[c.ID] {
			c.ID = fmt.Sprintf("run-%d", i+1)
			for seen[c.ID] {
				c.ID += "x"
			}
		}
		seen[c.ID] = true
		if _, err := insideRoot(root, c.Cwd); err != nil {
			return fmt.Errorf("%s: working directory: %w", c.Name, err)
		}
		if c.Env == nil {
			c.Env = map[string]string{}
		}
		clean = append(clean, c)
	}
	var shared, local []RunConfig
	order := make([]string, 0, len(clean))
	for _, c := range clean {
		order = append(order, c.ID)
		isShared := c.Shared
		c.Shared = false
		if isShared {
			shared = append(shared, c)
		} else {
			local = append(local, c)
		}
	}
	lp := localPath(root)
	if lp == "" && len(local) > 0 {
		return errors.New("no settings folder to keep run configurations in: mark them Shared")
	}
	if lp != "" {
		if local == nil {
			local = []RunConfig{}
		}
		data, err := json.MarshalIndent(localFile{Version: 1, Root: filepath.Clean(root), Order: order, Configurations: local}, "", "  ")
		if err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(lp), 0o700); err != nil {
			return err
		}
		if err := fsutil.WriteFileAtomic(lp, append(data, '\n'), 0o600); err != nil {
			return err
		}
	}
	if len(shared) == 0 {
		// Nothing shared: the project keeps no file of ours (it was moved to Scarp's folder).
		if err := os.Remove(p); err != nil && !os.IsNotExist(err) {
			return err
		}
		_ = os.Remove(filepath.Dir(p)) // only if .scarp is now empty
		return nil
	}
	data, err := json.MarshalIndent(fileFormat{Version: 1, Configurations: shared}, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	return fsutil.WriteFileAtomic(p, append(data, '\n'), 0o644)
}

// Resolve prepares configuration id for launching: absolute cwd, the command line and merged
// env (.env file values first, explicit env entries override them).
func (s *Service) Resolve(root string, id string) (*ResolvedRun, error) {
	c, err := s.find(root, id)
	if err != nil {
		return nil, err
	}
	r, _, err := resolve(root, *c)
	return r, err
}

func (s *Service) find(root, id string) (*RunConfig, error) {
	configs, err := s.List(root)
	if err != nil {
		return nil, err
	}
	for i := range configs {
		if configs[i].ID == id {
			return &configs[i], nil
		}
	}
	return nil, fmt.Errorf("run configuration %q not found", id)
}

// resolve builds the run of c. The interpreter is returned for Python configurations.
func resolve(root string, c RunConfig) (*ResolvedRun, string, error) {
	cwd, err := insideRoot(root, c.Cwd)
	if err != nil {
		return nil, "", err
	}
	if fi, err := os.Stat(cwd); err != nil || !fi.IsDir() {
		return nil, "", fmt.Errorf("working directory not found: %s", c.Cwd)
	}
	command, interpreter := c.Command, ""
	env := map[string]string{}
	if c.isPython() {
		var pyEnv map[string]string
		command, interpreter, pyEnv, err = pythonCommand(root, cwd, c)
		if err != nil {
			return nil, interpreter, err
		}
		for k, v := range pyEnv {
			env[k] = v
		}
	}
	if c.EnvFile != "" {
		envPath, err := insideRoot(root, c.EnvFile)
		if err != nil {
			return nil, interpreter, fmt.Errorf("env file: %w", err)
		}
		fileEnv, err := ParseEnvFile(envPath)
		if err != nil {
			return nil, interpreter, err
		}
		for k, v := range fileEnv {
			env[k] = v
		}
	}
	for k, v := range c.Env {
		env[k] = v
	}
	return &ResolvedRun{Name: c.Name, Command: command, Cwd: cwd, Env: env}, interpreter, nil
}

// Preview shows what an unsaved configuration would run, for the dialog.
func (s *Service) Preview(root string, c RunConfig) Preview {
	if _, err := configPath(root); err != nil {
		return Preview{Error: err.Error()}
	}
	r, interpreter, err := resolve(root, c)
	if err != nil {
		return Preview{Interpreter: interpreter, Error: err.Error()}
	}
	return Preview{Command: r.Command, Interpreter: interpreter}
}

// PythonInterpreters lists interpreters for a configuration running in cwd (relative to
// root), nearest virtualenv first.
func (s *Service) PythonInterpreters(root string, cwd string) []pyenv.Interpreter {
	if _, err := configPath(root); err != nil {
		return []pyenv.Interpreter{}
	}
	start, err := insideRoot(root, cwd)
	if err != nil {
		start = root
	}
	out := pyenv.Detect(start, root)
	if out == nil {
		out = []pyenv.Interpreter{}
	}
	return out
}

// ConvertToPython returns configuration id rewritten as a Python configuration, unsaved, so
// the dialog can show it for review. ok is false when the command is not a plain Python run.
func (s *Service) ConvertToPython(root string, id string) (*RunConfig, bool, error) {
	c, err := s.find(root, id)
	if err != nil {
		return nil, false, err
	}
	out, ok := ToPython(root, *c)
	return &out, ok, nil
}

// ExplainFailure looks at the end of a failed run's output for a known cause.
func (s *Service) ExplainFailure(root string, id string, output string) *Hint {
	c, err := s.find(root, id)
	if err != nil {
		return nil
	}
	return Explain(*c, output)
}

// insideRoot resolves rel against root and refuses paths that escape the project.
func insideRoot(root string, rel string) (string, error) {
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return "", err
	}
	target := filepath.Join(absRoot, filepath.FromSlash(rel))
	r, err := filepath.Rel(absRoot, target)
	if err != nil || r == ".." || strings.HasPrefix(r, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("%q is outside the project", rel)
	}
	return target, nil
}

// ParseEnvFile reads KEY=VALUE lines (dotenv syntax: comments, `export` prefix, single/double
// quotes, \n escapes in double quotes).
func ParseEnvFile(path string) (map[string]string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("open env file: %w", err)
	}
	defer f.Close()
	out := map[string]string{}
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		line = strings.TrimPrefix(line, "export ")
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		k = strings.TrimSpace(k)
		v = strings.TrimSpace(v)
		switch {
		case len(v) >= 2 && v[0] == '"' && v[len(v)-1] == '"':
			v = strings.NewReplacer(`\n`, "\n", `\"`, `"`, `\\`, `\`).Replace(v[1 : len(v)-1])
		case len(v) >= 2 && v[0] == '\'' && v[len(v)-1] == '\'':
			v = v[1 : len(v)-1]
		default:
			if i := strings.Index(v, " #"); i >= 0 {
				v = strings.TrimSpace(v[:i])
			}
		}
		if k != "" {
			out[k] = v
		}
	}
	return out, sc.Err()
}
