package git

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"scarp/internal/gitaccounts"
)

// Creating and editing pull requests: templates, people, labels, milestones, draft state.

const (
	maxTemplateBytes = 64 << 10
	maxMetaItems     = 1000
	maxDraftCommits  = 250
)

// PullRequestTemplate is a PR description template from the repository.
type PullRequestTemplate struct {
	Name string `json:"name"` // file name, e.g. "pull_request_template.md" or "bugfix.md"
	Path string `json:"path"` // relative to the repository root
	Body string `json:"body"`
}

// DraftCommit is a commit that the new PR would contain.
type DraftCommit struct {
	Hash    string `json:"hash"`
	Subject string `json:"subject"`
	Body    string `json:"body"`
}

// NewPullRequestInfo is everything the "New pull request" form needs for head -> base.
type NewPullRequestInfo struct {
	Head          string                `json:"head"`
	Base          string                `json:"base"`
	DefaultBase   string                `json:"defaultBase"`
	Branches      []string              `json:"branches"`      // remote branches that can be the base
	OnRemote      bool                  `json:"onRemote"`      // origin/<head> exists
	Ahead         int                   `json:"ahead"`         // local commits not on origin/<head>
	Behind        int                   `json:"behind"`        // origin/<head> commits not in the local branch
	NeedsPush     bool                  `json:"needsPush"`     // push before the PR can show these commits
	Commits       []DraftCommit         `json:"commits"`       // base..head, newest first
	FilesChanged  int                   `json:"filesChanged"`  // base...head
	SuggestTitle  string                `json:"suggestTitle"`  // from the commits or the branch name
	SuggestBody   string                `json:"suggestBody"`   // template, or the commit messages
	Templates     []PullRequestTemplate `json:"templates"`     // all templates found
	ExistingPR    *PullRequestSummary   `json:"existingPr"`    // an open PR for this head already
	ExistingError string                `json:"existingError"` // why the existing-PR lookup failed
}

// GitHubUser is a user that can be assigned or asked for a review.
type GitHubUser struct {
	Login     string `json:"login"`
	AvatarURL string `json:"avatarUrl"`
}

// GitHubLabel is a repository label.
type GitHubLabel struct {
	Name        string `json:"name"`
	Color       string `json:"color"` // hex without '#'
	Description string `json:"description"`
}

// GitHubMilestone is an open milestone.
type GitHubMilestone struct {
	Number int    `json:"number"`
	Title  string `json:"title"`
	DueOn  string `json:"dueOn"`
}

// PullRequestMeta lists what can be put on a PR in this repository.
type PullRequestMeta struct {
	Viewer     string            `json:"viewer"`
	Assignable []GitHubUser      `json:"assignable"` // assignees and reviewers
	Labels     []GitHubLabel     `json:"labels"`
	Milestones []GitHubMilestone `json:"milestones"`
	// CanPush is false when the user can't change labels, assignees or milestones here (GitHub
	// then silently ignores them on create): the UI hides those fields.
	CanPush bool `json:"canPush"`
}

// CreatePullRequestResult is the new PR plus whatever could not be applied after it was created.
type CreatePullRequestResult struct {
	PR       PullRequestSummary `json:"pr"`
	Warnings []string           `json:"warnings"`
}

// PullRequestUpdate changes a PR. Nil fields are left alone.
type PullRequestUpdate struct {
	Title *string `json:"title"`
	Body  *string `json:"body"`
	Base  *string `json:"base"`
	State *string `json:"state"` // "open" | "closed"
	// ExpectBody is the description the user started editing from. When it no longer matches
	// GitHub, someone else changed it meanwhile and the save is refused instead of overwriting.
	ExpectBody *string `json:"expectBody"`
	// Milestone: 0 removes it.
	Milestone *int `json:"milestone"`
}

// ErrPullRequestChanged: the PR description changed on GitHub since the user started editing.
var ErrPullRequestChanged = errors.New("the description was changed on GitHub after you started editing; reload the pull request and apply your changes again")

// ---- read helpers ----

