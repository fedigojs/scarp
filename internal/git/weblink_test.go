package git

import (
	"strings"
	"testing"
)

func TestWebBaseFromRemote(t *testing.T) {
	cases := map[string]string{ //nolint:gosec // G101: a fake token in a remote URL, to check it is stripped
		"git@github.com:fedigojs/scarp.git":                 "https://github.com/fedigojs/scarp",
		"https://github.com/fedigojs/scarp.git":             "https://github.com/fedigojs/scarp",
		"https://user:secret-token@github.com/o/r.git":      "https://github.com/o/r",
		"ssh://git@gitlab.example.com:2222/group/sub/r.git": "https://gitlab.example.com/group/sub/r",
		"https://git.example.com:8443/o/r":                  "https://git.example.com:8443/o/r",
		"http://intranet/o/r.git/":                          "http://intranet/o/r",
	}
	for in, want := range cases {
		got, _, err := webBaseFromRemote(in)
		if err != nil || got != want {
			t.Errorf("%s: got %q, %v; want %q", in, got, err, want)
		}
		if strings.Contains(got, "secret") {
			t.Errorf("%s: credentials leaked into %q", in, got)
		}
	}
	for _, bad := range []string{"/srv/git/r.git", "file:///srv/r.git", "", "ext::sh -c x"} {
		if got, _, err := webBaseFromRemote(bad); err == nil {
			t.Errorf("%q: want an error, got %q", bad, got)
		}
	}
}

func TestFileWebURLPerHost(t *testing.T) {
	cases := []struct{ kind, want string }{
		{"GitHub", "https://h/o/r/blob/abc/src/a%20b.go#L3-L5"},
		{"GitLab", "https://h/o/r/-/blob/abc/src/a%20b.go#L3-5"},
		{"Bitbucket", "https://h/o/r/src/abc/src/a%20b.go#lines-3:5"},
		{"Gitea", "https://h/o/r/src/commit/abc/src/a%20b.go#L3-L5"},
	}
	for _, c := range cases {
		if got := fileWebURL(c.kind, "https://h/o/r", "abc", "src/a b.go", 3, 5); got != c.want {
			t.Errorf("%s: got %q, want %q", c.kind, got, c.want)
		}
	}
	if got := fileWebURL("GitHub", "https://h/o/r", "abc", "a.go", 7, 7); got != "https://h/o/r/blob/abc/a.go#L7" {
		t.Errorf("single line: %q", got)
	}
	if got := fileWebURL("GitHub", "https://h/o/r", "abc", "a.go", 0, 0); got != "https://h/o/r/blob/abc/a.go" {
		t.Errorf("no line: %q", got)
	}
}

func TestGetFileWebLinkUsesPushedCommitElseBranch(t *testing.T) {
	repo := cloneWithRemoteBranch(t)
	// The link is read from the remote URL only; no network is used.
	gitT(t, repo, "remote", "set-url", "origin", "git@github.com:o/r.git")
	svc := NewService()

	head := strings.TrimSpace(gitT(t, repo, "rev-parse", "HEAD"))
	link, err := svc.GetFileWebLink(repo, "a.txt", 1, 1)
	if err != nil {
		t.Fatal(err)
	}
	if link.URL != "https://github.com/o/r/blob/"+head+"/a.txt#L1" || link.Note != "" || link.Host != "GitHub" {
		t.Fatalf("pushed commit: %+v", link)
	}

	commitFile(t, repo, "a.txt", "changed\n", "local only")
	link, err = svc.GetFileWebLink(repo, "a.txt", 1, 1)
	if err != nil {
		t.Fatal(err)
	}
	if link.URL != "https://github.com/o/r/blob/main/a.txt#L1" || link.Note == "" {
		t.Fatalf("unpushed commit must link the branch with a note: %+v", link)
	}
}

func TestGetFileWebLinkWithoutRemote(t *testing.T) {
	repo := initTestRepo(t)
	commitFile(t, repo, "a.txt", "a\n", "base")
	if _, err := NewService().GetFileWebLink(repo, "a.txt", 1, 1); err == nil {
		t.Fatal("want an error without a remote")
	}
}
