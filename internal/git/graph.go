package git

// computeGraphLanes assigns vertical lane indices and row-to-row edges for topological commit logs.
func computeGraphLanes(commits []CommitEntry) {
	type laneSlot struct {
		hash     string
		colorIdx int
	}

	var lanes []laneSlot
	nextColor := 0
	allocColor := func() int {
		c := nextColor
		nextColor = (nextColor + 1) % 8
		return c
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

		// Find first lane expecting this commit hash.
		commitLane := -1
		for i, slot := range lanes {
			if slot.hash == c.Hash {
				commitLane = i
				break
			}
		}

		commitColor := 0
		if commitLane == -1 {
			c.HasIncoming = false
			commitColor = allocColor()
			commitLane = findEmptyOrAppend(laneSlot{hash: c.Hash, colorIdx: commitColor})
		} else {
			c.HasIncoming = true
			commitColor = lanes[commitLane].colorIdx
		}

		c.Lane = commitLane
		c.ColorIdx = commitColor

		// Build next-row lanes and connecting edges.
		nextLanes := make([]laneSlot, len(lanes))
		copy(nextLanes, lanes)
		var edges []GraphEdge

		// Collapse any duplicate lanes expecting this same commit hash into commitLane.
		for i, slot := range lanes {
			if i == commitLane || slot.hash == "" {
				continue
			}
			if slot.hash == c.Hash {
				edges = append(edges, GraphEdge{
					FromLane: i,
					ToLane:   commitLane,
					ColorIdx: slot.colorIdx,
					Kind:     "merge",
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
			// Primary parent continues straight down commitLane (or merges into existing lane if already tracked).
			p0 := c.Parents[0]
			existingP0 := -1
			for i, slot := range nextLanes {
				if i != commitLane && slot.hash == p0 {
					existingP0 = i
					break
				}
			}
			if existingP0 != -1 {
				edges = append(edges, GraphEdge{
					FromLane: commitLane,
					ToLane:   existingP0,
					ColorIdx: commitColor,
					Kind:     "merge",
				})
				nextLanes[commitLane] = laneSlot{}
			} else {
				nextLanes[commitLane] = laneSlot{hash: p0, colorIdx: commitColor}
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
					targetColor = allocColor()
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
