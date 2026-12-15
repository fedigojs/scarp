package git

import "testing"

func TestComputeGraphLanesColorSegmentation(t *testing.T) {
	// Simulate unpushed main ahead of origin/main plus a side branch:
	//   c4 (HEAD -> main, unpushed) -> c3 (unpushed) -> c2 (origin/main, pushed) -> c1 (v1.0.2, pushed)
	//   plus side branch t1 (origin/test) forked from c1!
	commits := []CommitEntry{
		{
			Hash: "c4", Parents: []string{"c3"}, IsHead: true, OnHead: true, Unpushed: true,
			Refs: []CommitRef{{Name: "main", Kind: "head"}},
		},
		{
			Hash: "c3", Parents: []string{"c2"}, OnHead: true, Unpushed: true,
		},
		{
			Hash: "c2", Parents: []string{"c1"}, OnHead: true, Unpushed: false,
			Refs: []CommitRef{{Name: "origin/main", Kind: "remote"}},
		},
		{
			Hash: "t1", Parents: []string{"c1"}, OnHead: false, Unpushed: false,
			Refs: []CommitRef{{Name: "origin/test", Kind: "remote"}},
		},
		{
			Hash: "c1", Parents: nil, OnHead: true, Unpushed: false,
			Refs: []CommitRef{{Name: "v1.0.2", Kind: "tag"}},
		},
	}

	computeGraphLanes(commits)

	// c4 and c3 (unpushed local commits) must have colorUnpushed (teal = 0) on lane 0.
	if commits[0].ColorIdx != colorUnpushed || commits[1].ColorIdx != colorUnpushed {
		t.Fatalf("expected unpushed commits to use colorUnpushed (%d), got c4=%d c3=%d",
			colorUnpushed, commits[0].ColorIdx, commits[1].ColorIdx)
	}

	// c2 (origin/main) must receive teal incoming edge from c3, then switch dot & outgoing edge to colorMainPushed (purple = 1).
	if commits[2].IncomingColorIdx != colorUnpushed {
		t.Fatalf("expected c2 IncomingColorIdx=%d (teal), got %d", colorUnpushed, commits[2].IncomingColorIdx)
	}
	if commits[2].ColorIdx != colorMainPushed {
		t.Fatalf("expected c2 ColorIdx=%d (purple), got %d", colorMainPushed, commits[2].ColorIdx)
	}

	// t1 (origin/test) must be on lane 1 with a distinct side-branch color (lime green = 2).
	if commits[3].Lane != 1 {
		t.Fatalf("expected t1 on lane 1, got lane %d", commits[3].Lane)
	}
	if commits[3].ColorIdx == colorUnpushed || commits[3].ColorIdx == colorMainPushed {
		t.Fatalf("expected t1 to get distinct side branch color, got %d", commits[3].ColorIdx)
	}

	// c1 (common base v1.0.2) must stay on lane 0 with colorMainPushed (never swerving to lane 1!).
	if commits[4].Lane != 0 || commits[4].ColorIdx != colorMainPushed {
		t.Fatalf("expected c1 on lane 0 with colorMainPushed (%d), got lane=%d color=%d",
			colorMainPushed, commits[4].Lane, commits[4].ColorIdx)
	}
}

func TestComputeGraphLanesDivergedBranches(t *testing.T) {
	// Diverged local main (unpushed) and origin/main (incoming) meeting at common base b1.
	commits := []CommitEntry{
		{
			Hash: "loc1", Parents: []string{"b1"}, IsHead: true, OnHead: true, Unpushed: true,
			Refs: []CommitRef{{Name: "main", Kind: "head"}},
		},
		{
			Hash: "rem1", Parents: []string{"b1"}, OnHead: false, Incoming: true,
			Refs: []CommitRef{{Name: "origin/main", Kind: "remote"}},
		},
		{
			Hash: "b1", Parents: nil, OnHead: true, Unpushed: false, Incoming: false,
		},
	}

	computeGraphLanes(commits)

	if commits[0].ColorIdx != colorUnpushed {
		t.Fatalf("expected local diverged commit color=%d, got %d", colorUnpushed, commits[0].ColorIdx)
	}
	if commits[1].ColorIdx != colorIncoming {
		t.Fatalf("expected remote diverged commit color=%d, got %d", colorIncoming, commits[1].ColorIdx)
	}
	if commits[2].IncomingColorIdx != colorUnpushed || commits[2].ColorIdx != colorMainPushed {
		t.Fatalf("expected base commit incoming=%d color=%d, got incoming=%d color=%d",
			colorUnpushed, colorMainPushed, commits[2].IncomingColorIdx, commits[2].ColorIdx)
	}
}

