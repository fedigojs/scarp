package mcpserver

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"scarp/internal/applog"
	"scarp/internal/ci"
)

const (
	toolPipelines = "ci_pipelines"
	toolFailure   = "ci_failure"

	defaultLogLines = 150
	maxLogLines     = 1000
	// maxLogBytes bounds all logs of one answer: clients cut or refuse long ones.
	maxLogBytes = 48 << 10
	maxLineLen  = 500
	// maxFailedSteps is how many failed steps' logs one answer carries.
	maxFailedSteps = 3
	// errorContext is how many lines from the first error on are kept when it is above the end
	// of the log.
	errorContext = 40
)

// pipelinesArgs and failureArgs are the tools' arguments, shared with the bridge, which
// describes them to the client.
type pipelinesArgs struct {
	Project string `json:"project,omitempty" jsonschema:"folder inside a project open in Scarp, or the open project's name; default: the folder the client runs in"`
	Branch  string `json:"branch,omitempty" jsonschema:"only this branch"`
	Status  string `json:"status,omitempty" jsonschema:"only this state: failure, running, pending, blocked, success, killed or error"`
	Limit   int    `json:"limit,omitempty" jsonschema:"how many to list, 1 to 30; default 10"`
}

type failureArgs struct {
	Project  string `json:"project,omitempty" jsonschema:"folder inside a project open in Scarp, or the open project's name; default: the folder the client runs in"`
	Pipeline int64  `json:"pipeline,omitempty" jsonschema:"pipeline number or id from ci_pipelines; default: the latest failed one"`
	Branch   string `json:"branch,omitempty" jsonschema:"without pipeline: the latest failed one of this branch"`
	Lines    int    `json:"lines,omitempty" jsonschema:"log lines per failed step, up to 1000; default 150"`
}

type handler func(d Deps, t target, args json.RawMessage) (string, error)

var handlers = map[string]handler{
	toolPipelines: withArgs(ciPipelines),
	toolFailure:   withArgs(ciFailure),
}

func withArgs[A any](fn func(Deps, target, A) (string, error)) handler {
	return func(d Deps, t target, raw json.RawMessage) (string, error) {
		var a A
		if len(raw) > 0 {
			if err := json.Unmarshal(raw, &a); err != nil {
				return "", fmt.Errorf("bad arguments: %w", err)
			}
		}
		return fn(d, t, a)
	}
}

// ciProject makes sure a CI server builds the repository.
func ciProject(d Deps, t target) (ci.ProjectCI, error) {
	p, err := d.CI.Project(t.repo)
	if err != nil {
		return p, err
	}
	if p.Found {
		return p, nil
	}
	switch p.Reason {
	case "no-remote":
		return p, errors.New("the repository has no origin remote, so no CI can be found for it")
	case "no-server":
		return p, errors.New("no CI server is set up for this repository; add one in Scarp's CI tool window")
	}
	return p, errors.New("no CI server known to Scarp builds " + p.FullName)
}

func ciPipelines(d Deps, t target, a pipelinesArgs) (string, error) {
	p, err := ciProject(d, t)
	if err != nil {
		return "", err
	}
	list, err := d.CI.Pipelines(t.repo, ci.PipelineFilter{Branch: a.Branch, Status: a.Status}, 1)
	if err != nil {
		return "", err
	}
	limit := a.Limit
	if limit <= 0 {
		limit = 10
	}
	if len(list) > limit {
		list = list[:limit]
	}
	var b strings.Builder
	fmt.Fprintf(&b, "CI: %s, %s\n", p.Provider, p.WebURL)
	if len(list) == 0 {
		b.WriteString("No pipelines match.")
		return b.String(), nil
	}
	for _, pl := range list {
		b.WriteString("\n" + pipelineLine(pl))
	}
	return applog.Redact(b.String()), nil
}

