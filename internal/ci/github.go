package ci

import (
	"bufio"
	"bytes"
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

// GitHub Actions as a second provider of the CI tool window. A workflow run is a pipeline, its
// jobs are the workflows and the jobs' steps are the steps, so the panel shows both providers
// the same way. Runs are addressed by their id (Pipeline.Number) and shown by their run number
// (Pipeline.Seq). GitHub has no per-step log and no live log: a job's log comes once the job is
// done, and a step's part of it is cut out by the timestamps on its lines.

const (
	githubAPI = "https://api.github.com"
	githubWeb = "https://github.com"
)

// ghStepBase packs a job id and a step number into one Step.ID: job ids stay far below
// 2^53/1000, so the result is still exact in JavaScript.
const ghStepBase = 1000

type ghClient struct {
	base  string // https://api.github.com
	token string // "" asks anonymously (public repositories, 60 requests an hour)
	http  *http.Client
	repo  string // owner/name
}

// ghError is a refusal from GitHub, worded for the user.
type ghError struct {
	Status    int
	RateLimit bool
	// Message is GitHub's own explanation of a 400 or 422 (a bad input of a workflow run).
	Message string
}

func (e *ghError) Error() string {
	switch {
	case e.RateLimit:
		return "GitHub's API rate limit is used up; add a GitHub account in Settings → Git, or wait a little"
	case e.Status == http.StatusUnauthorized:
		return "GitHub rejected the token (401): sign in to the account again in Settings → Git"
	case e.Status == http.StatusNotFound:
		return "not found on GitHub (404): the repository is private and no account with access is set, or it was removed"
	case e.Status == http.StatusGone:
		return "GitHub no longer keeps this log (410)"
	case e.Status == http.StatusForbidden:
		return "GitHub refused (403): the account's token may not change this repository's Actions"
	case e.Status == http.StatusConflict:
		return "GitHub refused (409): the run is not in a state that allows this"
	case e.Message != "":
		return fmt.Sprintf("GitHub refused (%d): %s", e.Status, e.Message)
	}
	return fmt.Sprintf("GitHub API error %d", e.Status)
}

func (c *ghClient) do(ctx context.Context, path string) (*http.Response, error) {
	return c.send(ctx, http.MethodGet, path, nil)
}

// send makes a request with an optional JSON body; any 2xx is success.
func (c *ghClient) send(ctx context.Context, method, path string, body any) (*http.Response, error) {
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, rd)
	if err != nil {
		return nil, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	req.Header.Set("User-Agent", "Scarp-IDE")
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		var msg struct {
			Message string `json:"message"`
		}
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
		resp.Body.Close()
		limited := (resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusTooManyRequests) &&
			resp.Header.Get("X-RateLimit-Remaining") == "0"
		ge := &ghError{Status: resp.StatusCode, RateLimit: limited}
		if resp.StatusCode == http.StatusBadRequest || resp.StatusCode == http.StatusUnprocessableEntity {
			if json.Unmarshal(b, &msg) == nil {
				ge.Message = strings.TrimSpace(msg.Message)
			}
		}
		return nil, ge
	}
	return resp, nil
}

func (c *ghClient) get(ctx context.Context, path string, out any) error {
	ctx, cancel := context.WithTimeout(ctx, apiTimeout)
	defer cancel()
	resp, err := c.do(ctx, path)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	return json.NewDecoder(io.LimitReader(resp.Body, 32<<20)).Decode(out)
}

func (c *ghClient) repoPath() string { return "/repos/" + escapePath(c.repo) }

func (c *ghClient) user(ctx context.Context) (string, error) {
	var u struct {
		Login string `json:"login"`
	}
	err := c.get(ctx, "/user", &u)
	return u.Login, err
}

// hasWorkflows tells whether the repository has any Actions workflow. False, not an error,
// when GitHub does not show the repository (private without access).
func (c *ghClient) hasWorkflows(ctx context.Context) (bool, error) {
	var r struct {
		TotalCount int `json:"total_count"`
	}
	err := c.get(ctx, c.repoPath()+"/actions/workflows?per_page=1", &r)
	var ge *ghError
	if errors.As(err, &ge) && !ge.RateLimit && (ge.Status == http.StatusNotFound || ge.Status == http.StatusForbidden) {
		return false, nil
	}
	return r.TotalCount > 0, err
}

type ghRun struct {
	ID           int64     `json:"id"`
	RunNumber    int64     `json:"run_number"`
	Name         string    `json:"name"`
	DisplayTitle string    `json:"display_title"`
	Event        string    `json:"event"`
	HeadBranch   string    `json:"head_branch"`
	HeadSHA      string    `json:"head_sha"`
	Status       string    `json:"status"`
	Conclusion   string    `json:"conclusion"`
	CreatedAt    time.Time `json:"created_at"`
	RunStartedAt time.Time `json:"run_started_at"`
	UpdatedAt    time.Time `json:"updated_at"`
	HTMLURL      string    `json:"html_url"`
	Actor        struct {
		Login string `json:"login"`
	} `json:"actor"`
}

