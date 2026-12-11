package database

import (
	"context"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/go-sql-driver/mysql"
	_ "github.com/jackc/pgx/v5/stdlib" // "pgx" driver
	_ "modernc.org/sqlite"             // "sqlite" driver (pure Go)
)

const (
	connectTimeout  = 10 * time.Second
	queryTimeout    = 5 * time.Minute
	defaultMaxRows  = 500
	hardMaxRows     = 10000
	maxCellChars    = 10000
	maxSchemaTables = 3000
)

// SchemaColumn is one column of a table or view.
type SchemaColumn struct {
	Name       string `json:"name"`
	Type       string `json:"type"`
	Nullable   bool   `json:"nullable"`
	PrimaryKey bool   `json:"primaryKey"`
}

// SchemaTable is a table or view with its columns.
type SchemaTable struct {
	Schema  string         `json:"schema"`
	Name    string         `json:"name"`
	Kind    string         `json:"kind"` // "table" | "view"
	Columns []SchemaColumn `json:"columns"`
}

// QueryResult is the outcome of one statement.
type QueryResult struct {
	Kind         string      `json:"kind"` // "rows" | "exec"
	Columns      []string    `json:"columns"`
	ColumnTypes  []string    `json:"columnTypes"`
	Rows         [][]*string `json:"rows"`
	RowsAffected int64       `json:"rowsAffected"` // -1 when unknown
	Truncated    bool        `json:"truncated"`    // more rows than maxRows
	DurationMs   int64       `json:"durationMs"`
	ReadOnly     bool        `json:"readOnly"`
}

// Service is exposed to the frontend as DatabaseService.
type Service struct {
	store    store
	mu       sync.Mutex
	pools    map[string]*sql.DB
	inflight map[string]context.CancelFunc
}

// NewService creates the database tool service.
func NewService() *Service {
	return &Service{pools: map[string]*sql.DB{}, inflight: map[string]context.CancelFunc{}}
}

// ---- connections ----

// ListConnections returns saved connections (passwords are never included).
func (s *Service) ListConnections() ([]Connection, error) {
	s.store.mu.Lock()
	defer s.store.mu.Unlock()
	conns, _, err := s.store.load()
	return conns, err
}

// SaveConnection creates or updates a connection and returns it.
func (s *Service) SaveConnection(in SaveConnectionInput) (*Connection, error) {
	c := in.Connection
	if err := normalize(&c); err != nil {
		return nil, err
	}
	s.store.mu.Lock()
	defer s.store.mu.Unlock()
	conns, secrets, err := s.store.load()
	if err != nil {
		return nil, err
	}
	if c.ID == "" {
		c.ID = newID()
		conns = append(conns, c)
	} else {
		found := false
		for i := range conns {
			if conns[i].ID == c.ID {
				conns[i] = c
				found = true
			}
		}
		if !found {
			return nil, fmt.Errorf("connection %s not found", c.ID)
		}
	}
	if !in.KeepPassword {
		if in.Password == "" {
			delete(secrets, c.ID)
		} else {
			secrets[c.ID] = in.Password
		}
	}
	if err := s.store.save(conns, secrets); err != nil {
		return nil, err
	}
	s.closePool(c.ID)
	c.HasPassword = secrets[c.ID] != ""
	return &c, nil
}

// DeleteConnection removes a connection and its password.
func (s *Service) DeleteConnection(id string) error {
	s.store.mu.Lock()
	defer s.store.mu.Unlock()
	conns, secrets, err := s.store.load()
	if err != nil {
		return err
	}
	out := conns[:0]
	for _, c := range conns {
		if c.ID != id {
			out = append(out, c)
		}
	}
	delete(secrets, id)
	s.closePool(id)
	return s.store.save(out, secrets)
}

// TestConnection opens a connection with the dialog's values and pings it.
func (s *Service) TestConnection(in SaveConnectionInput) (string, error) {
	c := in.Connection
	if err := normalize(&c); err != nil {
		return "", err
	}
	password := in.Password
	if in.KeepPassword && c.ID != "" {
		s.store.mu.Lock()
		_, secrets, err := s.store.load()
		s.store.mu.Unlock()
		if err != nil {
			return "", err
		}
		password = secrets[c.ID]
	}
	db, err := openDB(c, password)
	if err != nil {
		return "", err
	}
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), connectTimeout)
	defer cancel()
	if err := db.PingContext(ctx); err != nil {
		return "", friendlyError(err)
	}
	return serverVersion(ctx, db, c.Driver), nil
}

// CloseAll closes every open connection pool (app shutdown).
func (s *Service) CloseAll() {
	s.mu.Lock()
	pools := s.pools
	s.pools = map[string]*sql.DB{}
	cancels := s.inflight
	s.inflight = map[string]context.CancelFunc{}
	s.mu.Unlock()
	for _, cancel := range cancels {
		cancel()
	}
	for _, db := range pools {
		_ = db.Close()
	}
}