// pipelineLine is one pipeline on one line, with its id where that differs from the number.
func pipelineLine(p ci.Pipeline) string {
	parts := []string{fmt.Sprintf("#%d", p.Seq)}
	if p.Number != p.Seq {
		parts[0] += fmt.Sprintf(" (id %d)", p.Number)
	}
	if p.Name != "" {
		parts = append(parts, p.Name)
	}
	event := p.Event
	if p.DeployTo != "" {
		event += " to " + p.DeployTo
	}
	parts = append(parts, p.Status, event, p.Branch, shortHash(p.Commit), p.Author)
	if p.Created > 0 {
		parts = append(parts, time.Unix(p.Created, 0).UTC().Format("2006-01-02 15:04 UTC"))
	}
	title, _, _ := strings.Cut(p.Message, "\n")
	parts = append(parts, clip(title, 120))
	kept := parts[:0]
	for _, s := range parts {
		if s != "" {
			kept = append(kept, s)
		}
	}
	return strings.Join(kept, " | ")
}

func shortHash(h string) string {
	if len(h) > 8 {
		return h[:8]
	}
	return h
}

func hasFailed(state string) bool { return state == "failure" || state == "error" }

func ciFailure(d Deps, t target, a failureArgs) (string, error) {
	if _, err := ciProject(d, t); err != nil {
		return "", err
	}
	number, note, err := pickPipeline(d, t, a)
	if err != nil {
		return "", err
	}
	if number == 0 {
		return note, nil
	}
	p, err := d.CI.Pipeline(t.repo, number)
	if err != nil {
		return "", err
	}

	var b strings.Builder
	b.WriteString(pipelineLine(*p) + "\n" + p.WebURL + "\n")
	if note != "" {
		b.WriteString(note + "\n")
	}
	for _, e := range p.Errors {
		b.WriteString("Error: " + e + "\n")
	}
	failed := failedSteps(p, &b)
	if len(failed) == 0 {
		fmt.Fprintf(&b, "No step of this pipeline failed (its state is %s).\n", p.Status)
	}

	lines := a.Lines
	if lines <= 0 {
		lines = defaultLogLines
	}
	lines = min(lines, maxLogLines)
	shown := failed[:min(len(failed), maxFailedSteps)]
	for _, f := range shown {
		fmt.Fprintf(&b, "\n=== Log of %s / %s ===\n", f.workflow, f.step.Name)
		log, err := d.CI.StepLog(t.repo, number, f.step.ID)
		if err != nil {
			b.WriteString("The log could not be read: " + err.Error() + "\n")
			continue
		}
		b.WriteString(excerpt(log, lines, maxLogBytes/len(shown)))
	}
	if n := len(failed) - len(shown); n > 0 {
		fmt.Fprintf(&b, "\n%d more failed steps are listed above without their logs.\n", n)
	}
	return applog.Redact(b.String()), nil
}

// pickPipeline returns the pipeline to report. Number 0 with a note means there is none.
func pickPipeline(d Deps, t target, a failureArgs) (number int64, note string, err error) {
	list, err := d.CI.Pipelines(t.repo, ci.PipelineFilter{Branch: a.Branch}, 1)
	if err != nil {
		return 0, "", err
	}
	if a.Pipeline > 0 {
		// People say the number they see; GitHub counts it per workflow, so it can repeat.
		var ids []string
		for _, p := range list {
			if p.Number == a.Pipeline {
				return p.Number, "", nil
			}
			if p.Seq == a.Pipeline {
				number = p.Number
				ids = append(ids, strconv.FormatInt(p.Number, 10)+" ("+p.Name+")")
			}
		}
		if len(ids) > 1 {
			return 0, "", fmt.Errorf("several workflows have a run #%d; pass the id: %s", a.Pipeline, strings.Join(ids, ", "))
		}
		if number == 0 {
			number = a.Pipeline // older than the first page
		}
		return number, "", nil
	}
	found := latestFailed(list)
	if found == nil {
		older, err := d.CI.Pipelines(t.repo, ci.PipelineFilter{Branch: a.Branch, Status: "failure"}, 1)
		if err != nil {
			return 0, "", err
		}
		if found = latestFailed(older); found == nil {
			return 0, "No failed pipeline found.", nil
		}
	}
	// A failure that has been fixed since is not what is broken now.
	for _, p := range list {
		if p.Number == found.Number {
			break
		}
		if p.Branch == found.Branch && p.Name == found.Name && p.Event == found.Event && p.Status == "success" {
			note = fmt.Sprintf("Note: #%d, newer on the same branch, succeeded.", p.Seq)
			break
		}
	}
	return found.Number, note, nil
}

