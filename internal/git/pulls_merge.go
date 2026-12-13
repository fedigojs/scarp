package git

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
)

// PullRequestMergeBlocker explains a specific reason a PR cannot (or should not yet) be merged.
type PullRequestMergeBlocker struct {
	Code     string `json:"code"`     // draft | conflicts | changes_requested | review_required | checks_failed | checks_pending | unresolved_threads | behind | blocked | hooks
	Severity string `json:"severity"` // error | warn | info
	Message  string `json:"message"`
}

// PullRequestAutoMerge describes an active GitHub auto-merge configuration on a PR.
type PullRequestAutoMerge struct {
	EnabledBy     string `json:"enabledBy"`
	MergeMethod   string `json:"mergeMethod"` // MERGE | SQUASH | REBASE
	CommitTitle   string `json:"commitTitle"`
	CommitMessage string `json:"commitMessage"`
}

// PullRequestMergeStatus summarizes mergeability, allowed methods, blockers and auto-merge state.
type PullRequestMergeStatus struct {
	NodeID                string                    `json:"nodeId"`
	Mergeable             string                    `json:"mergeable"`        // MERGEABLE | CONFLICTING | UNKNOWN
	MergeStateStatus      string                    `json:"mergeStateStatus"` // CLEAN | BLOCKED | BEHIND | DIRTY | DRAFT | UNSTABLE | HAS_HOOKS | UNKNOWN
	ReviewDecision        string                    `json:"reviewDecision"`   // APPROVED | CHANGES_REQUESTED | REVIEW_REQUIRED | ""
	ViewerCanMergeAsAdmin bool                      `json:"viewerCanMergeAsAdmin"`
	AutoMergeAllowed      bool                      `json:"autoMergeAllowed"`
	AllowMergeCommit      bool                      `json:"allowMergeCommit"`
	AllowSquashMerge      bool                      `json:"allowSquashMerge"`
	AllowRebaseMerge      bool                      `json:"allowRebaseMerge"`
	DeleteBranchOnMerge   bool                      `json:"deleteBranchOnMerge"`
	UnresolvedThreads     int                       `json:"unresolvedThreads"`
	AutoMerge             *PullRequestAutoMerge     `json:"autoMerge,omitempty"`
	Blockers              []PullRequestMergeBlocker `json:"blockers"`
}

// MergePullRequestOptions configures merging a PR from the editor.
type MergePullRequestOptions struct {
	Method        string `json:"method"` // merge | squash | rebase
	CommitTitle   string `json:"commitTitle"`
	CommitMessage string `json:"commitMessage"`
	SHA           string `json:"sha"`
	DeleteBranch  bool   `json:"deleteBranch"`
	HeadRef       string `json:"headRef"`
	BaseRef       string `json:"baseRef"`
	IsFork        bool   `json:"isFork"`
}

// MergePullRequestResult reports the outcome of a merge and optional branch cleanup.
type MergePullRequestResult struct {
	Merged            bool   `json:"merged"`
	SHA               string `json:"sha"`
	Message           string `json:"message"`
	BranchDeleted     bool   `json:"branchDeleted"`
	BranchDeleteError string `json:"branchDeleteError"`
}

// UpdatePullRequestBranchResult reports the outcome of updating or conflict-resolving a PR branch.
type UpdatePullRequestBranchResult struct {
	Status        string   `json:"status"` // updated | conflicts | clean
	Branch        string   `json:"branch"`
	ConflictFiles []string `json:"conflictFiles"`
	Message       string   `json:"message"`
}

// AutoMergeOptions enables GitHub auto-merge on a PR.
type AutoMergeOptions struct {
	PullRequestID string `json:"pullRequestId"` // GraphQL node ID (PR_...)
	Method        string `json:"method"`        // merge | squash | rebase
	CommitTitle   string `json:"commitTitle"`
	CommitMessage string `json:"commitMessage"`
}

