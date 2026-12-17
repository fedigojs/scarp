package ci

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"sync"
	"sync/atomic"

	"gopkg.in/yaml.v3"
)

// Run Workflow: start a GitHub Actions workflow that has a workflow_dispatch trigger, on a
// branch, with the inputs its file declares, like the Run workflow button on GitHub. The form
// is read from the workflow file on the chosen branch, since inputs may differ between
// branches.

// runWorkflowsAllowed mirrors Settings → Git → CI Tool Window: Run Workflows. It is a part of
// Allow Actions: both must be on.
var runWorkflowsAllowed atomic.Bool

// SetRunWorkflowsAllowed applies the setting.
func SetRunWorkflowsAllowed(on bool) { runWorkflowsAllowed.Store(on) }

var errRunWorkflowsOff = errors.New("running workflows is off: turn on Settings → Git → CI Tool Window: Allow Actions and Run Workflows")

// errDispatchNotGitHub: Woodpecker has no workflow_dispatch; its Deploy dialog is the way there.
var errDispatchNotGitHub = errors.New("only GitHub Actions workflows can be run from here; use Deploy on a Woodpecker pipeline")

// DispatchInput is one input of a workflow_dispatch trigger.
type DispatchInput struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	// Type is string, boolean, choice, number or environment.
	Type     string   `json:"type"`
	Default  string   `json:"default"`
	Required bool     `json:"required"`
	Options  []string `json:"options"`
}

// DispatchWorkflow is a workflow that can be run by hand.
type DispatchWorkflow struct {
	ID     int64           `json:"id"`
	Name   string          `json:"name"`
	Path   string          `json:"path"`
	Inputs []DispatchInput `json:"inputs"`
}

// DispatchRefs are the branches a workflow can be run on; Default is the repository's own.
type DispatchRefs struct {
	Default  string   `json:"default"`
	Branches []string `json:"branches"`
}

// DispatchRefs lists the repository's branches on GitHub, the default one first.
func (s *Service) DispatchRefs(root string) (DispatchRefs, error) {
	out := DispatchRefs{Branches: []string{}}
	_, _, gh, err := s.clientFor(root)
	if err != nil {
		return out, err
	}
	if gh == nil {
		return out, errDispatchNotGitHub
	}
	ctx := context.Background()
	var repo struct {
		DefaultBranch string `json:"default_branch"`
	}
	if err := gh.get(ctx, gh.repoPath(), &repo); err != nil {
		return out, err
	}
	out.Default = repo.DefaultBranch
	for page := 1; page <= 5; page++ {
		var list []struct {
			Name string `json:"name"`
		}
		if err := gh.get(ctx, fmt.Sprintf("%s/branches?per_page=100&page=%d", gh.repoPath(), page), &list); err != nil {
			return out, err
		}
		for _, b := range list {
			out.Branches = append(out.Branches, b.Name)
		}
		if len(list) < 100 {
			break
		}
	}
	sort.SliceStable(out.Branches, func(i, j int) bool {
		return out.Branches[i] == out.Default && out.Branches[j] != out.Default
	})
	return out, nil
}

