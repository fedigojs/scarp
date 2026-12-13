package lsp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"scarp/internal/tools"
	"scarp/internal/trust"
)

// ProjectCheckResult holds structured project-wide compiler/linter diagnostics across Go, Python & TypeScript.
type ProjectCheckResult struct {
	WorkspaceRoot     string                  `json:"workspaceRoot"`
	CheckersRun       []string                `json:"checkersRun"`
	DiagnosticsByFile map[string][]Diagnostic `json:"diagnosticsByFile"`
	TotalErrors       int                     `json:"totalErrors"`
	TotalWarnings     int                     `json:"totalWarnings"`
	DurationMs        int64                   `json:"durationMs"`
	Summary           string                  `json:"summary"`
}

var (
	goDiagRe  = regexp.MustCompile(`^(.+?\.go):(\d+):(?:(\d+):)?\s*(.+)$`)
	tscDiagRe = regexp.MustCompile(`^(.+?)\((\d+),(\d+)\):\s+(error|warning)\s+(TS\d+):\s+(.+)$`)
)

// RunProjectDiagnostics runs static error checkers for Go, Python, and/or TypeScript across workspaceRoot.
// target may be "auto", "go", "python", or "typescript".
func (s *Service) RunProjectDiagnostics(workspaceRoot string, target string) (*ProjectCheckResult, error) {
	if workspaceRoot == "" || strings.HasPrefix(workspaceRoot, "ssh://") {
		return nil, errors.New("project error check requires a local workspace")
	}

	start := time.Now()
	target = strings.ToLower(strings.TrimSpace(target))
	if target == "" {
		target = "auto"
	}

	res := &ProjectCheckResult{
		WorkspaceRoot:     workspaceRoot,
		DiagnosticsByFile: make(map[string][]Diagnostic),
	}

	addDiag := func(filePath string, d Diagnostic) {
		if filePath == "" {
			return
		}
		if !filepath.IsAbs(filePath) {
			filePath = filepath.Join(workspaceRoot, filepath.FromSlash(filePath))
		}
		filePath = filepath.Clean(filePath)
		res.DiagnosticsByFile[filePath] = append(res.DiagnosticsByFile[filePath], d)
		if d.Severity == "error" {
			res.TotalErrors++
		} else {
			res.TotalWarnings++
		}
	}

	if target == "auto" || target == "go" {
		if fileExists(filepath.Join(workspaceRoot, "go.mod")) {
			if name, diags := runGoVetCheck(workspaceRoot); name != "" {
				res.CheckersRun = append(res.CheckersRun, name)
				for fp, list := range diags {
					for _, d := range list {
						addDiag(fp, d)
					}
				}
			}
		}
	}

	if target == "auto" || target == "python" {
		if hasPythonFiles(workspaceRoot) {
			if name, diags := runPythonCheck(workspaceRoot); name != "" {
				res.CheckersRun = append(res.CheckersRun, name)
				for fp, list := range diags {
					for _, d := range list {
						addDiag(fp, d)
					}
				}
			}
		}
	}

	if target == "auto" || target == "typescript" {
		if tsDir := findTSConfigDir(workspaceRoot); tsDir != "" {
			if name, diags := runTypeScriptCheck(workspaceRoot, tsDir); name != "" {
				res.CheckersRun = append(res.CheckersRun, name)
				for fp, list := range diags {
					for _, d := range list {
						addDiag(fp, d)
					}
				}
			}
		}
	}

	res.DurationMs = time.Since(start).Milliseconds()
	if len(res.CheckersRun) == 0 {
		res.Summary = "No Go, Python, or TypeScript checkers matched this project."
	} else if res.TotalErrors == 0 && res.TotalWarnings == 0 {
		res.Summary = fmt.Sprintf("Clean (%s) in %dms", strings.Join(res.CheckersRun, ", "), res.DurationMs)
	} else {
		res.Summary = fmt.Sprintf("%d error(s), %d warning(s) via %s (%dms)", res.TotalErrors, res.TotalWarnings, strings.Join(res.CheckersRun, ", "), res.DurationMs)
	}
	return res, nil
}

func runGoVetCheck(wsRoot string) (string, map[string][]Diagnostic) {
	goBin := tools.FindBinary("go")
	if goBin == "" {
		return "", nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, goBin, "vet", "./...")
	cmd.Dir = wsRoot
	cmd.Env = tools.AugmentedEnv()
	out, _ := cmd.CombinedOutput()

	byFile := make(map[string][]Diagnostic)
	for _, line := range strings.Split(string(out), "\n") {
		line = strings.TrimSpace(line)
		m := goDiagRe.FindStringSubmatch(line)
		if len(m) < 5 {
			continue
		}
		ln, _ := strconv.Atoi(m[2])
		col := 1
		if m[3] != "" {
			if c, err := strconv.Atoi(m[3]); err == nil && c > 0 {
				col = c
			}
		}
		fp := filepath.Join(wsRoot, filepath.FromSlash(m[1]))
		byFile[fp] = append(byFile[fp], Diagnostic{
			Line:     ln,
			Col:      col,
			EndLine:  ln,
			EndCol:   col + 1,
			Severity: "error",
			Message:  strings.TrimSpace(m[4]),
			Source:   "go vet",
		})
	}
	return "go vet", byFile
}

