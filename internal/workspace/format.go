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

	"scarp/internal/tools"
	"scarp/internal/trust"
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

	// Formatters run from the file's folder and prefer the nearest sub-project's own tools, so a
	// monorepo package (apps/web/node_modules, backend/.venv) is formatted with its own version
	// and config.
	fileDir := ""
	if filePath != "" && !strings.HasPrefix(filePath, "ssh://") && filepath.IsAbs(filePath) {
		fileDir = filepath.Dir(filePath)
	}
	runStdinFormatter := func(workspaceRoot, content string, cands []formatterCandidate, hint string) (*FormatResult, error) {
		return runStdinFormatterIn(workspaceRoot, fileDir, content, cands, hint)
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
		// The full path lets ruff/black find the sub-project's pyproject.toml.
		fname := filePath
		if fileDir == "" {
			fname = "stdin.py"
		}
		return runStdinFormatter(workspaceRoot, content, []formatterCandidate{
			{name: "ruff", bin: "ruff", args: []string{"format", "--stdin-filename", fname, "-"}},
			{name: "black", bin: "black", args: []string{"--quiet", "--stdin-filename", fname, "-"}},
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

func runStdinFormatterIn(workspaceRoot, fileDir, content string, candidates []formatterCandidate, installHint string) (*FormatResult, error) {
	env := formatterEnv()
	for _, cand := range candidates {
		binPath := resolveFormatterBin(workspaceRoot, fileDir, cand.bin, env)
		if binPath == "" {
			continue
		}
		ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
		cmd := exec.CommandContext(ctx, binPath, cand.args...)
		cmd.Env = env
		for _, dir := range []string{fileDir, workspaceRoot} {
			if dir == "" || strings.HasPrefix(dir, "ssh://") {
				continue
			}
			if st, err := os.Stat(dir); err == nil && st.IsDir() {
				cmd.Dir = dir
				break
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

func resolveFormatterBin(workspaceRoot string, fileDir string, bin string, env []string) string {
	// Prefer project-local node_modules/.bin or .venv/bin if present — but only in trusted
	// projects: those binaries are code shipped by the repository (Workspace Trust). The
	// nearest one wins: from the file's folder up to the project root (monorepo packages).
	if workspaceRoot != "" && !strings.HasPrefix(workspaceRoot, "ssh://") && trust.Shared().IsTrusted(workspaceRoot) {
		var localChecks []string
		for _, dir := range dirsUpTo(fileDir, workspaceRoot) {
			localChecks = append(localChecks,
				filepath.Join(dir, "node_modules", ".bin", bin),
				filepath.Join(dir, ".venv", "bin", bin),
				filepath.Join(dir, "venv", "bin", bin),
			)
		}
		localChecks = append(localChecks, filepath.Join(workspaceRoot, "frontend", "node_modules", ".bin", bin))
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

// dirsUpTo lists dir and its parents up to root (inclusive), nearest first. A dir outside root
// (or empty) yields just root.
func dirsUpTo(dir, root string) []string {
	root = filepath.Clean(root)
	rel, err := filepath.Rel(root, filepath.Clean(dir))
	if dir == "" || err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return []string{root}
	}
	var out []string
	for d := filepath.Clean(dir); ; d = filepath.Dir(d) {
		out = append(out, d)
		if d == root || d == filepath.Dir(d) {
			break
		}
	}
	return out
}

func formatterEnv() []string {
	return tools.AugmentedEnv()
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
