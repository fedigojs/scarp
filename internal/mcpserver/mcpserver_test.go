package mcpserver

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"scarp/internal/ci"
)

// fakeCI answers per repository, so a test sees which one was asked.
type fakeCI struct {
	pipelines map[string][]ci.Pipeline
	logs      map[int64][]ci.LogLine
	block     chan struct{} // when set, Project waits for it
}

func (f *fakeCI) Project(root string) (ci.ProjectCI, error) {
	if f.block != nil {
		<-f.block
	}
	if _, ok := f.pipelines[root]; !ok {
		return ci.ProjectCI{Reason: "no-remote"}, nil
	}
	return ci.ProjectCI{Found: true, Provider: "woodpecker", WebURL: "https://ci.example.org/repos/1"}, nil
}

func (f *fakeCI) Pipelines(root string, filter ci.PipelineFilter, _ int) ([]ci.Pipeline, error) {
	var out []ci.Pipeline
	for _, p := range f.pipelines[root] {
		if (filter.Status == "" || p.Status == filter.Status) && (filter.Branch == "" || p.Branch == filter.Branch) {
			out = append(out, p)
		}
	}
	return out, nil
}

func (f *fakeCI) Pipeline(root string, number int64) (*ci.Pipeline, error) {
	for _, p := range f.pipelines[root] {
		if p.Number == number {
			return &p, nil
		}
	}
	return nil, errors.New("not found")
}

func (f *fakeCI) StepLog(_ string, _, stepID int64) ([]ci.LogLine, error) { return f.logs[stepID], nil }

func lines(text ...string) []ci.LogLine {
	out := make([]ci.LogLine, len(text))
	for i, s := range text {
		out[i] = ci.LogLine{Line: i, Text: s}
	}
	return out
}

func failedPipeline(number int64, branch string, stepID int64) ci.Pipeline {
	return ci.Pipeline{
		Number: number, Seq: number, Status: "failure", Event: "push", Branch: branch,
		Workflows: []ci.Workflow{{Name: "build", State: "failure", Steps: []ci.Step{
			{ID: 900, Name: "postgres", State: "failure", Type: "service", ExitCode: 137},
			{ID: stepID, Name: "check", State: "failure", Type: "commands", ExitCode: 1},
			{ID: 901, Name: "image", State: "skipped"},
		}}},
	}
}

// startService runs a server for one open project in its own endpoint folder.
func startService(t *testing.T, dir string, roots []string, fake *fakeCI) *Service {
	t.Helper()
	s := NewService(dir, Deps{
		Open:  func() ([]string, string) { return roots, roots[0] },
		Repos: func(string) []string { return nil },
		CI:    fake,
	})
	SetEnabled(s, true)
	if st := s.Status(); !st.Running {
		t.Fatalf("the server did not start: %s", st.Error)
	}
	t.Cleanup(func() { SetEnabled(s, false) })
	return s
}

// callTool goes the whole way: an MCP client, the bridge, the socket and the server.
func callTool(t *testing.T, dir, cwd, tool string, args map[string]any) (string, bool) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	clientEnd, serverEnd := mcp.NewInMemoryTransports()
	srv, err := newBridge(dir, cwd, "test").Connect(ctx, serverEnd, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()
	client, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil).Connect(ctx, clientEnd, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	res, err := client.CallTool(ctx, &mcp.CallToolParams{Name: tool, Arguments: args})
	if err != nil {
		t.Fatal(err)
	}
	text, ok := res.Content[0].(*mcp.TextContent)
	if !ok {
		t.Fatalf("unexpected content %T", res.Content[0])
	}
	return text.Text, res.IsError
}

