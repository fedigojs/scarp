package git

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
)

// CICheckInfo summarizes CI workflow status for a branch or commit.
type CICheckInfo struct {
	Status     string `json:"status"`     // "success" | "failure" | "pending" | "approval" | "cancelled"
	Workflow   string `json:"workflow"`   // primary workflow name (e.g. "CI")
	Conclusion string `json:"conclusion"` // raw conclusion or status
	URL        string `json:"url"`        // clickable URL to the workflow run
	UpdatedAt  string `json:"updatedAt"`
	Summary    string `json:"summary"` // human-readable summary across workflows
}

// RepoCIStatus holds CI check badges mapped by commit SHA and by branch name.
type RepoCIStatus struct {
	Provider  string                 `json:"provider"` // "github" | ""
	RepoSlug  string                 `json:"repoSlug"` // "owner/repo"
	ByCommit  map[string]CICheckInfo `json:"byCommit"` // full 40-char SHA -> status
	ByBranch  map[string]CICheckInfo `json:"byBranch"` // branch name -> latest status
	FetchedAt int64                  `json:"fetchedAt"`
}

type ciCacheEntry struct {
	data *RepoCIStatus
	at   time.Time
}

var (
	ciCacheMu          sync.Mutex
	ciCache            = map[string]ciCacheEntry{}
	ciRateLimitedUntil time.Time
)

const ciCacheTTL = 45 * time.Second

type ghWorkflowRun struct {
	Name       string `json:"name"`
	HeadBranch string `json:"head_branch"`
	HeadSHA    string `json:"head_sha"`
	Status     string `json:"status"`     // "queued" | "in_progress" | "completed"
	Conclusion string `json:"conclusion"` // "success" | "failure" | "cancelled" | "timed_out" | ...
	HTMLURL    string `json:"html_url"`
	UpdatedAt  string `json:"updated_at"`
}

type ghRunsResponse struct {
	WorkflowRuns []ghWorkflowRun `json:"workflow_runs"`
}

// GetCIStatus fetches the latest CI status for branches and commits in repoRoot: GitHub Actions
// and, with a token, commit statuses posted by outside CI such as Woodpecker.
func (s *Service) GetCIStatus(repoRoot string, force bool) (*RepoCIStatus, error) {
	if strings.TrimSpace(repoRoot) == "" {
		return &RepoCIStatus{ByCommit: map[string]CICheckInfo{}, ByBranch: map[string]CICheckInfo{}}, nil
	}

	remoteURL, _, err := runGit(repoRoot, "", "remote", "get-url", "origin")
	if err != nil || strings.TrimSpace(remoteURL) == "" {
		return &RepoCIStatus{ByCommit: map[string]CICheckInfo{}, ByBranch: map[string]CICheckInfo{}}, nil
	}

	owner, repo := parseGitHubRemote(strings.TrimSpace(remoteURL))
	if owner == "" || repo == "" {
		return &RepoCIStatus{ByCommit: map[string]CICheckInfo{}, ByBranch: map[string]CICheckInfo{}}, nil
	}
	slug := owner + "/" + repo

	ciCacheMu.Lock()
	if time.Now().Before(ciRateLimitedUntil) {
		if entry, ok := ciCache[slug]; ok && entry.data != nil {
			stale := entry.data
			ciCacheMu.Unlock()
			return stale, nil
		}
		ciCacheMu.Unlock()
		return &RepoCIStatus{Provider: "github", RepoSlug: slug, ByCommit: map[string]CICheckInfo{}, ByBranch: map[string]CICheckInfo{}}, nil
	}
	if !force {
		if entry, ok := ciCache[slug]; ok && time.Since(entry.at) < ciCacheTTL && entry.data != nil {
			res := entry.data
			ciCacheMu.Unlock()
			return res, nil
		}
	}
	ciCacheMu.Unlock()

	var branches []string
	outside := currentPreferences().CIOutsideStatuses
	if outside {
		branches = recentRemoteBranches(repoRoot, rollupBranches)
	}
	res, err := fetchCIStatus(ciAPIBase, owner, repo, resolveGitHubToken(repoRoot), outside, branches)
	if err != nil {
		// Return stale cached data if available so UI doesn't flicker on transient offline errors.
		ciCacheMu.Lock()
		if entry, ok := ciCache[slug]; ok && entry.data != nil {
			stale := entry.data
			ciCacheMu.Unlock()
			return stale, nil
		}
		ciCacheMu.Unlock()
		return &RepoCIStatus{
			Provider: "github",
			RepoSlug: slug,
			ByCommit: map[string]CICheckInfo{},
			ByBranch: map[string]CICheckInfo{},
		}, nil
	}

	ciCacheMu.Lock()
	ciCache[slug] = ciCacheEntry{data: res, at: time.Now()}
	ciCacheMu.Unlock()
	return res, nil
}