const prMergeStatusQuery = `query($owner: String!, $repo: String!, $number: Int!) {
  repository(owner: $owner, name: $repo) {
    autoMergeAllowed
    mergeCommitAllowed
    squashMergeAllowed
    rebaseMergeAllowed
    deleteBranchOnMerge
    pullRequest(number: $number) {
      id
      mergeable
      mergeStateStatus
      reviewDecision
      viewerCanMergeAsAdmin
      autoMergeRequest {
        mergeMethod
        commitHeadline
        commitBody
        enabledBy { login }
      }
    }
  }
}`

const enableAutoMergeMutation = `mutation($id: ID!, $method: PullRequestMergeMethod!, $title: String, $body: String) {
  enablePullRequestAutoMerge(input: {
    pullRequestId: $id
    mergeMethod: $method
    commitHeadline: $title
    commitBody: $body
  }) {
    pullRequest {
      id
      autoMergeRequest { mergeMethod }
    }
  }
}`

const disableAutoMergeMutation = `mutation($id: ID!) {
  disablePullRequestAutoMerge(input: { pullRequestId: $id }) {
    pullRequest { id }
  }
}`

// buildPullRequestMergeStatus enriches a PullRequestDetail with GraphQL merge readiness and
// plain-English merge blockers. Falls back cleanly to REST fields when GraphQL is unavailable.
func buildPullRequestMergeStatus(ctx context.Context, owner, repo string, number int, detail *PullRequestDetail) *PullRequestMergeStatus {
	ms := &PullRequestMergeStatus{
		AllowMergeCommit: true,
		AllowSquashMerge: true,
		AllowRebaseMerge: true,
		Blockers:         []PullRequestMergeBlocker{},
	}
	for _, t := range detail.Threads {
		if !t.IsResolved {
			ms.UnresolvedThreads++
		}
	}

	var resp struct {
		Repository struct {
			AutoMergeAllowed    bool `json:"autoMergeAllowed"`
			MergeCommitAllowed  bool `json:"mergeCommitAllowed"`
			SquashMergeAllowed  bool `json:"squashMergeAllowed"`
			RebaseMergeAllowed  bool `json:"rebaseMergeAllowed"`
			DeleteBranchOnMerge bool `json:"deleteBranchOnMerge"`
			PullRequest         struct {
				ID                    string `json:"id"`
				Mergeable             string `json:"mergeable"`
				MergeStateStatus      string `json:"mergeStateStatus"`
				ReviewDecision        string `json:"reviewDecision"`
				ViewerCanMergeAsAdmin bool   `json:"viewerCanMergeAsAdmin"`
				AutoMergeRequest      *struct {
					MergeMethod    string `json:"mergeMethod"`
					CommitHeadline string `json:"commitHeadline"`
					CommitBody     string `json:"commitBody"`
					EnabledBy      *struct {
						Login string `json:"login"`
					} `json:"enabledBy"`
				} `json:"autoMergeRequest"`
			} `json:"pullRequest"`
		} `json:"repository"`
	}
	err := githubGraphQL(ctx, prMergeStatusQuery, map[string]any{
		"owner":  owner,
		"repo":   repo,
		"number": number,
	}, &resp)
	if err == nil && resp.Repository.PullRequest.ID != "" {
		r := resp.Repository
		pr := r.PullRequest
		ms.NodeID = pr.ID
		ms.Mergeable = pr.Mergeable
		ms.MergeStateStatus = pr.MergeStateStatus
		ms.ReviewDecision = pr.ReviewDecision
		ms.ViewerCanMergeAsAdmin = pr.ViewerCanMergeAsAdmin
		ms.AutoMergeAllowed = r.AutoMergeAllowed
		ms.AllowMergeCommit = r.MergeCommitAllowed
		ms.AllowSquashMerge = r.SquashMergeAllowed
		ms.AllowRebaseMerge = r.RebaseMergeAllowed
		ms.DeleteBranchOnMerge = r.DeleteBranchOnMerge
		if pr.AutoMergeRequest != nil {
			am := &PullRequestAutoMerge{
				MergeMethod:   pr.AutoMergeRequest.MergeMethod,
				CommitTitle:   pr.AutoMergeRequest.CommitHeadline,
				CommitMessage: pr.AutoMergeRequest.CommitBody,
			}
			if pr.AutoMergeRequest.EnabledBy != nil {
				am.EnabledBy = pr.AutoMergeRequest.EnabledBy.Login
			}
			ms.AutoMerge = am
		}
	} else {
		// Fallback to REST fields when GraphQL is unavailable.
		if detail.Mergeable != nil {
			if *detail.Mergeable {
				ms.Mergeable = "MERGEABLE"
			} else {
				ms.Mergeable = "CONFLICTING"
			}
		} else {
			ms.Mergeable = "UNKNOWN"
		}
		if detail.MergeableState != "" {
			ms.MergeStateStatus = strings.ToUpper(detail.MergeableState)
		}
	}

	ms.Blockers = computeMergeBlockers(detail, ms)
	return ms
}

