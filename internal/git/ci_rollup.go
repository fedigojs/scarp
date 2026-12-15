package git

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// The Actions runs list only knows GitHub Actions. A repository built by an outside CI
// (Woodpecker, Drone, Jenkins…) reports back through commit statuses instead, which that list
// never shows, so its commits had no badge at all. The status check rollup carries both kinds
// for every commit, so one GraphQL request covers the recent history of the recent branches.
//
// GraphQL needs a token; without one GetCIStatus stays on the anonymous runs list.

const (
	rollupBranches = 25
	rollupCommits  = 15
	rollupContexts = 50
	// A status left pending this long will not finish: its pipeline was lost or killed without
	// reporting back. Shown as pending, it would keep the UI polling forever.
	ciStalePending = 12 * time.Hour
)

const ciRollupQuery = `query($owner: String!, $name: String!, $branches: Int!, $commits: Int!, $contexts: Int!) {
  repository(owner: $owner, name: $name) {
    refs(refPrefix: "refs/heads/", first: $branches, orderBy: {field: TAG_COMMIT_DATE, direction: DESC}) {
      nodes {
        name
        target {
          ... on Commit {
            history(first: $commits) {
              nodes {
                oid
                statusCheckRollup {
                  contexts(first: $contexts) {
                    nodes {
                      __typename
                      ... on StatusContext { context state description targetUrl createdAt }
                      ... on CheckRun {
                        name status conclusion detailsUrl startedAt completedAt
                        checkSuite { workflowRun { workflow { name } } }
                      }
                    }
                  }
                }
              }
            }
          }
        }
      }
    }
  }
}`

type rollupContext struct {
	Typename string `json:"__typename"`
	// StatusContext
	Context     string `json:"context"`
	State       string `json:"state"`
	Description string `json:"description"`
	TargetURL   string `json:"targetUrl"`
	CreatedAt   string `json:"createdAt"`
	// CheckRun
	Name        string `json:"name"`
	Status      string `json:"status"`
	Conclusion  string `json:"conclusion"`
	DetailsURL  string `json:"detailsUrl"`
	StartedAt   string `json:"startedAt"`
	CompletedAt string `json:"completedAt"`
	CheckSuite  *struct {
		WorkflowRun *struct {
			Workflow *struct {
				Name string `json:"name"`
			} `json:"workflow"`
		} `json:"workflowRun"`
	} `json:"checkSuite"`
}

type rollupCommit struct {
	OID               string `json:"oid"`
	StatusCheckRollup *struct {
		Contexts struct {
			Nodes []rollupContext `json:"nodes"`
		} `json:"contexts"`
	} `json:"statusCheckRollup"`
}

type rollupResponse struct {
	Data struct {
		Repository *struct {
			Refs struct {
				Nodes []struct {
					Name   string `json:"name"`
					Target struct {
						History *struct {
							Nodes []rollupCommit `json:"nodes"`
						} `json:"history"`
					} `json:"target"`
				} `json:"nodes"`
			} `json:"refs"`
		} `json:"repository"`
	} `json:"data"`
	Errors []struct {
		Type    string `json:"type"`
		Message string `json:"message"`
	} `json:"errors"`
}

