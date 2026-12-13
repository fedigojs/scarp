package terminal

import (
	"errors"
	"fmt"
	"os/exec"

	"github.com/creack/pty"
)

// ClientLaunch is a database command-line client to run in a terminal tab. Env holds the
// password and is added to the process environment only.
type ClientLaunch struct {
	Program string
	Args    []string
	Env     []string
	Close   func() // runs when the client exits (stops an SSH port forward)
}

// SetDatabaseClient installs what builds a connection's client launch. A package function,
// so it does not become a frontend binding.
func SetDatabaseClient(s *Service, fn func(connID, database string) (*ClientLaunch, error)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.dbClient = fn
}

// CreateDatabaseClientSession opens psql / mysql / sqlite3 for a saved database connection
// (database "" = the connection's own).
func (s *Service) CreateDatabaseClientSession(cwd, connID, database string, cols, rows int) (*SessionInfo, error) {
	s.mu.Lock()
	build := s.dbClient
	s.mu.Unlock()
	if build == nil {
		return nil, errors.New("database clients are not available")
	}
	l, err := build(connID, database)
	if err != nil {
		return nil, err
	}
	if l.Close == nil {
		l.Close = func() {}
	}
	cwd = safeLocalCwd(cwd)
	if cols <= 0 {
		cols = 100
	}
	if rows <= 0 {
		rows = 24
	}
	cmd := exec.Command(l.Program, l.Args...) //nolint:gosec // the program is a found database client
	cmd.Dir = cwd
	cmd.Env = append(augmentedTermEnv(), "TERM=xterm-256color", "COLORTERM=truecolor", "TERM_PROGRAM=scarp")
	cmd.Env = append(cmd.Env, l.Env...)
	ptmx, err := pty.StartWithSize(cmd, &pty.Winsize{Rows: uint16(rows), Cols: uint16(cols)})
	if err != nil {
		l.Close()
		return nil, fmt.Errorf("start %s: %w", l.Program, err)
	}
	id := fmt.Sprintf("term-%d", s.seq.Add(1))
	info := SessionInfo{ID: id, Cwd: cwd, Shell: l.Program}
	sess := &ptySession{info: info, ptmx: ptmx, cmd: cmd, kind: "command", label: l.Program, cleanup: l.Close}
	s.mu.Lock()
	s.sessions[id] = sess
	s.mu.Unlock()
	go s.readLoop(sess)
	return &info, nil
}