// computeMergeBlockers turns GitHub merge state, reviews, checks and threads into clear reasons.
func computeMergeBlockers(detail *PullRequestDetail, ms *PullRequestMergeStatus) []PullRequestMergeBlocker {
	if detail == nil || detail.State != "open" {
		return []PullRequestMergeBlocker{}
	}
	out := []PullRequestMergeBlocker{}
	hasError := false

	if detail.Draft || ms.MergeStateStatus == "DRAFT" {
		out = append(out, PullRequestMergeBlocker{
			Code:     "draft",
			Severity: "error",
			Message:  "Pull request is still a draft — mark it Ready for review before merging.",
		})
		hasError = true
	}

	if ms.Mergeable == "CONFLICTING" || ms.MergeStateStatus == "DIRTY" || (detail.Mergeable != nil && !*detail.Mergeable) {
		out = append(out, PullRequestMergeBlocker{
			Code:     "conflicts",
			Severity: "error",
			Message:  fmt.Sprintf("This branch has conflicts with %s that must be resolved.", detail.BaseRef),
		})
		hasError = true
	}

	switch ms.ReviewDecision {
	case "CHANGES_REQUESTED":
		out = append(out, PullRequestMergeBlocker{
			Code:     "changes_requested",
			Severity: "error",
			Message:  "Changes were requested in a review.",
		})
		hasError = true
	case "REVIEW_REQUIRED":
		out = append(out, PullRequestMergeBlocker{
			Code:     "review_required",
			Severity: "error",
			Message:  "At least one approving review is required before merging.",
		})
		hasError = true
	}

	var failedChecks []string
	pendingChecks := 0
	for _, c := range detail.Checks {
		if c.Status != "completed" {
			pendingChecks++
		} else if c.Conclusion == "failure" || c.Conclusion == "timed_out" || c.Conclusion == "action_required" {
			failedChecks = append(failedChecks, c.Name)
		}
	}
	if len(failedChecks) > 0 {
		preview := failedChecks
		suffix := ""
		if len(preview) > 3 {
			suffix = fmt.Sprintf(" (+%d more)", len(preview)-3)
			preview = preview[:3]
		}
		out = append(out, PullRequestMergeBlocker{
			Code:     "checks_failed",
			Severity: "error",
			Message:  fmt.Sprintf("%d check(s) failed: %s%s.", len(failedChecks), strings.Join(preview, ", "), suffix),
		})
		hasError = true
	}
	if pendingChecks > 0 {
		out = append(out, PullRequestMergeBlocker{
			Code:     "checks_pending",
			Severity: "warn",
			Message:  fmt.Sprintf("%d check(s) still running.", pendingChecks),
		})
	}

	if ms.UnresolvedThreads > 0 {
		out = append(out, PullRequestMergeBlocker{
			Code:     "unresolved_threads",
			Severity: "warn",
			Message:  fmt.Sprintf("%d unresolved review conversation(s).", ms.UnresolvedThreads),
		})
	}

	if ms.MergeStateStatus == "BEHIND" {
		out = append(out, PullRequestMergeBlocker{
			Code:     "behind",
			Severity: "warn",
			Message:  fmt.Sprintf("This branch is out of date with %s — update the branch before merging.", detail.BaseRef),
		})
	}

	if ms.MergeStateStatus == "BLOCKED" && !hasError {
		out = append(out, PullRequestMergeBlocker{
			Code:     "blocked",
			Severity: "error",
			Message:  "Merging is blocked by repository branch protection rules or required checks.",
		})
	}

	if ms.MergeStateStatus == "HAS_HOOKS" {
		out = append(out, PullRequestMergeBlocker{
			Code:     "hooks",
			Severity: "info",
			Message:  "Repository pre-receive hooks will run when merging.",
		})
	}

	return out
}

