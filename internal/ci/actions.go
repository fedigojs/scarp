package ci

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync/atomic"
)

// Actions on a pipeline: approve or decline one that waits for approval, cancel a running one,
// restart a finished one and deploy a commit (Woodpecker). The tool window asks first for each
// of them; the server checks the token's rights.

// actionsAllowed mirrors Settings → Git → CI Tool Window: Allow Actions. Off (the default) keeps
// the tool window read only, here as well as in its buttons.
var actionsAllowed atomic.Bool

// SetActionsAllowed applies the setting.
func SetActionsAllowed(on bool) { actionsAllowed.Store(on) }

var errActionsOff = errors.New("CI actions are off: turn on Settings → Git → CI Tool Window: Allow Actions")

func checkAllowed() error {
	if !actionsAllowed.Load() {
		return errActionsOff
	}
	return nil
}

// errNotOnGitHub is returned for what GitHub Actions has no counterpart of.
var errNotOnGitHub = errors.New("GitHub Actions has no such action; use the run's page on GitHub")

// ApprovePipeline starts a pipeline that waits for approval. On GitHub it approves every
// environment of the run the account may approve.
func (s *Service) ApprovePipeline(root string, number int64) error {
	return s.review(root, number, true)
}

// DeclinePipeline refuses a pipeline that waits for approval; it does not run.
func (s *Service) DeclinePipeline(root string, number int64) error {
	return s.review(root, number, false)
}

func (s *Service) review(root string, number int64, approve bool) error {
	if err := checkAllowed(); err != nil {
		return err
	}
	p, c, gh, err := s.clientFor(root)
	if err != nil {
		return err
	}
	ctx := context.Background()
	if gh != nil {
		return gh.reviewDeployments(ctx, number, approve)
	}
	verb := "decline"
	if approve {
		verb = "approve"
	}
	return c.send(ctx, http.MethodPost, fmt.Sprintf("/repos/%d/pipelines/%d/%s", p.RepoID, number, verb), nil)
}

// CancelPipeline stops a running or queued pipeline.
func (s *Service) CancelPipeline(root string, number int64) error {
	if err := checkAllowed(); err != nil {
		return err
	}
	p, c, gh, err := s.clientFor(root)
	if err != nil {
		return err
	}
	ctx := context.Background()
	if gh != nil {
		resp, err := gh.send(ctx, http.MethodPost, fmt.Sprintf("%s/actions/runs/%d/cancel", gh.repoPath(), number), nil)
		if err == nil {
			resp.Body.Close()
		}
		return err
	}
	return c.send(ctx, http.MethodPost, fmt.Sprintf("/repos/%d/pipelines/%d/cancel", p.RepoID, number), nil)
}

// RestartPipeline runs a finished pipeline again as it was (a deploy deploys again). On GitHub
// onlyFailed reruns just the failed jobs. It returns the new pipeline's number (Woodpecker
// makes a new pipeline; GitHub reruns the same run, so its id).
func (s *Service) RestartPipeline(root string, number int64, onlyFailed bool) (int64, error) {
	if err := checkAllowed(); err != nil {
		return 0, err
	}
	p, c, gh, err := s.clientFor(root)
	if err != nil {
		return 0, err
	}
	ctx := context.Background()
	if gh != nil {
		what := "rerun"
		if onlyFailed {
			what = "rerun-failed-jobs"
		}
		resp, err := gh.send(ctx, http.MethodPost, fmt.Sprintf("%s/actions/runs/%d/%s", gh.repoPath(), number, what), nil)
		if err != nil {
			return 0, err
		}
		resp.Body.Close()
		return number, nil
	}
	var out wpPipeline
	err = c.send(ctx, http.MethodPost, fmt.Sprintf("/repos/%d/pipelines/%d", p.RepoID, number), &out)
	return out.Number, err
}

// DeployPipeline deploys the commit of a pipeline to target with variables (Woodpecker's
// Deploy dialog: SITE=staff…). It returns the deploy pipeline's number.
func (s *Service) DeployPipeline(root string, number int64, target string, variables map[string]string) (int64, error) {
	if err := checkAllowed(); err != nil {
		return 0, err
	}
	target = strings.TrimSpace(target)
	if target == "" {
		return 0, errors.New("name the deploy target")
	}
	p, c, gh, err := s.clientFor(root)
	if err != nil {
		return 0, err
	}
	if gh != nil {
		return 0, errNotOnGitHub
	}
	var out wpPipeline
	err = c.send(context.Background(), http.MethodPost, deployPath(p.RepoID, number, target, variables), &out)
	return out.Number, err
}

// deployPath is the restart request that makes a deploy: Woodpecker takes the event and target
// as parameters, and every other parameter as a variable of the pipeline.
func deployPath(repoID, number int64, target string, variables map[string]string) string {
	q := url.Values{}
	q.Set("event", "deployment")
	q.Set("deploy_to", target)
	for k, v := range variables {
		k = strings.TrimSpace(k)
		if k == "" || k == "event" || k == "deploy_to" || k == "fork" {
			continue
		}
		q.Set(k, v)
	}
	return fmt.Sprintf("/repos/%d/pipelines/%d?%s", repoID, number, q.Encode())
}