func mkdir(t *testing.T, parts ...string) string {
	t.Helper()
	p := filepath.Join(parts...)
	if err := os.MkdirAll(p, 0o755); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestFailureReachesTheClient(t *testing.T) {
	root := mkdir(t, t.TempDir(), "app")
	fake := &fakeCI{
		pipelines: map[string][]ci.Pipeline{root: {failedPipeline(487, "staffing", 5)}},
		logs: map[int64][]ci.LogLine{
			5:   lines("collecting", "\x1b[31mFAILED tests/test_admin.py\x1b[0m", "password=hunter2secret"),
			900: lines("the database was stopped"),
		},
	}
	dir := t.TempDir()
	startService(t, dir, []string{root}, fake)

	got, isErr := callTool(t, dir, root, toolFailure, nil)
	if isErr {
		t.Fatalf("failed: %s", got)
	}
	for _, want := range []string{"#487", "check: failure, exit code 1", "\nFAILED tests/test_admin.py\n"} {
		if !strings.Contains(got, want) {
			t.Errorf("answer lacks %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "hunter2secret") {
		t.Error("a password in the log reached the client")
	}
	if strings.Contains(got, "the database was stopped") {
		t.Error("the log of a stopped service was given as the failure")
	}
}

func TestOnlyOpenProjectsAnswer(t *testing.T) {
	base := t.TempDir()
	open, closed := mkdir(t, base, "app"), mkdir(t, base, "app-secret")
	fake := &fakeCI{pipelines: map[string][]ci.Pipeline{
		open:   {failedPipeline(1, "main", 5)},
		closed: {failedPipeline(666, "main", 5)},
	}}
	dir := t.TempDir()
	startService(t, dir, []string{open}, fake)

	for _, project := range []string{closed, filepath.Join(open, "..", "app-secret"), "app-secret"} {
		got, isErr := callTool(t, dir, open, toolPipelines, map[string]any{"project": project})
		if !isErr || strings.Contains(got, "#666") || strings.Contains(got, "#1 ") {
			t.Errorf("project %q: want a refusal, got: %s", project, got)
		}
	}
	// A client started elsewhere gets the project in front, and is told so.
	got, isErr := callTool(t, dir, closed, toolPipelines, nil)
	if isErr || !strings.Contains(got, "#1 ") || !strings.Contains(got, "is not open there") {
		t.Errorf("want the project in front with a note, got: %s", got)
	}
}

func TestLinkOutOfTheProjectIsRefused(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlinks need extra rights on Windows")
	}
	base := t.TempDir()
	open, closed := mkdir(t, base, "app"), mkdir(t, base, "other")
	if err := os.Symlink(closed, filepath.Join(open, "link")); err != nil {
		t.Fatal(err)
	}
	s := NewService("", Deps{Open: func() ([]string, string) { return []string{open}, open }, Repos: func(string) []string { return nil }})
	if got, code, err := s.resolve(filepath.Join(open, "link"), false); err == nil || code != codeNotOpen {
		t.Errorf("a link out of the project was followed to %+v", got)
	}
}

func TestMonorepoUsesTheClosestRepository(t *testing.T) {
	root := realPath(t.TempDir())
	mkdir(t, root, ".git")
	front := mkdir(t, root, "apps", "front")
	mkdir(t, front, ".git")
	src := mkdir(t, front, "src")
	docs := mkdir(t, root, "docs")
	s := NewService("", Deps{
		Open:  func() ([]string, string) { return []string{root}, root },
		Repos: func(string) []string { return []string{front, root} }, // the user picked front
	})
	for path, want := range map[string]string{src: front, front: front, docs: root, root: front} {
		got, _, err := s.resolve(path, false)
		if err != nil || got.repo != want {
			t.Errorf("%s: repository %q, want %q (%v)", path, got.repo, want, err)
		}
	}
}

func TestTheScarpWithTheProjectOpenAnswers(t *testing.T) {
	base := t.TempDir()
	a, b := mkdir(t, base, "a"), mkdir(t, base, "b")
	dir := t.TempDir()
	startService(t, dir, []string{a}, &fakeCI{pipelines: map[string][]ci.Pipeline{a: {failedPipeline(1, "main", 5)}}})
	// Both run in this process here: keep the first one's file under another name.
	if err := os.Rename(endpointFile(dir, os.Getpid()), filepath.Join(dir, "first.json")); err != nil {
		t.Fatal(err)
	}
	startService(t, dir, []string{b}, &fakeCI{pipelines: map[string][]ci.Pipeline{b: {failedPipeline(2, "main", 5)}}})

	for cwd, want := range map[string]string{a: "#1 ", b: "#2 "} {
		if got, isErr := callTool(t, dir, cwd, toolPipelines, nil); isErr || !strings.Contains(got, want) {
			t.Errorf("from %s: want %s, got: %s", cwd, want, got)
		}
	}
}

func TestWrongTokenGetsNothing(t *testing.T) {
	root := mkdir(t, t.TempDir(), "app")
	dir := t.TempDir()
	startService(t, dir, []string{root}, &fakeCI{pipelines: map[string][]ci.Pipeline{root: {failedPipeline(1, "main", 5)}}})
	ep := readEndpoints(dir)[0]
	for _, token := range []string{"", "x", ep.Token[1:]} {
		bad := ep
		bad.Token = token
		if resp, err := ask(t.Context(), bad, request{Tool: toolPipelines, Project: root}); err == nil {
			t.Errorf("token %q was answered: %+v", token, resp)
		}
	}
}

func TestOnlyTheUserCanReachTheSocket(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no Unix permissions; the user's profile folder protects it")
	}
	dir := filepath.Join(t.TempDir(), "mcp")
	mkdir(t, dir) // as if made earlier with wide permissions
	startService(t, dir, []string{t.TempDir()}, &fakeCI{})
	ep := readEndpoints(dir)[0]
	for path, want := range map[string]os.FileMode{dir: 0o700, ep.Socket: 0o600, endpointFile(dir, ep.PID): 0o600} {
		fi, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if got := fi.Mode().Perm(); got != want {
			t.Errorf("%s has mode %o, want %o", path, got, want)
		}
	}
}

func TestTurningOffCutsClientsAndLeavesNothing(t *testing.T) {
	root := mkdir(t, t.TempDir(), "app")
	dir := t.TempDir()
	fake := &fakeCI{pipelines: map[string][]ci.Pipeline{root: {failedPipeline(1, "main", 5)}}, block: make(chan struct{})}
	s := startService(t, dir, []string{root}, fake)
	asked := make(chan struct{}, 1)
	s.emit = func(Activity) { asked <- struct{}{} }
	ep := readEndpoints(dir)[0]

	result := make(chan error, 1)
	go func() {
		_, err := ask(context.Background(), ep, request{Tool: toolPipelines, Project: root})
		result <- err
	}()
	<-asked
	SetEnabled(s, false)
	select {
	case err := <-result:
		if err == nil {
			t.Error("a request was answered after the setting was turned off")
		}
	case <-time.After(5 * time.Second):
		t.Error("turning off did not end a request in progress")
	}
	close(fake.block)

	if left, _ := os.ReadDir(dir); len(left) != 0 {
		t.Errorf("left behind: %v", left)
	}
	if got, isErr := callTool(t, dir, root, toolPipelines, nil); !isErr || !strings.Contains(got, "turn on") {
		t.Errorf("want a hint to turn it on, got: %s", got)
	}
}

func TestCrashedScarpDoesNotBlockTheNext(t *testing.T) {
	root := mkdir(t, t.TempDir(), "app")
	dir := t.TempDir()
	dead := endpoint{PID: 1, Socket: filepath.Join(dir, "dead.sock"), Token: "t", Started: time.Now().Add(time.Hour).UnixNano()}
	if err := writeEndpoint(dir, dead); err != nil {
		t.Fatal(err)
	}
	if got, isErr := callTool(t, dir, root, toolPipelines, nil); !isErr || !strings.Contains(got, "open Scarp") {
		t.Errorf("with only a dead Scarp: %s", got)
	}
	startService(t, dir, []string{root}, &fakeCI{pipelines: map[string][]ci.Pipeline{root: {failedPipeline(3, "main", 5)}}})
	if _, err := os.Stat(endpointFile(dir, 1)); !os.IsNotExist(err) {
		t.Error("the dead endpoint was kept")
	}
	if got, isErr := callTool(t, dir, root, toolPipelines, nil); isErr || !strings.Contains(got, "#3") {
		t.Errorf("got: %s", got)
	}
}

func TestLongConfigPathStillListens(t *testing.T) {
	dir := filepath.Join(t.TempDir(), strings.Repeat("long", 30))
	startService(t, dir, []string{t.TempDir()}, &fakeCI{})
	if sock := readEndpoints(dir)[0].Socket; len(sock) > maxSocketPath {
		t.Errorf("socket path of %d bytes", len(sock))
	}
}

func TestExcerptKeepsTheFirstErrorAndTheEnd(t *testing.T) {
	var text []string
	for i := range 5000 {
		text = append(text, fmt.Sprintf("line %d", i))
	}
	text[1000] = "main.go:3: error: undefined: x"
	got := excerpt(lines(text...), 100, maxLogBytes)
	for _, want := range []string{"undefined: x", "line 999\n", "line 4999\n", "[... 997 lines left out ...]"} {
		if !strings.Contains(got, want) {
			t.Errorf("excerpt lacks %q", want)
		}
	}
	if n := strings.Count(got, "\n"); n > 100+errorContext+2 {
		t.Errorf("%d lines", n)
	}

	huge := make([]string, 3000)
	for i := range huge {
		huge[i] = "error " + strings.Repeat("я", 5000)
	}
	if got := excerpt(lines(huge...), maxLogLines, maxLogBytes); len(got) > maxLogBytes+200 {
		t.Errorf("%d bytes, over the limit of %d", len(got), maxLogBytes)
	}
}

func TestPickPipeline(t *testing.T) {
	run := func(id, seq int64, name, status string) ci.Pipeline {
		return ci.Pipeline{Number: id, Seq: seq, Name: name, Status: status, Branch: "main", Event: "push"}
	}
	d := Deps{CI: &fakeCI{pipelines: map[string][]ci.Pipeline{"r": {
		run(9004, 13, "Test", "success"),
		run(9003, 7, "Deploy", "failure"),
		run(9002, 7, "Lint", "success"),
		run(9001, 12, "Test", "failure"),
	}}}}
	r := target{repo: "r"}

	if n, note, err := pickPipeline(d, r, failureArgs{}); err != nil || n != 9003 || note != "" {
		t.Errorf("latest failed: %d %q %v", n, note, err)
	}
	if n, _, err := pickPipeline(d, r, failureArgs{Pipeline: 12}); err != nil || n != 9001 {
		t.Errorf("by the number people see: %d %v", n, err)
	}
	if n, _, err := pickPipeline(d, r, failureArgs{Pipeline: 9002}); err != nil || n != 9002 {
		t.Errorf("by id: %d %v", n, err)
	}
	if _, _, err := pickPipeline(d, r, failureArgs{Pipeline: 7}); err == nil || !strings.Contains(err.Error(), "9003") {
		t.Errorf("a number two workflows share must be refused with their ids: %v", err)
	}

	d.CI = &fakeCI{pipelines: map[string][]ci.Pipeline{"r": {run(2, 2, "", "success"), run(1, 1, "", "failure")}}}
	if n, note, _ := pickPipeline(d, r, failureArgs{}); n != 1 || !strings.Contains(note, "#2") {
		t.Errorf("a failure fixed since must say so: %d %q", n, note)
	}
}

func TestBridgeStartsOnlyForItsFlag(t *testing.T) {
	for args, want := range map[string]bool{"--mcp": true, "mcp": false, "": false, "--mcp /some/folder": false} {
		if got := BridgeRequested(strings.Fields(args)); got != want {
			t.Errorf("%q: %v", args, got)
		}
	}
}

func TestQuoteArg(t *testing.T) {
	for _, c := range []struct{ in, goos, want string }{
		{"/Applications/Scarp.app/Contents/MacOS/scarp", "darwin", "/Applications/Scarp.app/Contents/MacOS/scarp"},
		{"/Users/a b/it's $HOME", "darwin", `'/Users/a b/it'\''s $HOME'`},
		{`C:\Program Files\Scarp\scarp.exe`, "windows", `"C:\Program Files\Scarp\scarp.exe"`},
	} {
		if got := quoteArg(c.in, c.goos); got != c.want {
			t.Errorf("%s: got %s, want %s", c.in, got, c.want)
		}
	}
}

func TestUnknownToolIsExplained(t *testing.T) {
	s := NewService("", Deps{Open: func() ([]string, string) { return []string{"/x"}, "/x" }})
	if r := s.answer(request{Tool: "later_tool", Args: json.RawMessage(`{}`)}); r.Code != codeError || !strings.Contains(r.Text, "later_tool") {
		t.Errorf("%+v", r)
	}
}