// MergePullRequestWithOptions merges a PR with an optional custom commit title/message and
// optional post-merge remote branch deletion.
func (s *Service) MergePullRequestWithOptions(repoRoot string, number int, opts MergePullRequestOptions) (*MergePullRequestResult, error) {
	gh, err := s.github(repoRoot)
	if err != nil {
		return nil, err
	}
	switch opts.Method {
	case "merge", "squash", "rebase":
	default:
		return nil, fmt.Errorf("unknown merge method %q", opts.Method)
	}
	payload := map[string]any{"merge_method": opts.Method}
	if opts.Method != "rebase" {
		if t := strings.TrimSpace(opts.CommitTitle); t != "" {
			payload["commit_title"] = t
		}
		if m := strings.TrimSpace(opts.CommitMessage); m != "" {
			payload["commit_message"] = m
		}
	}
	if sha := strings.TrimSpace(opts.SHA); sha != "" {
		payload["sha"] = sha
	}

	ctx, cancel := gh.ctx()
	defer cancel()
	var resp struct {
		SHA     string `json:"sha"`
		Merged  bool   `json:"merged"`
		Message string `json:"message"`
	}
	if err := githubDo(ctx, http.MethodPut, fmt.Sprintf("/repos/%s/%s/pulls/%d/merge", gh.owner, gh.repo, number), payload, &resp); err != nil {
		return nil, err
	}
	res := &MergePullRequestResult{
		Merged:  resp.Merged || resp.SHA != "",
		SHA:     resp.SHA,
		Message: resp.Message,
	}

	if opts.DeleteBranch && !opts.IsFork {
		head := strings.TrimSpace(opts.HeadRef)
		base := strings.TrimSpace(opts.BaseRef)
		if head != "" && head != base && head != "main" && head != "master" && rejectOptionLikeArgs(head) == nil {
			delPath := fmt.Sprintf("/repos/%s/%s/git/refs/heads/%s", gh.owner, gh.repo, escapeGitRefPath(head))
			if err := githubDo(ctx, http.MethodDelete, delPath, nil, nil); err != nil {
				// GitHub returns 422 "Reference does not exist" when repo auto-deleted the branch.
				if strings.Contains(strings.ToLower(err.Error()), "reference does not exist") {
					res.BranchDeleted = true
				} else {
					res.BranchDeleteError = err.Error()
				}
			} else {
				res.BranchDeleted = true
			}
		}
	}
	return res, nil
}

