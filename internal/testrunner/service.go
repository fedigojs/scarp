package testrunner

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"scarp/internal/pyenv"
	"scarp/internal/tools"

	"github.com/wailsapp/wails/v3/pkg/application"
)

const EventTest = "testrunner:event"

// TestItem describes one runnable test discovered in a source file (used for inline ▶ gutter icons).
type TestItem struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Suite    string `json:"suite"`
	FilePath string `json:"filePath"`
	Line     int    `json:"line"` // 1-based
	Kind     string `json:"kind"` // "func" | "class"
	Runner   string `json:"runner"`
}

// TestRunRequest specifies what test scope to execute.
type TestRunRequest struct {
	WorkspaceRoot string `json:"workspaceRoot"`
	FilePath      string `json:"filePath"`
	Language      string `json:"language"`
	TestName      string `json:"testName"` // empty = entire file or package
	SuiteName     string `json:"suiteName"`
}

// TestCaseResult holds the final status, duration, and output of one executed test case.
type TestCaseResult struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Suite      string `json:"suite"`
	FilePath   string `json:"filePath"`
	Status     string `json:"status"` // "running" | "passed" | "failed" | "skipped"
	DurationMs int64  `json:"durationMs"`
	Output     string `json:"output"`
}

// TestRunSummary summarizes a completed test run.
type TestRunSummary struct {
	RunID      string           `json:"runId"`
	Runner     string           `json:"runner"`
	Command    string           `json:"command"`
	Status     string           `json:"status"` // "passed" | "failed" | "stopped" | "error"
	Passed     int              `json:"passed"`
	Failed     int              `json:"failed"`
	Skipped    int              `json:"skipped"`
	DurationMs int64            `json:"durationMs"`
	Cases      []TestCaseResult `json:"cases"`
	RawOutput  string           `json:"rawOutput"`
}

// TestEvent streams live test progress to the frontend.
type TestEvent struct {
	RunID   string          `json:"runId"`
	Type    string          `json:"type"` // "started" | "case" | "output" | "finished"
	Runner  string          `json:"runner,omitempty"`
	Cmd     string          `json:"cmd,omitempty"`
	Line    string          `json:"line,omitempty"`
	Case    *TestCaseResult `json:"case,omitempty"`
	Summary *TestRunSummary `json:"summary,omitempty"`
}

// Service discovers and executes tests for Go, Python (pytest), and TypeScript/JavaScript.
type Service struct {
	mu      sync.Mutex
	cancel  context.CancelFunc
	runSeq  int
	emitEvt func(TestEvent)
}

// NewService creates a Test Runner service.
func NewService() *Service {
	return &Service{}
}

var (
	goTestFnRe     = regexp.MustCompile(`^func\s+(Test[A-Za-z0-9_]+|Benchmark[A-Za-z0-9_]+)\s*\(`)
	pyTestClassRe  = regexp.MustCompile(`^class\s+(Test[A-Za-z0-9_]+)\s*[\(:]`)
	pyTestFnRe     = regexp.MustCompile(`^(\s*)(?:async\s+)?def\s+(test_[A-Za-z0-9_]+)\s*\(`)
	jsTestCallRe   = regexp.MustCompile(`^\s*(?:it|test)\s*\(\s*['"\x60]([^'"\x60]+)['"\x60]`)
	jsSuiteCallRe  = regexp.MustCompile(`^\s*describe\s*\(\s*['"\x60]([^'"\x60]+)['"\x60]`)
	pytestResultRe = regexp.MustCompile(`^(.+?::.+?)\s+(PASSED|FAILED|SKIPPED|ERROR|XFAIL|XPASS)\b`)
)

