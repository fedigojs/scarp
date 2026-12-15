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
	"sync"
	"time"
)

// The Actions runs list only knows GitHub Actions. A repository built by an outside CI
// (Woodpecker, Drone, Jenkins…) reports back through commit statuses instead, which that list
// never shows, so its commits had no badge at all. The status check rollup carries both kinds
// for every commit, so one GraphQL request covers the recent history of the recent branches.
//
// Which branches are recent is read from the local remote-tracking refs: GitHub's own ref
// ordering (TAG_COMMIT_DATE) does not order branches by their last commit, and it left the
// active ones (dev, the branch being worked on) out.
//
// GraphQL needs a token; without one GetCIStatus stays on the anonymous runs list.

const (
	rollupBranches = 25
	rollupCommits  = 15
	rollupContexts = 50
	// Commits whose rollup has a run awaiting approval get their status history read (one REST
	// request each), up to this many per refresh; the answers are kept (see lookbackCache).
	rollupLookbacks = 30
	// A status left pending this long will not finish: its pipeline was lost or killed without
	// reporting back. Shown as pending, it would keep the UI polling forever.
	ciStalePending = 12 * time.Hour
)

const rollupCommitFragment = `fragment CICommit on Commit {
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
}`

const rollupRefFragment = `fragment CIRef on Ref {
  name
  target {
    ... on Commit {
      history(first: $commits) {
        nodes { ...CICommit }
      }
    }
  }
}
` + rollupCommitFragment

// rollupQuery asks for each branch under an alias (b0, b1…), its name passed as a variable so
// no branch name is ever spliced into the query text.
func rollupQuery(branches []string) (string, map[string]any) {
	var decl, sel strings.Builder
	vars := map[string]any{}
	for i, br := range branches {
		fmt.Fprintf(&decl, ", $r%d: String!", i)
		fmt.Fprintf(&sel, "    b%d: ref(qualifiedName: $r%d) { ...CIRef }\n", i, i)
		vars[fmt.Sprintf("r%d", i)] = "refs/heads/" + br
	}
	q := "query($owner: String!, $name: String!, $commits: Int!, $contexts: Int!" + decl.String() + ") {\n" +
		"  repository(owner: $owner, name: $name) {\n" + sel.String() + "  }\n}\n" + rollupRefFragment
	return q, vars
}

// recentRemoteBranches lists the branches of origin with the newest commits first, as their
// names on the server.
func recentRemoteBranches(repoRoot string, max int) []string {
	out, _, err := runGit(repoRoot, "", "for-each-ref", "--sort=-committerdate",
		"--format=%(refname)", "refs/remotes/origin/")
	if err != nil {
		return nil
	}
	var res []string
	for _, line := range strings.Split(out, "\n") {
		name, ok := strings.CutPrefix(strings.TrimSpace(line), "refs/remotes/origin/")
		if !ok || name == "" || name == "HEAD" {
			continue
		}
		res = append(res, name)
		if len(res) == max {
			break
		}
	}
	return res
}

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

type rollupRef struct {
	Name   string `json:"name"`
	Target struct {
		History *struct {
			Nodes []rollupCommit `json:"nodes"`
		} `json:"history"`
	} `json:"target"`
}

type rollupResponse struct {
	Data struct {
		// b0, b1… (branches) or c0, c1… (commits) in the order asked; null for one the server
		// does not have.
		Repository map[string]json.RawMessage `json:"repository"`
	} `json:"data"`
	Errors []struct {
		Type    string `json:"type"`
		Message string `json:"message"`
	} `json:"errors"`
}

func fetchGitHubCIRollup(apiBase, owner, repo, token string, branches []string, now time.Time) (*RepoCIStatus, error) {
	if token == "" {
		return nil, errors.New("the status check rollup needs a GitHub token")
	}
	if len(branches) == 0 {
		return nil, errors.New("no remote branches to read CI for")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	query, vars := rollupQuery(branches)
	vars["owner"], vars["name"] = owner, repo
	vars["commits"], vars["contexts"] = rollupCommits, rollupContexts
	repoData, err := postCIGraphQL(ctx, apiBase, token, query, vars)
	if err != nil {
		return nil, err
	}

	out := &RepoCIStatus{
		Provider:  "github",
		RepoSlug:  owner + "/" + repo,
		ByCommit:  map[string]CICheckInfo{},
		ByBranch:  map[string]CICheckInfo{},
		FetchedAt: now.UnixMilli(),
	}
	// First every commit's own items, in branch order; then the look-backs, side by side.
	itemsOf := map[string][]ciItem{}
	var order []string
	heads := map[string]string{} // branch -> head commit
	for i := range branches {
		var ref *rollupRef
		if raw := repoData[fmt.Sprintf("b%d", i)]; len(raw) > 0 {
			_ = json.Unmarshal(raw, &ref)
		}
		if ref == nil || ref.Target.History == nil {
			continue
		}
		for j, c := range ref.Target.History.Nodes {
			if _, seen := itemsOf[c.OID]; !seen {
				items, ok := rollupCommitItems(c, now)
				if !ok {
					continue
				}
				itemsOf[c.OID] = items
				order = append(order, c.OID)
			}
			if j == 0 {
				heads[ref.Name] = c.OID
			}
		}
	}
	settleAll(ctx, apiBase, owner, repo, token, order, itemsOf)

	for sha, items := range itemsOf {
		out.ByCommit[sha] = collapseCIItems(items)
	}
	for br, sha := range heads {
		if info, ok := out.ByCommit[sha]; ok {
			out.ByBranch[br] = info
		}
	}
	return out, nil
}

// settleAll runs settleApprovals for the commits that have a run awaiting approval: from the
// cache when it has the answer, otherwise up to rollupLookbacks new reads, a few at a time.
func settleAll(ctx context.Context, apiBase, owner, repo, token string, order []string, itemsOf map[string][]ciItem) {
	type job struct{ sha, key string }
	var jobs []job
	for _, sha := range order {
		items := itemsOf[sha]
		if !hasApproval(items) {
			continue
		}
		key := lookbackKey(owner+"/"+repo, sha, items)
		if settled, ok := lookbackCache.get(key); ok {
			itemsOf[sha] = settled
			continue
		}
		if len(jobs) < rollupLookbacks {
			jobs = append(jobs, job{sha, key})
		}
	}

	results := make([][]ciItem, len(jobs))
	var wg sync.WaitGroup
	sem := make(chan struct{}, 6)
	for i, j := range jobs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			if settled, ok := settleApprovals(ctx, apiBase, owner, repo, token, j.sha, itemsOf[j.sha]); ok {
				results[i] = settled
			}
		}()
	}
	wg.Wait()
	for i, j := range jobs {
		if results[i] != nil {
			lookbackCache.put(j.key, results[i])
			itemsOf[j.sha] = results[i]
		}
	}
}

