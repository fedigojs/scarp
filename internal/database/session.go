package database

import (
	"context"
	"crypto/rand"
	"database/sql"
	"database/sql/driver"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"sync"
)

// Sessions: every console and table tab owns one database session (a connection taken
// from the pool for as long as the tab is open), so SET commands, temporary tables and
// manual transactions behave like in a terminal client.

// SessionInfo is the transaction state of a session, shown on the tab's toolbar.
type SessionInfo struct {
	ID string `json:"id"`
	// Manual: statements collect in a transaction until Commit or Rollback.
	Manual bool `json:"manual"`
	// InTx: a manual transaction is open.
	InTx bool `json:"inTx"`
	// Pending counts the statements run in the open transaction.
	Pending int `json:"pending"`
}

// SessionResult is a statement result together with the session state after it.
type SessionResult struct {
	Result  *QueryResult `json:"result"`
	Session SessionInfo  `json:"session"`
}

type session struct {
	mu       sync.Mutex // one statement at a time
	id       string
	connID   string
	database string
	conn     *sql.Conn
	tx       *sql.Tx
	manual   bool
	pending  int
	schema   string // schema put first on search_path ("" = the default)
}

func (ss *session) info() SessionInfo {
	return SessionInfo{ID: ss.id, Manual: ss.manual, InTx: ss.tx != nil, Pending: ss.pending}
}

// drop forgets the session's connection (after an error that broke it).
func (ss *session) drop() {
	if ss.tx != nil {
		_ = ss.tx.Rollback()
		ss.tx = nil
		ss.pending = 0
	}
	if ss.conn != nil {
		_ = ss.conn.Close()
		ss.conn = nil
	}
	ss.schema = ""
}

func newSessionID() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// OpenSession creates a session on a database of a connection ("" = its own). It connects
// on the first statement.
func (s *Service) OpenSession(id, database string) (*SessionInfo, error) {
	if _, _, err := s.connection(id); err != nil {
		return nil, err
	}
	ss := &session{id: newSessionID(), connID: id, database: database}
	s.mu.Lock()
	s.sessions[ss.id] = ss
	s.mu.Unlock()
	info := ss.info()
	return &info, nil
}

// CloseSession rolls back an open transaction and returns the connection.
func (s *Service) CloseSession(sid string) {
	s.mu.Lock()
	ss := s.sessions[sid]
	delete(s.sessions, sid)
	s.mu.Unlock()
	if ss != nil {
		ss.mu.Lock()
		ss.drop()
		ss.mu.Unlock()
	}
}

// GetSession returns the state of a session.
func (s *Service) GetSession(sid string) (*SessionInfo, error) {
	ss, err := s.session(sid)
	if err != nil {
		return nil, err
	}
	ss.mu.Lock()
	defer ss.mu.Unlock()
	info := ss.info()
	return &info, nil
}

// SetSessionManual switches between auto-commit and manual transactions. Leaving manual
// mode with an open transaction is refused: commit or roll it back first.
func (s *Service) SetSessionManual(sid string, manual bool) (*SessionInfo, error) {
	ss, err := s.session(sid)
	if err != nil {
		return nil, err
	}
	ss.mu.Lock()
	defer ss.mu.Unlock()
	if !manual && ss.tx != nil {
		return nil, errors.New("commit or roll back the open transaction first")
	}
	ss.manual = manual
	info := ss.info()
	return &info, nil
}

// EndTransaction commits or rolls back the session's manual transaction.
func (s *Service) EndTransaction(sid string, commit bool) (*SessionInfo, error) {
	ss, err := s.session(sid)
	if err != nil {
		return nil, err
	}
	ss.mu.Lock()
	defer ss.mu.Unlock()
	if ss.tx != nil {
		if commit {
			err = ss.tx.Commit()
		} else {
			err = ss.tx.Rollback()
		}
		ss.tx = nil
		ss.pending = 0
		// search_path set inside a rolled back transaction is undone too.
		ss.schema = "?"
	}
	info := ss.info()
	return &info, err
}

// SessionRun runs one statement in a session, with schema first on search_path (Postgres).
func (s *Service) SessionRun(sid, schema, queryID, statement string, maxRows int) (*SessionResult, error) {
	statement = strings.TrimSpace(statement)
	statement = strings.TrimSpace(strings.TrimSuffix(statement, ";"))
	if statement == "" {
		return nil, errors.New("nothing to run")
	}
	if maxRows <= 0 {
		maxRows = defaultMaxRows
	}
	maxRows = min(maxRows, hardMaxRows)
	var res *QueryResult
	info, err := s.inSession(sid, schema, queryID, func(ctx context.Context, q queryer, c Connection) error {
		var err error
		res, err = runStatement(ctx, q, statement, maxRows, c.ReadOnly)
		return err
	})
	if err != nil {
		return nil, err
	}
	return &SessionResult{Result: res, Session: info}, nil
}

// SessionTableData reads a page of a table in a session, so a manual transaction's own
// changes show up before they are committed.
func (s *Service) SessionTableData(sid string, req TableDataRequest) (*TableData, error) {
	var out *TableData
	_, err := s.inSession(sid, "", "", func(ctx context.Context, q queryer, c Connection) error {
		var err error
		out, err = readTablePage(ctx, q, c, req)
		return err
	})
	return out, err
}