// Disconnect closes the pooled connections of a saved connection.
func (s *Service) Disconnect(id string) { s.closePool(id) }

func (s *Service) closePool(id string) {
	s.mu.Lock()
	db := s.pools[id]
	delete(s.pools, id)
	s.mu.Unlock()
	if db != nil {
		_ = db.Close()
	}
}

func (s *Service) pool(id string) (*sql.DB, Connection, error) {
	s.store.mu.Lock()
	conns, secrets, err := s.store.load()
	s.store.mu.Unlock()
	if err != nil {
		return nil, Connection{}, err
	}
	var c *Connection
	for i := range conns {
		if conns[i].ID == id {
			c = &conns[i]
		}
	}
	if c == nil {
		return nil, Connection{}, fmt.Errorf("connection %s not found", id)
	}
	s.mu.Lock()
	db := s.pools[id]
	s.mu.Unlock()
	if db != nil {
		return db, *c, nil
	}
	db, err = openDB(*c, secrets[id])
	if err != nil {
		return nil, *c, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), connectTimeout)
	defer cancel()
	if err := db.PingContext(ctx); err != nil {
		_ = db.Close()
		return nil, *c, friendlyError(err)
	}
	s.mu.Lock()
	if existing := s.pools[id]; existing != nil {
		s.mu.Unlock()
		_ = db.Close()
		return existing, *c, nil
	}
	s.pools[id] = db
	s.mu.Unlock()
	return db, *c, nil
}

func expandHome(p string) string {
	if p == "~" || strings.HasPrefix(p, "~/") {
		if h, err := os.UserHomeDir(); err == nil {
			return filepath.Join(h, strings.TrimPrefix(p, "~"))
		}
	}
	return p
}