type ghJob struct {
	ID          int64     `json:"id"`
	Name        string    `json:"name"`
	Status      string    `json:"status"`
	Conclusion  string    `json:"conclusion"`
	StartedAt   time.Time `json:"started_at"`
	CompletedAt time.Time `json:"completed_at"`
	Steps       []struct {
		Name        string    `json:"name"`
		Number      int64     `json:"number"`
		Status      string    `json:"status"`
		Conclusion  string    `json:"conclusion"`
		StartedAt   time.Time `json:"started_at"`
		CompletedAt time.Time `json:"completed_at"`
	} `json:"steps"`
}

// ghState turns GitHub's status and conclusion into the Woodpecker states the panel knows.
func ghState(status, conclusion string) string {
	switch status {
	case "queued", "requested", "pending":
		return "pending"
	case "waiting", "action_required":
		return "blocked"
	case "in_progress":
		return "running"
	}
	switch conclusion {
	case "success", "neutral":
		return "success"
	case "failure", "timed_out":
		return "failure"
	case "cancelled":
		return "killed"
	case "skipped", "stale":
		return "skipped"
	case "action_required":
		return "blocked"
	case "startup_failure":
		return "error"
	}
	if status == "completed" {
		return "success"
	}
	return "pending"
}

// ghEvent names GitHub events the way the panel's filters do, and back.
var ghEvents = map[string]string{"workflow_dispatch": "manual", "schedule": "cron"}

func ghEventName(e string) string {
	if n, ok := ghEvents[e]; ok {
		return n
	}
	return e
}

func ghEventFilter(e string) string {
	for gh, n := range ghEvents {
		if n == e {
			return gh
		}
	}
	return e
}

// ghStatusFilter maps a panel state to GitHub's status parameter.
func ghStatusFilter(s string) string {
	switch s {
	case "running":
		return "in_progress"
	case "pending":
		return "queued"
	case "blocked":
		return "waiting"
	case "killed", "canceled":
		return "cancelled"
	}
	return s
}

func unix(t time.Time) int64 {
	if t.IsZero() {
		return 0
	}
	return t.Unix()
}

func (r ghRun) toPipeline() Pipeline {
	state := ghState(r.Status, r.Conclusion)
	p := Pipeline{
		Number: r.ID, Seq: r.RunNumber, Name: r.Name, Status: state, Event: ghEventName(r.Event),
		Branch: r.HeadBranch, Commit: r.HeadSHA, Message: strings.TrimSpace(r.DisplayTitle),
		Author: r.Actor.Login, Created: unix(r.CreatedAt), Started: unix(r.RunStartedAt),
		Errors: []string{}, Workflows: []Workflow{}, WebURL: r.HTMLURL,
	}
	if state == "pending" || state == "blocked" {
		p.Started = 0
	}
	if r.Status == "completed" {
		p.Finished = unix(r.UpdatedAt)
	}
	return p
}

func (j ghJob) toWorkflow() Workflow {
	w := Workflow{
		ID: j.ID, Name: j.Name, State: ghState(j.Status, j.Conclusion),
		Started: unix(j.StartedAt), Finished: unix(j.CompletedAt), Steps: []Step{},
	}
	for _, s := range j.Steps {
		w.Steps = append(w.Steps, Step{
			ID: j.ID*ghStepBase + s.Number, Name: s.Name, State: ghState(s.Status, s.Conclusion),
			Type: "commands", Started: unix(s.StartedAt), Finished: unix(s.CompletedAt),
		})
	}
	return w
}

func (c *ghClient) runs(ctx context.Context, f PipelineFilter, page int) ([]Pipeline, error) {
	q := url.Values{}
	q.Set("page", fmt.Sprint(max(page, 1)))
	q.Set("per_page", fmt.Sprint(pipelinesPerPage))
	if f.Branch != "" {
		q.Set("branch", f.Branch)
	}
	if f.Event != "" {
		q.Set("event", ghEventFilter(f.Event))
	}
	if f.Status != "" {
		q.Set("status", ghStatusFilter(f.Status))
	}
	var r struct {
		Runs []ghRun `json:"workflow_runs"`
	}
	if err := c.get(ctx, c.repoPath()+"/actions/runs?"+q.Encode(), &r); err != nil {
		return nil, err
	}
	out := make([]Pipeline, 0, len(r.Runs))
	for _, run := range r.Runs {
		out = append(out, run.toPipeline())
	}
	return out, nil
}