// ghList GETs every page of a list endpoint (up to max items).
func ghList[T any](ctx context.Context, p string, max int) ([]T, error) {
	sep := "?"
	if strings.Contains(p, "?") {
		sep = "&"
	}
	var all []T
	for page := 1; len(all) < max; page++ {
		var items []T
		if err := githubDo(ctx, http.MethodGet, fmt.Sprintf("%s%sper_page=100&page=%d", p, sep, page), nil, &items); err != nil {
			return nil, err
		}
		all = append(all, items...)
		if len(items) < 100 {
			break
		}
	}
	if len(all) > max {
		all = all[:max]
	}
	return all, nil
}

// ---- templates ----

// pullRequestTemplates finds PR templates where GitHub looks for them: the repository root,
// .github/ and docs/, as pull_request_template.md (any case, .md or .txt) or as files in a
// PULL_REQUEST_TEMPLATE/ folder. Symlinks are skipped: a cloned repository must not be able to
// pull a file from outside it (say ~/.ssh) into a description that is about to be published.
func pullRequestTemplates(top string) []PullRequestTemplate {
	out := []PullRequestTemplate{}
	seen := map[string]bool{}
	add := func(rel string) {
		abs := filepath.Join(top, filepath.FromSlash(rel))
		fi, err := os.Lstat(abs)
		if err != nil || !fi.Mode().IsRegular() || fi.Size() > maxTemplateBytes {
			return
		}
		b, err := os.ReadFile(abs)
		if err != nil {
			return
		}
		key := strings.ToLower(rel)
		if seen[key] {
			return
		}
		seen[key] = true
		out = append(out, PullRequestTemplate{Name: path.Base(rel), Path: rel, Body: strings.ReplaceAll(string(b), "\r\n", "\n")})
	}
	isTemplateName := func(n string) bool {
		l := strings.ToLower(n)
		return l == "pull_request_template.md" || l == "pull_request_template.txt" || l == "pull_request_template"
	}
	for _, dir := range []string{".github", "", "docs"} {
		entries, err := os.ReadDir(filepath.Join(top, filepath.FromSlash(dir)))
		if err != nil {
			continue
		}
		for _, e := range entries {
			rel := path.Join(dir, e.Name())
			if e.Type()&os.ModeSymlink != 0 {
				continue
			}
			if !e.IsDir() && isTemplateName(e.Name()) {
				add(rel)
			}
			if e.IsDir() && strings.EqualFold(e.Name(), "pull_request_template") {
				sub, err := os.ReadDir(filepath.Join(top, filepath.FromSlash(rel)))
				if err != nil {
					continue
				}
				for _, f := range sub {
					l := strings.ToLower(f.Name())
					if !f.IsDir() && f.Type()&os.ModeSymlink == 0 && (strings.HasSuffix(l, ".md") || strings.HasSuffix(l, ".txt")) {
						add(path.Join(rel, f.Name()))
					}
				}
			}
		}
	}
	return out
}

// GetPullRequestTemplates lists the repository's PR templates.
func (s *Service) GetPullRequestTemplates(repoRoot string) ([]PullRequestTemplate, error) {
	top, ok := resolveGitRoot(repoRoot)
	if !ok {
		return nil, errors.New("not a git repository")
	}
	return pullRequestTemplates(top), nil
}

// ---- new PR form ----

func humanizeBranch(branch string) string {
	b := branch
	if i := strings.LastIndex(b, "/"); i >= 0 {
		b = b[i+1:]
	}
	b = strings.TrimSpace(strings.Join(strings.FieldsFunc(b, func(r rune) bool { return r == '-' || r == '_' }), " "))
	if b == "" {
		return branch
	}
	return strings.ToUpper(b[:1]) + b[1:]
}

func refExists(root, ref string) bool {
	_, _, err := runGit(root, "", "rev-parse", "--verify", "--quiet", ref+"^{commit}")
	return err == nil
}

