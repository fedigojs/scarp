package database

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// Editing table data: the grid collects changes and submits them here in one go. Rows are
// found by their primary key; every UPDATE and DELETE must hit exactly one row.

// CellValue is a new value for a cell.
type CellValue struct {
	Null    bool   `json:"null"`
	Default bool   `json:"default"` // the column's DEFAULT
	Text    string `json:"text"`
}

// RowUpdate changes some cells of one row.
type RowUpdate struct {
	Key map[string]*string   `json:"key"` // primary key column -> current value
	Set map[string]CellValue `json:"set"`
}

// RowInsert adds one row; columns left out get their defaults.
type RowInsert struct {
	Values map[string]CellValue `json:"values"`
}

// ChangeSet is everything a table tab submits at once.
type ChangeSet struct {
	Schema     string               `json:"schema"`
	Table      string               `json:"table"`
	KeyColumns []string             `json:"keyColumns"`
	Deletes    []map[string]*string `json:"deletes"`
	Updates    []RowUpdate          `json:"updates"`
	Inserts    []RowInsert          `json:"inserts"`
}

// ApplyResult reports a submit. On failure nothing was applied.
type ApplyResult struct {
	Session SessionInfo `json:"session"`
	Applied int         `json:"applied"` // statements run
	// FailedKind / FailedIndex point at the change that failed: "delete" | "update" |
	// "insert" and its index in that list.
	FailedKind  string `json:"failedKind"`
	FailedIndex int    `json:"failedIndex"`
	Error       string `json:"error"`
}

type editStmt struct {
	kind  string
	index int
	sql   string
	args  []any
	// preview is the statement with the values written in, for "Preview SQL".
	preview string
}

