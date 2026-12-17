package git

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"scarp/internal/gitaccounts"
)

// GitHub Pull Requests for the repository's "origin" remote (github.com only).

const (
	githubAPI        = "https://api.github.com"
	githubAPITimeout = 20 * time.Second
	maxPatchBytes    = 400 << 10
)

// githubAPIBase is a variable so tests can point it at httptest.
var githubAPIBase = githubAPI

// GitHubAuthStatus tells the UI whether PR features can work.
type GitHubAuthStatus struct {
	RepoSlug    string `json:"repoSlug"`    // "owner/repo", "" when origin is not on github.com
	HasToken    bool   `json:"hasToken"`    // a token is available
	TokenSource string `json:"tokenSource"` // "project" | "env" | "scarp" | "account" | "gh" | ""
	Login       string `json:"login"`       // authenticated user, when the token works
	Account     string `json:"account"`     // the project's Git account, when it is used
	// NeedsAccount: the project has no Git account yet; the UI asks which one to use.
	NeedsAccount bool   `json:"needsAccount"`
	Error        string `json:"error"`
}

// PullRequestSummary is one row of the PR list.
type PullRequestSummary struct {
	Number    int      `json:"number"`
	Title     string   `json:"title"`
	State     string   `json:"state"` // "open" | "closed" | "merged"
	Draft     bool     `json:"draft"`
	Author    string   `json:"author"`
	HeadRef   string   `json:"headRef"`
	BaseRef   string   `json:"baseRef"`
	UpdatedAt string   `json:"updatedAt"`
	URL       string   `json:"url"`
	Labels    []string `json:"labels"`
	Comments  int      `json:"comments"`
}

// PullRequestCheck is a CI check run or commit status on the PR head.
type PullRequestCheck struct {
	Name       string `json:"name"`
	Status     string `json:"status"`     // "queued" | "in_progress" | "completed"
	Conclusion string `json:"conclusion"` // "success" | "failure" | "neutral" | "cancelled" | "skipped" | "timed_out" | "action_required" | ""
	URL        string `json:"url"`
}

// PullRequestReview is a submitted review.
type PullRequestReview struct {
	Author      string `json:"author"`
	State       string `json:"state"` // APPROVED | CHANGES_REQUESTED | COMMENTED | DISMISSED
	SubmittedAt string `json:"submittedAt"`
	Body        string `json:"body"`
}

// PullRequestComment is a conversation or inline review comment.
type PullRequestComment struct {
	ID        int64           `json:"id"`     // REST id (0 for review summaries)
	NodeID    string          `json:"nodeId"` // GraphQL id, for reactions
	Kind      string          `json:"kind"`   // CommentKindIssue | CommentKindReview | CommentKindReviewSummary
	Reactions []ReactionGroup `json:"reactions"`
	Author    string          `json:"author"`
	Body      string          `json:"body"`
	CreatedAt string          `json:"createdAt"`
	Path      string          `json:"path"` // inline review comments only
	Line      int             `json:"line"`
	URL       string          `json:"url"`
}

// PullRequestDetail is everything the PR view shows.
type PullRequestDetail struct {
	PullRequestSummary
	Body               string                    `json:"body"`
	HeadSHA            string                    `json:"headSha"`
	HeadRepo           string                    `json:"headRepo"` // "owner/repo" of the head branch
	IsFork             bool                      `json:"isFork"`
	Mergeable          *bool                     `json:"mergeable"`
	MergeableState     string                    `json:"mergeableState"`
	Additions          int                       `json:"additions"`
	Deletions          int                       `json:"deletions"`
	ChangedFiles       int                       `json:"changedFiles"`
	Commits            int                       `json:"commits"`
	RequestedReviewers []string                  `json:"requestedReviewers"`
	Assignees          []string                  `json:"assignees"`
	Milestone          *GitHubMilestone          `json:"milestone"`
	Checks             []PullRequestCheck        `json:"checks"`
	Reviews            []PullRequestReview       `json:"reviews"`
	Comments           []PullRequestComment      `json:"commentList"`
	Threads            []PullRequestReviewThread `json:"threads"`
	MergeStatus        *PullRequestMergeStatus   `json:"mergeStatus,omitempty"`
}

