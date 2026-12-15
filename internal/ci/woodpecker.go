package ci

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const apiTimeout = 15 * time.Second

// Pipeline is one Woodpecker pipeline: a push, a pull request, a deployment, a manual run…
type Pipeline struct {
	// Number addresses the pipeline (a GitHub run's id); Seq is the number people see
	// (#447, a run's run number), and Name the workflow of a GitHub run ("" for Woodpecker).
	Number   int64  `json:"number"`
	Seq      int64  `json:"seq"`
	Name     string `json:"name"`
	Status   string `json:"status"` // pending running success failure killed canceled error blocked declined created skipped
	Event    string `json:"event"`  // push pull_request tag deployment cron manual …
	Branch   string `json:"branch"`
	Commit   string `json:"commit"`
	Message  string `json:"message"`
	Author   string `json:"author"`
	DeployTo string `json:"deployTo"`
	// Variables are the ones given to a manual run or a deploy (SITE=staff).
	Variables map[string]string `json:"variables"`
	Created   int64             `json:"created"` // Unix seconds
	Started   int64             `json:"started"`
	Finished  int64             `json:"finished"`
	// Errors are what the server reports before any step ran (a broken config, a filter that
	// left nothing to run).
	Errors    []string   `json:"errors"`
	Workflows []Workflow `json:"workflows"` // only from GetPipeline
	WebURL    string     `json:"webUrl"`
}

// Workflow is one file of the pipeline config (build-staff.yml…) and its steps.
type Workflow struct {
	ID       int64  `json:"id"`
	Name     string `json:"name"`
	State    string `json:"state"`
	Started  int64  `json:"started"`
	Finished int64  `json:"finished"`
	Error    string `json:"error"`
	Steps    []Step `json:"steps"`
}

// Step is one step of a workflow (clone, check, build…).
type Step struct {
	ID       int64  `json:"id"`
	Name     string `json:"name"`
	State    string `json:"state"`
	Type     string `json:"type"` // clone service plugin commands cache
	ExitCode int    `json:"exitCode"`
	Started  int64  `json:"started"`
	Finished int64  `json:"finished"`
	Error    string `json:"error"`
}

// LogLine is one line of a step's output.
type LogLine struct {
	Line int    `json:"line"`
	Time int64  `json:"time"` // seconds since the step started
	Text string `json:"text"`
	Type int    `json:"type"` // 0 stdout/stderr, 1 exit code, 2 metadata, 3 progress
}

// wpPipeline, wpWorkflow and wpStep are the server's own shapes (snake_case).
type wpPipeline struct {
	Number    int64             `json:"number"`
	Status    string            `json:"status"`
	Event     string            `json:"event"`
	Branch    string            `json:"branch"`
	Commit    string            `json:"commit"`
	Message   string            `json:"message"`
	Author    string            `json:"author"`
	DeployTo  string            `json:"deploy_to"`
	Variables map[string]string `json:"variables"`
	Created   int64             `json:"created"`
	Started   int64             `json:"started"`
	Finished  int64             `json:"finished"`
	Workflows []wpWorkflow      `json:"workflows"`
	Errors    []struct {
		Message string `json:"message"`
	} `json:"errors"`
}

type wpWorkflow struct {
	ID       int64    `json:"id"`
	Name     string   `json:"name"`
	State    string   `json:"state"`
	Started  int64    `json:"started"`
	Finished int64    `json:"finished"`
	Error    string   `json:"error"`
	Children []wpStep `json:"children"`
}

type wpStep struct {
	ID       int64  `json:"id"`
	Name     string `json:"name"`
	State    string `json:"state"`
	Type     string `json:"type"`
	ExitCode int    `json:"exit_code"`
	Started  int64  `json:"started"`
	Finished int64  `json:"finished"`
	Error    string `json:"error"`
}

type wpLogEntry struct {
	Line int    `json:"line"`
	Time int64  `json:"time"`
	Data []byte `json:"data"` // base64 in JSON
	Type int    `json:"type"`
}

func (e wpLogEntry) line() LogLine {
	return LogLine{Line: e.Line, Time: e.Time, Text: strings.TrimRight(string(e.Data), "\r\n"), Type: e.Type}
}

func (p wpPipeline) toPipeline(webBase string) Pipeline {
	out := Pipeline{
		Number: p.Number, Seq: p.Number, Status: p.Status, Event: p.Event, Branch: p.Branch, Commit: p.Commit,
		Message: strings.TrimSpace(p.Message), Author: p.Author, DeployTo: p.DeployTo, Variables: p.Variables,
		Created: p.Created, Started: p.Started, Finished: p.Finished,
		Errors: []string{}, Workflows: []Workflow{},
		WebURL: fmt.Sprintf("%s/pipeline/%d", webBase, p.Number),
	}
	for _, e := range p.Errors {
		out.Errors = append(out.Errors, e.Message)
	}
	for _, w := range p.Workflows {
		wf := Workflow{ID: w.ID, Name: w.Name, State: w.State, Started: w.Started, Finished: w.Finished, Error: w.Error, Steps: []Step{}}
		for _, c := range w.Children {
			wf.Steps = append(wf.Steps, Step{ID: c.ID, Name: c.Name, State: c.State, Type: c.Type, ExitCode: c.ExitCode,
				Started: c.Started, Finished: c.Finished, Error: c.Error})
		}
		out.Workflows = append(out.Workflows, wf)
	}
	return out
}