func runPythonCheck(wsRoot string) (string, map[string][]Diagnostic) {
	// 1. Prefer ruff (ultra-fast linter + syntax checker)
	ruffBin := findLocalOrToolBin(wsRoot, "ruff")
	if ruffBin != "" {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		cmd := exec.CommandContext(ctx, ruffBin, "check", "--output-format=json", ".")
		cmd.Dir = wsRoot
		cmd.Env = tools.AugmentedEnv()
		var stdout bytes.Buffer
		cmd.Stdout = &stdout
		_ = cmd.Run()
		cancel()

		var entries []struct {
			Code     string `json:"code"`
			Message  string `json:"message"`
			Filename string `json:"filename"`
			Location struct {
				Row    int `json:"row"`
				Column int `json:"column"`
			} `json:"location"`
			EndLocation struct {
				Row    int `json:"row"`
				Column int `json:"column"`
			} `json:"end_location"`
		}
		if json.Unmarshal(stdout.Bytes(), &entries) == nil {
			byFile := make(map[string][]Diagnostic)
			for _, e := range entries {
				sev := "warning"
				if e.Code == "" || e.Code == "invalid-syntax" || strings.Contains(e.Code, "syntax") || strings.HasPrefix(e.Code, "E9") || strings.HasPrefix(e.Code, "F8") || strings.HasPrefix(e.Code, "F6") {
					sev = "error"
				}
				msg := e.Message
				if e.Code != "" {
					msg = fmt.Sprintf("[%s] %s", e.Code, e.Message)
				}
				byFile[e.Filename] = append(byFile[e.Filename], Diagnostic{
					Line:     max1(e.Location.Row),
					Col:      max1(e.Location.Column),
					EndLine:  max1(e.EndLocation.Row),
					EndCol:   max1(e.EndLocation.Column),
					Severity: sev,
					Message:  msg,
					Source:   "ruff",
				})
			}
			return "ruff", byFile
		}
	}

	// 2. Fallback: pyright CLI JSON output
	pyrightBin := findLocalOrToolBin(wsRoot, "pyright")
	if pyrightBin != "" {
		ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
		cmd := exec.CommandContext(ctx, pyrightBin, "--outputjson")
		cmd.Dir = wsRoot
		cmd.Env = tools.AugmentedEnv()
		var stdout bytes.Buffer
		cmd.Stdout = &stdout
		_ = cmd.Run()
		cancel()

		var report struct {
			GeneralDiagnostics []struct {
				File     string `json:"file"`
				Severity string `json:"severity"`
				Message  string `json:"message"`
				Rule     string `json:"rule"`
				Range    struct {
					Start struct {
						Line      int `json:"line"`
						Character int `json:"character"`
					} `json:"start"`
					End struct {
						Line      int `json:"line"`
						Character int `json:"character"`
					} `json:"end"`
				} `json:"range"`
			} `json:"generalDiagnostics"`
		}
		if json.Unmarshal(stdout.Bytes(), &report) == nil {
			byFile := make(map[string][]Diagnostic)
			for _, d := range report.GeneralDiagnostics {
				sev := "warning"
				if d.Severity == "error" {
					sev = "error"
				}
				msg := d.Message
				if d.Rule != "" {
					msg = fmt.Sprintf("[%s] %s", d.Rule, d.Message)
				}
				byFile[d.File] = append(byFile[d.File], Diagnostic{
					Line:     d.Range.Start.Line + 1,
					Col:      d.Range.Start.Character + 1,
					EndLine:  d.Range.End.Line + 1,
					EndCol:   d.Range.End.Character + 1,
					Severity: sev,
					Message:  msg,
					Source:   "pyright",
				})
			}
			return "pyright", byFile
		}
	}

	// 3. Zero-dependency stdlib fallback: Python AST syntax & compile check across project .py files
	pyBin := findLocalOrToolBin(wsRoot, "python")
	if pyBin == "" {
		pyBin = tools.FindBinary("python3")
	}
	if pyBin == "" {
		return "", nil
	}
	script := `
import ast, json, os, sys
root = sys.argv[1]
skip = {'.git', '.venv', 'venv', 'node_modules', '__pycache__', '.mypy_cache', '.pytest_cache', 'dist', 'build'}
out = []
count = 0
for dirpath, dirnames, filenames in os.walk(root):
    dirnames[:] = [d for d in dirnames if d not in skip]
    for fn in filenames:
        if not fn.endswith('.py'):
            continue
        fp = os.path.join(dirpath, fn)
        count += 1
        if count > 2000:
            break
        try:
            with open(fp, 'r', encoding='utf-8', errors='replace') as f:
                src = f.read()
            ast.parse(src, filename=fp)
        except SyntaxError as e:
            out.append({
                'file': fp,
                'line': e.lineno or 1,
                'col': e.offset or 1,
                'message': e.msg or str(e),
            })
print(json.dumps(out))
`
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, pyBin, "-c", script, wsRoot)
	cmd.Dir = wsRoot
	cmd.Env = tools.AugmentedEnv()
	out, err := cmd.Output()
	if err != nil {
		return "", nil
	}
	var items []struct {
		File    string `json:"file"`
		Line    int    `json:"line"`
		Col     int    `json:"col"`
		Message string `json:"message"`
	}
	if json.Unmarshal(out, &items) != nil {
		return "", nil
	}
	byFile := make(map[string][]Diagnostic)
	for _, it := range items {
		byFile[it.File] = append(byFile[it.File], Diagnostic{
			Line:     max1(it.Line),
			Col:      max1(it.Col),
			EndLine:  max1(it.Line),
			EndCol:   max1(it.Col) + 1,
			Severity: "error",
			Message:  it.Message,
			Source:   "python ast",
		})
	}
	return "python ast", byFile
}