// PullRequestFile is one changed file with its unified diff hunk text.
type PullRequestFile struct {
	Filename         string `json:"filename"`
	PreviousFilename string `json:"previousFilename"`
	Status           string `json:"status"` // added | removed | modified | renamed | ...
	Additions        int    `json:"additions"`
	Deletions        int    `json:"deletions"`
	Patch            string `json:"patch"`
	PatchTruncated   bool   `json:"patchTruncated"`
}

// CreatePullRequestOptions describes a new PR.
type CreatePullRequestOptions struct {
	Base  string `json:"base"`
	Head  string `json:"head"`
	Title string `json:"title"`
	Body  string `json:"body"`
	Draft bool   `json:"draft"`

	Reviewers []string `json:"reviewers"`
	Assignees []string `json:"assignees"`
	Labels    []string `json:"labels"`
	Milestone int      `json:"milestone"` // 0 = none
}

// ---- GitHub REST helpers ----

type ghUser struct {
	Login string `json:"login"`
}

type ghLabel struct {
	Name string `json:"name"`
}

type ghRef struct {
	Ref  string `json:"ref"`
	SHA  string `json:"sha"`
	Repo *struct {
		FullName string `json:"full_name"`
	} `json:"repo"`
}

type ghPull struct {
	Number             int       `json:"number"`
	Title              string    `json:"title"`
	State              string    `json:"state"`
	Draft              bool      `json:"draft"`
	MergedAt           *string   `json:"merged_at"`
	Merged             bool      `json:"merged"`
	User               ghUser    `json:"user"`
	Head               ghRef     `json:"head"`
	Base               ghRef     `json:"base"`
	UpdatedAt          string    `json:"updated_at"`
	HTMLURL            string    `json:"html_url"`
	Labels             []ghLabel `json:"labels"`
	Comments           int       `json:"comments"`
	ReviewComments     int       `json:"review_comments"`
	Body               *string   `json:"body"`
	Mergeable          *bool     `json:"mergeable"`
	MergeableState     string    `json:"mergeable_state"`
	Additions          int       `json:"additions"`
	Deletions          int       `json:"deletions"`
	ChangedFiles       int       `json:"changed_files"`
	CommitCount        int       `json:"commits"`
	RequestedReviewers []ghUser  `json:"requested_reviewers"`
	Assignees          []ghUser  `json:"assignees"`
	Milestone          *struct {
		Number int    `json:"number"`
		Title  string `json:"title"`
	} `json:"milestone"`
}

type githubError struct {
	Status  int
	Message string
}

func (e *githubError) Error() string {
	switch e.Status {
	case http.StatusUnauthorized:
		return "GitHub rejected the token (401). Sign in again with `gh auth login` or set a new token."
	case http.StatusNotFound:
		return "Not found on GitHub (404). For private repositories the token needs the repo scope."
	}
	if e.Message != "" {
		return fmt.Sprintf("GitHub API error %d: %s", e.Status, e.Message)
	}
	return fmt.Sprintf("GitHub API error %d", e.Status)
}

func githubDo(ctx context.Context, method, path string, body any, out any) error {
	// The token travels in the context (see ghSession.ctx), so a request can only ever use the
	// identity resolved for its repository, never a global one picked up by accident.
	token, _ := ctx.Value(ghTokenKey{}).(string)
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(githubAPIBase, "/")+path, rd)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	req.Header.Set("User-Agent", "Scarp-IDE")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	client := &http.Client{Timeout: githubAPITimeout}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		var e struct {
			Message string `json:"message"`
			Errors  []struct {
				Message string `json:"message"`
			} `json:"errors"`
		}
		_ = json.Unmarshal(data, &e)
		msg := e.Message
		for _, x := range e.Errors {
			if x.Message != "" {
				msg += ": " + x.Message
			}
		}
		if resp.StatusCode == http.StatusForbidden && resp.Header.Get("X-RateLimit-Remaining") == "0" {
			msg = "rate limit exceeded; sign in to GitHub to raise the limit"
		}
		return &githubError{Status: resp.StatusCode, Message: msg}
	}
	if out == nil || len(data) == 0 {
		return nil
	}
	return json.Unmarshal(data, out)
}