// DiscoverFileTests scans a source file for runnable tests and returns 1-based line positions for gutter ▶ icons.
func (s *Service) DiscoverFileTests(filePath string, language string, content string) []TestItem {
	base := strings.ToLower(filepath.Base(filePath))
	lines := strings.Split(strings.ReplaceAll(content, "\r\n", "\n"), "\n")
	var items []TestItem

	switch language {
	case "go":
		if !strings.HasSuffix(base, "_test.go") {
			return nil
		}
		for i, line := range lines {
			if m := goTestFnRe.FindStringSubmatch(line); len(m) > 1 {
				items = append(items, TestItem{
					ID:       filePath + "::" + m[1],
					Name:     m[1],
					FilePath: filePath,
					Line:     i + 1,
					Kind:     "func",
					Runner:   "go test",
				})
			}
		}

	case "python":
		curClass := ""
		for i, line := range lines {
			if cm := pyTestClassRe.FindStringSubmatch(line); len(cm) > 1 {
				curClass = cm[1]
				items = append(items, TestItem{
					ID:       filePath + "::" + curClass,
					Name:     curClass,
					Suite:    curClass,
					FilePath: filePath,
					Line:     i + 1,
					Kind:     "class",
					Runner:   "pytest",
				})
				continue
			}
			if line != "" && line[0] != ' ' && line[0] != '\t' && !strings.HasPrefix(line, "#") && !strings.HasPrefix(line, "@") {
				curClass = ""
			}
			if fm := pyTestFnRe.FindStringSubmatch(line); len(fm) > 2 {
				indent := fm[1]
				fnName := fm[2]
				suite := ""
				id := filePath + "::" + fnName
				if len(indent) > 0 && curClass != "" {
					suite = curClass
					id = filePath + "::" + curClass + "::" + fnName
				}
				items = append(items, TestItem{
					ID:       id,
					Name:     fnName,
					Suite:    suite,
					FilePath: filePath,
					Line:     i + 1,
					Kind:     "func",
					Runner:   "pytest",
				})
			}
		}

	case "typescript", "tsx", "javascript", "jsx":
		if !strings.Contains(base, ".test.") && !strings.Contains(base, ".spec.") {
			return nil
		}
		curSuite := ""
		for i, line := range lines {
			if sm := jsSuiteCallRe.FindStringSubmatch(line); len(sm) > 1 {
				curSuite = sm[1]
				items = append(items, TestItem{
					ID:       filePath + "::" + curSuite,
					Name:     curSuite,
					Suite:    curSuite,
					FilePath: filePath,
					Line:     i + 1,
					Kind:     "class",
					Runner:   "vitest/jest",
				})
				continue
			}
			if tm := jsTestCallRe.FindStringSubmatch(line); len(tm) > 1 {
				items = append(items, TestItem{
					ID:       filePath + "::" + tm[1],
					Name:     tm[1],
					Suite:    curSuite,
					FilePath: filePath,
					Line:     i + 1,
					Kind:     "func",
					Runner:   "vitest/jest",
				})
			}
		}
	}

	return items
}

// StopTestRun cancels any currently executing test run.
func (s *Service) StopTestRun() {
	s.mu.Lock()
	cancel := s.cancel
	s.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

// RunTests executes the requested test(s) and streams live TestEvent updates.
func (s *Service) RunTests(req TestRunRequest) (*TestRunSummary, error) {
	if req.WorkspaceRoot == "" || strings.HasPrefix(req.WorkspaceRoot, "ssh://") {
		return nil, errors.New("test runner requires a local workspace")
	}

	s.StopTestRun()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)

	s.mu.Lock()
	s.runSeq++
	runID := fmt.Sprintf("run-%d", s.runSeq)
	s.cancel = cancel
	s.mu.Unlock()

	defer func() {
		cancel()
		s.mu.Lock()
		s.cancel = nil
		s.mu.Unlock()
	}()

	switch req.Language {
	case "go":
		return s.runGoTests(ctx, runID, req)
	case "python":
		return s.runPytest(ctx, runID, req)
	case "typescript", "tsx", "javascript", "jsx":
		return s.runJSTests(ctx, runID, req)
	default:
		return nil, fmt.Errorf("no test runner configured for language %q", req.Language)
	}
}

