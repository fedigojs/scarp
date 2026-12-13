package database

import (
	"context"
	"fmt"
	"strings"
)

// ColumnValuesRequest asks for the values of one table column, for quick filters and
// value completion.
type ColumnValuesRequest struct {
	Schema string `json:"schema"`
	Table  string `json:"table"`
	Column string `json:"column"`
	// Where limits the rows looked at (the other filters of the table), without WHERE.
	Where string `json:"where"`
	// Search keeps only values whose text contains it (case-insensitive).
	Search string `json:"search"`
	Limit  int    `json:"limit"` // most frequent values to return, default 200
	Range  bool   `json:"range"` // also return the smallest and largest value
}

// ColumnValue is one distinct value and how many rows have it. Value nil = NULL.
type ColumnValue struct {
	Value *string `json:"value"`
	Count int64   `json:"count"`
}

// ColumnValues lists the most frequent values of a column, as text the database accepts
// back as a literal.
type ColumnValues struct {
	Values []ColumnValue `json:"values"`
	More   bool          `json:"more"` // there are more distinct values than returned
	Min    *string       `json:"min"`
	Max    *string       `json:"max"`
}

const (
	defaultColumnValues = 200
	maxColumnValues     = 1000
)

// SessionColumnValues reads the distinct values of a column on a tab's session.
func (s *Service) SessionColumnValues(sid string, req ColumnValuesRequest) (*ColumnValues, error) {
	var out *ColumnValues
	_, err := s.inSession(sid, "", "", func(ctx context.Context, q queryer, c Connection) error {
		var err error
		out, err = readColumnValues(ctx, q, c, req)
		return err
	})
	return out, err
}

// textOf renders an expression as text in the database's own literal format, so a value
// read back can be pasted into a condition as is.
func textOf(driver, expr string) string {
	switch driver {
	case "postgres":
		return "(" + expr + ")::text"
	case "mysql":
		return "CAST(" + expr + " AS CHAR)"
	default:
		return "CAST(" + expr + " AS TEXT)"
	}
}

func readColumnValues(ctx context.Context, q queryer, c Connection, req ColumnValuesRequest) (*ColumnValues, error) {
	if strings.TrimSpace(req.Column) == "" {
		return nil, fmt.Errorf("no column given")
	}
	if req.Limit <= 0 {
		req.Limit = defaultColumnValues
	}
	req.Limit = min(req.Limit, maxColumnValues)
	from := qualify(c.Driver, req.Schema, req.Table)
	col := quoteIdent(c.Driver, req.Column)
	val := textOf(c.Driver, col)
	cond, err := whereClause(req.Where)
	if err != nil {
		return nil, err
	}
	var args []any
	if s := strings.TrimSpace(req.Search); s != "" {
		like, ph := "LIKE", "?"
		pattern := "%" + strings.NewReplacer(`\`, `\\`, "%", `\%`, "_", `\_`).Replace(strings.ToLower(s)) + "%"
		if c.Driver == "postgres" {
			like, ph = "ILIKE", "$1"
		}
		match := "lower(" + val + ") " + like + " " + ph
		if c.Driver != "mysql" {
			match += ` ESCAPE '\'`
		}
		if cond == "" {
			cond = " WHERE " + match
		} else {
			cond += " AND " + match
		}
		args = append(args, pattern)
	}

	out := &ColumnValues{Values: []ColumnValue{}}
	// Most frequent first; ties by value, NULL last.
	stmt := fmt.Sprintf("SELECT v, n FROM (SELECT %s AS v, count(*) AS n FROM %s%s GROUP BY 1) g"+
		" ORDER BY n DESC, v IS NULL, v LIMIT %d", val, from, cond, req.Limit+1)
	rows, err := q.QueryContext(ctx, stmt, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var v any
		var n int64
		if err := rows.Scan(&v, &n); err != nil {
			return nil, err
		}
		if len(out.Values) == req.Limit {
			out.More = true
			break
		}
		text, _ := formatValue(v)
		out.Values = append(out.Values, ColumnValue{Value: text, Count: n})
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	_ = rows.Close()

	if req.Range {
		var lo, hi any
		stmt := fmt.Sprintf("SELECT %s, %s FROM %s%s", textOf(c.Driver, "min("+col+")"),
			textOf(c.Driver, "max("+col+")"), from, cond)
		if err := q.QueryRowContext(ctx, stmt, args...).Scan(&lo, &hi); err != nil {
			return nil, err
		}
		out.Min, _ = formatValue(lo)
		out.Max, _ = formatValue(hi)
	}
	return out, nil
}