// Errors for a repository that is not on GitHub. Background lookups (PR badge, PR activity)
// treat them as "nothing to show" instead of failing every few minutes.
var (
	ErrNoOrigin  = errors.New("this repository has no 'origin' remote")
	ErrNotGitHub = errors.New("'origin' is not a github.com repository")
)

// nothingToLookUp reports errors that mean a background GitHub lookup has nothing to do here:
// not a GitHub repository, or no account (with a token) chosen for it.
func nothingToLookUp(err error) bool {
	return errors.Is(err, ErrNoOrigin) || errors.Is(err, ErrNotGitHub) ||
		errors.Is(err, gitaccounts.ErrNoAccount) || errors.Is(err, gitaccounts.ErrAccountHasNoToken)
}

func (s *Service) githubRepo(repoRoot string) (string, string, error) {
	// The configured URL (not insteadOf-expanded) identifies the GitHub repository.
	remoteURL, _, err := runGit(repoRoot, "", "config", "--get", "remote.origin.url")
	if err != nil || strings.TrimSpace(remoteURL) == "" {
		return "", "", ErrNoOrigin
	}
	owner, repo := parseGitHubRemote(strings.TrimSpace(remoteURL))
	if owner == "" || repo == "" {
		return "", "", ErrNotGitHub
	}
	return owner, repo, nil
}

// ghSession is a GitHub repository plus the identity to call it with.
type ghSession struct {
	owner, repo, token string
}

type ghTokenKey struct{}

// github resolves the repository's GitHub slug and the token of the project's account (see
// githubTokenFor). An unusable account is an error, not a reason to fall back to another token.
func (s *Service) github(repoRoot string) (*ghSession, error) {
	owner, repo, err := s.githubRepo(repoRoot)
	if err != nil {
		return nil, err
	}
	tok, _, _, err := githubTokenFor(repoRoot)
	if err != nil {
		return nil, err
	}
	return &ghSession{owner: owner, repo: repo, token: tok}, nil
}

// ctx is an API call context carrying the session's token.
func (g *ghSession) ctx() (context.Context, context.CancelFunc) {
	return withGitHubToken(g.token)
}

func (g *ghSession) base() string { return fmt.Sprintf("/repos/%s/%s", g.owner, g.repo) }

func withGitHubToken(token string) (context.Context, context.CancelFunc) {
	ctx, cancel := apiCtx()
	return context.WithValue(ctx, ghTokenKey{}, token), cancel
}

func apiCtx() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), githubAPITimeout)
}

func toSummary(p ghPull) PullRequestSummary {
	state := p.State
	if p.Merged || (p.MergedAt != nil && *p.MergedAt != "") {
		state = "merged"
	}
	labels := make([]string, 0, len(p.Labels))
	for _, l := range p.Labels {
		labels = append(labels, l.Name)
	}
	return PullRequestSummary{
		Number:    p.Number,
		Title:     p.Title,
		State:     state,
		Draft:     p.Draft,
		Author:    p.User.Login,
		HeadRef:   p.Head.Ref,
		BaseRef:   p.Base.Ref,
		UpdatedAt: p.UpdatedAt,
		URL:       p.HTMLURL,
		Labels:    labels,
		Comments:  p.Comments + p.ReviewComments,
	}
}

// ---- exposed methods ----

// GetGitHubAuthStatus reports the repo slug and whether a working token is available.
func (s *Service) GetGitHubAuthStatus(repoRoot string) GitHubAuthStatus {
	st := GitHubAuthStatus{}
	owner, repo, err := s.githubRepo(repoRoot)
	if err == nil {
		st.RepoSlug = owner + "/" + repo
	} else {
		st.Error = err.Error()
	}
	tok, src, account, err := githubTokenFor(repoRoot)
	st.HasToken, st.TokenSource, st.Account = tok != "", src, account
	if err != nil {
		st.NeedsAccount = errors.Is(err, gitaccounts.ErrNoAccount)
		if st.Error == "" {
			st.Error = err.Error()
		}
		return st
	}
	if tok == "" {
		return st
	}
	ctx, cancel := withGitHubToken(tok)
	defer cancel()
	var u ghUser
	if err := githubDo(ctx, http.MethodGet, "/user", nil, &u); err != nil {
		st.Error = err.Error()
		return st
	}
	st.Login = u.Login
	return st
}