// DispatchWorkflows lists the active workflows that have a workflow_dispatch trigger in their
// file on ref, with that file's inputs. A workflow whose file is not on ref is left out.
func (s *Service) DispatchWorkflows(root, ref string) ([]DispatchWorkflow, error) {
	out := []DispatchWorkflow{}
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return out, errors.New("choose a branch")
	}
	_, _, gh, err := s.clientFor(root)
	if err != nil {
		return out, err
	}
	if gh == nil {
		return out, errDispatchNotGitHub
	}
	ctx := context.Background()
	var list struct {
		Workflows []struct {
			ID    int64  `json:"id"`
			Name  string `json:"name"`
			Path  string `json:"path"`
			State string `json:"state"`
		} `json:"workflows"`
	}
	if err := gh.get(ctx, gh.repoPath()+"/actions/workflows?per_page=100", &list); err != nil {
		return out, err
	}

	found := make([]*DispatchWorkflow, len(list.Workflows))
	errs := make([]error, len(list.Workflows))
	var wg sync.WaitGroup
	sem := make(chan struct{}, 6)
	for i, w := range list.Workflows {
		// Dynamic workflows (Dependabot, CodeQL…) have no file in the repository.
		if w.State != "active" || !strings.HasPrefix(w.Path, ".github/workflows/") {
			continue
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			src, err := gh.file(ctx, w.Path, ref)
			if err != nil {
				var ge *ghError
				if !errors.As(err, &ge) || ge.Status != http.StatusNotFound {
					errs[i] = err
				}
				return
			}
			name, inputs, ok, err := parseDispatch(src)
			if err != nil || !ok {
				return // a file GitHub could not run either
			}
			if name == "" {
				name = w.Name
			}
			found[i] = &DispatchWorkflow{ID: w.ID, Name: name, Path: w.Path, Inputs: inputs}
		}()
	}
	wg.Wait()

	needEnvs := false
	for i, w := range found {
		if w == nil {
			if errs[i] != nil {
				return []DispatchWorkflow{}, errs[i]
			}
			continue
		}
		for _, in := range w.Inputs {
			needEnvs = needEnvs || in.Type == "environment"
		}
		out = append(out, *w)
	}
	if needEnvs {
		envs := gh.environments(ctx)
		for i := range out {
			for j := range out[i].Inputs {
				if out[i].Inputs[j].Type == "environment" {
					out[i].Inputs[j].Options = envs
				}
			}
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name) })
	return out, nil
}

// RunWorkflow starts a workflow on ref with inputs (values as text, as GitHub's form sends
// them). It returns the new run's id when GitHub tells it, else 0.
func (s *Service) RunWorkflow(root string, workflowID int64, ref string, inputs map[string]string) (int64, error) {
	if err := checkAllowed(); err != nil {
		return 0, err
	}
	if !runWorkflowsAllowed.Load() {
		return 0, errRunWorkflowsOff
	}
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return 0, errors.New("choose a branch")
	}
	_, _, gh, err := s.clientFor(root)
	if err != nil {
		return 0, err
	}
	if gh == nil {
		return 0, errDispatchNotGitHub
	}
	return gh.dispatch(context.Background(), workflowID, ref, inputs)
}

func (c *ghClient) dispatch(ctx context.Context, workflowID int64, ref string, inputs map[string]string) (int64, error) {
	if c.token == "" {
		return 0, errors.New("running a workflow needs a GitHub account: add one with access to " + c.repo + " in Settings → Git")
	}
	body := map[string]any{"ref": ref, "return_run_details": true}
	if len(inputs) > 0 {
		body["inputs"] = inputs
	}
	ctx, cancel := context.WithTimeout(ctx, apiTimeout)
	defer cancel()
	resp, err := c.send(ctx, http.MethodPost, fmt.Sprintf("%s/actions/workflows/%d/dispatches", c.repoPath(), workflowID), body)
	if err != nil {
		var ge *ghError
		if errors.As(err, &ge) && !ge.RateLimit && (ge.Status == http.StatusForbidden || ge.Status == http.StatusNotFound) {
			return 0, fmt.Errorf("GitHub refused to run the workflow (%d): the account's token needs write access to Actions "+
				"(fine-grained token: Actions → Read and write; classic token: the repo and workflow scopes)", ge.Status)
		}
		return 0, err
	}
	defer resp.Body.Close()
	var out struct {
		RunID int64 `json:"workflow_run_id"`
	}
	if resp.StatusCode == http.StatusOK {
		_ = json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&out)
	}
	return out.RunID, nil
}

