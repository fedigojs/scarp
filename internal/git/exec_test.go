package git

import (
	"strings"
	"testing"
)

func TestGitTimeoutClassification(t *testing.T) {
	if gitTimeoutFor([]string{"fetch", "--all"}) != networkGitTimeout {
		t.Fatal("fetch should use network timeout")
	}
	if gitTimeoutFor([]string{"-c", "core.quotepath=off", "push", "origin"}) != networkGitTimeout {
		t.Fatal("push after -c should use network timeout")
	}
	if gitTimeoutFor([]string{"status", "--porcelain"}) != localGitTimeout {
		t.Fatal("status should use local timeout")
	}
}

func TestGitEnvDisablesOptionalLocks(t *testing.T) {
	env := strings.Join(gitEnv("X=1"), "\n")
	for _, want := range []string{"GIT_OPTIONAL_LOCKS=0", "GIT_TERMINAL_PROMPT=0", "X=1"} {
		if !strings.Contains(env, want) {
			t.Fatalf("missing %s", want)
		}
	}
}
