package git

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"scarp/internal/fsutil"
)

// PullRequestThreadComment is one comment inside a diff review thread.
type PullRequestThreadComment struct {
	ID        int64  `json:"id"`
	NodeID    string `json:"nodeId"`
	Author    string `json:"author"`
	Body      string `json:"body"`
	CreatedAt string `json:"createdAt"`
	URL       string `json:"url"`
	Path      string `json:"path"`
	Line      int    `json:"line"`
	StartLine int    `json:"startLine"`
	DiffSide  string `json:"diffSide"` // "RIGHT" | "LEFT"
	Outdated  bool   `json:"outdated"`

	Reactions []ReactionGroup `json:"reactions"`
}

// PullRequestReviewThread is a conversation thread attached to a line (or line range) of a PR diff.
type PullRequestReviewThread struct {
	ID           string                     `json:"id"` // GraphQL node id (PRRT_...)
	Path         string                     `json:"path"`
	Line         int                        `json:"line"`      // 0 when outdated on current head
	StartLine    int                        `json:"startLine"` // 0 for single-line thread
	OriginalLine int                        `json:"originalLine"`
	DiffSide     string                     `json:"diffSide"` // "RIGHT" | "LEFT"
	IsResolved   bool                       `json:"isResolved"`
	IsOutdated   bool                       `json:"isOutdated"`
	ResolvedBy   string                     `json:"resolvedBy"`
	Comments     []PullRequestThreadComment `json:"comments"`
}

// DraftReviewComment is an inline diff comment created either standalone or as part of a review.
type DraftReviewComment struct {
	Path      string `json:"path"`
	Line      int    `json:"line"`
	StartLine int    `json:"startLine,omitempty"` // >0 and <Line for multi-line comment
	Side      string `json:"side"`                // "RIGHT" | "LEFT"
	StartSide string `json:"startSide,omitempty"`
	Body      string `json:"body"`
}

// SubmitReviewOptions describes a pull request review submission.
type SubmitReviewOptions struct {
	Event    string               `json:"event"` // "APPROVE" | "REQUEST_CHANGES" | "COMMENT"
	Body     string               `json:"body"`
	CommitID string               `json:"commitId"` // optional; fetched from PR head if empty
	Comments []DraftReviewComment `json:"comments"` // optional inline comments submitted with the review
}

// ApplySuggestionOptions applies a GitHub ```suggestion code block to a local file in the repo.
type ApplySuggestionOptions struct {
	Path      string `json:"path"`      // repo-relative path
	StartLine int    `json:"startLine"` // 1-based inclusive; 0 means same as Line
	Line      int    `json:"line"`      // 1-based inclusive end line
	Body      string `json:"body"`      // replacement text (empty deletes the line range)
}

const prThreadsGraphQL = `
query($owner: String!, $repo: String!, $number: Int!) {
  repository(owner: $owner, name: $repo) {
    pullRequest(number: $number) {
      reviewThreads(first: 100) {
        nodes {
          id
          path
          line
          startLine
          originalLine
          diffSide
          isResolved
          isOutdated
          resolvedBy { login }
          comments(first: 50) {
            nodes {
              databaseId
              id
              author { login }
              body
              createdAt
              url
              outdated
              reactionGroups { content viewerHasReacted reactors { totalCount } }
            }
          }
        }
      }
    }
  }
}`

