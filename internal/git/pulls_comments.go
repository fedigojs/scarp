package git

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
)

// Editing and deleting pull request comments, and reactions on comments.

// Comment kinds. GitHub keeps conversation comments and inline review comments in separate id
// spaces with separate endpoints: the same number can name one comment of each kind, so an
// action must never fall back from one kind to the other.
const (
	CommentKindIssue  = "issue"  // conversation comment: /issues/comments/{id}
	CommentKindReview = "review" // inline diff comment: /pulls/comments/{id}
	// CommentKindReviewSummary is the text of a submitted review: it can get reactions, but is
	// not edited or deleted from Scarp.
	CommentKindReviewSummary = "review-summary"
)

// ReactionGroup is one emoji reaction on a comment.
type ReactionGroup struct {
	Content          string `json:"content"` // THUMBS_UP, THUMBS_DOWN, LAUGH, HOORAY, CONFUSED, HEART, ROCKET, EYES
	Count            int    `json:"count"`
	ViewerHasReacted bool   `json:"viewerHasReacted"`
}

// ErrCommentChanged: the comment was edited on GitHub after the user started editing it.
var ErrCommentChanged = errors.New("the comment was changed on GitHub after you started editing; reload and apply your changes again")

var reactionContents = map[string]bool{
	"THUMBS_UP": true, "THUMBS_DOWN": true, "LAUGH": true, "HOORAY": true,
	"CONFUSED": true, "HEART": true, "ROCKET": true, "EYES": true,
}

func commentPath(gh *ghSession, kind string, id int64) (string, error) {
	if id <= 0 {
		return "", errors.New("invalid comment id")
	}
	switch kind {
	case CommentKindIssue:
		return fmt.Sprintf("%s/issues/comments/%d", gh.base(), id), nil
	case CommentKindReview:
		return fmt.Sprintf("%s/pulls/comments/%d", gh.base(), id), nil
	}
	return "", fmt.Errorf("comments of kind %q can't be edited or deleted", kind)
}

// EditPullRequestComment replaces the text of a conversation ("issue") or inline ("review")
// comment. expectBody is the text the user started from: when GitHub has a different text now,
// the edit is refused instead of silently overwriting someone else's change.
func (s *Service) EditPullRequestComment(repoRoot, kind string, id int64, body, expectBody string) error {
	gh, err := s.github(repoRoot)
	if err != nil {
		return err
	}
	p, err := commentPath(gh, kind, id)
	if err != nil {
		return err
	}
	if strings.TrimSpace(body) == "" {
		return errors.New("the comment can't be empty; delete it instead")
	}
	ctx, cancel := gh.ctx()
	defer cancel()
	var cur struct {
		Body string `json:"body"`
	}
	if err := githubDo(ctx, http.MethodGet, p, nil, &cur); err != nil {
		return err
	}
	if normalizeNewlines(cur.Body) != normalizeNewlines(expectBody) {
		return ErrCommentChanged
	}
	return githubDo(ctx, http.MethodPatch, p, map[string]any{"body": body}, nil)
}

// DeletePullRequestComment deletes a conversation or inline comment. A comment that is already
// gone counts as deleted.
func (s *Service) DeletePullRequestComment(repoRoot, kind string, id int64) error {
	gh, err := s.github(repoRoot)
	if err != nil {
		return err
	}
	p, err := commentPath(gh, kind, id)
	if err != nil {
		return err
	}
	ctx, cancel := gh.ctx()
	defer cancel()
	err = githubDo(ctx, http.MethodDelete, p, nil, nil)
	var ge *githubError
	if errors.As(err, &ge) && ge.Status == http.StatusNotFound {
		return nil
	}
	return err
}

const reactionGroupsFields = `reactionGroups { content viewerHasReacted reactors { totalCount } }`

type ghReactionGroup struct {
	Content          string `json:"content"`
	ViewerHasReacted bool   `json:"viewerHasReacted"`
	Reactors         struct {
		TotalCount int `json:"totalCount"`
	} `json:"reactors"`
}

func toReactionGroups(in []ghReactionGroup) []ReactionGroup {
	out := []ReactionGroup{}
	for _, g := range in {
		if g.Reactors.TotalCount > 0 || g.ViewerHasReacted {
			out = append(out, ReactionGroup{Content: g.Content, Count: g.Reactors.TotalCount, ViewerHasReacted: g.ViewerHasReacted})
		}
	}
	return out
}

// SetPullRequestReaction adds (on=true) or removes the user's reaction on a comment (by its
// GraphQL node id) and returns the comment's reactions afterwards.
func (s *Service) SetPullRequestReaction(repoRoot, subjectNodeID, content string, on bool) ([]ReactionGroup, error) {
	gh, err := s.github(repoRoot)
	if err != nil {
		return nil, err
	}
	content = strings.ToUpper(strings.TrimSpace(content))
	if !reactionContents[content] {
		return nil, fmt.Errorf("unknown reaction %q", content)
	}
	if strings.TrimSpace(subjectNodeID) == "" {
		return nil, errors.New("this comment can't get reactions")
	}
	ctx, cancel := gh.ctx()
	defer cancel()
	op := "addReaction"
	if !on {
		op = "removeReaction"
	}
	q := fmt.Sprintf(`mutation($id: ID!, $content: ReactionContent!) {
  %s(input: {subjectId: $id, content: $content}) { subject { %s } }
}`, op, reactionGroupsFields)
	var data map[string]struct {
		Subject struct {
			ReactionGroups []ghReactionGroup `json:"reactionGroups"`
		} `json:"subject"`
	}
	if err := githubGraphQL(ctx, q, map[string]any{"id": subjectNodeID, "content": content}, &data); err != nil {
		return nil, err
	}
	return toReactionGroups(data[op].Subject.ReactionGroups), nil
}

// fetchReactions returns the reactions of the given nodes, keyed by node id. Best effort: the
// caller shows the comments without reactions if this fails.
func fetchReactions(ctx context.Context, ids []string) (map[string][]ReactionGroup, error) {
	out := map[string][]ReactionGroup{}
	for start := 0; start < len(ids); start += 100 {
		end := min(start+100, len(ids))
		var data struct {
			Nodes []*struct {
				ID             string            `json:"id"`
				ReactionGroups []ghReactionGroup `json:"reactionGroups"`
			} `json:"nodes"`
		}
		q := `query($ids: [ID!]!) { nodes(ids: $ids) { id ... on Reactable { ` + reactionGroupsFields + ` } } }`
		if err := githubGraphQL(ctx, q, map[string]any{"ids": ids[start:end]}, &data); err != nil {
			return out, err
		}
		for _, n := range data.Nodes {
			if n != nil {
				out[n.ID] = toReactionGroups(n.ReactionGroups)
			}
		}
	}
	return out, nil
}
