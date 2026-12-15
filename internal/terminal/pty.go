package terminal

import "io"

// ptyProcess is a program running in a pseudo terminal: a Unix PTY, or a ConPTY on Windows.
// Reading returns the terminal output, writing sends keystrokes.
type ptyProcess interface {
	io.ReadWriter
	// Close closes the terminal. The program gets a hangup (Unix) or console close
	// (Windows) and usually exits; Wait reports when it did.
	Close() error
	Resize(cols, rows int) error
	Pid() int
	// Wait blocks until the program exits and returns its exit code (-1 when unknown).
	Wait() int
	// snapshot captures the program's process tree so it can be stopped after Close.
	snapshot() processTree
}