// SetGitHubToken validates and stores a personal access token for Scarp (empty removes it).
func (s *Service) SetGitHubToken(token string) error {
	token = strings.TrimSpace(token)
	if token == "" {
		return writeStoredGitHubToken("")
	}
	if strings.ContainsAny(token, " \t\r\n") {
		return errors.New("the token must not contain whitespace")
	}
	ctx, cancel := apiCtx()
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(githubAPIBase, "/")+"/user", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "Scarp-IDE")
	resp, err := (&http.Client{Timeout: githubAPITimeout}).Do(req)
	if err != nil {
		return err
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return &githubError{Status: resp.StatusCode}
	}
	return writeStoredGitHubToken(token)
}

// ListPullRequests lists PRs. filter: "open" | "closed" | "all" | "mine" | "review".
func (s *Service) ListPullRequests(repoRoot, filter string) ([]PullRequestSummary, error) {
	gh, err := s.github(repoRoot)
	if err != nil {
		return nil, err
	}
	owner, repo := gh.owner, gh.repo
	ctx, cancel := gh.ctx()
	defer cancel()
	out := []PullRequestSummary{}
	switch filter {
	case "mine", "review":
		qual := "author:@me"
		if filter == "review" {
			qual = "review-requested:@me"
		}
		q := fmt.Sprintf("repo:%s/%s is:pr is:open %s", owner, repo, qual)
		var res struct {
			Items []struct {
				Number int `json:"number"`
			} `json:"items"`
		}
		if err := githubDo(ctx, http.MethodGet, "/search/issues?per_page=50&sort=updated&q="+url.QueryEscape(q), nil, &res); err != nil {
			return nil, err
		}
		// The search API returns issues; fetch the PR objects for branch info.
		for _, it := range res.Items {
			var p ghPull
			if err := githubDo(ctx, http.MethodGet, fmt.Sprintf("/repos/%s/%s/pulls/%d", owner, repo, it.Number), nil, &p); err != nil {
				return nil, err
			}
			out = append(out, toSummary(p))
		}
		return out, nil
	case "closed", "all":
	default:
		filter = "open"
	}
	var pulls []ghPull
	path := fmt.Sprintf("/repos/%s/%s/pulls?state=%s&sort=updated&direction=desc&per_page=50", owner, repo, filter)
	if err := githubDo(ctx, http.MethodGet, path, nil, &pulls); err != nil {
		return nil, err
	}
	for _, p := range pulls {
		out = append(out, toSummary(p))
	}
	return out, nil
}