func fetchPullRequestThreads(ctx context.Context, owner, repo string, number int) ([]PullRequestReviewThread, error) {
	var data struct {
		Repository struct {
			PullRequest struct {
				ReviewThreads struct {
					Nodes []struct {
						ID           string `json:"id"`
						Path         string `json:"path"`
						Line         *int   `json:"line"`
						StartLine    *int   `json:"startLine"`
						OriginalLine *int   `json:"originalLine"`
						DiffSide     string `json:"diffSide"`
						IsResolved   bool   `json:"isResolved"`
						IsOutdated   bool   `json:"isOutdated"`
						ResolvedBy   *struct {
							Login string `json:"login"`
						} `json:"resolvedBy"`
						Comments struct {
							Nodes []struct {
								DatabaseID int64  `json:"databaseId"`
								ID         string `json:"id"`
								Author     *struct {
									Login string `json:"login"`
								} `json:"author"`
								Body      string `json:"body"`
								CreatedAt string `json:"createdAt"`
								URL       string `json:"url"`
								Outdated  bool   `json:"outdated"`

								ReactionGroups []ghReactionGroup `json:"reactionGroups"`
							} `json:"nodes"`
						} `json:"comments"`
					} `json:"nodes"`
				} `json:"reviewThreads"`
			} `json:"pullRequest"`
		} `json:"repository"`
	}
	vars := map[string]any{"owner": owner, "repo": repo, "number": number}
	if err := githubGraphQL(ctx, prThreadsGraphQL, vars, &data); err != nil {
		return nil, err
	}
	nodes := data.Repository.PullRequest.ReviewThreads.Nodes
	out := make([]PullRequestReviewThread, 0, len(nodes))
	for _, n := range nodes {
		t := PullRequestReviewThread{
			ID:         n.ID,
			Path:       n.Path,
			DiffSide:   normalizeDiffSide(n.DiffSide),
			IsResolved: n.IsResolved,
			IsOutdated: n.IsOutdated,
			Comments:   make([]PullRequestThreadComment, 0, len(n.Comments.Nodes)),
		}
		if n.Line != nil {
			t.Line = *n.Line
		}
		if n.StartLine != nil {
			t.StartLine = *n.StartLine
		}
		if n.OriginalLine != nil {
			t.OriginalLine = *n.OriginalLine
		}
		if n.ResolvedBy != nil {
			t.ResolvedBy = n.ResolvedBy.Login
		}
		for _, c := range n.Comments.Nodes {
			author := "ghost"
			if c.Author != nil && c.Author.Login != "" {
				author = c.Author.Login
			}
			t.Comments = append(t.Comments, PullRequestThreadComment{
				ID:        c.DatabaseID,
				NodeID:    c.ID,
				Author:    author,
				Body:      c.Body,
				CreatedAt: c.CreatedAt,
				URL:       c.URL,
				Path:      t.Path,
				Line:      t.Line,
				StartLine: t.StartLine,
				DiffSide:  t.DiffSide,
				Outdated:  c.Outdated || t.IsOutdated,
				Reactions: toReactionGroups(c.ReactionGroups),
			})
		}
		out = append(out, t)
	}
	return out, nil
}

func normalizeDiffSide(side string) string {
	if strings.EqualFold(strings.TrimSpace(side), "LEFT") {
		return "LEFT"
	}
	return "RIGHT"
}

// GetPullRequestThreads fetches all diff review threads (with resolved/outdated state and replies).
func (s *Service) GetPullRequestThreads(repoRoot string, number int) ([]PullRequestReviewThread, error) {
	gh, err := s.github(repoRoot)
	if err != nil {
		return nil, err
	}
	ctx, cancel := gh.ctx()
	defer cancel()
	return fetchPullRequestThreads(ctx, gh.owner, gh.repo, number)
}

// CreatePullRequestLineComment posts a single inline comment on a diff line (or line range).
func (s *Service) CreatePullRequestLineComment(repoRoot string, number int, c DraftReviewComment) (*PullRequestThreadComment, error) {
	c.Path = strings.TrimSpace(c.Path)
	c.Body = strings.TrimSpace(c.Body)
	if c.Path == "" {
		return nil, errors.New("file path is required")
	}
	if c.Line <= 0 {
		return nil, errors.New("line number must be positive")
	}
	if c.Body == "" {
		return nil, errors.New("comment cannot be empty")
	}
	if c.StartLine > 0 && c.StartLine >= c.Line {
		return nil, errors.New("start line must be less than end line")
	}

	gh, err := s.github(repoRoot)
	if err != nil {
		return nil, err
	}
	ctx, cancel := gh.ctx()
	defer cancel()

	var p struct {
		Head struct {
			SHA string `json:"sha"`
		} `json:"head"`
	}
	if err := githubDo(ctx, http.MethodGet, fmt.Sprintf("%s/pulls/%d", gh.base(), number), nil, &p); err != nil {
		return nil, err
	}
	if p.Head.SHA == "" {
		return nil, errors.New("could not determine pull request head commit")
	}

	side := normalizeDiffSide(c.Side)
	payload := map[string]any{
		"body":      c.Body,
		"commit_id": p.Head.SHA,
		"path":      c.Path,
		"line":      c.Line,
		"side":      side,
	}
	if c.StartLine > 0 {
		payload["start_line"] = c.StartLine
		startSide := side
		if strings.TrimSpace(c.StartSide) != "" {
			startSide = normalizeDiffSide(c.StartSide)
		}
		payload["start_side"] = startSide
	}

	var created struct {
		ID        int64  `json:"id"`
		NodeID    string `json:"node_id"`
		User      ghUser `json:"user"`
		Body      string `json:"body"`
		CreatedAt string `json:"created_at"`
		HTMLURL   string `json:"html_url"`
		Path      string `json:"path"`
		Line      *int   `json:"line"`
		StartLine *int   `json:"start_line"`
		Side      string `json:"side"`
	}
	if err := githubDo(ctx, http.MethodPost, fmt.Sprintf("%s/pulls/%d/comments", gh.base(), number), payload, &created); err != nil {
		return nil, err
	}
	res := &PullRequestThreadComment{
		ID:        created.ID,
		NodeID:    created.NodeID,
		Author:    created.User.Login,
		Body:      created.Body,
		CreatedAt: created.CreatedAt,
		URL:       created.HTMLURL,
		Path:      created.Path,
		DiffSide:  normalizeDiffSide(created.Side),
	}
	if created.Line != nil {
		res.Line = *created.Line
	} else {
		res.Line = c.Line
	}
	if created.StartLine != nil {
		res.StartLine = *created.StartLine
	} else {
		res.StartLine = c.StartLine
	}
	return res, nil
}