func (s *Service) session(sid string) (*session, error) {
	s.mu.Lock()
	ss := s.sessions[sid]
	s.mu.Unlock()
	if ss == nil {
		return nil, errors.New("the session is closed: reopen the tab")
	}
	return ss, nil
}

// connection reads a saved connection by id.
func (s *Service) connection(id string) (Connection, int, error) {
	s.store.mu.Lock()
	conns, err := s.store.load()
	s.store.mu.Unlock()
	if err != nil {
		return Connection{}, -1, err
	}
	i := findConn(conns, id)
	if i < 0 {
		return Connection{}, -1, fmt.Errorf("connection %s not found", id)
	}
	return conns[i], i, nil
}

// inSession runs fn on the session's connection: in the open manual transaction (begun on
// demand), or else straight on the connection (read-only connections: in a read-only
// transaction that is rolled back). A connection broken outside a transaction is replaced
// once, transparently.
func (s *Service) inSession(sid, schema, queryID string, fn func(context.Context, queryer, Connection) error) (SessionInfo, error) {
	ss, err := s.session(sid)
	if err != nil {
		return SessionInfo{}, err
	}
	ss.mu.Lock()
	defer ss.mu.Unlock()
	_, c, err := s.poolFor(ss.connID, ss.database)
	if err != nil {
		return ss.info(), err
	}
	ctx, cancel := context.WithTimeout(context.Background(), queryTimeoutOf(c))
	defer cancel()
	if queryID != "" {
		s.mu.Lock()
		s.inflight[queryID] = cancel
		s.mu.Unlock()
		defer func() {
			s.mu.Lock()
			delete(s.inflight, queryID)
			s.mu.Unlock()
		}()
	}
	for attempt := 0; ; attempt++ {
		err = s.runInSession(ctx, ss, c, schema, fn)
		if err == nil || ss.tx != nil || attempt > 0 || !brokenConn(err) || ctx.Err() != nil {
			break
		}
		ss.drop()
	}
	if err != nil {
		return ss.info(), queryError(ctx, err, queryTimeoutOf(c))
	}
	return ss.info(), nil
}

func brokenConn(err error) bool {
	return errors.Is(err, driver.ErrBadConn) || errors.Is(err, sql.ErrConnDone) ||
		strings.Contains(err.Error(), "database is closed") || strings.Contains(err.Error(), "conn closed")
}

func (s *Service) runInSession(ctx context.Context, ss *session, c Connection, schema string, fn func(context.Context, queryer, Connection) error) error {
	if ss.conn == nil {
		db, _, err := s.poolFor(ss.connID, ss.database)
		if err != nil {
			return err
		}
		ss.conn, err = db.Conn(ctx)
		if err != nil {
			ss.conn = nil
			return err
		}
		ss.schema = "?"
	}
	if c.Driver == "postgres" && schema != ss.schema {
		stmt := "RESET search_path"
		if schema != "" {
			stmt = "SET search_path TO " + quotePG(schema) + ", public"
		}
		var q queryer = ss.conn
		if ss.tx != nil {
			q = ss.tx
		}
		if _, err := q.ExecContext(ctx, stmt); err != nil {
			return err
		}
		ss.schema = schema
	}
	if ss.manual {
		if ss.tx == nil {
			// The transaction outlives this call: database/sql rolls a transaction back
			// when the context it was begun with ends.
			tx, err := ss.conn.BeginTx(context.WithoutCancel(ctx), &sql.TxOptions{ReadOnly: c.ReadOnly && c.Driver != "sqlite"})
			if err != nil {
				return err
			}
			ss.tx = tx
			ss.pending = 0
		}
		err := inSavepoint(ctx, ss.tx, c, func() error { return fn(ctx, ss.tx, c) })
		if err == nil {
			ss.pending++
		}
		return err
	}
	if c.ReadOnly && c.Driver != "sqlite" {
		tx, err := ss.conn.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
		if err != nil {
			return err
		}
		defer func() { _ = tx.Rollback() }()
		return fn(ctx, tx, c)
	}
	return fn(ctx, ss.conn, c)
}

// inSavepoint keeps a Postgres transaction usable after a failed statement: the statement
// is rolled back to a savepoint instead of aborting the whole transaction.
func inSavepoint(ctx context.Context, tx *sql.Tx, c Connection, fn func() error) error {
	if c.Driver != "postgres" {
		return fn()
	}
	if _, err := tx.ExecContext(ctx, "SAVEPOINT scarp_stmt"); err != nil {
		return err
	}
	if err := fn(); err != nil {
		_, _ = tx.ExecContext(context.WithoutCancel(ctx), "ROLLBACK TO SAVEPOINT scarp_stmt")
		return err
	}
	_, err := tx.ExecContext(ctx, "RELEASE SAVEPOINT scarp_stmt")
	return err
}

// closeSessionsOn drops the connections of sessions on one database of a connection
// (database "\x00" = every database), e.g. before the database is dropped.
func (s *Service) closeSessionsOn(id, database string) {
	s.mu.Lock()
	var list []*session
	for _, ss := range s.sessions {
		if ss.connID == id && (database == "\x00" || ss.database == database) {
			list = append(list, ss)
		}
	}
	s.mu.Unlock()
	for _, ss := range list {
		ss.mu.Lock()
		ss.drop()
		ss.mu.Unlock()
	}
}