func (c *ghClient) run(ctx context.Context, id int64) (*Pipeline, error) {
	var run ghRun
	if err := c.get(ctx, fmt.Sprintf("%s/actions/runs/%d", c.repoPath(), id), &run); err != nil {
		return nil, err
	}
	var jobs struct {
		Jobs []ghJob `json:"jobs"`
	}
	if err := c.get(ctx, fmt.Sprintf("%s/actions/runs/%d/jobs?filter=latest&per_page=100", c.repoPath(), id), &jobs); err != nil {
		return nil, err
	}
	p := run.toPipeline()
	for _, j := range jobs.Jobs {
		p.Workflows = append(p.Workflows, j.toWorkflow())
	}
	return &p, nil
}

// errGitHubLogPending is why a running job has no log yet.
var errGitHubLogPending = errors.New("GitHub gives a job's log once the job has finished; it shows here then")

// stepLog returns the part of a job's log that one step printed.
func (c *ghClient) stepLog(ctx context.Context, stepID int64) ([]LogLine, error) {
	jobID, num := stepID/ghStepBase, stepID%ghStepBase
	var job ghJob
	if err := c.get(ctx, fmt.Sprintf("%s/actions/jobs/%d", c.repoPath(), jobID), &job); err != nil {
		return nil, err
	}
	if job.Status != "completed" {
		return nil, errGitHubLogPending
	}
	ctx, cancel := context.WithTimeout(ctx, 2*apiTimeout)
	defer cancel()
	// GitHub answers with a redirect to signed storage; Go drops the token on the way there.
	resp, err := c.do(ctx, fmt.Sprintf("%s/actions/jobs/%d/logs", c.repoPath(), jobID))
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	var from, to time.Time
	for _, s := range job.Steps {
		if s.Number == num {
			from, to = s.StartedAt, s.CompletedAt
		}
	}
	return sliceGitHubLog(io.LimitReader(resp.Body, 64<<20), from, to)
}

// sliceGitHubLog keeps the lines of a job log that belong to one step and drops the stamps.
// GitHub gives a step's start and end only to the second, so the lines are first taken by time
// (within [from, to+1s]) and the edges are then trimmed at the "##[group]" header that opens
// each step: lines of the step before that share its first second, and lines of the next step
// in its last second, are left out. Zero times keep every line.
func sliceGitHubLog(r io.Reader, from, to time.Time) ([]LogLine, error) {
	type stamped struct {
		ts   time.Time
		text string
	}
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64<<10), 4<<20)
	end := to
	if !end.IsZero() {
		end = end.Add(time.Second)
	}
	var kept []stamped
	keep := false // whether the last stamped line was kept
	for sc.Scan() {
		raw := strings.TrimRight(strings.TrimPrefix(sc.Text(), "\uFEFF"), "\r")
		stamp, text, ok := strings.Cut(raw, " ")
		ts, err := time.Parse(time.RFC3339Nano, stamp)
		if !ok || err != nil {
			// a continuation without a stamp belongs to the line before it
			if keep && len(kept) > 0 {
				kept = append(kept, stamped{kept[len(kept)-1].ts, raw})
			}
			continue
		}
		keep = (from.IsZero() || !ts.Before(from)) && (end.IsZero() || ts.Before(end))
		if keep {
			kept = append(kept, stamped{ts, text})
		}
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}

	isGroup := func(t string) bool { return strings.HasPrefix(t, "##[group]") }
	first, last := 0, len(kept)
	if !from.IsZero() {
		for i, l := range kept {
			if l.ts.Sub(from) >= time.Second {
				break
			}
			if isGroup(l.text) {
				first = i
				break
			}
		}
	}
	if !to.IsZero() {
		for i := first + 1; i < len(kept); i++ {
			if !kept[i].ts.Before(to) && isGroup(kept[i].text) {
				last = i
				break
			}
		}
	}

	out := []LogLine{}
	for _, l := range kept[first:last] {
		text, typ := l.text, 0
		switch {
		case text == "##[endgroup]":
			continue
		case isGroup(text):
			text, typ = strings.TrimPrefix(text, "##[group]"), 2
		case strings.HasPrefix(text, "##[error]"):
			text = "Error: " + strings.TrimPrefix(text, "##[error]")
		case strings.HasPrefix(text, "##[warning]"):
			text = "Warning: " + strings.TrimPrefix(text, "##[warning]")
		case strings.HasPrefix(text, "##[notice]"):
			text = "Notice: " + strings.TrimPrefix(text, "##[notice]")
		case strings.HasPrefix(text, "[command]"):
			text, typ = "$ "+strings.TrimPrefix(text, "[command]"), 2
		}
		var rel int64
		if !from.IsZero() {
			rel = max(0, int64(l.ts.Sub(from).Seconds()))
		}
		out = append(out, LogLine{Line: len(out), Time: rel, Text: text, Type: typ})
	}
	return out, nil
}