// UpdatePullRequestBranch brings the PR head branch up to date with its base branch.
//   - method "merge" (default): calls GitHub's Update Branch API remotely without touching local files.
//   - method "rebase": checks out the PR locally (requires clean working tree), rebases onto
//     origin/<baseRef>, and pushes with --force-with-lease. If conflicts happen, leaves the rebase
//     active and returns status="conflicts" so the 3-way merge tool can resolve them.
func (s *Service) UpdatePullRequestBranch(repoRoot string, number int, method string, expectedHeadSHA string) (*UpdatePullRequestBranchResult, error) {
	if method == "" {
		method = "merge"
	}
	if method != "merge" && method != "rebase" {
		return nil, fmt.Errorf("unknown update method %q (expected merge or rebase)", method)
	}

	if method == "merge" {
		gh, err := s.github(repoRoot)
		if err != nil {
			return nil, err
		}
		ctx, cancel := gh.ctx()
		defer cancel()
		payload := map[string]any{}
		if sha := strings.TrimSpace(expectedHeadSHA); sha != "" {
			payload["expected_head_sha"] = sha
		}
		var resp struct {
			Message string `json:"message"`
		}
		path := fmt.Sprintf("/repos/%s/%s/pulls/%d/update-branch", gh.owner, gh.repo, number)
		if err := githubDo(ctx, http.MethodPut, path, payload, &resp); err != nil {
			return nil, err
		}
		msg := strings.TrimSpace(resp.Message)
		if msg == "" {
			msg = "Pull request branch updated with base branch."
		}
		return &UpdatePullRequestBranchResult{
			Status:        "updated",
			ConflictFiles: []string{},
			Message:       msg,
		}, nil
	}

	// Local rebase + safe force-with-lease push.
	res, detail, err := s.integrateBaseIntoPRLocally(repoRoot, number, "rebase")
	if err != nil {
		return nil, err
	}
	if res.Status == "conflicts" {
		return res, nil
	}
	if detail.IsFork {
		res.Message = fmt.Sprintf("Rebased %s onto %s locally (fork PR — push to your fork to update the PR).", res.Branch, detail.BaseRef)
		return res, nil
	}
	if _, err := s.PushBranch(repoRoot, res.Branch, "origin", res.Branch, true, ""); err != nil {
		return nil, fmt.Errorf("rebased %s onto %s locally, but push failed: %w", res.Branch, detail.BaseRef, err)
	}
	res.Status = "updated"
	res.Message = fmt.Sprintf("Rebased %s onto %s and pushed (--force-with-lease).", res.Branch, detail.BaseRef)
	return res, nil
}

// ResolvePullRequestConflictsLocally checks out the PR branch and starts merging (or rebasing)
// the base branch into it so the user can resolve conflicts in Scarp's 3-Way Merge tool.
func (s *Service) ResolvePullRequestConflictsLocally(repoRoot string, number int, strategy string) (*UpdatePullRequestBranchResult, error) {
	if strategy == "" {
		strategy = "merge"
	}
	if strategy != "merge" && strategy != "rebase" {
		return nil, fmt.Errorf("unknown conflict resolution strategy %q", strategy)
	}
	res, _, err := s.integrateBaseIntoPRLocally(repoRoot, number, strategy)
	return res, err
}