// GetPullRequest returns details, checks, reviews and comments of one PR.
func (s *Service) GetPullRequest(repoRoot string, number int) (*PullRequestDetail, error) {
	gh, err := s.github(repoRoot)
	if err != nil {
		return nil, err
	}
	owner, repo := gh.owner, gh.repo
	ctx, cancel := gh.ctx()
	defer cancel()
	base := fmt.Sprintf("/repos/%s/%s", owner, repo)
	var p ghPull
	if err := githubDo(ctx, http.MethodGet, fmt.Sprintf("%s/pulls/%d", base, number), nil, &p); err != nil {
		return nil, err
	}
	d := &PullRequestDetail{
		PullRequestSummary: toSummary(p),
		HeadSHA:            p.Head.SHA,
		Mergeable:          p.Mergeable,
		MergeableState:     p.MergeableState,
		Additions:          p.Additions,
		Deletions:          p.Deletions,
		ChangedFiles:       p.ChangedFiles,
		Commits:            p.CommitCount,
		RequestedReviewers: []string{},
		Checks:             []PullRequestCheck{},
		Reviews:            []PullRequestReview{},
		Comments:           []PullRequestComment{},
		Threads:            []PullRequestReviewThread{},
	}
	if p.Body != nil {
		d.Body = *p.Body
	}
	if p.Head.Repo != nil {
		d.HeadRepo = p.Head.Repo.FullName
	}
	d.IsFork = d.HeadRepo != "" && !strings.EqualFold(d.HeadRepo, owner+"/"+repo)
	for _, u := range p.RequestedReviewers {
		d.RequestedReviewers = append(d.RequestedReviewers, u.Login)
	}
	d.Assignees = []string{}
	for _, u := range p.Assignees {
		d.Assignees = append(d.Assignees, u.Login)
	}
	if p.Milestone != nil {
		d.Milestone = &GitHubMilestone{Number: p.Milestone.Number, Title: p.Milestone.Title}
	}

	// Secondary data is best-effort: a failure there should not hide the PR itself.
	var checks struct {
		CheckRuns []struct {
			Name       string `json:"name"`
			Status     string `json:"status"`
			Conclusion string `json:"conclusion"`
			HTMLURL    string `json:"html_url"`
		} `json:"check_runs"`
	}
	if p.Head.SHA != "" && githubDo(ctx, http.MethodGet, fmt.Sprintf("%s/commits/%s/check-runs?per_page=100", base, p.Head.SHA), nil, &checks) == nil {
		for _, c := range checks.CheckRuns {
			d.Checks = append(d.Checks, PullRequestCheck{Name: c.Name, Status: c.Status, Conclusion: c.Conclusion, URL: c.HTMLURL})
		}
	}
	var statuses struct {
		Statuses []struct {
			Context   string `json:"context"`
			State     string `json:"state"`
			TargetURL string `json:"target_url"`
		} `json:"statuses"`
	}
	if p.Head.SHA != "" && githubDo(ctx, http.MethodGet, fmt.Sprintf("%s/commits/%s/status", base, p.Head.SHA), nil, &statuses) == nil {
		for _, st := range statuses.Statuses {
			c := PullRequestCheck{Name: st.Context, Status: "completed", Conclusion: st.State, URL: st.TargetURL}
			if st.State == "pending" {
				c.Status, c.Conclusion = "in_progress", ""
			} else if st.State == "error" {
				c.Conclusion = "failure"
			}
			d.Checks = append(d.Checks, c)
		}
	}
	sort.SliceStable(d.Checks, func(i, j int) bool { return checkRank(d.Checks[i]) < checkRank(d.Checks[j]) })

	var reviews []struct {
		NodeID      string `json:"node_id"`
		User        ghUser `json:"user"`
		State       string `json:"state"`
		SubmittedAt string `json:"submitted_at"`
		Body        string `json:"body"`
	}
	if githubDo(ctx, http.MethodGet, fmt.Sprintf("%s/pulls/%d/reviews?per_page=100", base, number), nil, &reviews) == nil {
		for _, r := range reviews {
			d.Reviews = append(d.Reviews, PullRequestReview{Author: r.User.Login, State: r.State, SubmittedAt: r.SubmittedAt, Body: r.Body})
			if strings.TrimSpace(r.Body) != "" {
				d.Comments = append(d.Comments, PullRequestComment{NodeID: r.NodeID, Kind: CommentKindReviewSummary, Author: r.User.Login, Body: r.Body, CreatedAt: r.SubmittedAt})
			}
		}
	}
	var issueComments []struct {
		ID        int64  `json:"id"`
		NodeID    string `json:"node_id"`
		User      ghUser `json:"user"`
		Body      string `json:"body"`
		CreatedAt string `json:"created_at"`
		HTMLURL   string `json:"html_url"`
	}
	if githubDo(ctx, http.MethodGet, fmt.Sprintf("%s/issues/%d/comments?per_page=100", base, number), nil, &issueComments) == nil {
		for _, c := range issueComments {
			d.Comments = append(d.Comments, PullRequestComment{ID: c.ID, NodeID: c.NodeID, Kind: CommentKindIssue, Author: c.User.Login, Body: c.Body, CreatedAt: c.CreatedAt, URL: c.HTMLURL})
		}
	}
	var reviewComments []struct {
		ID        int64  `json:"id"`
		NodeID    string `json:"node_id"`
		User      ghUser `json:"user"`
		Body      string `json:"body"`
		CreatedAt string `json:"created_at"`
		HTMLURL   string `json:"html_url"`
		Path      string `json:"path"`
		Line      *int   `json:"line"`
	}
	if githubDo(ctx, http.MethodGet, fmt.Sprintf("%s/pulls/%d/comments?per_page=100", base, number), nil, &reviewComments) == nil {
		for _, c := range reviewComments {
			pc := PullRequestComment{ID: c.ID, NodeID: c.NodeID, Kind: CommentKindReview, Author: c.User.Login, Body: c.Body, CreatedAt: c.CreatedAt, URL: c.HTMLURL, Path: c.Path}
			if c.Line != nil {
				pc.Line = *c.Line
			}
			d.Comments = append(d.Comments, pc)
		}
	}
	sort.SliceStable(d.Comments, func(i, j int) bool { return d.Comments[i].CreatedAt < d.Comments[j].CreatedAt })
	var nodeIDs []string
	for _, c := range d.Comments {
		if c.NodeID != "" {
			nodeIDs = append(nodeIDs, c.NodeID)
		}
	}
	reactions, _ := fetchReactions(ctx, nodeIDs) // best effort
	for i := range d.Comments {
		d.Comments[i].Reactions = reactions[d.Comments[i].NodeID]
		if d.Comments[i].Reactions == nil {
			d.Comments[i].Reactions = []ReactionGroup{}
		}
	}
	if threads, err := fetchPullRequestThreads(ctx, owner, repo, number); err == nil && threads != nil {
		d.Threads = threads
	}
	d.MergeStatus = buildPullRequestMergeStatus(ctx, owner, repo, number, d)
	return d, nil
}

