package testrunner

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"scarp/internal/procgroup"
	"scarp/internal/pyenv"
	"scarp/internal/tools"

	"github.com/wailsapp/wails/v3/pkg/application"
)

const EventTest = "testrunner:event"

// runTimeout bounds one whole run (all of its commands).
const runTimeout = 30 * time.Minute

// TestItem describes one runnable test discovered in a source file (gutter ▶ icons and the
// project test tree).
type TestItem struct {
	ID        string `json:"id"` // equals the ID of its TestCaseResult
	Name      string `json:"name"`
	Suite     string `json:"suite"` // class, "describe > describe", or Rust module path
	FilePath  string `json:"filePath"`
	Line      int    `json:"line"` // 1-based
	Kind      string `json:"kind"` // "func" | "class"
	Runner    string `json:"runner"`
	ProjectID string `json:"projectId,omitempty"`
}

// TestRunRequest specifies what test scope to execute (editor gutter, Run File Tests).
type TestRunRequest struct {
	WorkspaceRoot string `json:"workspaceRoot"`
	FilePath      string `json:"filePath"`
	Language      string `json:"language"`
	TestName      string `json:"testName"` // empty = entire file
	SuiteName     string `json:"suiteName"`
}

// TestCaseResult holds the final status, duration, and output of one executed test case.
type TestCaseResult struct {
	ID         string `json:"id"`
	ParentID   string `json:"parentId,omitempty"` // tree test of a subtest / parameter set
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

// Service discovers and executes tests: Go, Python (pytest or Django), JS/TS (vitest, jest,
// node --test), Rust (cargo test) and user-defined test commands, per sub-project.
type Service struct {
	mu      sync.Mutex
	cancel  context.CancelFunc
	done    chan struct{}
	runSeq  int
	emitEvt func(TestEvent)
}

// NewService creates a Test Runner service.
func NewService() *Service {
	return &Service{}
}

// DiscoverFileTests scans a source file for runnable tests and returns 1-based line positions for gutter ▶ icons.
func (s *Service) DiscoverFileTests(filePath string, language string, content string) []TestItem {
	base := strings.ToLower(filepath.Base(filePath))
	switch language {
	case "go":
		if !isGoTestFile(base) {
			return nil
		}
		return parseGo(filePath, content, true)
	case "python":
		return parsePython(filePath, content)
	case "typescript", "tsx", "javascript", "jsx":
		if !isJSTestFile(base) && !strings.Contains(filepath.ToSlash(filePath), "/__tests__/") {
			return nil
		}
		return parseJS(filePath, content, "vitest/jest")
	case "rust":
		return parseRust("", filePath, content)
	}
	return nil
}

// DiscoverProjectTests finds every test in the workspace, grouped by sub-project, without
// running any of the project's code. User-defined test commands are listed as sub-projects too.
func (s *Service) DiscoverProjectTests(root string) (*ProjectTests, error) {
	if root == "" || strings.Contains(root, "://") {
		return nil, errors.New("test discovery requires a local project")
	}
	out, err := discoverProject(root)
	if err != nil {
		return nil, err
	}
	cmds, err := s.ListTestCommands(root)
	if err != nil {
		return nil, err
	}
	for _, c := range cmds {
		if p, err := customProject(root, c); err == nil {
			out.Projects = append(out.Projects, p)
		}
	}
	return out, nil
}

// StopTestRun cancels the running test run and waits until its processes are gone.
func (s *Service) StopTestRun() {
	s.mu.Lock()
	cancel, done := s.cancel, s.done
	s.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	if done != nil {
		select {
		case <-done:
		case <-time.After(5 * time.Second):
		}
	}
}

// RunTests runs the tests of one file, or one test/class in it (editor gutter). It goes through
// the same planner as the test tree, so it runs from the file's own sub-project.
func (s *Service) RunTests(req TestRunRequest) (*TestRunSummary, error) {
	if req.WorkspaceRoot == "" || strings.HasPrefix(req.WorkspaceRoot, "ssh://") {
		return nil, errors.New("test runner requires a local workspace")
	}
	if req.FilePath == "" {
		return nil, errors.New("no test file given")
	}
	root := filepath.Clean(req.WorkspaceRoot)
	file := req.FilePath
	if !filepath.IsAbs(file) {
		file = filepath.Join(root, file)
	}
	kind := ""
	switch req.Language {
	case "go":
		kind = KindGo
	case "python":
		kind = KindPython
	case "typescript", "tsx", "javascript", "jsx":
		kind = KindJS
	case "rust":
		kind = KindRust
	default:
		return nil, fmt.Errorf("no test runner configured for language %q", req.Language)
	}
	p := projectFor(root, kind, file)
	target := TestTarget{ProjectID: p.ID, FilePath: file}
	if req.TestName != "" {
		tests, err := testsMatching(p, file, req.TestName, req.SuiteName)
		if err != nil {
			return nil, err
		}
		target.Tests = tests
	}
	return s.RunSelected(RunSelectedRequest{WorkspaceRoot: root, Targets: []TestTarget{target}})
}

// testsMatching finds the tests a gutter click means: one test, or every test of a class /
// describe / module when name is the group's name.
func testsMatching(p TestProject, file, name, suite string) ([]TestItem, error) {
	data, err := readSmall(file)
	if err != nil {
		return nil, err
	}
	var items []TestItem
	switch p.Kind {
	case KindGo:
		items = parseGo(file, string(data), false)
	case KindPython:
		items = parsePython(file, string(data))
	case KindJS:
		items = parseJS(file, string(data), p.Runner)
	case KindRust:
		items = parseRust(p.Dir, file, string(data))
	}
	var out []TestItem
	for _, it := range items {
		if it.Kind == "class" && it.Name == name && it.Suite == suite {
			// A group: every test inside it.
			for _, t := range items {
				sep := jsSuiteSep
				if p.Kind != KindJS {
					sep = "::"
				}
				if t.Kind == "func" && (t.Suite == suite || strings.HasPrefix(t.Suite, suite+sep)) {
					out = append(out, t)
				}
			}
			return out, nil
		}
	}
	for _, it := range items {
		if it.Kind == "func" && it.Name == name && (suite == "" || it.Suite == suite || p.Kind == KindGo) {
			out = append(out, it)
		}
	}
	if len(out) == 0 {
		if p.Kind == KindRust {
			// Gutter items of a file outside a known crate layout: run by name.
			return []TestItem{{Name: name, Suite: suite, FilePath: file, Kind: "func"}}, nil
		}
		return nil, fmt.Errorf("test %q not found in %s", name, filepath.Base(file))
	}
	return out, nil
}

// RunSelected runs a selection from the test tree: each sub-project with its own runner, from
// its own folder, one command after another, streaming results as TestEvents.
func (s *Service) RunSelected(req RunSelectedRequest) (*TestRunSummary, error) {
	root := filepath.Clean(req.WorkspaceRoot)
	if req.WorkspaceRoot == "" || strings.Contains(root, "://") {
		return nil, errors.New("test runner requires a local workspace")
	}
	if len(req.Targets) == 0 {
		return nil, errors.New("no tests selected")
	}
	custom, err := s.ListTestCommands(root)
	if err != nil {
		return nil, err
	}
	sels, err := groupTargets(root, req.Targets, custom)
	if err != nil {
		return nil, err
	}
	cmds, err := plan(root, sels)
	if err != nil {
		return nil, err
	}
	return s.execute(cmds), nil
}

func (s *Service) execute(cmds []*runCmd) *TestRunSummary {
	s.StopTestRun()
	ctx, cancel := context.WithTimeout(context.Background(), runTimeout)
	done := make(chan struct{})

	s.mu.Lock()
	s.runSeq++
	runID := fmt.Sprintf("run-%d", s.runSeq)
	s.cancel, s.done = cancel, done
	s.mu.Unlock()

	defer func() {
		cancel()
		close(done)
		s.mu.Lock()
		if s.done == done {
			s.cancel, s.done = nil, nil
		}
		s.mu.Unlock()
	}()

	runners := []string{}
	seenRunner := map[string]bool{}
	cmdLines := make([]string, len(cmds))
	for i, c := range cmds {
		cmdLines[i] = c.display()
		r := c.project.Runner
		if !seenRunner[r] {
			seenRunner[r] = true
			runners = append(runners, r)
		}
	}
	runnerName := strings.Join(runners, ", ")
	s.emit(TestEvent{RunID: runID, Type: "started", Runner: runnerName, Cmd: strings.Join(cmdLines, " && ")})

	start := time.Now()
	acc := newAccumulator()
	var raw strings.Builder
	var lastErr error
	for i, c := range cmds {
		if ctx.Err() != nil {
			break
		}
		header := fmt.Sprintf("$ cd %s && %s", c.project.RelDir, cmdLines[i])
		raw.WriteString(header + "\n")
		s.emit(TestEvent{RunID: runID, Type: "output", Line: header})
		out, err := s.runOne(ctx, runID, c, acc)
		raw.WriteString(out)
		if err != nil {
			lastErr = err
			if !isExitError(err) && ctx.Err() == nil {
				msg := "Error: " + err.Error()
				raw.WriteString(msg + "\n")
				s.emit(TestEvent{RunID: runID, Type: "output", Line: msg})
			}
		}
	}
	return s.finalizeSummary(ctx, runID, runnerName, strings.Join(cmdLines, "\n"), start, acc, raw.String(), lastErr)
}

func isExitError(err error) bool {
	var ee *exec.ExitError
	return errors.As(err, &ee)
}

type accumulator struct {
	order []string
	cases map[string]*TestCaseResult
}

func newAccumulator() *accumulator {
	return &accumulator{cases: map[string]*TestCaseResult{}}
}

func (a *accumulator) put(tc TestCaseResult) TestCaseResult {
	if _, ok := a.cases[tc.ID]; !ok {
		a.order = append(a.order, tc.ID)
	}
	cp := tc
	a.cases[tc.ID] = &cp
	return cp
}

// runOne starts one command and feeds its output to the command's parser.
func (s *Service) runOne(ctx context.Context, runID string, c *runCmd, acc *accumulator) (string, error) {
	args := append([]string{}, c.args...)
	if c.jsonArgs != nil || c.preArgs != nil {
		tmp, err := os.MkdirTemp("", "scarp-tests-")
		if err != nil {
			return "", err
		}
		defer os.RemoveAll(tmp)
		if c.preArgs != nil {
			pre, err := c.preArgs(tmp)
			if err != nil {
				return "", err
			}
			args = append(pre, args...)
		}
		if c.jsonArgs != nil {
			c.jsonFile = filepath.Join(tmp, "report.json")
			args = append(args, c.jsonArgs(c.jsonFile)...)
		}
	}
	parser := c.newOut(c)

	cmd := exec.CommandContext(ctx, c.bin, args...)
	cmd.Dir = c.project.Dir
	cmd.Env = append(tools.AugmentedEnv(), "NO_COLOR=1", "FORCE_COLOR=0", "CARGO_TERM_COLOR=never", "CI=1")
	if c.env != nil {
		cmd.Env = append(cmd.Env, c.env...)
	}
	// Runners start workers (vitest pools, cargo test binaries, pytest-xdist) that would
	// outlive a killed parent: cancellation kills the whole group.
	procgroup.Own(cmd)
	cmd.Cancel = func() error { return procgroup.Kill(cmd) }
	cmd.WaitDelay = 3 * time.Second
	pr, pw := io.Pipe()
	cmd.Stdout = pw
	cmd.Stderr = pw
	if err := cmd.Start(); err != nil {
		_ = pw.Close()
		return "", err
	}
	waitErr := make(chan error, 1)
	go func() {
		err := cmd.Wait()
		_ = pw.Close()
		waitErr <- err
	}()

	var raw strings.Builder
	sc := bufio.NewScanner(pr)
	sc.Buffer(make([]byte, 64*1024), 8*1024*1024)
	for sc.Scan() {
		line := sc.Text()
		show, cases := parser.line(line)
		if show != "" || line == "" {
			raw.WriteString(show + "\n")
			s.emit(TestEvent{RunID: runID, Type: "output", Line: show})
		}
		for _, tc := range cases {
			if !c.wants(tc) {
				continue
			}
			cp := acc.put(tc)
			s.emit(TestEvent{RunID: runID, Type: "case", Case: &cp})
		}
	}
	_, _ = io.Copy(io.Discard, pr)
	err := <-waitErr
	for _, tc := range parser.finish(raw.String(), err) {
		if !c.wants(tc) {
			continue
		}
		cp := acc.put(tc)
		s.emit(TestEvent{RunID: runID, Type: "case", Case: &cp})
	}
	return raw.String(), err
}

func (s *Service) finalizeSummary(
	ctx context.Context,
	runID string,
	runner string,
	cmdStr string,
	start time.Time,
	acc *accumulator,
	raw string,
	waitErr error,
) *TestRunSummary {
	summary := &TestRunSummary{
		RunID:      runID,
		Runner:     runner,
		Command:    cmdStr,
		DurationMs: time.Since(start).Milliseconds(),
		Cases:      make([]TestCaseResult, 0, len(acc.order)),
		RawOutput:  raw,
	}
	for _, k := range acc.order {
		tc := *acc.cases[k]
		if tc.Status == "running" {
			tc.Status = "failed"
		}
		summary.Cases = append(summary.Cases, tc)
		if tc.ParentID != "" {
			continue // subtests and parameter sets are counted through their parent
		}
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
	case errors.Is(ctx.Err(), context.Canceled):
		summary.Status = "stopped"
	case summary.Failed > 0 || waitErr != nil:
		summary.Status = "failed"
	default:
		summary.Status = "passed"
	}

	s.emit(TestEvent{RunID: runID, Type: "finished", Runner: runner, Summary: summary})
	return summary
}

// findPytestCommand picks pytest for tests in startDir. A sub-project with its own virtualenv
// always runs with that virtualenv (its pytest, else its python -m pytest): a global pytest
// would import the wrong interpreter's packages. Without a virtualenv: pytest / python3 on PATH.
func findPytestCommand(wsRoot, startDir string) (string, []string) {
	if venv := pyenv.FindVenv(startDir, wsRoot); venv != "" {
		if p := filepath.Join(venv, "bin", "pytest"); isFile(p) {
			return p, nil
		}
		return pyenv.PythonIn(venv), []string{"-m", "pytest"}
	}
	if p := tools.FindBinary("pytest"); p != "" {
		return p, nil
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
