package ci

import (
	"os"
	"path/filepath"
	"testing"
)

func TestGroupDeploymentsKeepsWhatRunsAndTheLastAttempt(t *testing.T) {
	list := []Pipeline{ // newest first, as the server lists them
		{Number: 9, DeployTo: "prod", Status: "failure"},
		{Number: 8, DeployTo: "staging", Status: "success"},
		{Number: 7, DeployTo: "prod", Status: "killed"},
		{Number: 6, DeployTo: "prod", Status: "success"},
		{Number: 5, DeployTo: "staging", Status: "success"},
		{Number: 4, DeployTo: "dev", Status: "blocked"},
	}
	got := groupDeployments(list)
	if len(got) != 3 || got[0].Target != "prod" || got[1].Target != "staging" || got[2].Target != "dev" {
		t.Fatalf("targets = %+v", got)
	}
	if got[0].Current.Number != 6 || got[0].Latest.Number != 9 {
		t.Errorf("prod: current %+v, latest %+v", got[0].Current, got[0].Latest)
	}
	if got[1].Current.Number != 8 || got[1].Latest != nil {
		t.Errorf("staging: a successful newest deploy is current, not also latest: %+v", got[1])
	}
	if got[2].Current != nil || got[2].Latest.Number != 4 {
		t.Errorf("dev never deployed: %+v", got[2])
	}
	if allSettled(list) {
		t.Error("dev has no success yet; older pages may still have one")
	}
}

func TestGitHubDeploymentStatusLinksTheRun(t *testing.T) {
	p := ghDeployPipeline(ghDeployment{ID: 1, Environment: "prod", SHA: "abc"},
		[]ghDeploymentStatus{{State: "failure", LogURL: "https://github.com/o/r/actions/runs/123/job/9"}})
	if p.Status != "failure" || p.Number != 123 || p.DeployTo != "prod" {
		t.Errorf("= %+v", p)
	}
	if p := ghDeployPipeline(ghDeployment{}, []ghDeploymentStatus{{State: "inactive"}}); p.Status != "success" {
		t.Errorf("an inactive deployment once succeeded: %+v", p)
	}
}

func TestSaveLogWritesTheFile(t *testing.T) {
	dest := filepath.Join(t.TempDir(), "step.log")
	if err := testService("").SaveLog(dest, "a\nb\n"); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(dest); string(b) != "a\nb\n" {
		t.Errorf("file = %q", b)
	}
}