func (s *Service) runGoTests(ctx context.Context, runID string, req TestRunRequest) (*TestRunSummary, error) {
	goBin := tools.FindBinary("go")
	if goBin == "" {
		return nil, errors.New("go binary not found in PATH")
	}

	pkgTarget := "./..."
	if req.FilePath != "" {
		if relDir, err := filepath.Rel(req.WorkspaceRoot, filepath.Dir(req.FilePath)); err == nil {
			relDir = filepath.ToSlash(relDir)
			if relDir == "." {
				pkgTarget = "."
			} else {
				pkgTarget = "./" + relDir
			}
		}
	}

	args := []string{"test", "-v", "-json", "-count=1"}
	if req.TestName != "" {
		args = append(args, "-run", "^"+regexp.QuoteMeta(req.TestName)+"$")
	}
	args = append(args, pkgTarget)

	cmdStr := "go " + strings.Join(args, " ")
	s.emit(TestEvent{RunID: runID, Type: "started", Runner: "go test", Cmd: cmdStr})

	start := time.Now()
	cmd := exec.CommandContext(ctx, goBin, args...)
	cmd.Dir = req.WorkspaceRoot
	cmd.Env = tools.AugmentedEnv()

	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	cmd.Stderr = cmd.Stdout

	if err := cmd.Start(); err != nil {
		return nil, err
	}

	type goTestJSON struct {
		Action  string  `json:"Action"`
		Package string  `json:"Package"`
		Test    string  `json:"Test"`
		Output  string  `json:"Output"`
		Elapsed float64 `json:"Elapsed"`
	}

	casesMap := make(map[string]*TestCaseResult)
	var caseOrder []string
	var rawBuf strings.Builder

	scanner := bufio.NewScanner(stdout)
	scanner.Buffer(make([]byte, 64*1024), 4*1024*1024)
	for scanner.Scan() {
		line := scanner.Text()
		var ev goTestJSON
		if json.Unmarshal([]byte(line), &ev) != nil {
			rawBuf.WriteString(line + "\n")
			s.emit(TestEvent{RunID: runID, Type: "output", Line: line})
			continue
		}
		if ev.Output != "" {
			rawBuf.WriteString(ev.Output)
			s.emit(TestEvent{RunID: runID, Type: "output", Line: strings.TrimRight(ev.Output, "\r\n")})
		}
		if ev.Test == "" {
			continue
		}
		key := ev.Package + "::" + ev.Test
		tc, ok := casesMap[key]
		if !ok {
			tc = &TestCaseResult{
				ID:       key,
				Name:     ev.Test,
				Suite:    ev.Package,
				FilePath: req.FilePath,
				Status:   "running",
			}
			casesMap[key] = tc
			caseOrder = append(caseOrder, key)
		}
		if ev.Output != "" {
			tc.Output += ev.Output
		}
		switch ev.Action {
		case "pass":
			tc.Status = "passed"
			tc.DurationMs = int64(ev.Elapsed * 1000)
			cp := *tc
			s.emit(TestEvent{RunID: runID, Type: "case", Case: &cp})
		case "fail":
			tc.Status = "failed"
			tc.DurationMs = int64(ev.Elapsed * 1000)
			cp := *tc
			s.emit(TestEvent{RunID: runID, Type: "case", Case: &cp})
		case "skip":
			tc.Status = "skipped"
			tc.DurationMs = int64(ev.Elapsed * 1000)
			cp := *tc
			s.emit(TestEvent{RunID: runID, Type: "case", Case: &cp})
		case "run":
			cp := *tc
			s.emit(TestEvent{RunID: runID, Type: "case", Case: &cp})
		}
	}

	waitErr := cmd.Wait()
	return s.finalizeSummary(ctx, runID, "go test", cmdStr, start, caseOrder, casesMap, rawBuf.String(), waitErr), nil
}