type ghPending struct {
	Environment struct {
		ID   int64  `json:"id"`
		Name string `json:"name"`
	} `json:"environment"`
	CanApprove bool `json:"current_user_can_approve"`
}

// reviewDeployments approves or rejects the environments a GitHub run waits for.
func (c *ghClient) reviewDeployments(ctx context.Context, runID int64, approve bool) error {
	var pending []ghPending
	path := fmt.Sprintf("%s/actions/runs/%d/pending_deployments", c.repoPath(), runID)
	if err := c.get(ctx, path, &pending); err != nil {
		return err
	}
	var ids []int64
	var names []string
	for _, p := range pending {
		if p.CanApprove {
			ids = append(ids, p.Environment.ID)
		} else {
			names = append(names, p.Environment.Name)
		}
	}
	if len(ids) == 0 {
		if len(names) > 0 {
			return fmt.Errorf("your GitHub account may not review %s", strings.Join(names, ", "))
		}
		return errors.New("the run waits for nothing this account can approve")
	}
	state := "rejected"
	if approve {
		state = "approved"
	}
	resp, err := c.send(ctx, http.MethodPost, path, map[string]any{
		"environment_ids": ids, "state": state, "comment": "From Scarp",
	})
	if err == nil {
		resp.Body.Close()
	}
	return err
}

// DeployOptions are suggestions for the Deploy dialog.
type DeployOptions struct {
	// Targets deployed to before, most recent first.
	Targets []string `json:"targets"`
	// Variables maps a variable to the values seen: in earlier deploys, and in the pipeline
	// config's conditions (evaluate: 'SITE in ["staff", "all"]').
	Variables map[string][]string `json:"variables"`
}

// DeployOptions collects deploy targets and variables from earlier deploys and the project's
// Woodpecker config.
func (s *Service) DeployOptions(root string) (DeployOptions, error) {
	out := DeployOptions{Targets: []string{}, Variables: map[string][]string{}}
	p, c, gh, err := s.clientFor(root)
	if err != nil {
		return out, err
	}
	if gh != nil {
		return out, errNotOnGitHub
	}
	add := func(k, v string) {
		if k == "" || v == "" || slices.Contains(out.Variables[k], v) {
			return
		}
		out.Variables[k] = append(out.Variables[k], v)
	}
	for _, cond := range configConditions(root) {
		add(cond[0], cond[1])
	}
	list, err := c.pipelines(context.Background(), p.RepoID, PipelineFilter{Event: "deployment"}, 1)
	if err != nil {
		return out, err
	}
	for _, pl := range list {
		if pl.DeployTo != "" && !slices.Contains(out.Targets, pl.DeployTo) {
			out.Targets = append(out.Targets, pl.DeployTo)
		}
		for k, v := range pl.Variables {
			add(k, v)
		}
	}
	for k := range out.Variables {
		sort.Strings(out.Variables[k])
	}
	return out, nil
}

var (
	condIn = regexp.MustCompile(`\b([A-Z][A-Z0-9_]*)\s+in\s+\[([^\]]*)\]`)
	condEq = regexp.MustCompile(`\b([A-Z][A-Z0-9_]*)\s*==\s*["']([^"']+)["']`)
	quoted = regexp.MustCompile(`["']([^"']+)["']`)
)

// configConditions reads the variable values a project's Woodpecker config tests in its
// `evaluate:` conditions, as (name, value) pairs. Woodpecker's own CI_* variables are left out.
func configConditions(root string) [][2]string {
	var files []string
	for _, dir := range []string{".woodpecker", "woodpecker"} {
		for _, ext := range []string{"*.yml", "*.yaml"} {
			m, _ := filepath.Glob(filepath.Join(root, dir, ext))
			files = append(files, m...)
		}
	}
	for _, f := range []string{".woodpecker.yml", ".woodpecker.yaml"} {
		files = append(files, filepath.Join(root, f))
	}
	var out [][2]string
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil || len(b) > 1<<20 {
			continue
		}
		for _, line := range strings.Split(string(b), "\n") {
			_, cond, ok := strings.Cut(line, "evaluate:")
			if !ok {
				continue
			}
			for _, m := range condIn.FindAllStringSubmatch(cond, -1) {
				if strings.HasPrefix(m[1], "CI_") {
					continue
				}
				for _, v := range quoted.FindAllStringSubmatch(m[2], -1) {
					out = append(out, [2]string{m[1], v[1]})
				}
			}
			for _, m := range condEq.FindAllStringSubmatch(cond, -1) {
				if !strings.HasPrefix(m[1], "CI_") {
					out = append(out, [2]string{m[1], m[2]})
				}
			}
		}
	}
	return out
}