// apiError is a refusal from the server, worded for the user.
type apiError struct{ Status int }

func (e *apiError) Error() string {
	switch e.Status {
	case http.StatusUnauthorized:
		return "the Woodpecker token was rejected (401): it is wrong, expired or revoked"
	case http.StatusForbidden:
		return "Woodpecker denied access (403): this token's user may not see or change this repository"
	case http.StatusConflict, http.StatusUnprocessableEntity, http.StatusBadRequest:
		return fmt.Sprintf("Woodpecker refused (%d): the pipeline is not in a state that allows this", e.Status)
	case http.StatusNotFound:
		return "not found on the Woodpecker server (404)"
	}
	return fmt.Sprintf("Woodpecker API error %d", e.Status)
}

// client talks to one server with one token.
type client struct {
	base  string // https://ci.example.org
	token string
	http  *http.Client
}

func (c *client) get(ctx context.Context, path string, out any) error {
	return c.send(ctx, http.MethodGet, path, out)
}

// send makes a request without a body; out may be nil. Any 2xx is success.
func (c *client) send(ctx context.Context, method, path string, out any) error {
	ctx, cancel := context.WithTimeout(ctx, apiTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, method, c.base+"/api"+path, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "Scarp-IDE")
	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
		return &apiError{Status: resp.StatusCode}
	}
	if out == nil {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<20))
		return nil
	}
	return json.NewDecoder(io.LimitReader(resp.Body, 32<<20)).Decode(out)
}

func (c *client) user(ctx context.Context) (string, error) {
	var u struct {
		Login string `json:"login"`
	}
	if err := c.get(ctx, "/user", &u); err != nil {
		return "", err
	}
	return u.Login, nil
}

// lookupRepo returns the server's id of the repository fullName (owner/name), 0 when the
// server does not build it.
func (c *client) lookupRepo(ctx context.Context, fullName string) (int64, error) {
	var r struct {
		ID     int64 `json:"id"`
		Active bool  `json:"active"`
	}
	err := c.get(ctx, "/repos/lookup/"+escapePath(fullName), &r)
	var ae *apiError
	if errors.As(err, &ae) && (ae.Status == http.StatusNotFound || ae.Status == http.StatusForbidden) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	if !r.Active {
		return 0, nil
	}
	return r.ID, nil
}

// PipelineFilter narrows the pipeline list on the server; empty fields do not filter.
type PipelineFilter struct {
	Branch string `json:"branch"`
	Event  string `json:"event"`  // one event, or several comma-separated
	Status string `json:"status"` // one state
}

// pipelinesPerPage is one page of the list.
const pipelinesPerPage = 30

func (c *client) pipelines(ctx context.Context, repoID int64, f PipelineFilter, page int) ([]wpPipeline, error) {
	q := url.Values{}
	q.Set("page", fmt.Sprint(max(page, 1)))
	q.Set("perPage", fmt.Sprint(pipelinesPerPage))
	if f.Branch != "" {
		q.Set("branch", f.Branch)
	}
	if f.Event != "" {
		q.Set("event", f.Event)
	}
	if f.Status != "" {
		q.Set("status", f.Status)
	}
	var out []wpPipeline
	err := c.get(ctx, fmt.Sprintf("/repos/%d/pipelines?%s", repoID, q.Encode()), &out)
	return out, err
}

func (c *client) pipeline(ctx context.Context, repoID, number int64) (wpPipeline, error) {
	var out wpPipeline
	err := c.get(ctx, fmt.Sprintf("/repos/%d/pipelines/%d", repoID, number), &out)
	return out, err
}

func (c *client) stepLog(ctx context.Context, repoID, number, stepID int64) ([]LogLine, error) {
	var entries []wpLogEntry
	if err := c.get(ctx, fmt.Sprintf("/repos/%d/logs/%d/%d", repoID, number, stepID), &entries); err != nil {
		return nil, err
	}
	out := make([]LogLine, 0, len(entries))
	for _, e := range entries {
		out = append(out, e.line())
	}
	return out, nil
}

// escapePath escapes each segment of owner/name (GitLab groups add segments).
func escapePath(fullName string) string {
	parts := strings.Split(fullName, "/")
	for i, p := range parts {
		parts[i] = url.PathEscape(p)
	}
	return strings.Join(parts, "/")
}