// GetNewPullRequestInfo prepares the "New pull request" form for head (default: the current
// branch) into base (default: the repository's default branch). It works from the last fetch;
// GitHub is asked only for the default branch and for an already open PR.
func (s *Service) GetNewPullRequestInfo(repoRoot, head, base string) (*NewPullRequestInfo, error) {
	top, ok := resolveGitRoot(repoRoot)
	if !ok {
		return nil, errors.New("not a git repository")
	}
	gh, err := s.github(repoRoot)
	if err != nil {
		return nil, err
	}
	head, base = strings.TrimSpace(head), strings.TrimSpace(base)
	if head == "" {
		out, _, _ := runGit(top, "", "rev-parse", "--abbrev-ref", "HEAD")
		head = strings.TrimSpace(out)
	}
	if head == "" || head == "HEAD" {
		return nil, errors.New("check out a branch first: a pull request is opened from a branch")
	}
	if err := rejectOptionLikeArgs(head, base); err != nil {
		return nil, err
	}
	if !refExists(top, "refs/heads/"+head) {
		return nil, fmt.Errorf("there is no local branch '%s'", head)
	}
	info := &NewPullRequestInfo{Head: head, Commits: []DraftCommit{}, Branches: []string{}}

	ctx, cancel := gh.ctx()
	defer cancel()
	var repoInfo struct {
		DefaultBranch string `json:"default_branch"`
	}
	if err := githubDo(ctx, http.MethodGet, gh.base(), nil, &repoInfo); err != nil {
		return nil, err
	}
	info.DefaultBase = repoInfo.DefaultBranch
	if base == "" {
		base = info.DefaultBase
	}
	info.Base = base

	if out, _, err := runGit(top, "", "for-each-ref", "--format=%(refname:strip=3)", "refs/remotes/origin/"); err == nil {
		for _, b := range strings.Split(strings.TrimSpace(out), "\n") {
			if b != "" && b != "HEAD" && b != head {
				info.Branches = append(info.Branches, b)
			}
		}
	}

	remoteHead := "refs/remotes/origin/" + head
	info.OnRemote = refExists(top, remoteHead)
	if info.OnRemote {
		if out, _, err := runGit(top, "", "rev-list", "--left-right", "--count", remoteHead+"...refs/heads/"+head); err == nil {
			if f := strings.Fields(out); len(f) == 2 {
				info.Behind, _ = strconv.Atoi(f[0])
				info.Ahead, _ = strconv.Atoi(f[1])
			}
		}
	}
	info.NeedsPush = !info.OnRemote || info.Ahead > 0

	baseRef := "refs/remotes/origin/" + base
	if !refExists(top, baseRef) {
		baseRef = "refs/heads/" + base
	}
	if refExists(top, baseRef) {
		out, _, err := runGit(top, "", "log", "--no-merges", fmt.Sprintf("--max-count=%d", maxDraftCommits),
			"--format=%H%x1f%s%x1f%b%x1e", baseRef+"..refs/heads/"+head, "--")
		if err == nil {
			for _, rec := range strings.Split(out, "\x1e") {
				f := strings.SplitN(strings.TrimLeft(rec, "\n"), "\x1f", 3)
				if len(f) == 3 && f[0] != "" {
					info.Commits = append(info.Commits, DraftCommit{Hash: f[0], Subject: f[1], Body: strings.TrimSpace(f[2])})
				}
			}
		}
		if out, _, err := runGit(top, "", "diff", "--name-only", baseRef+"...refs/heads/"+head, "--"); err == nil {
			for _, l := range strings.Split(out, "\n") {
				if strings.TrimSpace(l) != "" {
					info.FilesChanged++
				}
			}
		}
	}

	info.Templates = pullRequestTemplates(top)
	switch {
	case len(info.Commits) == 1:
		info.SuggestTitle = info.Commits[0].Subject
	default:
		info.SuggestTitle = humanizeBranch(head)
	}
	switch {
	case len(info.Templates) > 0:
		info.SuggestBody = info.Templates[0].Body
	case len(info.Commits) == 1:
		info.SuggestBody = info.Commits[0].Body
	case len(info.Commits) > 1:
		var b strings.Builder
		for i := len(info.Commits) - 1; i >= 0; i-- {
			b.WriteString("- " + info.Commits[i].Subject + "\n")
		}
		info.SuggestBody = b.String()
	}

	open, err := findBranchPullRequest(ctx, gh, head, "open")
	if err != nil {
		info.ExistingError = err.Error()
	} else {
		info.ExistingPR = open
	}
	return info, nil
}

