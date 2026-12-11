package workspace

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// FormatResult holds formatted text and which formatter produced it.
type FormatResult struct {
	Content   string `json:"content"`
	Formatter string `json:"formatter"`
	Changed   bool   `json:"changed"`
}

// FormatContent formats source code using the best available formatter for language:
// - JSON: built-in Go json.Indent (zero external dependencies)
// - Go: goimports -> gofmt
// - Python: ruff format -> black
// - JS/TS/JSX/TSX/CSS/HTML/YAML/Markdown/Svelte: project-local or global prettier
// - Rust: rustfmt
func (s *Service) FormatContent(workspaceRoot string, filePath string, language string, content string) (*FormatResult, error) {
	lang := strings.ToLower(strings.TrimSpace(language))
	if lang == "" || lang == "plaintext" {
		lang = DetectLanguage(filePath)
	}

	switch lang {
	case "json":
		return formatJSON(content)
	case "go":
		return runStdinFormatter(workspaceRoot, content, []formatterCandidate{
			{name: "goimports", bin: "goimports", args: []string{}},
			{name: "gofmt", bin: "gofmt", args: []string{}},
		}, "Install Go toolchain (gofmt)")
	case "python":
		fname := filepath.Base(filePath)
		if fname == "" || fname == "." {
			fname = "stdin.py"
		}
		return runStdinFormatter(workspaceRoot, content, []formatterCandidate{
			{name: "ruff", bin: "ruff", args: []string{"format", "--stdin-filename", fname, "-"}},
			{name: "black", bin: "black", args: []string{"--quiet", "-"}},
		}, "Install ruff (`brew install ruff`) or black (`pip install black`)")
	case "rust":
		return runStdinFormatter(workspaceRoot, content, []formatterCandidate{
			{name: "rustfmt", bin: "rustfmt", args: []string{"--emit", "stdout"}},
		}, "Install rustfmt (`rustup component add rustfmt`)")
	case "typescript", "tsx", "javascript", "jsx", "css", "html", "yaml", "markdown", "svelte":
		fname := filePath
		if fname == "" || strings.HasPrefix(fname, "ssh://") {
			fname = "file." + extForPrettier(lang)
		}
		return runStdinFormatter(workspaceRoot, content, []formatterCandidate{
			{name: "prettier", bin: "prettier", args: []string{"--stdin-filepath", fname}},
		}, "Install prettier (`npm i -g prettier`)")
	default:
		return nil, fmt.Errorf("no formatter configured for %s", lang)
	}
}

func formatJSON(content string) (*FormatResult, error) {
	var buf bytes.Buffer
	if err := json.Indent(&buf, []byte(content), "", "  "); err != nil {
		return nil, fmt.Errorf("invalid JSON: %w", err)
	}
	formatted := buf.String() + "\n"
	return &FormatResult{
		Content:   formatted,
		Formatter: "json",
		Changed:   formatted != content,
	}, nil
}

type formatterCandidate struct {
	name string
	bin  string
	args []string
}

func runStdinFormatter(workspaceRoot string, content string, candidates []formatterCandidate, installHint string) (*FormatResult, error) {
	env := formatterEnv()
	for _, cand := range candidates {
		binPath := resolveFormatterBin(workspaceRoot, cand.bin, env)
		if binPath == "" {
			continue
		}
		ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
		cmd := exec.CommandContext(ctx, binPath, cand.args...)
		cmd.Env = env
		if workspaceRoot != "" && !strings.HasPrefix(workspaceRoot, "ssh://") {
			if st, err := os.Stat(workspaceRoot); err == nil && st.IsDir() {
				cmd.Dir = workspaceRoot
			}
		}
		cmd.Stdin = strings.NewReader(content)
		var stdout, stderr bytes.Buffer
		cmd.Stdout = &stdout
		cmd.Stderr = &stderr
		err := cmd.Run()
		cancel()
		if err != nil {
			msg := strings.TrimSpace(stderr.String())
			if msg == "" {
				msg = err.Error()
			}
			return nil, fmt.Errorf("%s failed: %s", cand.name, msg)
		}
		out := stdout.String()
		return &FormatResult{
			Content:   out,
			Formatter: cand.name,
			Changed:   out != content,
		}, nil
	}
	return nil, errors.New("formatter not installed — " + installHint)
}

func resolveFormatterBin(workspaceRoot string, bin string, env []string) string {
	// Prefer project-local node_modules/.bin or .venv/bin if present.
	if workspaceRoot != "" && !strings.HasPrefix(workspaceRoot, "ssh://") {
		localChecks := []string{
			filepath.Join(workspaceRoot, "node_modules", ".bin", bin),
			filepath.Join(workspaceRoot, "frontend", "node_modules", ".bin", bin),
			filepath.Join(workspaceRoot, ".venv", "bin", bin),
			filepath.Join(workspaceRoot, "venv", "bin", bin),
		}
		for _, p := range localChecks {
			if st, err := os.Stat(p); err == nil && !st.IsDir() {
				return p
			}
		}
	}

	var pathVal string
	for _, kv := range env {
		if strings.HasPrefix(kv, "PATH=") {
			pathVal = strings.TrimPrefix(kv, "PATH=")
			break
		}
	}
	for _, dir := range filepath.SplitList(pathVal) {
		if dir == "" {
			continue
		}
		full := filepath.Join(dir, bin)
		if st, err := os.Stat(full); err == nil && !st.IsDir() && (st.Mode()&0o111) != 0 {
			return full
		}
	}
	return ""
}

func formatterEnv() []string {
	env := os.Environ()
	home, _ := os.UserHomeDir()
	extra := strings.Join([]string{
		"/opt/homebrew/bin",
		"/usr/local/bin",
		filepath.Join(home, "go", "bin"),
		filepath.Join(home, ".cargo", "bin"),
		filepath.Join(home, ".local", "bin"),
		filepath.Join(home, ".npm-global", "bin"),
	}, ":")
	for i, kv := range env {
		if strings.HasPrefix(kv, "PATH=") {
			env[i] = kv + ":" + extra
			return env
		}
	}
	return append(env, "PATH="+extra)
}

func extForPrettier(lang string) string {
	switch lang {
	case "typescript":
		return "ts"
	case "tsx":
		return "tsx"
	case "javascript":
		return "js"
	case "jsx":
		return "jsx"
	case "css":
		return "css"
	case "html":
		return "html"
	case "yaml":
		return "yaml"
	case "markdown":
		return "md"
	case "svelte":
		return "svelte"
	default:
		return "txt"
	}
}
