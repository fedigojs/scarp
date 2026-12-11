// Package runconfig stores named Run Configurations per project (like "Run/Debug
// Configurations" in other IDEs): a shell command, a working directory, environment variables
// and an optional .env file. They live in <project>/.scarp/run.json so a team can commit them.
package runconfig

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"scarp/internal/fsutil"
)

// RunConfig is one named launch command.
type RunConfig struct {
	ID      string            `json:"id"`
	Name    string            `json:"name"`
	Command string            `json:"command"`
	Cwd     string            `json:"cwd"`     // relative to the project root ("" = root)
	Env     map[string]string `json:"env"`     // extra environment variables
	EnvFile string            `json:"envFile"` // optional .env file, relative to the project root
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
type Service struct{}

// NewService creates the Run Configurations service.
func NewService() *Service { return &Service{} }

func configPath(root string) (string, error) {
	root = strings.TrimSpace(root)
	if root == "" || strings.Contains(root, "://") {
		return "", errors.New("run configurations are only supported for local projects")
	}
	return filepath.Join(root, ".scarp", "run.json"), nil
}

// List returns the project's Run Configurations (empty when none are defined).
func (s *Service) List(root string) ([]RunConfig, error) {
	p, err := configPath(root)
	if err != nil {
		return []RunConfig{}, nil
	}
	data, err := os.ReadFile(p)
	if err != nil {
		if os.IsNotExist(err) {
			return []RunConfig{}, nil
		}
		return nil, err
	}
	var f fileFormat
	if err := json.Unmarshal(data, &f); err != nil {
		return nil, fmt.Errorf("parse %s: %w", p, err)
	}
	if f.Configurations == nil {
		f.Configurations = []RunConfig{}
	}
	return f.Configurations, nil
}

// Save replaces the project's Run Configurations.
func (s *Service) Save(root string, configs []RunConfig) error {
	p, err := configPath(root)
	if err != nil {
		return err
	}
	seen := map[string]bool{}
	clean := make([]RunConfig, 0, len(configs))
	for i, c := range configs {
		c.Name = strings.TrimSpace(c.Name)
		c.Command = strings.TrimSpace(c.Command)
		c.Cwd = strings.TrimSpace(c.Cwd)
		c.EnvFile = strings.TrimSpace(c.EnvFile)
		if c.Name == "" || c.Command == "" {
			return fmt.Errorf("configuration #%d needs a name and a command", i+1)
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
	data, err := json.MarshalIndent(fileFormat{Version: 1, Configurations: clean}, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	return fsutil.WriteFileAtomic(p, append(data, '\n'), 0o644)
}

// Resolve prepares configuration id for launching: absolute cwd and merged env (.env file
// values first, explicit env entries override them).
func (s *Service) Resolve(root string, id string) (*ResolvedRun, error) {
	configs, err := s.List(root)
	if err != nil {
		return nil, err
	}
	for _, c := range configs {
		if c.ID != id {
			continue
		}
		cwd, err := insideRoot(root, c.Cwd)
		if err != nil {
			return nil, err
		}
		env := map[string]string{}
		if c.EnvFile != "" {
			envPath, err := insideRoot(root, c.EnvFile)
			if err != nil {
				return nil, fmt.Errorf("env file: %w", err)
			}
			fileEnv, err := ParseEnvFile(envPath)
			if err != nil {
				return nil, err
			}
			for k, v := range fileEnv {
				env[k] = v
			}
		}
		for k, v := range c.Env {
			env[k] = v
		}
		return &ResolvedRun{Name: c.Name, Command: c.Command, Cwd: cwd, Env: env}, nil
	}
	return nil, fmt.Errorf("run configuration %q not found", id)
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
