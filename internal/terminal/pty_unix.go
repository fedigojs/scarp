//go:build !windows

package terminal

import (
	"errors"
	"os"
	"os/exec"

	"github.com/creack/pty"
)

type unixPTY struct {
	f   *os.File
	cmd *exec.Cmd
}

// startPTY starts cmd attached to a new pseudo terminal of the given size.
func startPTY(cmd *exec.Cmd, cols, rows int) (ptyProcess, error) {
	f, err := pty.StartWithSize(cmd, winsize(cols, rows))
	if err != nil {
		return nil, err
	}
	return &unixPTY{f: f, cmd: cmd}, nil
}

func (u *unixPTY) Read(b []byte) (int, error)  { return u.f.Read(b) }
func (u *unixPTY) Write(b []byte) (int, error) { return u.f.Write(b) }
func (u *unixPTY) Close() error                { return u.f.Close() }
func (u *unixPTY) Pid() int                    { return u.cmd.Process.Pid }

func (u *unixPTY) Resize(cols, rows int) error {
	return pty.Setsize(u.f, winsize(cols, rows))
}

func (u *unixPTY) Wait() int {
	if err := u.cmd.Wait(); err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			return exitErr.ExitCode()
		}
		return -1
	}
	return 0
}

func (u *unixPTY) snapshot() processTree { return snapshotTree(u.cmd.Process.Pid) }

func winsize(cols, rows int) *pty.Winsize {
	clamp := func(v int) uint16 { return uint16(min(max(v, 1), 0xFFFF)) } //nolint:gosec // clamped to uint16 range
	return &pty.Winsize{Rows: clamp(rows), Cols: clamp(cols)}
}
