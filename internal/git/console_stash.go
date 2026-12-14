package git

import (
	"errors"
	"strconv"
	"strings"
	"sync"
	"time"

	"scarp/internal/workspace"
)

// ConsoleEntry records one Git CLI command execution for the Git Console tab.
type ConsoleEntry struct {
	ID      int    `json:"id"`
	Time    string `json:"time"`
	Repo    string `json:"repo"`
	Command string `json:"command"`
	Stdout  string `json:"stdout"`
	Stderr  string `json:"stderr"`
	Failed  bool   `json:"failed"`
}

var (
	consoleMu   sync.Mutex
	consoleLogs []ConsoleEntry
	consoleSeq  int
)

var consoleLoggedSubcommands = map[string]bool{
	"commit":      true,
	"push":        true,
	"pull":        true,
	"fetch":       true,
	"rebase":      true,
	"merge":       true,
	"checkout":    true,
	"branch":      true,
	"stash":       true,
	"reset":       true,
	"revert":      true,
	"cherry-pick": true,
	"tag":         true,
	"apply":       true,
	"restore":     true,
	"worktree":    true,
}

// recordGitConsole adds a history-changing command to the Git Console and the command log file
// (cmdlog.go). Read-only commands are left out of both.
func recordGitConsole(repoRoot string, args []string, stdout string, stderr string, err error, took time.Duration) {
	if len(args) == 0 {
		return
	}
	sub := args[0]
	if !consoleLoggedSubcommands[sub] {
		return
	}
	// Skip read-only `branch --merged` / `stash list` / `stash show` polling calls.
	if sub == "branch" && len(args) > 1 && (args[1] == "--merged" || strings.HasPrefix(args[1], "--format")) {
		return
	}
	if sub == "stash" && len(args) > 1 && (args[1] == "list" || args[1] == "show") {
		return
	}
	if sub == "worktree" && len(args) > 1 && args[1] == "list" {
		return
	}
	logGitCommand(repoRoot, args, stdout, stderr, err, took)

	consoleMu.Lock()
	defer consoleMu.Unlock()
	consoleSeq++
	outTrim := strings.TrimSpace(stdout)
	errTrim := strings.TrimSpace(stderr)
	if len(outTrim) > 4000 {
		outTrim = outTrim[:4000] + "\n... (truncated)"
	}
	if len(errTrim) > 4000 {
		errTrim = errTrim[:4000] + "\n... (truncated)"
	}
	consoleLogs = append(consoleLogs, ConsoleEntry{
		ID:      consoleSeq,
		Time:    time.Now().Format("15:04:05"),
		Repo:    repoRoot,
		Command: "git " + strings.Join(args, " "),
		Stdout:  outTrim,
		Stderr:  errTrim,
		Failed:  err != nil,
	})
	if len(consoleLogs) > 120 {
		consoleLogs = consoleLogs[len(consoleLogs)-120:]
	}
}

// GetConsoleLog returns recent Git CLI command invocations (oldest -> newest) for the Git Console tab.
func (s *Service) GetConsoleLog() []ConsoleEntry {
	consoleMu.Lock()
	defer consoleMu.Unlock()
	out := make([]ConsoleEntry, len(consoleLogs))
	copy(out, consoleLogs)
	return out
}

// ClearConsoleLog clears the Git Console output buffer.
func (s *Service) ClearConsoleLog() {
	consoleMu.Lock()
	defer consoleMu.Unlock()
	consoleLogs = nil
}

// StashApply applies a stash entry WITHOUT removing it from the stash list.
func (s *Service) StashApply(repoRoot string, ref string) error {
	root, ok := resolveGitRoot(repoRoot)
	if !ok {
		return errors.New("not a git repository")
	}
	args := []string{"stash", "apply"}
	if strings.TrimSpace(ref) != "" {
		args = append(args, strings.TrimSpace(ref))
	}
	_, err := runGitOK(root, args...)
	return err
}

