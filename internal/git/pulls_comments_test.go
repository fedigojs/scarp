package git

import (
	"errors"
	"net/http"
	"strings"
	"testing"
)

// Conversation and inline comments have separate id spaces: comment 7 can exist as both. An
// action on one kind must go to that kind's endpoint and never be retried on the other.
func TestPullRequestCommentActionsUseTheirKindsEndpoint(t *testing.T) {
	repo := githubRepoFixture(t)
	calls := fakeAPI(t, map[string]func(http.ResponseWriter, *http.Request, map[string]any){
		"GET /repos/acme/app/pulls/comments/7":     reply(200, map[string]any{"body": "inline"}),
		"PATCH /repos/acme/app/pulls/comments/7":   reply(200, map[string]any{}),
		"DELETE /repos/acme/app/issues/comments/7": reply(204, nil),
	})
	s := NewService()
	if err := s.EditPullRequestComment(repo, CommentKindReview, 7, "new", "inline"); err != nil {
		t.Fatal(err)
	}
	if err := s.DeletePullRequestComment(repo, CommentKindIssue, 7); err != nil {
		t.Fatal(err)
	}
	for _, kind := range []string{"", CommentKindReviewSummary, "pulls"} {
		if err := s.DeletePullRequestComment(repo, kind, 7); err == nil {
			t.Fatalf("kind %q must be refused", kind)
		}
	}
	var got []string
	for _, c := range *calls {
		got = append(got, c.Method+" "+c.Path)
	}
	want := "GET /repos/acme/app/pulls/comments/7,PATCH /repos/acme/app/pulls/comments/7,DELETE /repos/acme/app/issues/comments/7"
	if strings.Join(got, ",") != want {
		t.Fatalf("calls = %v", got)
	}
}

// Saving an edit must not overwrite a change someone made on GitHub meanwhile.
func TestEditPullRequestCommentRefusesStaleText(t *testing.T) {
	repo := githubRepoFixture(t)
	calls := fakeAPI(t, map[string]func(http.ResponseWriter, *http.Request, map[string]any){
		"GET /repos/acme/app/issues/comments/3": reply(200, map[string]any{"body": "fixed typo\r\n"}),
	})
	s := NewService()
	if err := s.EditPullRequestComment(repo, CommentKindIssue, 3, "mine", "fixd typo"); !errors.Is(err, ErrCommentChanged) {
		t.Fatalf("got %v", err)
	}
	if err := s.EditPullRequestComment(repo, CommentKindIssue, 3, "  ", "fixed typo"); err == nil {
		t.Fatal("an empty comment must be refused")
	}
	for _, c := range *calls {
		if c.Method == http.MethodPatch {
			t.Fatal("nothing may be written")
		}
	}
}

// Deleting a comment that is already gone (deleted in the browser) is not an error.
func TestDeletePullRequestCommentAlreadyGone(t *testing.T) {
	repo := githubRepoFixture(t)
	fakeAPI(t, map[string]func(http.ResponseWriter, *http.Request, map[string]any){
		"DELETE /repos/acme/app/pulls/comments/9":  reply(404, map[string]any{"message": "Not Found"}),
		"DELETE /repos/acme/app/pulls/comments/10": reply(403, map[string]any{"message": "Must have admin rights"}),
	})
	s := NewService()
	if err := s.DeletePullRequestComment(repo, CommentKindReview, 9); err != nil {
		t.Fatalf("already deleted: %v", err)
	}
	if err := s.DeletePullRequestComment(repo, CommentKindReview, 10); err == nil || !strings.Contains(err.Error(), "admin") {
		t.Fatalf("a refused delete must be reported: %v", err)
	}
}

func TestSetPullRequestReaction(t *testing.T) {
	repo := githubRepoFixture(t)
	calls := fakeAPI(t, map[string]func(http.ResponseWriter, *http.Request, map[string]any){
		"POST /graphql": reply(200, map[string]any{"data": map[string]any{"removeReaction": map[string]any{"subject": map[string]any{
			"reactionGroups": []any{
				map[string]any{"content": "HEART", "viewerHasReacted": false, "reactors": map[string]any{"totalCount": 0}},
				map[string]any{"content": "THUMBS_UP", "viewerHasReacted": false, "reactors": map[string]any{"totalCount": 2}},
			},
		}}}}),
	})
	s := NewService()
	got, err := s.SetPullRequestReaction(repo, "IC_1", "thumbs_up", false)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Content != "THUMBS_UP" || got[0].Count != 2 {
		t.Fatalf("reactions = %+v", got)
	}
	last := (*calls)[len(*calls)-1]
	if !strings.Contains(last.Body["query"].(string), "removeReaction") || last.Body["variables"].(map[string]any)["content"] != "THUMBS_UP" {
		t.Fatalf("mutation = %+v", last.Body)
	}
	if _, err := s.SetPullRequestReaction(repo, "IC_1", "PARTY_PARROT", true); err == nil {
		t.Fatal("unknown reaction must be refused")
	}
}