func latestFailed(list []ci.Pipeline) *ci.Pipeline {
	for i := range list {
		if hasFailed(list[i].Status) {
			return &list[i]
		}
	}
	return nil
}

type failedStep struct {
	workflow string
	step     ci.Step
}

// failedSteps writes the state of every workflow and step to b and returns the steps that
// failed. Services beside the steps are stopped at the end and look failed then, so they count
// only when no step did.
func failedSteps(p *ci.Pipeline, b *strings.Builder) []failedStep {
	var steps, services []failedStep
	for _, w := range p.Workflows {
		fmt.Fprintf(b, "\n%s: %s", w.Name, w.State)
		if w.Error != "" {
			b.WriteString(" (" + w.Error + ")")
		}
		b.WriteString("\n")
		for _, s := range w.Steps {
			fmt.Fprintf(b, "  %s: %s", s.Name, s.State)
			if hasFailed(s.State) && s.ExitCode != 0 {
				fmt.Fprintf(b, ", exit code %d", s.ExitCode)
			}
			if s.Error != "" {
				b.WriteString(" (" + s.Error + ")")
			}
			b.WriteString("\n")
			if !hasFailed(s.State) {
				continue
			}
			if s.Type == "service" {
				services = append(services, failedStep{w.Name, s})
			} else {
				steps = append(steps, failedStep{w.Name, s})
			}
		}
	}
	if len(steps) == 0 {
		return services
	}
	return steps
}

var (
	ansi = regexp.MustCompile(`\x1b\[[0-?]*[ -/]*[@-~]|\x1b\][^\x07]*(?:\x07|\x1b\\)`)
	// The same words the CI tool window's First Error looks for (ciView.ts).
	errorLine  = regexp.MustCompile(`(?i)(^|[^\w])(error|errors|failed|failure|fail|fatal|panic|exception|traceback)\b|^\s*npm ERR!|exit (code|status) [1-9]`)
	zeroErrors = regexp.MustCompile(`(?i)\b0 (errors|failed|failures)\b`)
)

func isErrorLine(s string) bool { return errorLine.MatchString(s) && !zeroErrors.MatchString(s) }

// excerpt cuts a log to the part that explains a failure: its end, and the lines from the first
// error on when that is further up. What is left out is said, never dropped silently.
func excerpt(log []ci.LogLine, lines, maxBytes int) string {
	text := make([]string, 0, len(log))
	for _, l := range log {
		if l.Type != 0 { // exit codes, metadata and progress
			continue
		}
		s := strings.TrimRight(ansi.ReplaceAllString(l.Text, ""), "\r\n")
		// A progress bar redraws its line with \r; the last state is what a terminal shows.
		if i := strings.LastIndexByte(s, '\r'); i >= 0 {
			s = s[i+1:]
		}
		text = append(text, clip(s, maxLineLen))
	}
	if len(text) == 0 {
		return "(the log is empty)\n"
	}

	// The end first, as much as fits; then the first error above it with what is left.
	from, size := len(text), 0
	for from > 0 && len(text)-from < lines && size+len(text[from-1])+1 <= maxBytes*3/4 {
		from--
		size += len(text[from]) + 1
	}
	var b strings.Builder
	if from > 0 {
		first := -1
		for i := range from {
			if isErrorLine(text[i]) {
				first = i
				break
			}
		}
		next := 0
		if first >= 0 {
			start := max(first-3, 0)
			end := start
			for end < from && end-start < errorContext && size+len(text[end])+1 <= maxBytes {
				size += len(text[end]) + 1
				end++
			}
			writeGap(&b, start)
			writeLines(&b, text[start:end])
			next = end
		}
		writeGap(&b, from-next)
	}
	writeLines(&b, text[from:])
	return b.String()
}

func writeGap(b *strings.Builder, n int) {
	if n > 0 {
		fmt.Fprintf(b, "[... %d lines left out ...]\n", n)
	}
}

func writeLines(b *strings.Builder, lines []string) {
	for _, l := range lines {
		b.WriteString(l + "\n")
	}
}

// clip shortens s to n bytes without cutting a character in half.
func clip(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return strings.ToValidUTF8(s[:n], "") + "…"
}