// findBranchPullRequest returns the newest PR from origin's branch (state "open" or "all").
func findBranchPullRequest(ctx context.Context, gh *ghSession, branch, state string) (*PullRequestSummary, error) {
	var pulls []ghPull
	q := url.Values{"head": {gh.owner + ":" + branch}, "state": {state}, "sort": {"updated"}, "direction": {"desc"}, "per_page": {"10"}}
	if err := githubDo(ctx, http.MethodGet, gh.base()+"/pulls?"+q.Encode(), nil, &pulls); err != nil {
		return nil, err
	}
	// An open PR wins over newer closed ones: it is the one the branch is "in".
	for _, p := range pulls {
		if p.State == "open" && p.Head.Ref == branch {
			sum := toSummary(p)
			return &sum, nil
		}
	}
	for _, p := range pulls {
		if p.Head.Ref == branch {
			sum := toSummary(p)
			return &sum, nil
		}
	}
	return nil, nil
}

// GetBranchPullRequest returns the PR of a branch of origin (open first, else the newest one),
// or nil. It powers the PR badge of the current branch, which is refreshed in the background: a
// project whose account is not chosen yet (or can't call the API) simply has no badge. Returning
// an error there would be logged on every git status refresh, and nothing would ask the user.
func (s *Service) GetBranchPullRequest(repoRoot, branch string) (*PullRequestSummary, error) {
	branch = strings.TrimSpace(branch)
	if branch == "" || branch == "HEAD" {
		return nil, nil
	}
	gh, err := s.github(repoRoot)
	if errors.Is(err, gitaccounts.ErrNoAccount) || errors.Is(err, gitaccounts.ErrAccountHasNoToken) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	ctx, cancel := gh.ctx()
	defer cancel()
	return findBranchPullRequest(ctx, gh, branch, "all")
}

// ---- metadata ----

// GetPullRequestMeta lists assignable users, labels and open milestones.
func (s *Service) GetPullRequestMeta(repoRoot string) (*PullRequestMeta, error) {
	gh, err := s.github(repoRoot)
	if err != nil {
		return nil, err
	}
	ctx, cancel := gh.ctx()
	defer cancel()
	meta := &PullRequestMeta{Assignable: []GitHubUser{}, Labels: []GitHubLabel{}, Milestones: []GitHubMilestone{}}
	var me ghUser
	if err := githubDo(ctx, http.MethodGet, "/user", nil, &me); err == nil {
		meta.Viewer = me.Login
	}
	var repoInfo struct {
		Permissions struct {
			Push bool `json:"push"`
		} `json:"permissions"`
	}
	if err := githubDo(ctx, http.MethodGet, gh.base(), nil, &repoInfo); err != nil {
		return nil, err
	}
	meta.CanPush = repoInfo.Permissions.Push

	users, err := ghList[struct {
		Login     string `json:"login"`
		AvatarURL string `json:"avatar_url"`
	}](ctx, gh.base()+"/assignees", maxMetaItems)
	if err != nil {
		return nil, err
	}
	for _, u := range users {
		meta.Assignable = append(meta.Assignable, GitHubUser{Login: u.Login, AvatarURL: u.AvatarURL})
	}
	labels, err := ghList[struct {
		Name        string  `json:"name"`
		Color       string  `json:"color"`
		Description *string `json:"description"`
	}](ctx, gh.base()+"/labels", maxMetaItems)
	if err != nil {
		return nil, err
	}
	for _, l := range labels {
		gl := GitHubLabel{Name: l.Name, Color: l.Color}
		if l.Description != nil {
			gl.Description = *l.Description
		}
		meta.Labels = append(meta.Labels, gl)
	}
	ms, err := ghList[struct {
		Number int     `json:"number"`
		Title  string  `json:"title"`
		DueOn  *string `json:"due_on"`
	}](ctx, gh.base()+"/milestones?state=open", maxMetaItems)
	if err != nil {
		return nil, err
	}
	for _, m := range ms {
		gm := GitHubMilestone{Number: m.Number, Title: m.Title}
		if m.DueOn != nil {
			gm.DueOn = *m.DueOn
		}
		meta.Milestones = append(meta.Milestones, gm)
	}
	sort.SliceStable(meta.Assignable, func(i, j int) bool {
		return strings.ToLower(meta.Assignable[i].Login) < strings.ToLower(meta.Assignable[j].Login)
	})
	return meta, nil
}