func checkRank(c PullRequestCheck) int {
	switch {
	case c.Conclusion == "failure" || c.Conclusion == "timed_out" || c.Conclusion == "action_required":
		return 0
	case c.Status != "completed":
		return 1
	case c.Conclusion == "success":
		return 3
	}
	return 2
}

// GetPullRequestFiles lists the changed files of a PR with their diff hunks.
func (s *Service) GetPullRequestFiles(repoRoot string, number int) ([]PullRequestFile, error) {
	gh, err := s.github(repoRoot)
	if err != nil {
		return nil, err
	}
	owner, repo := gh.owner, gh.repo
	ctx, cancel := gh.ctx()
	defer cancel()
	out := []PullRequestFile{}
	for page := 1; page <= 10; page++ {
		var files []struct {
			Filename         string `json:"filename"`
			PreviousFilename string `json:"previous_filename"`
			Status           string `json:"status"`
			Additions        int    `json:"additions"`
			Deletions        int    `json:"deletions"`
			Patch            string `json:"patch"`
		}
		path := fmt.Sprintf("/repos/%s/%s/pulls/%d/files?per_page=100&page=%d", owner, repo, number, page)
		if err := githubDo(ctx, http.MethodGet, path, nil, &files); err != nil {
			return nil, err
		}
		for _, f := range files {
			pf := PullRequestFile{
				Filename: f.Filename, PreviousFilename: f.PreviousFilename, Status: f.Status,
				Additions: f.Additions, Deletions: f.Deletions, Patch: f.Patch,
			}
			if len(pf.Patch) > maxPatchBytes {
				pf.Patch = pf.Patch[:maxPatchBytes]
				pf.PatchTruncated = true
			}
			out = append(out, pf)
		}
		if len(files) < 100 {
			break
		}
	}
	return out, nil
}