func TestComputeGraphLanesSideBranchBeforeBaseKeepsMainOnLaneZero(t *testing.T) {
	// Side branch t1 appears BEFORE intermediate main commit m2, both sharing parent c1 (base).
	// Lane 0 (main) MUST stay on lane 0 in purple, and lane 1 (t1) MUST merge-in to lane 0 at c1!
	commits := []CommitEntry{
		{Hash: "m3", Parents: []string{"m2"}, IsHead: true, OnHead: true},
		{Hash: "t1", Parents: []string{"c1"}, OnHead: false, Refs: []CommitRef{{Name: "origin/test", Kind: "remote"}}},
		{Hash: "m2", Parents: []string{"c1"}, OnHead: true},
		{Hash: "c1", Parents: nil, OnHead: true},
	}

	computeGraphLanes(commits)

	if commits[2].Lane != 0 || commits[2].ColorIdx != colorMainPushed {
		t.Fatalf("expected m2 on lane 0 color=%d, got lane=%d color=%d", colorMainPushed, commits[2].Lane, commits[2].ColorIdx)
	}
	if commits[3].Lane != 0 || commits[3].ColorIdx != colorMainPushed {
		t.Fatalf("expected c1 on lane 0 color=%d, got lane=%d color=%d", colorMainPushed, commits[3].Lane, commits[3].ColorIdx)
	}
	foundMergeIn := false
	for _, e := range commits[3].Edges {
		if e.Kind == "merge-in" && e.FromLane == 1 && e.ToLane == 0 && e.ColorIdx == commits[1].ColorIdx {
			foundMergeIn = true
		}
	}
	if !foundMergeIn {
		t.Fatalf("expected merge-in edge from lane 1 -> 0 in t1 color (%d) on c1, got edges=%+v", commits[1].ColorIdx, commits[3].Edges)
	}
}

// A commit on the current branch that is ahead of its upstream but already sits on
// another remote branch (origin/fix/...) is still part of the current branch's
// outgoing run: it keeps the unpushed colour instead of starting a new branch colour.
func TestComputeGraphLanesUnpushedRunKeepsColourAcrossRemoteRef(t *testing.T) {
	commits := []CommitEntry{
		{
			Hash: "c3", Parents: []string{"c2"}, IsHead: true, OnHead: true, Unpushed: true,
			Refs: []CommitRef{{Name: "dev", Kind: "head"}},
		},
		{
			Hash: "c2", Parents: []string{"c1"}, OnHead: true, Unpushed: true,
			Refs: []CommitRef{{Name: "origin/fix/audit", Kind: "remote"}},
		},
		{
			Hash: "c1", Parents: nil, OnHead: true, Unpushed: false,
			Refs: []CommitRef{{Name: "origin/dev", Kind: "remote"}},
		},
	}

	computeGraphLanes(commits)

	if commits[0].ColorIdx != colorUnpushed || commits[1].ColorIdx != colorUnpushed {
		t.Fatalf("expected both outgoing commits in colorUnpushed (%d), got c3=%d c2=%d",
			colorUnpushed, commits[0].ColorIdx, commits[1].ColorIdx)
	}
	if commits[2].ColorIdx != colorMainPushed {
		t.Fatalf("expected c1 (origin/dev) in colorMainPushed (%d), got %d", colorMainPushed, commits[2].ColorIdx)
	}
}