// ---- create ----

func cleanList(values []string) []string {
	out := []string{}
	seen := map[string]bool{}
	for _, v := range values {
		v = strings.TrimSpace(v)
		if v != "" && !seen[strings.ToLower(v)] {
			seen[strings.ToLower(v)] = true
			out = append(out, v)
		}
	}
	return out
}

// friendlyCreateError turns GitHub's 422 answers into something the user can act on.
func friendlyCreateError(err error, head, base string) error {
	var ge *githubError
	if !errors.As(err, &ge) || ge.Status != http.StatusUnprocessableEntity {
		return err
	}
	m := strings.ToLower(ge.Message)
	switch {
	case strings.Contains(m, "already exists"):
		return fmt.Errorf("a pull request from '%s' is already open; open it from the list", head)
	case strings.Contains(m, "no commits between"):
		return fmt.Errorf("'%s' has no commits that '%s' doesn't already have", head, base)
	case strings.Contains(m, "head") && strings.Contains(m, "invalid"):
		return fmt.Errorf("GitHub doesn't know the branch '%s': push it first", head)
	case strings.Contains(m, "base") && strings.Contains(m, "invalid"):
		return fmt.Errorf("there is no branch '%s' on GitHub to merge into", base)
	}
	return err
}

// CreatePullRequest opens a PR, then sets labels, assignees, milestone and reviewers. The head
// branch must already be pushed. Once the PR exists, a failure in the later steps is reported
// as a warning instead of an error: the PR is there, and retrying "Create" would only fail with
// "already exists".
func (s *Service) CreatePullRequest(repoRoot string, opts CreatePullRequestOptions) (*CreatePullRequestResult, error) {
	gh, err := s.github(repoRoot)
	if err != nil {
		return nil, err
	}
	opts.Title = strings.TrimSpace(opts.Title)
	opts.Head = strings.TrimSpace(opts.Head)
	opts.Base = strings.TrimSpace(opts.Base)
	if opts.Title == "" || opts.Head == "" || opts.Base == "" {
		return nil, errors.New("title, head and base are required")
	}
	if opts.Head == opts.Base {
		return nil, errors.New("choose a different branch to merge into")
	}
	ctx, cancel := gh.ctx()
	defer cancel()
	payload := map[string]any{"title": opts.Title, "head": opts.Head, "base": opts.Base, "body": opts.Body, "draft": opts.Draft}
	var p ghPull
	if err := githubDo(ctx, http.MethodPost, gh.base()+"/pulls", payload, &p); err != nil {
		return nil, friendlyCreateError(err, opts.Head, opts.Base)
	}
	res := &CreatePullRequestResult{PR: toSummary(p), Warnings: []string{}}

	issue := map[string]any{}
	if l := cleanList(opts.Labels); len(l) > 0 {
		issue["labels"] = l
	}
	if a := cleanList(opts.Assignees); len(a) > 0 {
		issue["assignees"] = a
	}
	if opts.Milestone > 0 {
		issue["milestone"] = opts.Milestone
	}
	if len(issue) > 0 {
		var applied struct {
			Labels    []ghLabel `json:"labels"`
			Assignees []ghUser  `json:"assignees"`
		}
		if err := githubDo(ctx, http.MethodPatch, fmt.Sprintf("%s/issues/%d", gh.base(), p.Number), issue, &applied); err != nil {
			res.Warnings = append(res.Warnings, "Labels, assignees and milestone were not set: "+err.Error())
		} else {
			labels := make([]string, 0, len(applied.Labels))
			for _, l := range applied.Labels {
				labels = append(labels, l.Name)
			}
			res.PR.Labels = labels
			// GitHub drops assignees it can't assign without an error.
			got := map[string]bool{}
			for _, u := range applied.Assignees {
				got[strings.ToLower(u.Login)] = true
			}
			for _, a := range cleanList(opts.Assignees) {
				if !got[strings.ToLower(a)] {
					res.Warnings = append(res.Warnings, fmt.Sprintf("%s could not be assigned (no access to this repository?)", a))
				}
			}
		}
	}
	if r := cleanList(opts.Reviewers); len(r) > 0 {
		if err := githubDo(ctx, http.MethodPost, fmt.Sprintf("%s/pulls/%d/requested_reviewers", gh.base(), p.Number), map[string]any{"reviewers": r}, nil); err != nil {
			res.Warnings = append(res.Warnings, "Reviewers were not requested: "+err.Error())
		}
	}
	return res, nil
}