// buildChanges turns a change set into statements: deletes, then updates, then inserts.
func buildChanges(c Connection, cs ChangeSet) ([]editStmt, error) {
	if cs.Table == "" {
		return nil, errors.New("no table")
	}
	if len(cs.KeyColumns) == 0 && (len(cs.Deletes) > 0 || len(cs.Updates) > 0) {
		return nil, errors.New("the table has no primary key: rows cannot be identified")
	}
	table := qualify(c.Driver, cs.Schema, cs.Table)
	var out []editStmt
	for i, key := range cs.Deletes {
		b := newStmtBuilder(c.Driver)
		where, err := b.where(cs.KeyColumns, key)
		if err != nil {
			return nil, err
		}
		out = append(out, b.done("delete", i, "DELETE FROM "+table+" WHERE "+where))
	}
	for i, u := range cs.Updates {
		if len(u.Set) == 0 {
			continue
		}
		b := newStmtBuilder(c.Driver)
		var sets []string
		for _, col := range sortedKeys(u.Set) {
			v := u.Set[col]
			if v.Default && c.Driver == "sqlite" {
				return nil, errors.New("SQLite cannot set a column to DEFAULT in an UPDATE")
			}
			sets = append(sets, quoteIdent(c.Driver, col)+" = "+b.value(v))
		}
		where, err := b.where(cs.KeyColumns, u.Key)
		if err != nil {
			return nil, err
		}
		out = append(out, b.done("update", i, "UPDATE "+table+" SET "+strings.Join(sets, ", ")+" WHERE "+where))
	}
	for i, ins := range cs.Inserts {
		b := newStmtBuilder(c.Driver)
		var cols, vals []string
		for _, col := range sortedKeys(ins.Values) {
			v := ins.Values[col]
			if v.Default {
				continue
			}
			cols = append(cols, quoteIdent(c.Driver, col))
			vals = append(vals, b.value(v))
		}
		stmt := "INSERT INTO " + table
		switch {
		case len(cols) > 0:
			stmt += " (" + strings.Join(cols, ", ") + ") VALUES (" + strings.Join(vals, ", ") + ")"
		case c.Driver == "mysql":
			stmt += " () VALUES ()"
		default:
			stmt += " DEFAULT VALUES"
		}
		out = append(out, b.done("insert", i, stmt))
	}
	return out, nil
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

// stmtBuilder collects bind parameters and, alongside, a readable copy of the statement.
type stmtBuilder struct {
	driver   string
	args     []any
	literals []string
}

func newStmtBuilder(driver string) *stmtBuilder { return &stmtBuilder{driver: driver} }

func (b *stmtBuilder) param(text string) string {
	b.args = append(b.args, text)
	b.literals = append(b.literals, quoteLiteral(text))
	if b.driver == "postgres" {
		return "$" + strconv.Itoa(len(b.args))
	}
	return "?"
}

func (b *stmtBuilder) value(v CellValue) string {
	switch {
	case v.Null:
		return "NULL"
	case v.Default:
		return "DEFAULT"
	}
	return b.param(v.Text)
}

func (b *stmtBuilder) where(keyCols []string, key map[string]*string) (string, error) {
	var parts []string
	for _, col := range keyCols {
		v, ok := key[col]
		if !ok {
			return "", fmt.Errorf("the row has no value for key column %s", col)
		}
		if v == nil {
			parts = append(parts, quoteIdent(b.driver, col)+" IS NULL")
			continue
		}
		parts = append(parts, quoteIdent(b.driver, col)+" = "+b.param(*v))
	}
	return strings.Join(parts, " AND "), nil
}

func (b *stmtBuilder) done(kind string, index int, stmt string) editStmt {
	return editStmt{kind: kind, index: index, sql: stmt, args: b.args, preview: b.render(stmt)}
}

// render writes the literals in place of the placeholders. Placeholders only ever appear
// where the builder put them: identifiers are quoted and values are never inlined.
func (b *stmtBuilder) render(stmt string) string {
	if len(b.literals) == 0 {
		return stmt + ";"
	}
	var sb strings.Builder
	n := 0
	inQuote := byte(0)
	for i := 0; i < len(stmt); i++ {
		ch := stmt[i]
		switch {
		case inQuote != 0:
			if ch == inQuote {
				inQuote = 0
			}
			sb.WriteByte(ch)
		case ch == '"' || ch == '`':
			inQuote = ch
			sb.WriteByte(ch)
		case b.driver == "postgres" && ch == '$':
			j := i + 1
			for j < len(stmt) && stmt[j] >= '0' && stmt[j] <= '9' {
				j++
			}
			k, _ := strconv.Atoi(stmt[i+1 : j])
			sb.WriteString(b.literals[k-1])
			i = j - 1
		case b.driver != "postgres" && ch == '?':
			sb.WriteString(b.literals[n])
			n++
		default:
			sb.WriteByte(ch)
		}
	}
	return sb.String() + ";"
}

// PreviewTableChanges returns the statements a submit would run, with the values written in.
func (s *Service) PreviewTableChanges(sid string, cs ChangeSet) ([]string, error) {
	ss, err := s.session(sid)
	if err != nil {
		return nil, err
	}
	c, _, err := s.connection(ss.connID)
	if err != nil {
		return nil, err
	}
	stmts, err := buildChanges(c, cs)
	if err != nil {
		return nil, err
	}
	out := make([]string, len(stmts))
	for i, st := range stmts {
		out[i] = st.preview
	}
	return out, nil
}

// ApplyTableChanges runs a change set in the tab's session, all or nothing. In auto-commit
// mode it is committed at once; in manual mode it joins the open transaction.
func (s *Service) ApplyTableChanges(sid string, cs ChangeSet) (*ApplyResult, error) {
	ss, err := s.session(sid)
	if err != nil {
		return nil, err
	}
	c, _, err := s.connection(ss.connID)
	if err != nil {
		return nil, err
	}
	if c.ReadOnly {
		return nil, errors.New("the connection is read-only")
	}
	stmts, err := buildChanges(c, cs)
	if err != nil {
		return nil, err
	}
	res := &ApplyResult{FailedIndex: -1}
	info, err := s.inSession(sid, "", "", func(ctx context.Context, q queryer, _ Connection) error {
		return applyStatements(ctx, q, ss, stmts, res)
	})
	res.Session = info
	if err != nil {
		res.Error = err.Error()
		res.Applied = 0
	}
	return res, nil
}

// applyStatements runs the statements in one transaction: the session's manual one (inside
// a savepoint, so a failure leaves it as it was) or a new one committed at the end.
func applyStatements(ctx context.Context, q queryer, ss *session, stmts []editStmt, res *ApplyResult) error {
	run := func(q queryer) error {
		for _, st := range stmts {
			r, err := q.ExecContext(ctx, st.sql, st.args...)
			if err == nil && st.kind != "insert" {
				n, nerr := r.RowsAffected()
				switch {
				case nerr != nil:
				case n == 0:
					err = errors.New("the row was not found: it was changed or deleted meanwhile; reload the data")
				case n > 1:
					err = fmt.Errorf("the key matches %d rows, so nothing was changed", n)
				}
			}
			if err != nil {
				res.FailedKind, res.FailedIndex = st.kind, st.index
				return err
			}
			res.Applied++
		}
		return nil
	}
	if ss.manual {
		// Already in the manual transaction (and, on Postgres, in a savepoint).
		if err := runSavepoint(ctx, q, run); err != nil {
			return err
		}
		return nil
	}
	conn, ok := q.(*sql.Conn)
	if !ok {
		return errors.New("unexpected session state")
	}
	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	if err := run(tx); err != nil {
		_ = tx.Rollback()
		return err
	}
	return tx.Commit()
}

// runSavepoint undoes a failed batch inside an open transaction on every driver.
func runSavepoint(ctx context.Context, q queryer, fn func(queryer) error) error {
	if _, err := q.ExecContext(ctx, "SAVEPOINT scarp_apply"); err != nil {
		return err
	}
	if err := fn(q); err != nil {
		_, _ = q.ExecContext(context.WithoutCancel(ctx), "ROLLBACK TO SAVEPOINT scarp_apply")
		return err
	}
	_, err := q.ExecContext(ctx, "RELEASE SAVEPOINT scarp_apply")
	return err
}