// file reads a file of the repository at ref.
func (c *ghClient) file(ctx context.Context, path, ref string) ([]byte, error) {
	var f struct {
		Content  string `json:"content"`
		Encoding string `json:"encoding"`
	}
	if err := c.get(ctx, c.repoPath()+"/contents/"+escapePath(path)+"?ref="+url.QueryEscape(ref), &f); err != nil {
		return nil, err
	}
	if f.Encoding != "base64" {
		return nil, fmt.Errorf("%s: GitHub sent the file as %q", path, f.Encoding)
	}
	return base64.StdEncoding.DecodeString(strings.ReplaceAll(f.Content, "\n", ""))
}

// environments lists the repository's deployment environments; none when GitHub refuses.
func (c *ghClient) environments(ctx context.Context) []string {
	var r struct {
		Environments []struct {
			Name string `json:"name"`
		} `json:"environments"`
	}
	out := []string{}
	if c.get(ctx, c.repoPath()+"/environments?per_page=100", &r) != nil {
		return out
	}
	for _, e := range r.Environments {
		out = append(out, e.Name)
	}
	return out
}

// parseDispatch reads a workflow file: its name, and whether `on:` has workflow_dispatch and
// with what inputs, in the file's order. `on` may be a word, a list or a map.
func parseDispatch(src []byte) (name string, inputs []DispatchInput, ok bool, err error) {
	var doc yaml.Node
	if err := yaml.Unmarshal(src, &doc); err != nil {
		return "", nil, false, err
	}
	if doc.Kind != yaml.DocumentNode || len(doc.Content) == 0 || doc.Content[0].Kind != yaml.MappingNode {
		return "", nil, false, errors.New("not a workflow")
	}
	top := doc.Content[0]
	if n := mapValue(top, "name"); n != nil && n.Kind == yaml.ScalarNode {
		name = n.Value
	}
	on := mapValue(top, "on")
	if on == nil {
		return name, nil, false, nil
	}
	inputs = []DispatchInput{}
	switch on.Kind {
	case yaml.ScalarNode:
		return name, inputs, on.Value == "workflow_dispatch", nil
	case yaml.SequenceNode:
		for _, e := range on.Content {
			if e.Kind == yaml.ScalarNode && e.Value == "workflow_dispatch" {
				return name, inputs, true, nil
			}
		}
		return name, nil, false, nil
	case yaml.MappingNode:
	default:
		return name, nil, false, nil
	}
	wd, found := mapEntry(on, "workflow_dispatch")
	if !found {
		return name, nil, false, nil
	}
	ins := mapValue(wd, "inputs")
	if ins == nil || ins.Kind != yaml.MappingNode {
		return name, inputs, true, nil
	}
	for i := 0; i+1 < len(ins.Content); i += 2 {
		spec := ins.Content[i+1]
		in := DispatchInput{Name: ins.Content[i].Value, Type: "string", Options: []string{}}
		if v := mapValue(spec, "description"); v != nil {
			in.Description = v.Value
		}
		if v := mapValue(spec, "type"); v != nil && v.Value != "" {
			in.Type = v.Value
		}
		if v := mapValue(spec, "default"); v != nil && v.Kind == yaml.ScalarNode {
			in.Default = v.Value
		}
		if v := mapValue(spec, "required"); v != nil {
			in.Required = v.Value == "true"
		}
		if v := mapValue(spec, "options"); v != nil && v.Kind == yaml.SequenceNode {
			for _, o := range v.Content {
				in.Options = append(in.Options, o.Value)
			}
		}
		if in.Type == "boolean" && in.Default != "true" {
			in.Default = "false"
		}
		inputs = append(inputs, in)
	}
	return name, inputs, true, nil
}

// mapEntry finds key in a mapping; found is true also for a key with no value
// (`workflow_dispatch:`), which comes back as a null scalar.
func mapEntry(m *yaml.Node, key string) (*yaml.Node, bool) {
	if m == nil || m.Kind != yaml.MappingNode {
		return nil, false
	}
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == key {
			return m.Content[i+1], true
		}
	}
	return nil, false
}

func mapValue(m *yaml.Node, key string) *yaml.Node {
	v, _ := mapEntry(m, key)
	return v
}
