package git

import "strings"

const (
	colorUnpushed   = 0 // Teal/cyan: local unpushed commits ahead of origin
	colorMainPushed = 1 // Indigo/purple: pushed main / base branch (origin/main)
	colorIncoming   = 4 // Sky blue: incoming commits on tracked upstream (matches ↙ blue)
)

// sideBranchPalette cycles distinct high-contrast colors for side branches (green, orange, pink, gold, violet, ...).
var sideBranchPalette = []int{2, 3, 5, 6, 7, 4, 0, 1}

func hasNonHeadBranchRef(refs []CommitRef) bool {
	for _, r := range refs {
		if r.Kind == "local" {
			return true
		}
		if r.Kind == "remote" && !strings.HasSuffix(r.Name, "/HEAD") {
			return true
		}
	}
	return false
}

func hasLocalBranchRef(refs []CommitRef) bool {
	for _, r := range refs {
		if r.Kind == "local" {
			return true
		}
	}
	return false
}

// computeGraphLanes assigns vertical lane indices, row-to-row edges, and segmented
// branch color segments for chronological/topological commit logs.
func computeGraphLanes(commits []CommitEntry) {
	type laneSlot struct {
		hash     string
		colorIdx int
		unpushed bool
		incoming bool
	}

	var lanes []laneSlot
	paletteCursor := 0

	activeColors := func(extra ...int) []int {
		out := make([]int, 0, len(lanes)+len(extra))
		for _, slot := range lanes {
			if slot.hash != "" {
				out = append(out, slot.colorIdx)
			}
		}
		out = append(out, extra...)
		return out
	}

	allocBranchColor := func(avoid ...int) int {
		avoidSet := make(map[int]bool, len(avoid))
		for _, a := range avoid {
			avoidSet[a] = true
		}
		for step := 0; step < len(sideBranchPalette); step++ {
			cand := sideBranchPalette[(paletteCursor+step)%len(sideBranchPalette)]
			if !avoidSet[cand] {
				paletteCursor = (paletteCursor + step + 1) % len(sideBranchPalette)
				return cand
			}
		}
		cand := sideBranchPalette[paletteCursor%len(sideBranchPalette)]
		paletteCursor = (paletteCursor + 1) % len(sideBranchPalette)
		return cand
	}

	findEmptyOrAppend := func(slot laneSlot) int {
		for i := range lanes {
			if lanes[i].hash == "" {
				lanes[i] = slot
				return i
			}
		}
		lanes = append(lanes, slot)
		return len(lanes) - 1
	}

	for idx := range commits {
		c := &commits[idx]

		// Find first (leftmost) lane expecting this commit hash.
		commitLane := -1
		for i, slot := range lanes {
			if slot.hash == c.Hash {
				commitLane = i
				break
			}
		}

		commitColor := colorMainPushed
		incomingColor := colorMainPushed
		if commitLane == -1 {
			c.HasIncoming = false
			switch {
			case c.Unpushed && (c.OnHead || c.IsHead):
				commitColor = colorUnpushed
			case c.Incoming:
				commitColor = colorIncoming
			case c.OnHead || c.IsHead:
				commitColor = colorMainPushed
			default:
				commitColor = allocBranchColor(activeColors(colorMainPushed, colorUnpushed)...)
			}
			incomingColor = commitColor
			commitLane = findEmptyOrAppend(laneSlot{
				hash:     c.Hash,
				colorIdx: commitColor,
				unpushed: c.Unpushed,
				incoming: c.Incoming,
			})
		} else {
			prev := lanes[commitLane]
			c.HasIncoming = true
			incomingColor = prev.colorIdx
			commitColor = prev.colorIdx

			crossedUnpushedToPushed := prev.unpushed && !c.Unpushed
			crossedIncomingToShared := prev.incoming && !c.Incoming
			enteredHeadBase := c.OnHead && !c.Unpushed && !c.Incoming && prev.colorIdx != colorMainPushed
			// Only a local branch splits an outgoing run: a remote ref inside it (the commit was
			// pushed under another branch) does not take it off the current branch's push.
			unpushedSubBranch := prev.unpushed && c.Unpushed && hasLocalBranchRef(c.Refs)
			sideBranchBoundary := !c.OnHead && !c.Unpushed && !c.Incoming && hasNonHeadBranchRef(c.Refs)

			switch {
			case crossedUnpushedToPushed || crossedIncomingToShared || enteredHeadBase:
				if c.OnHead {
					commitColor = colorMainPushed
				} else {
					commitColor = allocBranchColor(activeColors(prev.colorIdx, colorUnpushed)...)
				}
			case unpushedSubBranch:
				commitColor = allocBranchColor(activeColors(prev.colorIdx, colorMainPushed)...)
			case sideBranchBoundary:
				commitColor = allocBranchColor(activeColors(prev.colorIdx, colorMainPushed)...)
			}
		}

		c.Lane = commitLane
		c.ColorIdx = commitColor
		c.IncomingColorIdx = incomingColor

		// Build next-row lanes and connecting edges.
		nextLanes := make([]laneSlot, len(lanes))
		copy(nextLanes, lanes)
		var edges []GraphEdge

		// Collapse any duplicate higher-index lanes expecting this same commit hash into commitLane.
		for i, slot := range lanes {
			if i == commitLane || slot.hash == "" {
				continue
			}
			if slot.hash == c.Hash {
				edges = append(edges, GraphEdge{
					FromLane: i,
					ToLane:   commitLane,
					ColorIdx: slot.colorIdx,
					Kind:     "merge-in",
				})
				nextLanes[i] = laneSlot{}
			} else {
				edges = append(edges, GraphEdge{
					FromLane: i,
					ToLane:   i,
					ColorIdx: slot.colorIdx,
					Kind:     "straight",
				})
			}
		}

		// Route commit's parents into nextLanes.
		if len(c.Parents) == 0 {
			nextLanes[commitLane] = laneSlot{}
		} else {
			// Primary parent continues straight down commitLane, or merges LEFT into an existing lower-index lane
			// so the main leftmost rail (e.g. lane 0) never swerves right into a side branch.
			p0 := c.Parents[0]
			existingP0 := -1
			for i, slot := range nextLanes {
				if i != commitLane && slot.hash == p0 {
					existingP0 = i
					break
				}
			}
			if existingP0 != -1 && existingP0 < commitLane {
				edges = append(edges, GraphEdge{
					FromLane: commitLane,
					ToLane:   existingP0,
					ColorIdx: commitColor,
					Kind:     "merge",
				})
				nextLanes[commitLane] = laneSlot{}
			} else {
				nextLanes[commitLane] = laneSlot{
					hash:     p0,
					colorIdx: commitColor,
					unpushed: c.Unpushed,
					incoming: c.Incoming,
				}
				edges = append(edges, GraphEdge{
					FromLane: commitLane,
					ToLane:   commitLane,
					ColorIdx: commitColor,
					Kind:     "straight",
				})
			}

			// Secondary parents (merge commits) branch out to existing or new lanes.
			for _, p := range c.Parents[1:] {
				targetLane := -1
				targetColor := 0
				for i, slot := range nextLanes {
					if slot.hash == p {
						targetLane = i
						targetColor = slot.colorIdx
						break
					}
				}
				if targetLane == -1 {
					targetColor = allocBranchColor(activeColors(commitColor, colorMainPushed)...)
					placed := false
					for i := range nextLanes {
						if nextLanes[i].hash == "" {
							nextLanes[i] = laneSlot{hash: p, colorIdx: targetColor}
							targetLane = i
							placed = true
							break
						}
					}
					if !placed {
						nextLanes = append(nextLanes, laneSlot{hash: p, colorIdx: targetColor})
						targetLane = len(nextLanes) - 1
					}
				}
				edges = append(edges, GraphEdge{
					FromLane: commitLane,
					ToLane:   targetLane,
					ColorIdx: targetColor,
					Kind:     "branch",
				})
			}
		}

		// Trim trailing empty slots to keep graph compact.
		for len(nextLanes) > 0 && nextLanes[len(nextLanes)-1].hash == "" {
			nextLanes = nextLanes[:len(nextLanes)-1]
		}

		maxLanes := len(lanes)
		if len(nextLanes) > maxLanes {
			maxLanes = len(nextLanes)
		}
		if commitLane+1 > maxLanes {
			maxLanes = commitLane + 1
		}
		c.MaxLanes = maxLanes
		c.Edges = edges

		lanes = nextLanes
	}
}
