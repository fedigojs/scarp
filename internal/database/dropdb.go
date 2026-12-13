package database

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
)

// Dropping whole databases from the explorer, one or many at a time.

const dropTimeout = 5 * time.Minute

// DropResult is the outcome of dropping one database.
type DropResult struct {
	Name  string `json:"name"`
	Error string `json:"error"` // "" when the database was dropped
}

// protectedReason says why a database must not be dropped from Scarp, or "" if it may be.
// current marks the database Scarp's own session is connected to.
func protectedReason(c Connection, name string, current bool) string {
	switch {
	case c.Driver == "sqlite":
		return "SQLite has a single database"
	case c.Driver == "postgres" && slices.Contains([]string{"postgres", "template0", "template1"}, name):
		return "system database"
	case isSystemDatabase(c.Driver, name):
		return "system database"
	case c.Database != "" && name == c.Database:
		return "the connection's own database"
	case current:
		return "Scarp's session is connected to it"
	}
	return ""
}

// DropDatabases drops the named databases one by one and reports each result. A failure
// does not stop the rest. force (Postgres only) closes other sessions on the database first.
func (s *Service) DropDatabases(id string, names []string, force bool) ([]DropResult, error) {
	db, c, err := s.pool(id)
	if err != nil {
		return nil, err
	}
	if c.ReadOnly {
		return nil, errors.New("the connection is read-only")
	}
	if c.Driver == "sqlite" {
		return nil, errors.New("SQLite has a single database: delete the file instead")
	}
	ctx, cancel := context.WithTimeout(context.Background(), explorerTimeout)
	var current string
	var version int
	if c.Driver == "postgres" {
		err = db.QueryRowContext(ctx, "SELECT current_database(), current_setting('server_version_num')::int").
			Scan(&current, &version)
	} else {
		var cur sql.NullString
		err = db.QueryRowContext(ctx, "SELECT DATABASE()").Scan(&cur)
		current = cur.String
	}
	cancel()
	if err != nil {
		return nil, err
	}

	out := make([]DropResult, 0, len(names))
	var dropped []string
	for _, name := range names {
		r := DropResult{Name: name}
		if why := protectedReason(c, name, name == current); why != "" {
			r.Error = "not dropped: " + why
		} else if err := s.dropOne(db, c, name, force, version); err != nil {
			r.Error = err.Error()
		} else {
			dropped = append(dropped, name)
		}
		out = append(out, r)
	}
	if len(dropped) > 0 {
		s.forgetDatabases(id, dropped)
	}
	return out, nil
}

func (s *Service) dropOne(db *sql.DB, c Connection, name string, force bool, version int) error {
	s.closeSessionsOn(c.ID, name)
	s.closeDatabasePool(c.ID, name)
	ctx, cancel := context.WithTimeout(context.Background(), dropTimeout)
	defer cancel()
	if c.Driver == "mysql" {
		_, err := db.ExecContext(ctx, "DROP DATABASE "+quoteMySQL(name))
		return err
	}
	stmt := "DROP DATABASE " + quotePG(name) //nolint:gosec // identifiers cannot be bound; quotePG escapes it
	if force {
		if version >= 130000 {
			stmt += " WITH (FORCE)"
		} else {
			// Before Postgres 13: end the other sessions by hand, then drop.
			_, err := db.ExecContext(ctx,
				"SELECT pg_terminate_backend(pid) FROM pg_stat_activity WHERE datname = $1 AND pid <> pg_backend_pid()", name)
			if err != nil {
				return err
			}
		}
	}
	_, err := db.ExecContext(ctx, stmt)
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "55006" { // object_in_use
		var n int
		_ = db.QueryRowContext(ctx, "SELECT count(*) FROM pg_stat_activity WHERE datname = $1", name).Scan(&n)
		return fmt.Errorf("%d other session(s) are connected to it: turn on \"Terminate active connections\" to close them", n)
	}
	return err
}

// closeDatabasePool closes Scarp's own pool for one database of a connection, if any.
func (s *Service) closeDatabasePool(id, database string) {
	s.mu.Lock()
	h := s.pools[poolKey(id, database)]
	delete(s.pools, poolKey(id, database))
	s.mu.Unlock()
	if h != nil {
		h.Close()
	}
}

// forgetDatabases removes dropped databases from the connection's tree filter.
func (s *Service) forgetDatabases(id string, names []string) {
	s.store.mu.Lock()
	defer s.store.mu.Unlock()
	conns, err := s.store.load()
	if err != nil {
		return
	}
	i := findConn(conns, id)
	if i < 0 || len(conns[i].VisibleDatabases) == 0 {
		return
	}
	conns[i].VisibleDatabases = slices.DeleteFunc(conns[i].VisibleDatabases, func(n string) bool {
		return slices.Contains(names, n)
	})
	_ = s.store.save(conns)
}