func (s *Service) integrateBaseIntoPRLocally(repoRoot string, number int, strategy string) (*UpdatePullRequestBranchResult, *PullRequestDetail, error) {
	root, ok := resolveGitRoot(repoRoot)
	if !ok {
		return nil, nil, errors.New("not a git repository")
	}
	// Refuse if the working tree has uncommitted changes so we never overwrite or lose local edits.
	dirty, _, err := runGit(root, "", "status", "--porcelain")
	if err != nil {
		return nil, nil, fmt.Errorf("could not check working tree status: %w", err)
	}
	if strings.TrimSpace(dirty) != "" {
		return nil, nil, errors.New("working tree has uncommitted changes — commit or stash them first")
	}

	detail, err := s.GetPullRequest(root, number)
	if err != nil {
		return nil, nil, err
	}
	if err := rejectOptionLikeArgs(detail.BaseRef); err != nil {
		return nil, nil, err
	}

	branch, err := s.CheckoutPullRequest(root, number)
	if err != nil {
		return nil, nil, err
	}

	if _, stderr, err := runGit(root, "", "fetch", "origin", "--end-of-options", detail.BaseRef); err != nil {
		return nil, nil, fmt.Errorf("git fetch origin %s failed: %s", detail.BaseRef, strings.TrimSpace(firstNonEmpty(stderr, err.Error())))
	}

	var opErr error
	var stderr string
	if strategy == "rebase" {
		_, stderr, opErr = runGit(root, "", "rebase", "FETCH_HEAD")
	} else {
		_, stderr, opErr = runGit(root, "", "merge", "--no-edit", "FETCH_HEAD")
	}

	if opErr != nil {
		conflicts := listUnmergedFiles(root)
		if len(conflicts) > 0 {
			return &UpdatePullRequestBranchResult{
				Status:        "conflicts",
				Branch:        branch,
				ConflictFiles: conflicts,
				Message:       fmt.Sprintf("%d file(s) have conflicts with %s — resolve them and push %s.", len(conflicts), detail.BaseRef, branch),
			}, detail, nil
		}
		return nil, nil, fmt.Errorf("git %s failed: %s", strategy, strings.TrimSpace(firstNonEmpty(stderr, opErr.Error())))
	}

	return &UpdatePullRequestBranchResult{
		Status:        "clean",
		Branch:        branch,
		ConflictFiles: []string{},
		Message:       fmt.Sprintf("Updated %s with %s cleanly — push to update the PR.", branch, detail.BaseRef),
	}, detail, nil
}

func listUnmergedFiles(repoRoot string) []string {
	out, _, err := runGit(repoRoot, "", "diff", "--name-only", "--diff-filter=U")
	if err != nil {
		return nil
	}
	var files []string
	for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
		if f := strings.TrimSpace(line); f != "" {
			files = append(files, f)
		}
	}
	return files
}

// EnablePullRequestAutoMerge enables GitHub auto-merge on a PR via GraphQL.
func (s *Service) EnablePullRequestAutoMerge(repoRoot string, opts AutoMergeOptions) error {
	gh, err := s.github(repoRoot)
	if err != nil {
		return err
	}
	id := strings.TrimSpace(opts.PullRequestID)
	if id == "" {
		return errors.New("pull request GraphQL node id is required")
	}
	var method string
	switch strings.ToLower(strings.TrimSpace(opts.Method)) {
	case "merge":
		method = "MERGE"
	case "squash":
		method = "SQUASH"
	case "rebase":
		method = "REBASE"
	default:
		return fmt.Errorf("unknown merge method %q", opts.Method)
	}
	vars := map[string]any{
		"id":     id,
		"method": method,
	}
	if method != "REBASE" {
		if t := strings.TrimSpace(opts.CommitTitle); t != "" {
			vars["title"] = t
		}
		if m := strings.TrimSpace(opts.CommitMessage); m != "" {
			vars["body"] = m
		}
	}
	ctx, cancel := gh.ctx()
	defer cancel()
	return githubGraphQL(ctx, enableAutoMergeMutation, vars, nil)
}

// DisablePullRequestAutoMerge disables GitHub auto-merge on a PR via GraphQL.
func (s *Service) DisablePullRequestAutoMerge(repoRoot string, pullRequestNodeID string) error {
	gh, err := s.github(repoRoot)
	if err != nil {
		return err
	}
	id := strings.TrimSpace(pullRequestNodeID)
	if id == "" {
		return errors.New("pull request GraphQL node id is required")
	}
	ctx, cancel := gh.ctx()
	defer cancel()
	return githubGraphQL(ctx, disableAutoMergeMutation, map[string]any{"id": id}, nil)
}

func escapeGitRefPath(ref string) string {
	parts := strings.Split(ref, "/")
	for i, p := range parts {
		parts[i] = url.PathEscape(p)
	}
	return strings.Join(parts, "/")
}