// StashBranch creates a new branch from the commit the stash was made on, checks it out,
// applies the stash there and drops it when that succeeds (`git stash branch`).
func (s *Service) StashBranch(repoRoot string, ref string, branch string) error {
	root, ok := resolveGitRoot(repoRoot)
	if !ok {
		return errors.New("not a git repository")
	}
	name := strings.TrimSpace(branch)
	if name == "" {
		return errors.New("branch name is empty")
	}
	if strings.HasPrefix(name, "-") {
		return errors.New("invalid branch name: " + name)
	}
	if _, err := runGitOK(root, "check-ref-format", "--branch", name); err != nil {
		return errors.New("invalid branch name: " + name)
	}
	args := []string{"stash", "branch", name}
	if r := strings.TrimSpace(ref); r != "" {
		args = append(args, r)
	}
	_, err := runGitOK(root, args...)
	return err
}

// GetStashFiles returns the list of changed files inside a stash entry (including untracked files if present).
func (s *Service) GetStashFiles(repoRoot string, ref string) ([]CommitFileChange, error) {
	root, ok := resolveGitRoot(repoRoot)
	if !ok {
		return []CommitFileChange{}, nil
	}
	r := strings.TrimSpace(ref)
	if r == "" {
		r = "stash@{0}"
	}
	statusOut, _, err := runGit(root, "", "stash", "show", "--include-untracked", "--name-status", r)
	if err != nil {
		statusOut, _, err = runGit(root, "", "stash", "show", "--name-status", r)
		if err != nil {
			return []CommitFileChange{}, nil
		}
	}
	numOut, _, _ := runGit(root, "", "stash", "show", "--include-untracked", "--numstat", r)
	numMap := make(map[string][2]int)
	for _, line := range strings.Split(strings.TrimRight(numOut, "\n"), "\n") {
		cols := strings.Split(line, "\t")
		if len(cols) >= 3 {
			a, _ := strconv.Atoi(cols[0])
			d, _ := strconv.Atoi(cols[1])
			numMap[cols[2]] = [2]int{a, d}
		}
	}

	files := []CommitFileChange{}
	for _, line := range strings.Split(strings.TrimRight(statusOut, "\n"), "\n") {
		if line == "" {
			continue
		}
		cols := strings.Split(line, "\t")
		if len(cols) < 2 {
			continue
		}
		code := cols[0][:1]
		p := cols[1]
		orig := ""
		if (code == "R" || code == "C") && len(cols) >= 3 {
			orig = cols[1]
			p = cols[2]
		}
		ns := numMap[p]
		files = append(files, CommitFileChange{
			Path:      p,
			OrigPath:  orig,
			Status:    code,
			Additions: ns[0],
			Deletions: ns[1],
		})
	}
	return files, nil
}

// GetStashFileDiff returns a Side-by-Side diff of a single file inside a stash entry.
func (s *Service) GetStashFileDiff(repoRoot string, ref string, relPath string) (*FileDiff, error) {
	root, ok := resolveGitRoot(repoRoot)
	if !ok {
		return nil, errors.New("not a git repository")
	}
	r := strings.TrimSpace(ref)
	if r == "" {
		r = "stash@{0}"
	}
	oldBytes := readGitObject(root, r+"^:"+relPath)
	newBytes := readGitObject(root, r+":"+relPath)
	if len(newBytes) == 0 {
		// Untracked files in stash live in the 3rd parent (`<ref>^3:<path>`)!
		newBytes = readGitObject(root, r+"^3:"+relPath)
	}
	diffOut, _, _ := runGit(root, "", "diff", "--no-color", "--unified=3", r+"^", r, "--", relPath)

	isBin := hasNullByte(oldBytes) || hasNullByte(newBytes)
	oldStr, newStr := "", ""
	if !isBin {
		oldStr = string(oldBytes)
		newStr = string(newBytes)
	}
	return &FileDiff{
		Path:       relPath,
		Staged:     false,
		Language:   workspace.DetectLanguage(relPath),
		IsBinary:   isBin,
		OldContent: oldStr,
		NewContent: newStr,
		OldLabel:   r + " (base)",
		NewLabel:   r,
		Hunks:      parseUnifiedDiffHunks(diffOut),
	}, nil
}