func (s *Service) runPytest(ctx context.Context, runID string, req TestRunRequest) (*TestRunSummary, error) {
	startDir := req.WorkspaceRoot
	if req.FilePath != "" {
		startDir = filepath.Dir(req.FilePath)
		if !filepath.IsAbs(startDir) {
			startDir = filepath.Join(req.WorkspaceRoot, startDir)
		}
	}
	bin, baseArgs := findPytestCommand(req.WorkspaceRoot, startDir)
	if bin == "" {
		return nil, errors.New("pytest not found (install pytest in your project's .venv or globally)")
	}

	args := append([]string{}, baseArgs...)
	args = append(args, "-v", "--tb=short", "--color=no")

	if req.FilePath != "" {
		target := req.FilePath
		if rel, err := filepath.Rel(req.WorkspaceRoot, req.FilePath); err == nil {
			target = filepath.ToSlash(rel)
		}
		if req.SuiteName != "" && req.TestName != "" && req.SuiteName != req.TestName {
			target = fmt.Sprintf("%s::%s::%s", target, req.SuiteName, req.TestName)
		} else if req.TestName != "" {
			target = fmt.Sprintf("%s::%s", target, req.TestName)
		}
		args = append(args, target)
	}

	cmdStr := filepath.Base(bin) + " " + strings.Join(args, " ")
	s.emit(TestEvent{RunID: runID, Type: "started", Runner: "pytest", Cmd: cmdStr})

	start := time.Now()
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Dir = req.WorkspaceRoot
	cmd.Env = tools.AugmentedEnv()

	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	cmd.Stderr = cmd.Stdout
	if err := cmd.Start(); err != nil {
		return nil, err
	}

	casesMap := make(map[string]*TestCaseResult)
	var caseOrder []string
	var rawBuf strings.Builder

	scanner := bufio.NewScanner(stdout)
	scanner.Buffer(make([]byte, 64*1024), 4*1024*1024)
	for scanner.Scan() {
		line := scanner.Text()
		rawBuf.WriteString(line + "\n")
		s.emit(TestEvent{RunID: runID, Type: "output", Line: line})

		if m := pytestResultRe.FindStringSubmatch(strings.TrimSpace(line)); len(m) > 2 {
			nodeID := m[1]
			rawStatus := m[2]
			status := "passed"
			switch rawStatus {
			case "FAILED", "ERROR":
				status = "failed"
			case "SKIPPED", "XFAIL":
				status = "skipped"
			}
			parts := strings.Split(nodeID, "::")
			name := parts[len(parts)-1]
			suite := ""
			if len(parts) >= 3 {
				suite = parts[len(parts)-2]
			}
			fp := req.FilePath
			if len(parts) > 0 && parts[0] != "" {
				fp = filepath.Join(req.WorkspaceRoot, filepath.FromSlash(parts[0]))
			}
			tc := &TestCaseResult{
				ID:       nodeID,
				Name:     name,
				Suite:    suite,
				FilePath: fp,
				Status:   status,
				Output:   line + "\n",
			}
			if _, exists := casesMap[nodeID]; !exists {
				caseOrder = append(caseOrder, nodeID)
			}
			casesMap[nodeID] = tc
			cp := *tc
			s.emit(TestEvent{RunID: runID, Type: "case", Case: &cp})
		}
	}

	waitErr := cmd.Wait()
	raw := rawBuf.String()
	// Attach failure traceback section to failed test cases for quick inspection
	if idx := strings.Index(raw, "=== FAILURES ==="); idx >= 0 {
		failBlock := raw[idx:]
		for _, tc := range casesMap {
			if tc.Status == "failed" {
				tc.Output = failBlock
			}
		}
	}
	return s.finalizeSummary(ctx, runID, "pytest", cmdStr, start, caseOrder, casesMap, raw, waitErr), nil
}

func (s *Service) runJSTests(ctx context.Context, runID string, req TestRunRequest) (*TestRunSummary, error) {
	bin, runnerName, args := findJSTestCommand(req.WorkspaceRoot, req.FilePath, req.TestName)
	if bin == "" {
		return nil, errors.New("no JS/TS test runner found (install vitest, jest, or Node 20+)")
	}

	cmdStr := runnerName + " " + strings.Join(args, " ")
	s.emit(TestEvent{RunID: runID, Type: "started", Runner: runnerName, Cmd: cmdStr})

	start := time.Now()
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Dir = req.WorkspaceRoot
	cmd.Env = tools.AugmentedEnv()

	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	cmd.Stderr = cmd.Stdout
	if err := cmd.Start(); err != nil {
		return nil, err
	}

	var rawBuf strings.Builder
	scanner := bufio.NewScanner(stdout)
	scanner.Buffer(make([]byte, 64*1024), 4*1024*1024)
	for scanner.Scan() {
		line := scanner.Text()
		rawBuf.WriteString(line + "\n")
		s.emit(TestEvent{RunID: runID, Type: "output", Line: line})
	}
	waitErr := cmd.Wait()

	casesMap := make(map[string]*TestCaseResult)
	caseName := req.TestName
	if caseName == "" {
		caseName = filepath.Base(req.FilePath)
	}
	st := "passed"
	if waitErr != nil {
		st = "failed"
	}
	casesMap[caseName] = &TestCaseResult{
		ID:         caseName,
		Name:       caseName,
		FilePath:   req.FilePath,
		Status:     st,
		DurationMs: time.Since(start).Milliseconds(),
		Output:     rawBuf.String(),
	}
	return s.finalizeSummary(ctx, runID, runnerName, cmdStr, start, []string{caseName}, casesMap, rawBuf.String(), waitErr), nil
}

