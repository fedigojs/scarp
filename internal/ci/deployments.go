package ci

import (
	"context"
	"fmt"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"time"

	"scarp/internal/fsutil"
)

// Deployment is what one deploy target (an environment) runs now and what was tried last.
type Deployment struct {
	Target string `json:"target"`
	// Current is the newest successful deploy: what the target runs. Nil when none is known.
	Current *Pipeline `json:"current"`
	// Latest is the newest deploy when it is not Current (running, failed, awaiting approval).
	Latest *Pipeline `json:"latest"`
}

// deployPages bounds the history read for deployments: targets deployed to less recently than
// that show only what was found.
const deployPages = 4

// Deployments lists the project's deploy targets, the one deployed to most recently first.
func (s *Service) Deployments(root string) ([]Deployment, error) {
	p, c, gh, err := s.clientFor(root)
	if err != nil {
		return nil, err
	}
	ctx := context.Background()
	if gh != nil {
		return gh.deployments(ctx)
	}
	var all []Pipeline
	for page := 1; page <= deployPages; page++ {
		list, err := c.pipelines(ctx, p.RepoID, PipelineFilter{Event: "deployment"}, page)
		if err != nil {
			return nil, err
		}
		for _, pl := range list {
			all = append(all, pl.toPipeline(p.WebURL))
		}
		if len(list) < pipelinesPerPage || allSettled(all) {
			break
		}
	}
	return groupDeployments(all), nil
}

// allSettled tells whether every target seen so far already has a successful deploy, so older
// pages cannot change the answer.
func allSettled(list []Pipeline) bool {
	ok := map[string]bool{}
	for _, p := range list {
		ok[p.DeployTo] = ok[p.DeployTo] || p.Status == "success"
	}
	for _, v := range ok {
		if !v {
			return false
		}
	}
	return true
}

// groupDeployments folds deploys, newest first, into one entry per target.
func groupDeployments(list []Pipeline) []Deployment {
	byTarget := map[string]*Deployment{}
	var order []string
	for i := range list {
		p := list[i]
		d := byTarget[p.DeployTo]
		if d == nil {
			d = &Deployment{Target: p.DeployTo}
			byTarget[p.DeployTo] = d
			order = append(order, p.DeployTo)
			if p.Status != "success" {
				d.Latest = &p
			}
		}
		if d.Current == nil && p.Status == "success" {
			d.Current = &p
		}
	}
	out := make([]Deployment, 0, len(order))
	for _, t := range order {
		out = append(out, *byTarget[t])
	}
	return out
}

type ghDeployment struct {
	ID          int64     `json:"id"`
	SHA         string    `json:"sha"`
	Ref         string    `json:"ref"`
	Environment string    `json:"environment"`
	Description string    `json:"description"`
	CreatedAt   time.Time `json:"created_at"`
	Creator     struct {
		Login string `json:"login"`
	} `json:"creator"`
}

type ghDeploymentStatus struct {
	State     string    `json:"state"`
	TargetURL string    `json:"target_url"`
	LogURL    string    `json:"log_url"`
	CreatedAt time.Time `json:"created_at"`
}

// ghDeployChecks bounds the status lookups per environment while looking for its last success.
const ghDeployChecks = 5

var ghRunURL = regexp.MustCompile(`/actions/runs/(\d+)`)

func (c *ghClient) deployments(ctx context.Context) ([]Deployment, error) {
	var list []ghDeployment
	if err := c.get(ctx, c.repoPath()+"/deployments?per_page=100", &list); err != nil {
		return nil, err
	}
	byEnv := map[string][]ghDeployment{}
	var order []string
	for _, d := range list {
		if _, ok := byEnv[d.Environment]; !ok {
			order = append(order, d.Environment)
		}
		byEnv[d.Environment] = append(byEnv[d.Environment], d)
	}
	out := []Deployment{}
	for _, env := range order {
		dep := Deployment{Target: env}
		for i, d := range byEnv[env] {
			if i >= ghDeployChecks {
				break
			}
			var st []ghDeploymentStatus
			if err := c.get(ctx, fmt.Sprintf("%s/deployments/%d/statuses?per_page=1", c.repoPath(), d.ID), &st); err != nil {
				return nil, err
			}
			p := ghDeployPipeline(d, st)
			if i == 0 && p.Status != "success" {
				dep.Latest = &p
			}
			// GitHub marks an older success "inactive" once a newer one succeeds.
			if p.Status == "success" || (len(st) > 0 && st[0].State == "inactive") {
				p.Status = "success"
				dep.Current = &p
				break
			}
		}
		out = append(out, dep)
	}
	sort.SliceStable(out, func(i, j int) bool { return newest(out[i]) > newest(out[j]) })
	return out, nil
}

func newest(d Deployment) int64 {
	var t int64
	for _, p := range []*Pipeline{d.Current, d.Latest} {
		if p != nil && p.Created > t {
			t = p.Created
		}
	}
	return t
}

func ghDeployPipeline(d ghDeployment, st []ghDeploymentStatus) Pipeline {
	p := Pipeline{
		Status: "pending", Event: "deployment", Branch: d.Ref, Commit: d.SHA, Message: d.Description,
		Author: d.Creator.Login, DeployTo: d.Environment, Created: unix(d.CreatedAt),
		Errors: []string{}, Workflows: []Workflow{},
	}
	if len(st) == 0 {
		return p
	}
	s := st[0]
	switch s.State {
	case "success", "inactive":
		p.Status = "success"
	case "failure", "error":
		p.Status = "failure"
	case "in_progress":
		p.Status = "running"
	case "queued", "pending":
		p.Status = "pending"
	}
	if s.State != "in_progress" && s.State != "queued" && s.State != "pending" {
		p.Finished = unix(s.CreatedAt)
	}
	for _, u := range []string{s.LogURL, s.TargetURL} {
		if m := ghRunURL.FindStringSubmatch(u); m != nil {
			if id, err := strconv.ParseInt(m[1], 10, 64); err == nil {
				p.Number = id
				p.WebURL = u
				break
			}
		}
		if p.WebURL == "" {
			if _, err := url.Parse(u); err == nil {
				p.WebURL = u
			}
		}
	}
	return p
}

// SaveLog writes a step's log (as shown, colours removed) to dest, a file the user picked.
func (s *Service) SaveLog(dest, text string) error {
	return fsutil.WriteFileAtomic(dest, []byte(text), 0o644)
}