func runTypeScriptCheck(wsRoot string, tsDir string) (string, map[string][]Diagnostic) {
	tscBin := findLocalOrToolBin(tsDir, "tsc")
	if tscBin == "" {
		tscBin = findLocalOrToolBin(wsRoot, "tsc")
	}
	if tscBin == "" {
		return "", nil
	}

	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, tscBin, "--noEmit", "--pretty", "false")
	cmd.Dir = tsDir
	cmd.Env = tools.AugmentedEnv()
	out, _ := cmd.CombinedOutput()

	byFile := make(map[string][]Diagnostic)
	for _, line := range strings.Split(string(out), "\n") {
		line = strings.TrimSpace(line)
		m := tscDiagRe.FindStringSubmatch(line)
		if len(m) < 7 {
			continue
		}
		ln, _ := strconv.Atoi(m[2])
		col, _ := strconv.Atoi(m[3])
		sev := "warning"
		if m[4] == "error" {
			sev = "error"
		}
		fp := m[1]
		if !filepath.IsAbs(fp) {
			fp = filepath.Join(tsDir, filepath.FromSlash(fp))
		}
		byFile[fp] = append(byFile[fp], Diagnostic{
			Line:     max1(ln),
			Col:      max1(col),
			EndLine:  max1(ln),
			EndCol:   max1(col) + 1,
			Severity: sev,
			Message:  fmt.Sprintf("[%s] %s", m[5], m[6]),
			Source:   "tsc",
		})
	}
	return "tsc", byFile
}

// findLocalOrToolBin prefers the project's own virtualenv / node_modules binary, but only in a
// trusted project: those binaries are code shipped by the repository (Workspace Trust).
func findLocalOrToolBin(root string, name string) string {
	if !trust.Shared().IsTrusted(root) {
		return tools.FindBinary(name)
	}
	checks := []string{
		filepath.Join(root, ".venv", "bin", name),
		filepath.Join(root, "venv", "bin", name),
		filepath.Join(root, "node_modules", ".bin", name),
		filepath.Join(root, "frontend", "node_modules", ".bin", name),
	}
	for _, p := range checks {
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			return p
		}
	}
	return tools.FindBinary(name)
}

func fileExists(p string) bool {
	st, err := os.Stat(p)
	return err == nil && !st.IsDir()
}

func findTSConfigDir(wsRoot string) string {
	if fileExists(filepath.Join(wsRoot, "tsconfig.json")) {
		return wsRoot
	}
	if fileExists(filepath.Join(wsRoot, "frontend", "tsconfig.json")) {
		return filepath.Join(wsRoot, "frontend")
	}
	return ""
}

func hasPythonFiles(wsRoot string) bool {
	if fileExists(filepath.Join(wsRoot, "pyproject.toml")) ||
		fileExists(filepath.Join(wsRoot, "requirements.txt")) ||
		fileExists(filepath.Join(wsRoot, "manage.py")) {
		return true
	}
	entries, err := os.ReadDir(wsRoot)
	if err != nil {
		return false
	}
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".py") {
			return true
		}
	}
	return false
}

func max1(v int) int {
	if v < 1 {
		return 1
	}
	return v
}