// ---- edit ----

// UpdatePullRequest edits title, description, base branch, open/closed state and milestone.
func (s *Service) UpdatePullRequest(repoRoot string, number int, u PullRequestUpdate) (*PullRequestSummary, error) {
	gh, err := s.github(repoRoot)
	if err != nil {
		return nil, err
	}
	payload := map[string]any{}
	if u.Title != nil {
		t := strings.TrimSpace(*u.Title)
		if t == "" {
			return nil, errors.New("the title can't be empty")
		}
		payload["title"] = t
	}
	if u.Body != nil {
		payload["body"] = *u.Body
	}
	if u.Base != nil {
		b := strings.TrimSpace(*u.Base)
		if b == "" {
			return nil, errors.New("choose a branch to merge into")
		}
		payload["base"] = b
	}
	if u.State != nil {
		if *u.State != "open" && *u.State != "closed" {
			return nil, fmt.Errorf("unknown state %q", *u.State)
		}
		payload["state"] = *u.State
	}
	ctx, cancel := gh.ctx()
	defer cancel()
	prPath := fmt.Sprintf("%s/pulls/%d", gh.base(), number)
	if u.ExpectBody != nil && u.Body != nil {
		var cur ghPull
		if err := githubDo(ctx, http.MethodGet, prPath, nil, &cur); err != nil {
			return nil, err
		}
		curBody := ""
		if cur.Body != nil {
			curBody = *cur.Body
		}
		if normalizeNewlines(curBody) != normalizeNewlines(*u.ExpectBody) {
			return nil, ErrPullRequestChanged
		}
	}
	var p ghPull
	if len(payload) > 0 {
		if err := githubDo(ctx, http.MethodPatch, prPath, payload, &p); err != nil {
			return nil, err
		}
	}
	if u.Milestone != nil {
		var m any
		if *u.Milestone > 0 {
			m = *u.Milestone
		}
		if err := githubDo(ctx, http.MethodPatch, fmt.Sprintf("%s/issues/%d", gh.base(), number), map[string]any{"milestone": m}, nil); err != nil {
			return nil, err
		}
	}
	if len(payload) == 0 {
		if err := githubDo(ctx, http.MethodGet, prPath, nil, &p); err != nil {
			return nil, err
		}
	}
	sum := toSummary(p)
	return &sum, nil
}

// GitHub stores descriptions edited in the browser with CRLF.
func normalizeNewlines(s string) string {
	return strings.TrimRight(strings.ReplaceAll(s, "\r\n", "\n"), "\n")
}

