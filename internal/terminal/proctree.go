//go:build !windows

package terminal

import (
	"context"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// procInfo is one row of the process table.
type procInfo struct {
	pid, ppid, pgid int
	comm            string
}

// listProcesses reads the process table with ps(1) (works on macOS and Linux).
func listProcesses() ([]procInfo, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "ps", "-A", "-o", "pid=", "-o", "ppid=", "-o", "pgid=", "-o", "comm=").Output()
	if err != nil {
		return nil, err
	}
	var procs []procInfo
	for _, line := range strings.Split(string(out), "\n") {
		f := strings.Fields(line)
		if len(f) < 4 {
			continue
		}
		pid, e1 := strconv.Atoi(f[0])
		ppid, e2 := strconv.Atoi(f[1])
		pgid, e3 := strconv.Atoi(f[2])
		if e1 != nil || e2 != nil || e3 != nil {
			continue
		}
		procs = append(procs, procInfo{pid: pid, ppid: ppid, pgid: pgid, comm: strings.Join(f[3:], " ")})
	}
	return procs, nil
}

// descendants returns every process below root (children, grandchildren, ...), parents first.
func descendants(procs []procInfo, root int) []procInfo {
	children := map[int][]procInfo{}
	for _, p := range procs {
		children[p.ppid] = append(children[p.ppid], p)
	}
	var out []procInfo
	queue := []int{root}
	seen := map[int]bool{root: true}
	for len(queue) > 0 {
		pid := queue[0]
		queue = queue[1:]
		for _, c := range children[pid] {
			if seen[c.pid] {
				continue
			}
			seen[c.pid] = true
			out = append(out, c)
			queue = append(queue, c.pid)
		}
	}
	return out
}

// processTree is a snapshot of a session's shell and everything it started.
type processTree struct {
	root  int
	pids  []int
	pgids []int // process groups to signal (job-control groups of the shell's jobs)
}

func snapshotTree(root int) processTree {
	t := processTree{root: root, pids: []int{root}}
	self := syscall.Getpgrp()
	groups := map[int]bool{}
	if pg, err := syscall.Getpgid(root); err == nil && pg != self && pg > 1 {
		groups[pg] = true
	}
	if procs, err := listProcesses(); err == nil {
		for _, p := range descendants(procs, root) {
			t.pids = append(t.pids, p.pid)
			if p.pgid != self && p.pgid > 1 {
				groups[p.pgid] = true
			}
		}
	}
	for g := range groups {
		t.pgids = append(t.pgids, g)
	}
	return t
}

func (t processTree) signal(sig syscall.Signal) {
	// Whole process groups first: this also reaches members that were already reparented.
	for _, g := range t.pgids {
		_ = syscall.Kill(-g, sig)
	}
	for _, pid := range t.pids {
		_ = syscall.Kill(pid, sig)
	}
}

func alive(pid int) bool {
	if pid <= 0 {
		return false
	}
	err := syscall.Kill(pid, 0)
	return err == nil || err == syscall.EPERM
}

func (t processTree) anyAlive() bool {
	for _, pid := range t.pids {
		if alive(pid) {
			return true
		}
	}
	for _, g := range t.pgids {
		if err := syscall.Kill(-g, 0); err == nil {
			return true
		}
	}
	return false
}

// terminateTrees asks every process to stop (SIGHUP + SIGTERM), waits up to grace for them to
// exit and SIGKILLs whatever is left. Zombies of our own direct children are reaped by Wait in
// readLoop, so they do not keep this loop waiting: their pids report as gone after reaping.
func terminateTrees(trees []processTree, grace time.Duration) {
	if len(trees) == 0 {
		return
	}
	for _, t := range trees {
		t.signal(syscall.SIGHUP)
		t.signal(syscall.SIGTERM)
		// A stopped job (Ctrl+Z) never handles SIGTERM until continued.
		t.signal(syscall.SIGCONT)
	}
	deadline := time.Now().Add(grace)
	for time.Now().Before(deadline) {
		anyLeft := false
		for _, t := range trees {
			if t.anyAlive() {
				anyLeft = true
				break
			}
		}
		if !anyLeft {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	for _, t := range trees {
		t.signal(syscall.SIGKILL)
	}
}

// runningChildren lists the commands running under a shell (empty when it is idle at a prompt).
func runningChildren(root int) []string {
	procs, err := listProcesses()
	if err != nil {
		return nil
	}
	var names []string
	seen := map[string]bool{}
	for _, p := range descendants(procs, root) {
		name := filepath.Base(strings.TrimSpace(p.comm))
		name = strings.TrimPrefix(name, "-")
		if name == "" || name == "ps" || seen[name] || isPromptHelper(name) {
			continue
		}
		seen[name] = true
		names = append(names, name)
	}
	return names
}

// isPromptHelper filters out daemons that shell prompts keep running in the background
// (powerlevel10k's gitstatusd, starship), which are not "something the user started".
func isPromptHelper(name string) bool {
	for _, prefix := range []string{"gitstatusd", "starship"} {
		if strings.HasPrefix(name, prefix) {
			return true
		}
	}
	return false
}
