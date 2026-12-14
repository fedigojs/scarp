package git

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Messages typed for Reword / Squash in an interactive rebase are handed to git through
// GIT_EDITOR. They used to live in a temp folder removed when `git rebase -i` returned, and
// Continue ran with GIT_EDITOR=true: when the rebase stopped at a conflict, the typed message
// was gone and git silently used the old one. Now they are kept in the repository's git dir
// until the rebase is over, and the editor picks the message by the commit git is working on
// (the last line of rebase-merge/done), so a Continue after a conflict still uses it and an
// unrelated commit-message prompt (a resolved pick) keeps git's message.

const rebaseMsgDirName = "scarp-rebase-messages"

func gitPath(root, name string) (string, error) {
	out, err := runGitOK(root, "rev-parse", "--git-path", name)
	if err != nil {
		return "", err
	}
	p := strings.TrimSpace(out)
	if !filepath.IsAbs(p) {
		p = filepath.Join(root, p)
	}
	return p, nil
}

// shQuote quotes s for a POSIX shell.
func shQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// prepareRebaseMessages stores the messages (commit -> message) for the rebase about to start
// and returns the GIT_EDITOR script that applies them.
func prepareRebaseMessages(root string, msgs map[string]string) (string, error) {
	dir, err := gitPath(root, rebaseMsgDirName)
	if err != nil {
		return "", err
	}
	done, err := gitPath(root, "rebase-merge/done")
	if err != nil {
		return "", err
	}
	if err := os.RemoveAll(dir); err != nil {
		return "", err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	for hash, msg := range msgs {
		full, err := resolveCommit(root, hash)
		if err != nil {
			return "", err
		}
		if err := os.WriteFile(filepath.Join(dir, "msg-"+full), []byte(msg+"\n"), 0o600); err != nil {
			return "", err
		}
	}
	script := filepath.Join(dir, "editor.sh")
	body := fmt.Sprintf(`#!/bin/sh
# Scarp: commit message for the commit the rebase is working on, if the user typed one.
target="$1"
done_file=%s
[ -f "$done_file" ] || exit 0
sha=$(grep -v '^#' "$done_file" | grep -v '^[[:space:]]*$' | tail -n 1 | awk '{print $2}')
[ -n "$sha" ] || exit 0
for f in %s/msg-"$sha"*; do
  if [ -f "$f" ]; then
    cp "$f" "$target"
    exit 0
  fi
done
exit 0
`, shQuote(done), shQuote(dir))
	if err := os.WriteFile(script, []byte(body), 0o700); err != nil {
		return "", err
	}
	return script, nil
}

// rebaseEditor is the GIT_EDITOR for continuing or skipping: the message script while a rebase
// started by Scarp is in progress, otherwise "true" (keep the message git prepared).
func rebaseEditor(root string) string {
	if detectRepoState(root) != "rebasing" {
		return "true"
	}
	dir, err := gitPath(root, rebaseMsgDirName)
	if err != nil {
		return "true"
	}
	script := filepath.Join(dir, "editor.sh")
	if _, err := os.Stat(script); err != nil {
		return "true"
	}
	return script
}

// cleanupRebaseMessages removes the stored messages once no rebase is in progress any more.
func cleanupRebaseMessages(root string) {
	if detectRepoState(root) == "rebasing" {
		return
	}
	if dir, err := gitPath(root, rebaseMsgDirName); err == nil {
		_ = os.RemoveAll(dir)
	}
}