func fetchGitHubCIRollup(apiBase, owner, repo, token string, now time.Time) (*RepoCIStatus, error) {
	if token == "" {
		return nil, errors.New("the status check rollup needs a GitHub token")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	body, err := json.Marshal(map[string]any{
		"query": ciRollupQuery,
		"variables": map[string]any{
			"owner": owner, "name": repo,
			"branches": rollupBranches, "commits": rollupCommits, "contexts": rollupContexts,
		},
	})
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(apiBase, "/")+"/graphql", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "Scarp-IDE")
	req.Header.Set("Authorization", "Bearer "+token)

	resp, err := (&http.Client{Timeout: 15 * time.Second}).Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusTooManyRequests {
		noteCIRateLimit(resp.Header.Get("X-RateLimit-Reset"))
		return nil, fmt.Errorf("github graphql API rate limited (HTTP %d)", resp.StatusCode)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("github graphql API returned HTTP %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, err
	}
	var parsed rollupResponse
	if err := json.Unmarshal(data, &parsed); err != nil {
		return nil, err
	}
	// GitHub answers GraphQL errors with HTTP 200, rate limiting included.
	if len(parsed.Errors) > 0 {
		for _, e := range parsed.Errors {
			if e.Type == "RATE_LIMITED" {
				noteCIRateLimit("")
			}
		}
		return nil, fmt.Errorf("github graphql: %s", parsed.Errors[0].Message)
	}
	if parsed.Data.Repository == nil {
		return nil, errors.New("github graphql: repository not found")
	}

	out := &RepoCIStatus{
		Provider:  "github",
		RepoSlug:  owner + "/" + repo,
		ByCommit:  map[string]CICheckInfo{},
		ByBranch:  map[string]CICheckInfo{},
		FetchedAt: now.UnixMilli(),
	}
	for _, ref := range parsed.Data.Repository.Refs.Nodes {
		if ref.Target.History == nil {
			continue
		}
		for i, c := range ref.Target.History.Nodes {
			info, ok := rollupCommitInfo(c, now)
			if !ok {
				continue
			}
			out.ByCommit[c.OID] = info
			if i == 0 {
				out.ByBranch[ref.Name] = info
			}
		}
	}
	return out, nil
}

func rollupCommitInfo(c rollupCommit, now time.Time) (CICheckInfo, bool) {
	if c.OID == "" || c.StatusCheckRollup == nil || len(c.StatusCheckRollup.Contexts.Nodes) == 0 {
		return CICheckInfo{}, false
	}
	items := make([]ciItem, 0, len(c.StatusCheckRollup.Contexts.Nodes))
	for _, n := range c.StatusCheckRollup.Contexts.Nodes {
		switch n.Typename {
		case "StatusContext":
			items = append(items, statusContextItem(n, now))
		case "CheckRun":
			items = append(items, checkRunItem(n))
		}
	}
	if len(items) == 0 {
		return CICheckInfo{}, false
	}
	return collapseCIItems(items), true
}

// statusContextItem reads a commit status. Woodpecker names its statuses
// "ci/woodpecker/<event>/<workflow>"; the workflow is what the user knows, so push and
// deployment statuses go by it alone, and other events keep theirs ("pr/build") so a pull
// request run does not merge into the push run of the same workflow.
func statusContextItem(n rollupContext, now time.Time) ciItem {
	name := n.Context
	if rest, ok := strings.CutPrefix(name, "ci/woodpecker/"); ok {
		name = rest
		for _, ev := range []string{"push/", "deployment/"} {
			if r, ok := strings.CutPrefix(name, ev); ok {
				name = r
				break
			}
		}
	}
	it := ciItem{Name: name, Label: strings.ToLower(n.State), URL: n.TargetURL, UpdatedAt: n.CreatedAt}
	switch n.State {
	case "SUCCESS":
		it.State = "success"
	case "PENDING", "EXPECTED":
		// Woodpecker says "Pipeline is pending approval" for a pipeline a maintainer has to
		// approve. It has not started, so it is not shown as running, and however long it waits
		// it is not abandoned.
		if strings.Contains(strings.ToLower(n.Description), "approval") {
			it.State = "approval"
			it.Label = "awaiting approval"
			break
		}
		it.State = "pending"
		if t, err := time.Parse(time.RFC3339, n.CreatedAt); err == nil && now.Sub(t) > ciStalePending {
			it.State = "cancelled"
			it.Label = "pending, stale"
		}
	default: // FAILURE, ERROR
		it.State = "failure"
	}
	return it
}

// checkRunItem reads one job of a check suite. Jobs go by their workflow's name, so the
// summary lists "CI: failure" rather than every job of CI.
func checkRunItem(n rollupContext) ciItem {
	name := n.Name
	if n.CheckSuite != nil && n.CheckSuite.WorkflowRun != nil && n.CheckSuite.WorkflowRun.Workflow != nil &&
		n.CheckSuite.WorkflowRun.Workflow.Name != "" {
		name = n.CheckSuite.WorkflowRun.Workflow.Name
	}
	updated := n.CompletedAt
	if updated == "" {
		updated = n.StartedAt
	}
	it := ciItem{Name: name, URL: n.DetailsURL, UpdatedAt: updated}
	if n.Status == "WAITING" { // a deployment review holds the job
		it.State = "approval"
		it.Label = "awaiting approval"
		return it
	}
	if n.Status != "COMPLETED" {
		it.State = "pending"
		it.Label = strings.ToLower(n.Status)
		return it
	}
	it.Label = strings.ToLower(n.Conclusion)
	switch n.Conclusion {
	case "SUCCESS", "NEUTRAL", "SKIPPED":
		it.State = "success"
	case "CANCELLED", "STALE":
		it.State = "cancelled"
	default: // FAILURE, TIMED_OUT, ACTION_REQUIRED, STARTUP_FAILURE
		it.State = "failure"
	}
	return it
}