func openDB(c Connection, password string) (*sql.DB, error) {
	var driver, dsn string
	switch c.Driver {
	case "postgres":
		u := &url.URL{Scheme: "postgres", Host: net.JoinHostPort(c.Host, strconv.Itoa(c.Port)), Path: "/" + c.Database}
		if password != "" {
			u.User = url.UserPassword(c.User, password)
		} else if c.User != "" {
			u.User = url.User(c.User)
		}
		q := url.Values{}
		q.Set("sslmode", c.SSLMode)
		q.Set("connect_timeout", strconv.Itoa(int(connectTimeout.Seconds())))
		q.Set("application_name", "Scarp")
		u.RawQuery = q.Encode()
		driver, dsn = "pgx", u.String()
	case "mysql":
		cfg := mysql.NewConfig()
		cfg.User = c.User
		cfg.Passwd = password
		cfg.Net = "tcp"
		cfg.Addr = net.JoinHostPort(c.Host, strconv.Itoa(c.Port))
		cfg.DBName = c.Database
		cfg.ParseTime = true
		cfg.Timeout = connectTimeout
		cfg.TLSConfig = c.SSLMode
		driver, dsn = "mysql", cfg.FormatDSN()
	case "sqlite":
		p := expandHome(c.File)
		if !filepath.IsAbs(p) {
			return nil, errors.New("the SQLite file path must be absolute")
		}
		if _, err := os.Stat(p); err != nil {
			return nil, fmt.Errorf("SQLite file: %w", err)
		}
		q := url.Values{}
		q.Add("_pragma", "busy_timeout(5000)")
		q.Add("_pragma", "foreign_keys(1)")
		if c.ReadOnly {
			q.Set("mode", "ro")
			q.Add("_pragma", "query_only(1)")
		}
		driver, dsn = "sqlite", "file:"+(&url.URL{Path: p}).EscapedPath()+"?"+q.Encode()
	default:
		return nil, fmt.Errorf("unsupported driver %q", c.Driver)
	}
	db, err := sql.Open(driver, dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(4)
	db.SetMaxIdleConns(2)
	db.SetConnMaxIdleTime(5 * time.Minute)
	return db, nil
}

func serverVersion(ctx context.Context, db *sql.DB, driver string) string {
	q := "SELECT version()"
	if driver == "sqlite" {
		q = "SELECT 'SQLite ' || sqlite_version()"
	}
	var v string
	if err := db.QueryRowContext(ctx, q).Scan(&v); err != nil {
		return "Connected"
	}
	if i := strings.Index(v, " on "); i > 0 && driver == "postgres" {
		v = v[:i]
	}
	return v
}

func friendlyError(err error) error {
	msg := err.Error()
	switch {
	case strings.Contains(msg, "connection refused"):
		return fmt.Errorf("connection refused: is the database server running and reachable? (%s)", msg)
	case strings.Contains(msg, "no such host"):
		return fmt.Errorf("unknown host: %s", msg)
	}
	return err
}

// ---- schema ----

// GetSchema lists tables and views with their columns.
func (s *Service) GetSchema(id string) ([]SchemaTable, error) {
	db, c, err := s.pool(id)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	switch c.Driver {
	case "postgres":
		return schemaInformation(ctx, db, `
SELECT c.table_schema, c.table_name, t.table_type, c.column_name,
       COALESCE(NULLIF(c.data_type, 'USER-DEFINED'), c.udt_name), c.is_nullable = 'YES',
       EXISTS (SELECT 1 FROM information_schema.table_constraints tc
               JOIN information_schema.key_column_usage k
                 ON k.constraint_name = tc.constraint_name AND k.table_schema = tc.table_schema AND k.table_name = tc.table_name
              WHERE tc.constraint_type = 'PRIMARY KEY' AND tc.table_schema = c.table_schema
                AND tc.table_name = c.table_name AND k.column_name = c.column_name)
FROM information_schema.columns c
JOIN information_schema.tables t ON t.table_schema = c.table_schema AND t.table_name = c.table_name
WHERE c.table_schema NOT IN ('pg_catalog', 'information_schema') AND c.table_schema NOT LIKE 'pg_toast%'
ORDER BY c.table_schema, c.table_name, c.ordinal_position`)
	case "mysql":
		where := "c.TABLE_SCHEMA = DATABASE()"
		if c.Database == "" {
			where = "c.TABLE_SCHEMA NOT IN ('mysql', 'information_schema', 'performance_schema', 'sys')"
		}
		return schemaInformation(ctx, db, `
SELECT c.TABLE_SCHEMA, c.TABLE_NAME, t.TABLE_TYPE, c.COLUMN_NAME, c.COLUMN_TYPE, c.IS_NULLABLE = 'YES', c.COLUMN_KEY = 'PRI'
FROM information_schema.COLUMNS c
JOIN information_schema.TABLES t ON t.TABLE_SCHEMA = c.TABLE_SCHEMA AND t.TABLE_NAME = c.TABLE_NAME
WHERE `+where+`
ORDER BY c.TABLE_SCHEMA, c.TABLE_NAME, c.ORDINAL_POSITION`)
	default:
		return schemaSQLite(ctx, db)
	}
}

func schemaInformation(ctx context.Context, db *sql.DB, query string) ([]SchemaTable, error) {
	rows, err := db.QueryContext(ctx, query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []SchemaTable{}
	index := map[string]int{}
	for rows.Next() {
		var schema, table, ttype, col, typ string
		var nullable, pk bool
		if err := rows.Scan(&schema, &table, &ttype, &col, &typ, &nullable, &pk); err != nil {
			return nil, err
		}
		key := schema + "\x00" + table
		i, ok := index[key]
		if !ok {
			if len(out) >= maxSchemaTables {
				continue
			}
			kind := "table"
			if strings.Contains(strings.ToUpper(ttype), "VIEW") {
				kind = "view"
			}
			out = append(out, SchemaTable{Schema: schema, Name: table, Kind: kind, Columns: []SchemaColumn{}})
			i = len(out) - 1
			index[key] = i
		}
		out[i].Columns = append(out[i].Columns, SchemaColumn{Name: col, Type: typ, Nullable: nullable, PrimaryKey: pk})
	}
	return out, rows.Err()
}

func quoteSQLiteIdent(s string) string { return `"` + strings.ReplaceAll(s, `"`, `""`) + `"` }

func schemaSQLite(ctx context.Context, db *sql.DB) ([]SchemaTable, error) {
	rows, err := db.QueryContext(ctx, `SELECT name, type FROM sqlite_master
WHERE type IN ('table', 'view') AND name NOT LIKE 'sqlite_%' ORDER BY name`)
	if err != nil {
		return nil, err
	}
	out := []SchemaTable{}
	for rows.Next() && len(out) < maxSchemaTables {
		var name, typ string
		if err := rows.Scan(&name, &typ); err != nil {
			_ = rows.Close()
			return nil, err
		}
		out = append(out, SchemaTable{Schema: "main", Name: name, Kind: typ, Columns: []SchemaColumn{}})
	}
	_ = rows.Close()
	for i := range out {
		cols, err := db.QueryContext(ctx, "PRAGMA table_info("+quoteSQLiteIdent(out[i].Name)+")")
		if err != nil {
			return nil, err
		}
		for cols.Next() {
			var cid, notNull, pk int
			var name, typ string
			var dflt sql.NullString
			if err := cols.Scan(&cid, &name, &typ, &notNull, &dflt, &pk); err != nil {
				_ = cols.Close()
				return nil, err
			}
			out[i].Columns = append(out[i].Columns, SchemaColumn{Name: name, Type: typ, Nullable: notNull == 0, PrimaryKey: pk > 0})
		}
		_ = cols.Close()
	}
	return out, nil
}

// ---- queries ----

var (
	leadingCommentRe = regexp.MustCompile(`^(?:\s+|--[^\n]*\n?|/\*(?s:.*?)\*/)*`)
	firstWordRe      = regexp.MustCompile(`^[A-Za-z]+`)
	returningRe      = regexp.MustCompile(`(?i)\breturning\b`)
)

var rowKeywords = map[string]bool{
	"select": true, "with": true, "show": true, "explain": true, "describe": true, "desc": true,
	"pragma": true, "values": true, "table": true, "call": true,
}

func returnsRows(stmt string) bool {
	rest := leadingCommentRe.ReplaceAllString(stmt, "")
	w := strings.ToLower(firstWordRe.FindString(rest))
	return rowKeywords[w] || returningRe.MatchString(rest)
}

// CancelQuery aborts a running query.
func (s *Service) CancelQuery(queryID string) {
	s.mu.Lock()
	cancel := s.inflight[queryID]
	s.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

// RunQuery executes one SQL statement. Read-only connections run it inside a read-only
// transaction that is always rolled back.
func (s *Service) RunQuery(id, queryID, statement string, maxRows int) (*QueryResult, error) {
	statement = strings.TrimSpace(statement)
	statement = strings.TrimSpace(strings.TrimSuffix(statement, ";"))
	if statement == "" {
		return nil, errors.New("nothing to run")
	}
	if maxRows <= 0 {
		maxRows = defaultMaxRows
	}
	maxRows = min(maxRows, hardMaxRows)
	db, c, err := s.pool(id)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), queryTimeout)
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

	type queryer interface {
		QueryContext(context.Context, string, ...any) (*sql.Rows, error)
		ExecContext(context.Context, string, ...any) (sql.Result, error)
	}
	var q queryer = db
	if c.ReadOnly && c.Driver != "sqlite" {
		tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
		if err != nil {
			return nil, err
		}
		defer func() { _ = tx.Rollback() }()
		q = tx
	}

	start := time.Now()
	res := &QueryResult{Columns: []string{}, ColumnTypes: []string{}, Rows: [][]*string{}, RowsAffected: -1, ReadOnly: c.ReadOnly}
	if !returnsRows(statement) {
		r, err := q.ExecContext(ctx, statement)
		if err != nil {
			return nil, queryError(ctx, err)
		}
		res.Kind = "exec"
		if n, err := r.RowsAffected(); err == nil {
			res.RowsAffected = n
		}
		res.DurationMs = time.Since(start).Milliseconds()
		return res, nil
	}

	rows, err := q.QueryContext(ctx, statement)
	if err != nil {
		return nil, queryError(ctx, err)
	}
	defer rows.Close()
	cols, err := rows.Columns()
	if err != nil {
		return nil, err
	}
	res.Kind = "rows"
	res.Columns = cols
	if types, err := rows.ColumnTypes(); err == nil {
		for _, t := range types {
			res.ColumnTypes = append(res.ColumnTypes, strings.ToLower(t.DatabaseTypeName()))
		}
	}
	vals := make([]any, len(cols))
	ptrs := make([]any, len(cols))
	for i := range vals {
		ptrs[i] = &vals[i]
	}
	for rows.Next() {
		if len(res.Rows) >= maxRows {
			res.Truncated = true
			break
		}
		if err := rows.Scan(ptrs...); err != nil {
			return nil, err
		}
		row := make([]*string, len(cols))
		for i, v := range vals {
			row[i] = formatValue(v)
		}
		res.Rows = append(res.Rows, row)
	}
	if err := rows.Err(); err != nil {
		return nil, queryError(ctx, err)
	}
	res.DurationMs = time.Since(start).Milliseconds()
	return res, nil
}

func queryError(ctx context.Context, err error) error {
	if errors.Is(ctx.Err(), context.Canceled) {
		return errors.New("query cancelled")
	}
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return fmt.Errorf("query timed out after %s", queryTimeout)
	}
	return err
}

func formatValue(v any) *string {
	var s string
	switch t := v.(type) {
	case nil:
		return nil
	case []byte:
		if utf8.Valid(t) {
			s = string(t)
		} else {
			b := t
			suffix := ""
			if len(b) > 64 {
				b, suffix = b[:64], "…"
			}
			s = fmt.Sprintf("0x%s%s (%d bytes)", hex.EncodeToString(b), suffix, len(t))
		}
	case time.Time:
		s = t.Format(time.RFC3339Nano)
	case string:
		s = t
	default:
		s = fmt.Sprint(t)
	}
	if utf8.RuneCountInString(s) > maxCellChars {
		r := []rune(s)
		s = string(r[:maxCellChars]) + "…"
	}
	return &s
}