// postCIGraphQL sends one GraphQL request and returns the fields of its repository object.
func postCIGraphQL(ctx context.Context, apiBase, token, query string, vars map[string]any) (map[string]json.RawMessage, error) {
	body, err := json.Marshal(map[string]any{"query": query, "variables": vars})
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
	if len(parsed.Data.Repository) == 0 {
		return nil, errors.New("github graphql: repository not found")
	}
	return parsed.Data.Repository, nil
}

func rollupCommitInfo(c rollupCommit, now time.Time) (CICheckInfo, bool) {
	items, ok := rollupCommitItems(c, now)
	if !ok {
		return CICheckInfo{}, false
	}
	return collapseCIItems(items), true
}

func rollupCommitItems(c rollupCommit, now time.Time) ([]ciItem, bool) {
	if c.OID == "" || c.StatusCheckRollup == nil || len(c.StatusCheckRollup.Contexts.Nodes) == 0 {
		return nil, false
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
	return items, len(items) > 0
}

func hasApproval(items []ciItem) bool {
	for _, it := range items {
		if it.State == "approval" {
			return true
		}
	}
	return false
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

// settleApprovals looks behind a status awaiting approval. GitHub keeps one status per commit
// and context, the newest; pushing a commit that dev already built to another branch posts a
// new "pending approval" status over dev's green one. The commit was built, so its badge should
// say so: the newest finished result of the same workflow replaces the waiting one, and the
// summary still mentions the run that waits. ok is false when the history could not be read.
func settleApprovals(ctx context.Context, apiBase, owner, repo, token, sha string, items []ciItem) ([]ciItem, bool) {
	var statuses []struct {
		Context     string `json:"context"`
		State       string `json:"state"`
		Description string `json:"description"`
		TargetURL   string `json:"target_url"`
		CreatedAt   string `json:"created_at"`
	}
	endpoint := fmt.Sprintf("%s/repos/%s/%s/commits/%s/statuses?per_page=100", strings.TrimRight(apiBase, "/"), owner, repo, sha)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return items, false
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "Scarp-IDE")
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := (&http.Client{Timeout: 10 * time.Second}).Do(req)
	if err != nil {
		return items, false
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return items, false
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 2<<20)).Decode(&statuses); err != nil {
		return items, false
	}

	// Newest first: the first finished status of a context is its latest result.
	finished := map[string]ciItem{}
	for _, st := range statuses {
		if st.State == "pending" {
			continue
		}
		it := statusContextItem(rollupContext{
			Context: st.Context, State: strings.ToUpper(st.State), Description: st.Description,
			TargetURL: st.TargetURL, CreatedAt: st.CreatedAt,
		}, time.Time{})
		if _, seen := finished[it.Name]; !seen {
			finished[it.Name] = it
		}
	}
	out := make([]ciItem, len(items))
	for i, it := range items {
		if done, ok := finished[it.Name]; ok && it.State == "approval" {
			done.Label += ", rerun awaiting approval"
			it = done
		}
		out[i] = it
	}
	return out, true
}

// lookbackCache keeps what settleApprovals read. A commit's status history only grows, so the
// answer holds until the rollup changes: the key carries the time of every waiting status, and a
// new run posts a newer one.
var lookbackCache = &settledCache{m: map[string][]ciItem{}}

type settledCache struct {
	mu sync.Mutex
	m  map[string][]ciItem
}

func (c *settledCache) get(key string) ([]ciItem, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	v, ok := c.m[key]
	return v, ok
}

func (c *settledCache) put(key string, v []ciItem) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.m) >= 5000 { // bounded: start over rather than grow for the life of the app
		c.m = map[string][]ciItem{}
	}
	c.m[key] = v
}

func lookbackKey(slug, sha string, items []ciItem) string {
	var b strings.Builder
	b.WriteString(slug + "@" + sha)
	for _, it := range items {
		if it.State == "approval" {
			b.WriteString("|" + it.Name + "=" + it.UpdatedAt)
		}
	}
	return b.String()
}