// ciAPIBase is a variable so tests can point it at httptest.
var ciAPIBase = "https://api.github.com"

// fetchCIStatus reads the status check rollup when outside statuses are switched on and there is
// a token, which covers outside CI systems as well as Actions, and falls back to the anonymous
// Actions runs list otherwise or when the rollup fails (a token without access to statuses, a
// GraphQL outage). A rate limit is not retried on the other API: both count against the same
// account.
func fetchCIStatus(apiBase, owner, repo, token string, outside bool, branches []string) (*RepoCIStatus, error) {
	if outside && token != "" && len(branches) > 0 {
		res, err := fetchGitHubCIRollup(apiBase, owner, repo, token, branches, time.Now())
		if err == nil {
			return res, nil
		}
		ciCacheMu.Lock()
		limited := time.Now().Before(ciRateLimitedUntil)
		ciCacheMu.Unlock()
		if limited {
			return nil, err
		}
	}
	return fetchGitHubCIStatus(apiBase, owner, repo, token)
}

// OpenExternalURL opens an http(s) URL in the OS default browser.
func (s *Service) OpenExternalURL(rawURL string) error {
	rawURL = strings.TrimSpace(rawURL)
	if !strings.HasPrefix(rawURL, "https://") && !strings.HasPrefix(rawURL, "http://") {
		return errors.New("only http(s) URLs are allowed")
	}
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", rawURL)
	case "linux":
		cmd = exec.Command("xdg-open", rawURL)
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", rawURL)
	default:
		return fmt.Errorf("open URL not supported on %s", runtime.GOOS)
	}
	return cmd.Start()
}

func fetchGitHubCIStatus(apiBase string, owner string, repo string, token string) (*RepoCIStatus, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	endpoint := fmt.Sprintf("%s/repos/%s/%s/actions/runs?per_page=60", strings.TrimRight(apiBase, "/"), owner, repo)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "Scarp-IDE")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}

	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusTooManyRequests {
		noteCIRateLimit(resp.Header.Get("X-RateLimit-Reset"))
		return nil, fmt.Errorf("github actions API rate limited (HTTP %d)", resp.StatusCode)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("github actions API returned HTTP %d", resp.StatusCode)
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, 2*1024*1024))
	if err != nil {
		return nil, err
	}
	var parsed ghRunsResponse
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, err
	}

	return aggregateGitHubRuns(owner+"/"+repo, parsed.WorkflowRuns), nil
}

// noteCIRateLimit stops CI polling until GitHub's reset time (X-RateLimit-Reset, Unix seconds)
// or, without a usable one, for five minutes.
func noteCIRateLimit(resetHeader string) {
	backoffUntil := time.Now().Add(5 * time.Minute)
	if resetStr := strings.TrimSpace(resetHeader); resetStr != "" {
		if unixSec, err := strconv.ParseInt(resetStr, 10, 64); err == nil {
			resetAt := time.Unix(unixSec, 0)
			if resetAt.After(time.Now()) && resetAt.Before(time.Now().Add(65*time.Minute)) {
				backoffUntil = resetAt
			}
		}
	}
	ciCacheMu.Lock()
	ciRateLimitedUntil = backoffUntil
	ciCacheMu.Unlock()
}

func aggregateGitHubRuns(slug string, runs []ghWorkflowRun) *RepoCIStatus {
	// Runs from GitHub API are ordered newest-first.
	// Keep the latest run per (commit, workflow) and per (branch, workflow).
	byCommitWf := map[string]map[string]ghWorkflowRun{}
	byBranchWf := map[string]map[string]ghWorkflowRun{}
	commitWfOrder := map[string][]string{}
	branchWfOrder := map[string][]string{}

	for _, r := range runs {
		wf := strings.TrimSpace(r.Name)
		if wf == "" {
			wf = "Workflow"
		}
		if r.HeadSHA != "" {
			if byCommitWf[r.HeadSHA] == nil {
				byCommitWf[r.HeadSHA] = map[string]ghWorkflowRun{}
			}
			if _, seen := byCommitWf[r.HeadSHA][wf]; !seen {
				byCommitWf[r.HeadSHA][wf] = r
				commitWfOrder[r.HeadSHA] = append(commitWfOrder[r.HeadSHA], wf)
			}
		}
		if r.HeadBranch != "" {
			if byBranchWf[r.HeadBranch] == nil {
				byBranchWf[r.HeadBranch] = map[string]ghWorkflowRun{}
			}
			if _, seen := byBranchWf[r.HeadBranch][wf]; !seen {
				byBranchWf[r.HeadBranch][wf] = r
				branchWfOrder[r.HeadBranch] = append(branchWfOrder[r.HeadBranch], wf)
			}
		}
	}

	out := &RepoCIStatus{
		Provider:  "github",
		RepoSlug:  slug,
		ByCommit:  make(map[string]CICheckInfo, len(byCommitWf)),
		ByBranch:  make(map[string]CICheckInfo, len(byBranchWf)),
		FetchedAt: time.Now().UnixMilli(),
	}

	for sha, wfMap := range byCommitWf {
		out.ByCommit[sha] = collapseWorkflowRuns(wfMap, commitWfOrder[sha])
	}
	for br, wfMap := range byBranchWf {
		out.ByBranch[br] = collapseWorkflowRuns(wfMap, branchWfOrder[br])
	}
	return out
}