// CheckoutPullRequest fetches the PR head and checks it out. Same-repository PRs use the real
// branch name (tracking origin); PRs from forks go to a local "pr/<number>" branch. Existing local
// branches are only fast-forwarded, never reset, so local commits are not lost.
func (s *Service) CheckoutPullRequest(repoRoot string, number int) (string, error) {
	d, err := s.GetPullRequest(repoRoot, number)
	if err != nil {
		return "", err
	}
	branch := d.HeadRef
	if d.IsFork || branch == "" {
		branch = "pr/" + strconv.Itoa(number)
	}
	if err := rejectOptionLikeArgs(branch); err != nil {
		return "", err
	}
	remoteRef := "refs/remotes/origin/pr/" + strconv.Itoa(number)
	if _, stderr, err := runGit(repoRoot, "", "fetch", "origin", fmt.Sprintf("+refs/pull/%d/head:%s", number, remoteRef)); err != nil {
		return "", fmt.Errorf("git fetch failed: %s", strings.TrimSpace(firstNonEmpty(stderr, err.Error())))
	}
	if !d.IsFork && d.HeadRef != "" {
		// Also update origin/<branch> so tracking info is right.
		_, _, _ = runGit(repoRoot, "", "fetch", "origin", "--end-of-options", d.HeadRef)
	}
	if _, _, err := runGit(repoRoot, "", "rev-parse", "--verify", "--quiet", "refs/heads/"+branch); err == nil {
		if _, stderr, err := runGit(repoRoot, "", "checkout", branch, "--"); err != nil {
			return "", fmt.Errorf("git checkout failed: %s", strings.TrimSpace(firstNonEmpty(stderr, err.Error())))
		}
		if _, stderr, err := runGit(repoRoot, "", "merge", "--ff-only", remoteRef); err != nil {
			return branch, fmt.Errorf("checked out %s, but it could not be fast-forwarded to the PR head: %s", branch, strings.TrimSpace(firstNonEmpty(stderr, err.Error())))
		}
		return branch, nil
	}
	args := []string{"checkout", "-b", branch, remoteRef}
	if _, stderr, err := runGit(repoRoot, "", args...); err != nil {
		return "", fmt.Errorf("git checkout failed: %s", strings.TrimSpace(firstNonEmpty(stderr, err.Error())))
	}
	if !d.IsFork && d.HeadRef != "" {
		_, _, _ = runGit(repoRoot, "", "branch", "--set-upstream-to", "origin/"+d.HeadRef, branch)
	}
	return branch, nil
}

// GetDefaultBranch returns the GitHub default branch (e.g. "main").
func (s *Service) GetDefaultBranch(repoRoot string) (string, error) {
	gh, err := s.github(repoRoot)
	if err != nil {
		return "", err
	}
	owner, repo := gh.owner, gh.repo
	ctx, cancel := gh.ctx()
	defer cancel()
	var r struct {
		DefaultBranch string `json:"default_branch"`
	}
	if err := githubDo(ctx, http.MethodGet, fmt.Sprintf("/repos/%s/%s", owner, repo), nil, &r); err != nil {
		return "", err
	}
	return r.DefaultBranch, nil
}

// MergePullRequest merges a PR. method: "merge" | "squash" | "rebase".
func (s *Service) MergePullRequest(repoRoot string, number int, method string) error {
	gh, err := s.github(repoRoot)
	if err != nil {
		return err
	}
	owner, repo := gh.owner, gh.repo
	switch method {
	case "merge", "squash", "rebase":
	default:
		return fmt.Errorf("unknown merge method %q", method)
	}
	ctx, cancel := gh.ctx()
	defer cancel()
	return githubDo(ctx, http.MethodPut, fmt.Sprintf("/repos/%s/%s/pulls/%d/merge", owner, repo, number), map[string]any{"merge_method": method}, nil)
}

// CommentOnPullRequest adds a conversation comment.
func (s *Service) CommentOnPullRequest(repoRoot string, number int, body string) error {
	gh, err := s.github(repoRoot)
	if err != nil {
		return err
	}
	owner, repo := gh.owner, gh.repo
	if strings.TrimSpace(body) == "" {
		return errors.New("comment is empty")
	}
	ctx, cancel := gh.ctx()
	defer cancel()
	return githubDo(ctx, http.MethodPost, fmt.Sprintf("/repos/%s/%s/issues/%d/comments", owner, repo, number), map[string]any{"body": body}, nil)
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}