// EditPullRequestPeople adds and removes labels, assignees or requested reviewers.
// kind: "labels" | "assignees" | "reviewers". Only the given names change, so edits made by
// others meanwhile are kept.
func (s *Service) EditPullRequestPeople(repoRoot string, number int, kind string, add []string, remove []string) error {
	gh, err := s.github(repoRoot)
	if err != nil {
		return err
	}
	add, remove = cleanList(add), cleanList(remove)
	ctx, cancel := gh.ctx()
	defer cancel()
	issue := fmt.Sprintf("%s/issues/%d", gh.base(), number)
	switch kind {
	case "labels":
		if len(add) > 0 {
			if err := githubDo(ctx, http.MethodPost, issue+"/labels", map[string]any{"labels": add}, nil); err != nil {
				return err
			}
		}
		for _, l := range remove {
			err := githubDo(ctx, http.MethodDelete, issue+"/labels/"+url.PathEscape(l), nil, nil)
			var ge *githubError
			if err != nil && (!errors.As(err, &ge) || ge.Status != http.StatusNotFound) { // already gone
				return err
			}
		}
	case "assignees":
		if len(add) > 0 {
			var applied struct {
				Assignees []ghUser `json:"assignees"`
			}
			if err := githubDo(ctx, http.MethodPost, issue+"/assignees", map[string]any{"assignees": add}, &applied); err != nil {
				return err
			}
			got := map[string]bool{}
			for _, u := range applied.Assignees {
				got[strings.ToLower(u.Login)] = true
			}
			var missing []string
			for _, a := range add {
				if !got[strings.ToLower(a)] {
					missing = append(missing, a)
				}
			}
			if len(missing) > 0 {
				return fmt.Errorf("GitHub did not assign %s (no access to this repository?)", strings.Join(missing, ", "))
			}
		}
		if len(remove) > 0 {
			if err := githubDo(ctx, http.MethodDelete, issue+"/assignees", map[string]any{"assignees": remove}, nil); err != nil {
				return err
			}
		}
	case "reviewers":
		rr := fmt.Sprintf("%s/pulls/%d/requested_reviewers", gh.base(), number)
		if len(add) > 0 {
			if err := githubDo(ctx, http.MethodPost, rr, map[string]any{"reviewers": add}, nil); err != nil {
				return err
			}
		}
		if len(remove) > 0 {
			if err := githubDo(ctx, http.MethodDelete, rr, map[string]any{"reviewers": remove}, nil); err != nil {
				return err
			}
		}
	default:
		return fmt.Errorf("unknown kind %q", kind)
	}
	return nil
}

// ---- draft / ready (GraphQL only) ----

// githubGraphQL runs a GraphQL request. GitHub answers GraphQL errors with HTTP 200 and an
// "errors" array, which must not be mistaken for success.
func githubGraphQL(ctx context.Context, query string, vars map[string]any, out any) error {
	var resp struct {
		Data   json.RawMessage `json:"data"`
		Errors []struct {
			Message string `json:"message"`
		} `json:"errors"`
	}
	if err := githubDo(ctx, http.MethodPost, "/graphql", map[string]any{"query": query, "variables": vars}, &resp); err != nil {
		return err
	}
	if len(resp.Errors) > 0 {
		msgs := make([]string, 0, len(resp.Errors))
		for _, e := range resp.Errors {
			msgs = append(msgs, e.Message)
		}
		return errors.New("GitHub: " + strings.Join(msgs, "; "))
	}
	if out != nil && len(resp.Data) > 0 {
		return json.Unmarshal(resp.Data, out)
	}
	return nil
}

// SetPullRequestDraft marks a PR ready for review (draft=false) or converts it back to a draft.
func (s *Service) SetPullRequestDraft(repoRoot string, number int, draft bool) error {
	gh, err := s.github(repoRoot)
	if err != nil {
		return err
	}
	ctx, cancel := gh.ctx()
	defer cancel()
	var p struct {
		NodeID string `json:"node_id"`
		Draft  bool   `json:"draft"`
		State  string `json:"state"`
	}
	if err := githubDo(ctx, http.MethodGet, fmt.Sprintf("%s/pulls/%d", gh.base(), number), nil, &p); err != nil {
		return err
	}
	if p.State != "open" {
		return errors.New("the pull request is not open")
	}
	if p.Draft == draft {
		return nil
	}
	mutation := `mutation($id: ID!) { markPullRequestReadyForReview(input: {pullRequestId: $id}) { pullRequest { isDraft } } }`
	if draft {
		mutation = `mutation($id: ID!) { convertPullRequestToDraft(input: {pullRequestId: $id}) { pullRequest { isDraft } } }`
	}
	return githubGraphQL(ctx, mutation, map[string]any{"id": p.NodeID}, nil)
}
