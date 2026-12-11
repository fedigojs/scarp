//go:build windows

package terminal

import "time"

type processTree struct{ root int }

func snapshotTree(root int) processTree               { return processTree{root: root} }
func terminateTrees(_ []processTree, _ time.Duration) {}
func runningChildren(_ int) []string                  { return nil }