// ReplyToPullRequestThread posts a reply to an existing review comment thread.
func (s *Service) ReplyToPullRequestThread(repoRoot string, number int, inReplyToID int64, body string) (*PullRequestThreadComment, error) {
	body = strings.TrimSpace(body)
	if inReplyToID <= 0 {
		return nil, errors.New("parent comment ID is required")
	}
	if body == "" {
		return nil, errors.New("reply cannot be empty")
	}
	gh, err := s.github(repoRoot)
	if err != nil {
		return nil, err
	}
	ctx, cancel := gh.ctx()
	defer cancel()

	var created struct {
		ID        int64  `json:"id"`
		NodeID    string `json:"node_id"`
		User      ghUser `json:"user"`
		Body      string `json:"body"`
		CreatedAt string `json:"created_at"`
		HTMLURL   string `json:"html_url"`
		Path      string `json:"path"`
		Line      *int   `json:"line"`
		Side      string `json:"side"`
	}
	endpoint := fmt.Sprintf("%s/pulls/%d/comments/%d/replies", gh.base(), number, inReplyToID)
	if err := githubDo(ctx, http.MethodPost, endpoint, map[string]string{"body": body}, &created); err != nil {
		return nil, err
	}
	res := &PullRequestThreadComment{
		ID:        created.ID,
		NodeID:    created.NodeID,
		Author:    created.User.Login,
		Body:      created.Body,
		CreatedAt: created.CreatedAt,
		URL:       created.HTMLURL,
		Path:      created.Path,
		DiffSide:  normalizeDiffSide(created.Side),
	}
	if created.Line != nil {
		res.Line = *created.Line
	}
	return res, nil
}

// SetPullRequestThreadResolved resolves or unresolves a PR review thread via GitHub GraphQL.
func (s *Service) SetPullRequestThreadResolved(repoRoot string, threadID string, resolved bool) error {
	threadID = strings.TrimSpace(threadID)
	if threadID == "" {
		return errors.New("review thread ID is required")
	}
	gh, err := s.github(repoRoot)
	if err != nil {
		return err
	}
	ctx, cancel := gh.ctx()
	defer cancel()

	mutation := `mutation($id: ID!) { resolveReviewThread(input: {threadId: $id}) { thread { id isResolved } } }`
	if !resolved {
		mutation = `mutation($id: ID!) { unresolveReviewThread(input: {threadId: $id}) { thread { id isResolved } } }`
	}
	return githubGraphQL(ctx, mutation, map[string]any{"id": threadID}, nil)
}

// SubmitPullRequestReview submits a review (APPROVE, REQUEST_CHANGES, or COMMENT) with optional
// summary body and batched inline diff comments.
func (s *Service) SubmitPullRequestReview(repoRoot string, number int, opts SubmitReviewOptions) error {
	event := strings.ToUpper(strings.TrimSpace(opts.Event))
	switch event {
	case "APPROVE", "REQUEST_CHANGES", "COMMENT":
	default:
		return fmt.Errorf("unknown review event %q (expected APPROVE, REQUEST_CHANGES, or COMMENT)", opts.Event)
	}
	body := strings.TrimSpace(opts.Body)
	if event == "REQUEST_CHANGES" && body == "" && len(opts.Comments) == 0 {
		return errors.New("requesting changes requires a review comment")
	}
	if event == "COMMENT" && body == "" && len(opts.Comments) == 0 {
		return errors.New("a comment review requires a summary or at least one line comment")
	}

	gh, err := s.github(repoRoot)
	if err != nil {
		return err
	}
	ctx, cancel := gh.ctx()
	defer cancel()

	payload := map[string]any{
		"event": event,
		"body":  body,
	}
	if sha := strings.TrimSpace(opts.CommitID); sha != "" {
		payload["commit_id"] = sha
	}
	if len(opts.Comments) > 0 {
		comments := make([]map[string]any, 0, len(opts.Comments))
		for i, c := range opts.Comments {
			p := strings.TrimSpace(c.Path)
			b := strings.TrimSpace(c.Body)
			if p == "" || c.Line <= 0 || b == "" {
				return fmt.Errorf("inline comment #%d requires path, positive line and body", i+1)
			}
			if c.StartLine > 0 && c.StartLine >= c.Line {
				return fmt.Errorf("inline comment #%d: start line must be less than end line", i+1)
			}
			side := normalizeDiffSide(c.Side)
			item := map[string]any{
				"path": p,
				"line": c.Line,
				"side": side,
				"body": b,
			}
			if c.StartLine > 0 {
				item["start_line"] = c.StartLine
				startSide := side
				if strings.TrimSpace(c.StartSide) != "" {
					startSide = normalizeDiffSide(c.StartSide)
				}
				item["start_side"] = startSide
			}
			comments = append(comments, item)
		}
		payload["comments"] = comments
	}

	return githubDo(ctx, http.MethodPost, fmt.Sprintf("%s/pulls/%d/reviews", gh.base(), number), payload, nil)
}

