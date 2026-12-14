package git

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
)

// The command log is a plain text file with every history-changing git command Scarp ran
// (the same commands the Git Console shows), its exit code, duration and output, plus one line
// per operation (Drop Commit, Rebase, ...) with where HEAD was before and after. Unlike the
// Git Console it survives a restart, so a report like "it said success but nothing changed"
// can be checked afterwards.

const (
	cmdLogMaxBytes  = 5 << 20 // rotate to git.log.1 past this size
	cmdLogMaxOutput = 2000    // per stream, per command
)

var cmdLog struct {
	mu   sync.Mutex
	path string
}

// DefaultCommandLogPath is ~/Library/Logs/Scarp/git.log on macOS and <user cache>/scarp/logs/git.log
// elsewhere; "" when neither directory is known.
func DefaultCommandLogPath() string {
	if runtime.GOOS == "darwin" {
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			return filepath.Join(home, "Library", "Logs", "Scarp", "git.log")
		}
	}
	if dir, err := os.UserCacheDir(); err == nil && dir != "" {
		return filepath.Join(dir, "scarp", "logs", "git.log")
	}
	return ""
}

// SetCommandLogFile turns the command log on (path) or off ("").
func SetCommandLogFile(path string) {
	cmdLog.mu.Lock()
	defer cmdLog.mu.Unlock()
	cmdLog.path = path
}

// CommandLogPath is the current log file ("" when the log is off).
func (s *Service) CommandLogPath() string {
	cmdLog.mu.Lock()
	defer cmdLog.mu.Unlock()
	return cmdLog.path
}

// RevealCommandLog shows the log file in the file manager.
func (s *Service) RevealCommandLog() error {
	path := s.CommandLogPath()
	if path == "" {
		return errors.New("the git log file is turned off")
	}
	if _, err := os.Stat(path); err != nil {
		return errors.New("no git commands have been logged yet")
	}
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", "-R", path)
	case "windows":
		cmd = exec.Command("explorer", "/select,", path)
	default:
		cmd = exec.Command("xdg-open", filepath.Dir(path))
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() { _ = cmd.Wait() }()
	return nil
}

// logGitCommand appends one command to the log file.
func logGitCommand(repoRoot string, args []string, stdout, stderr string, err error, took time.Duration) {
	var b strings.Builder
	fmt.Fprintf(&b, "%s  %s  git %s  -> %s (%s)\n",
		time.Now().Format("2006-01-02 15:04:05.000"), repoRoot, strings.Join(args, " "),
		exitText(err), took.Round(time.Millisecond))
	writeIndented(&b, "stdout", stdout)
	writeIndented(&b, "stderr", stderr)
	appendCommandLog(b.String())
}

// logOperation appends the summary line of a history-changing operation.
func logOperation(repoRoot, name, before, after, result string, err error) {
	status := result
	if err != nil {
		status = "error: " + oneLine(err.Error())
	}
	line := fmt.Sprintf("%s  %s  == %s: %s, HEAD %s -> %s",
		time.Now().Format("2006-01-02 15:04:05.000"), repoRoot, name, status, shortHash(before), shortHash(after))
	if err == nil && result == "ok" && before != "" && before == after {
		line += "  WARNING: reported success but HEAD did not move"
	}
	appendCommandLog(line + "\n")
}

func exitText(err error) string {
	if err == nil {
		return "exit 0"
	}
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		return fmt.Sprintf("exit %d", ee.ExitCode())
	}
	return "failed: " + oneLine(err.Error())
}

func writeIndented(b *strings.Builder, label, text string) {
	text = strings.TrimSpace(text)
	if text == "" {
		return
	}
	if len(text) > cmdLogMaxOutput {
		text = text[:cmdLogMaxOutput] + "\n... (truncated)"
	}
	b.WriteString("    " + label + ":\n")
	for _, l := range strings.Split(text, "\n") {
		b.WriteString("      " + l + "\n")
	}
}

func oneLine(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

func appendCommandLog(text string) {
	cmdLog.mu.Lock()
	defer cmdLog.mu.Unlock()
	if cmdLog.path == "" {
		return
	}
	if st, err := os.Stat(cmdLog.path); err == nil && st.Size()+int64(len(text)) > cmdLogMaxBytes {
		_ = os.Rename(cmdLog.path, cmdLog.path+".1")
	}
	if err := os.MkdirAll(filepath.Dir(cmdLog.path), 0o755); err != nil {
		return
	}
	f, err := os.OpenFile(cmdLog.path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return
	}
	_, _ = f.WriteString(text)
	_ = f.Close()
}