func (s *Service) finalizeSummary(
	ctx context.Context,
	runID string,
	runner string,
	cmdStr string,
	start time.Time,
	order []string,
	casesMap map[string]*TestCaseResult,
	raw string,
	waitErr error,
) *TestRunSummary {
	summary := &TestRunSummary{
		RunID:      runID,
		Runner:     runner,
		Command:    cmdStr,
		DurationMs: time.Since(start).Milliseconds(),
		Cases:      make([]TestCaseResult, 0, len(order)),
		RawOutput:  raw,
	}
	for _, k := range order {
		tc := *casesMap[k]
		summary.Cases = append(summary.Cases, tc)
		switch tc.Status {
		case "passed":
			summary.Passed++
		case "failed":
			summary.Failed++
		case "skipped":
			summary.Skipped++
		}
	}

	switch {
	case ctx.Err() == context.Canceled:
		summary.Status = "stopped"
	case summary.Failed > 0 || waitErr != nil:
		summary.Status = "failed"
	default:
		summary.Status = "passed"
	}

	s.emit(TestEvent{RunID: runID, Type: "finished", Runner: runner, Summary: summary})
	return summary
}

// findPytestCommand picks pytest for tests in startDir: the nearest virtualenv up to wsRoot
// (a sub-project's own .venv in a monorepo) first, then pytest / python3 on PATH.
func findPytestCommand(wsRoot, startDir string) (string, []string) {
	venv := pyenv.FindVenv(startDir, wsRoot)
	if venv != "" {
		if p := filepath.Join(venv, "bin", "pytest"); isFile(p) {
			return p, nil
		}
	}
	if p := tools.FindBinary("pytest"); p != "" {
		return p, nil
	}
	if venv != "" {
		return pyenv.PythonIn(venv), []string{"-m", "pytest"}
	}
	if p := tools.FindBinary("python3"); p != "" {
		return p, []string{"-m", "pytest"}
	}
	return "", nil
}

func isFile(p string) bool {
	st, err := os.Stat(p)
	return err == nil && !st.IsDir()
}

func findJSTestCommand(wsRoot string, filePath string, testName string) (string, string, []string) {
	rel := filePath
	if r, err := filepath.Rel(wsRoot, filePath); err == nil {
		rel = filepath.ToSlash(r)
	}
	for _, sub := range []string{"", "frontend"} {
		vitest := filepath.Join(wsRoot, sub, "node_modules", ".bin", "vitest")
		if st, err := os.Stat(vitest); err == nil && !st.IsDir() {
			args := []string{"run", rel}
			if testName != "" {
				args = append(args, "-t", testName)
			}
			return vitest, "vitest", args
		}
		jest := filepath.Join(wsRoot, sub, "node_modules", ".bin", "jest")
		if st, err := os.Stat(jest); err == nil && !st.IsDir() {
			args := []string{rel}
			if testName != "" {
				args = append(args, "-t", testName)
			}
			return jest, "jest", args
		}
	}
	if node := tools.FindBinary("node"); node != "" {
		args := []string{"--test", rel}
		if testName != "" {
			args = append(args, "--test-name-pattern", testName)
		}
		return node, "node --test", args
	}
	return "", "", nil
}

func (s *Service) emit(ev TestEvent) {
	s.mu.Lock()
	custom := s.emitEvt
	s.mu.Unlock()
	if custom != nil {
		custom(ev)
		return
	}
	if app := application.Get(); app != nil {
		app.Event.Emit(EventTest, ev)
	}
}