// ApplyPullRequestSuggestion applies a suggested code block to the local working-tree file.
// Strictly confines the target path inside repoRoot (rejecting traversal or escaping symlinks)
// and writes atomically while preserving line endings and permissions.
func (s *Service) ApplyPullRequestSuggestion(repoRoot string, opts ApplySuggestionOptions) error {
	root, ok := resolveGitRoot(repoRoot)
	if !ok {
		return errors.New("not a git repository")
	}
	rel := filepath.ToSlash(strings.TrimSpace(opts.Path))
	if rel == "" || strings.HasPrefix(rel, "/") || strings.Contains(rel, "\x00") {
		return errors.New("invalid relative file path")
	}
	cleanRel := filepath.Clean(filepath.FromSlash(rel))
	if cleanRel == "." || cleanRel == ".." || strings.HasPrefix(cleanRel, ".."+string(filepath.Separator)) || filepath.IsAbs(cleanRel) {
		return errors.New("suggestion path escapes repository root")
	}

	realRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		return fmt.Errorf("resolve repository root: %w", err)
	}
	absPath := filepath.Join(realRoot, cleanRel)
	realTarget, err := filepath.EvalSymlinks(absPath)
	if err != nil {
		if os.IsNotExist(err) {
			return fmt.Errorf("file %q does not exist in working tree (check out the PR branch first)", rel)
		}
		return err
	}
	if realTarget != realRoot && !strings.HasPrefix(realTarget, realRoot+string(filepath.Separator)) {
		return errors.New("suggestion target symlink escapes repository root")
	}

	endLine := opts.Line
	startLine := opts.StartLine
	if startLine <= 0 {
		startLine = endLine
	}
	if startLine <= 0 || endLine < startLine {
		return fmt.Errorf("invalid suggestion line range %d..%d", startLine, endLine)
	}

	st, err := os.Stat(realTarget)
	if err != nil {
		return err
	}
	if st.IsDir() {
		return errors.New("suggestion target is a directory")
	}
	raw, err := os.ReadFile(realTarget)
	if err != nil {
		return err
	}

	text := string(raw)
	eol := "\n"
	if strings.Contains(text, "\r\n") {
		eol = "\r\n"
	}
	norm := strings.ReplaceAll(text, "\r\n", "\n")
	hadTrailingNL := strings.HasSuffix(norm, "\n")
	trimmed := strings.TrimSuffix(norm, "\n")

	var lines []string
	if trimmed != "" {
		lines = strings.Split(trimmed, "\n")
	}
	if endLine > len(lines) {
		return fmt.Errorf("suggestion targets line %d, but %s only has %d lines (the PR branch may not be checked out or the file changed)", endLine, rel, len(lines))
	}

	// Build replacement lines from suggestion body (empty string deletes the targeted lines).
	var repl []string
	if opts.Body != "" {
		replNorm := strings.ReplaceAll(opts.Body, "\r\n", "\n")
		replNorm = strings.TrimSuffix(replNorm, "\n")
		repl = strings.Split(replNorm, "\n")
	}

	next := make([]string, 0, len(lines)-(endLine-startLine+1)+len(repl))
	next = append(next, lines[:startLine-1]...)
	next = append(next, repl...)
	next = append(next, lines[endLine:]...)

	out := strings.Join(next, eol)
	if len(next) > 0 && (hadTrailingNL || strings.HasSuffix(opts.Body, "\n")) {
		out += eol
	}
	return fsutil.WriteFileAtomic(realTarget, []byte(out), st.Mode().Perm())
}
