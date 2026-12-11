package git

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"scarp/internal/tools"
)

// CICheckInfo summarizes CI workflow status for a branch or commit.
type CICheckInfo struct {
	Status     string `json:"status"`     // "success" | "failure" | "pending" | "cancelled"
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

	ghTokenOnce sync.Once
	ghTokenVal  string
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

// GetCIStatus fetches latest CI workflow status (GitHub Actions) for branches and commits in repoRoot.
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

	res, err := fetchGitHubCIStatus("https://api.github.com", owner, repo, resolveGitHubToken())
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
		backoffUntil := time.Now().Add(5 * time.Minute)
		if resetStr := strings.TrimSpace(resp.Header.Get("X-RateLimit-Reset")); resetStr != "" {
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
	switch st {
	case "failure":
		return 4
	case "pending":
		return 3
	case "cancelled":
		return 2
	case "success":
		return 1
	default:
		return 0
	}
}

func collapseWorkflowRuns(wfMap map[string]ghWorkflowRun, order []string) CICheckInfo {
	var best ghWorkflowRun
	bestState := ""
	bestPrio := -1
	parts := make([]string, 0, len(order))

	for _, wf := range order {
		r := wfMap[wf]
		st := normalizeRunState(r)
		label := r.Conclusion
		if r.Status != "completed" || label == "" {
			label = r.Status
		}
		parts = append(parts, fmt.Sprintf("%s: %s", wf, label))

		p := statePriority(st)
		if p > bestPrio {
			bestPrio = p
			bestState = st
			best = r
		}
	}

	conc := best.Conclusion
	if best.Status != "completed" || conc == "" {
		conc = best.Status
	}
	return CICheckInfo{
		Status:     bestState,
		Workflow:   best.Name,
		Conclusion: conc,
		URL:        best.HTMLURL,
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

func resolveGitHubToken() string {
	if tok := strings.TrimSpace(os.Getenv("GITHUB_TOKEN")); tok != "" {
		return tok
	}
	if tok := strings.TrimSpace(os.Getenv("GH_TOKEN")); tok != "" {
		return tok
	}
	ghTokenOnce.Do(func() {
		ghBin := tools.FindBinary("gh")
		if ghBin == "" {
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		out, err := exec.CommandContext(ctx, ghBin, "auth", "token").Output()
		if err == nil {
			ghTokenVal = strings.TrimSpace(string(out))
		}
	})
	return ghTokenVal
}