func normalizeRunState(r ghWorkflowRun) string {
	if r.Status == "waiting" { // a deployment review holds the run
		return "approval"
	}
	if r.Status != "completed" {
		return "pending"
	}
	switch r.Conclusion {
	case "success", "neutral", "skipped":
		return "success"
	case "cancelled":
		return "cancelled"
	default:
		return "failure"
	}
}

func statePriority(st string) int {
	// A run that is going outranks one waiting for a person: the badge says what moves now.
	switch st {
	case "failure":
		return 5
	case "pending":
		return 4
	case "approval":
		return 3
	case "cancelled":
		return 2
	case "success":
		return 1
	default:
		return 0
	}
}

// ciItem is one CI signal on a commit, whatever reported it: a GitHub Actions run or job, or a
// commit status posted by an outside CI such as Woodpecker.
type ciItem struct {
	Name      string // what the user knows it by: workflow name, or Woodpecker workflow
	State     string // success | failure | pending | approval | cancelled
	Label     string // raw state shown in the summary
	URL       string
	UpdatedAt string
}

func collapseWorkflowRuns(wfMap map[string]ghWorkflowRun, order []string) CICheckInfo {
	items := make([]ciItem, 0, len(order))
	for _, wf := range order {
		r := wfMap[wf]
		label := r.Conclusion
		if r.Status != "completed" || label == "" {
			label = r.Status
		}
		if r.Status == "waiting" {
			label = "awaiting approval"
		}
		items = append(items, ciItem{Name: r.Name, State: normalizeRunState(r), Label: label, URL: r.HTMLURL, UpdatedAt: r.UpdatedAt})
	}
	return collapseCIItems(items)
}

// collapseCIItems folds the signals of one commit into one badge. Items sharing a name (the jobs
// of one workflow) become one entry carrying the worst state; the badge takes the worst entry,
// and the summary lists every entry in the order first seen.
func collapseCIItems(items []ciItem) CICheckInfo {
	byName := map[string]ciItem{}
	order := make([]string, 0, len(items))
	for _, it := range items {
		if it.Name == "" {
			it.Name = "Workflow"
		}
		prev, seen := byName[it.Name]
		if !seen {
			order = append(order, it.Name)
		}
		if !seen || statePriority(it.State) > statePriority(prev.State) {
			byName[it.Name] = it
		}
	}

	var best ciItem
	bestPrio := -1
	parts := make([]string, 0, len(order))
	for _, name := range order {
		it := byName[name]
		parts = append(parts, fmt.Sprintf("%s: %s", name, it.Label))
		if p := statePriority(it.State); p > bestPrio {
			bestPrio = p
			best = it
		}
	}
	return CICheckInfo{
		Status:     best.State,
		Workflow:   best.Name,
		Conclusion: best.Label,
		URL:        best.URL,
		UpdatedAt:  best.UpdatedAt,
		Summary:    strings.Join(parts, " · "),
	}
}

func parseGitHubRemote(raw string) (string, string) {
	raw = strings.TrimSpace(raw)
	raw = strings.TrimSuffix(raw, ".git")
	raw = strings.TrimSuffix(raw, "/")

	var path string
	switch {
	case strings.HasPrefix(raw, "https://github.com/"):
		path = strings.TrimPrefix(raw, "https://github.com/")
	case strings.HasPrefix(raw, "http://github.com/"):
		path = strings.TrimPrefix(raw, "http://github.com/")
	case strings.HasPrefix(raw, "git@github.com:"):
		path = strings.TrimPrefix(raw, "git@github.com:")
	case strings.HasPrefix(raw, "ssh://git@github.com/"):
		path = strings.TrimPrefix(raw, "ssh://git@github.com/")
	default:
		return "", ""
	}

	parts := strings.Split(path, "/")
	if len(parts) < 2 || parts[0] == "" || parts[1] == "" {
		return "", ""
	}
	return parts[0], parts[1]
}

// resolveGitHubToken is the token for background CI polling: the project's account when it has
// one; when the account can't be used (not chosen yet) the request goes out anonymously rather
// than with somebody else's token. Polling never asks the user anything.
func resolveGitHubToken(root string) string {
	tok, _, _, err := githubTokenFor(root)
	if err != nil {
		return ""
	}
	return tok
}
