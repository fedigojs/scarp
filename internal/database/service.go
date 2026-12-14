package database

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"encoding/hex"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

const (
	defaultMaxRows  = 500
	hardMaxRows     = 10000
	maxCellChars    = 10000
	maxSchemaTables = 3000
)

// ErrPasswordRequired is returned for "ask every time" connections until the user has typed
// the password in this app session (see Unlock).
var ErrPasswordRequired = errors.New("password required")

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
	// Clipped lists cells (row*len(columns)+column) shown shortened or as hex: they must
	// not be edited, since writing them back would lose data.
	Clipped []int `json:"clipped"`
}

// TestStep is one stage of a connection test.
type TestStep struct {
	Name   string `json:"name"` // "SSH" | "Database"
	OK     bool   `json:"ok"`
	Detail string `json:"detail"`
	Ms     int64  `json:"ms"`
}

// TestResult is what Test Connection reports.
type TestResult struct {
	OK            bool       `json:"ok"`
	Steps         []TestStep `json:"steps"`
	ServerVersion string     `json:"serverVersion"`
	LatencyMs     int64      `json:"latencyMs"` // round trip of SELECT 1
	Encryption    string     `json:"encryption"`
	Error         string     `json:"error"`
	Hint          string     `json:"hint"`
}

// Service is exposed to the frontend as DatabaseService.
type Service struct {
	store    store
	mu       sync.Mutex
	pools    map[string]*handle
	inflight map[string]context.CancelFunc
	sessions map[string]*session
	// asked keeps passwords of "ask every time" connections for this app session only.
	asked map[string]string
	// keysDir is where Scarp's own known_hosts lives; "" = the config dir.
	keysDir string
}

// NewService creates the database tool service.
func NewService() *Service {
	return &Service{
		pools:    map[string]*handle{},
		inflight: map[string]context.CancelFunc{},
		sessions: map[string]*session{},
		asked:    map[string]string{},
	}
}

func (s *Service) hostKeys() *hostKeys {
	dir := s.keysDir
	if dir == "" {
		dir, _ = s.store.base()
	}
	return newHostKeys(dir)
}

// ---- connections ----

// ListConnections returns saved connections (secrets are never included).
func (s *Service) ListConnections() ([]Connection, error) {
	s.store.mu.Lock()
	defer s.store.mu.Unlock()
	return s.store.load()
}

func findConn(conns []Connection, id string) int {
	for i := range conns {
		if conns[i].ID == id {
			return i
		}
	}
	return -1
}

// SaveConnection creates or updates a connection and returns it.
func (s *Service) SaveConnection(in SaveConnectionInput) (*Connection, error) {
	c := in.Connection
	if err := normalize(&c); err != nil {
		return nil, err
	}
	s.store.mu.Lock()
	defer s.store.mu.Unlock()
	conns, err := s.store.load()
	if err != nil {
		return nil, err
	}
	var prev Connection
	if c.ID == "" {
		c.ID = newID()
		conns = append(conns, c)
	} else {
		i := findConn(conns, c.ID)
		if i < 0 {
			return nil, fmt.Errorf("connection %s not found", c.ID)
		}
		prev = conns[i]
	}
	sec := s.store.secrets()

	// Database password.
	switch {
	case c.PasswordMode != PasswordSave:
		if err := sec.Delete(secretKeyDB(c.ID)); err != nil {
			return nil, err
		}
		c.HasPassword = false
	case in.KeepPassword && prev.HasPassword:
		c.HasPassword = true
	case in.Password == "":
		if err := sec.Delete(secretKeyDB(c.ID)); err != nil {
			return nil, err
		}
		c.HasPassword = false
	default:
		if err := sec.Set(secretKeyDB(c.ID), in.Password); err != nil {
			return nil, fmt.Errorf("saving the password: %w", err)
		}
		c.HasPassword = true
	}

	// SSH password or key passphrase.
	needsSSHSecret := c.SSH.Enabled && (c.SSH.Auth == SSHAuthPassword || c.SSH.Auth == SSHAuthKey)
	switch {
	case !needsSSHSecret:
		if err := sec.Delete(secretKeySSH(c.ID)); err != nil {
			return nil, err
		}
		c.SSH.HasSecret = false
	case in.KeepSSHSecret && prev.SSH.HasSecret:
		c.SSH.HasSecret = true
	case in.SSHSecret == "":
		if err := sec.Delete(secretKeySSH(c.ID)); err != nil {
			return nil, err
		}
		c.SSH.HasSecret = false
	default:
		if err := sec.Set(secretKeySSH(c.ID), in.SSHSecret); err != nil {
			return nil, fmt.Errorf("saving the SSH secret: %w", err)
		}
		c.SSH.HasSecret = true
	}

	conns[findConn(conns, c.ID)] = c
	if err := s.store.save(conns); err != nil {
		return nil, err
	}
	s.closePool(c.ID)
	s.mu.Lock()
	delete(s.asked, c.ID)
	s.mu.Unlock()
	return &c, nil
}

// DuplicateConnection copies a connection, with its saved secrets, and returns the copy.
func (s *Service) DuplicateConnection(id string) (*Connection, error) {
	s.store.mu.Lock()
	defer s.store.mu.Unlock()
	conns, err := s.store.load()
	if err != nil {
		return nil, err
	}
	i := findConn(conns, id)
	if i < 0 {
		return nil, fmt.Errorf("connection %s not found", id)
	}
	c := conns[i]
	c.ID = newID()
	c.Name += " copy"
	c.Params = append([]Param(nil), c.Params...)
	sec := s.store.secrets()
	for _, key := range [][2]string{{secretKeyDB(id), secretKeyDB(c.ID)}, {secretKeySSH(id), secretKeySSH(c.ID)}} {
		if v, ok, err := sec.Get(key[0]); err == nil && ok {
			if err := sec.Set(key[1], v); err != nil {
				return nil, err
			}
		}
	}
	conns = append(conns[:i+1], append([]Connection{c}, conns[i+1:]...)...)
	if err := s.store.save(conns); err != nil {
		return nil, err
	}
	return &c, nil
}

// MoveConnection puts a connection into a group ("" = no group).
func (s *Service) MoveConnection(id, group string) error {
	s.store.mu.Lock()
	defer s.store.mu.Unlock()
	conns, err := s.store.load()
	if err != nil {
		return err
	}
	i := findConn(conns, id)
	if i < 0 {
		return fmt.Errorf("connection %s not found", id)
	}
	conns[i].Group = strings.TrimSpace(group)
	return s.store.save(conns)
}

// DeleteConnection removes a connection and its secrets.
func (s *Service) DeleteConnection(id string) error {
	s.store.mu.Lock()
	defer s.store.mu.Unlock()
	conns, err := s.store.load()
	if err != nil {
		return err
	}
	// Passwords first: if one can't be removed, keep the connection so the user can retry
	// instead of leaving an orphaned password behind.
	sec := s.store.secrets()
	if err := sec.Delete(secretKeyDB(id)); err != nil {
		return err
	}
	if err := sec.Delete(secretKeySSH(id)); err != nil {
		return err
	}
	out := conns[:0]
	for _, c := range conns {
		if c.ID != id {
			out = append(out, c)
		}
	}
	s.closePool(id)
	s.mu.Lock()
	delete(s.asked, id)
	s.mu.Unlock()
	return s.store.save(out)
}

// secretsFor collects the secrets of a saved connection. dbPassword overrides the saved one
// when typed into the dialog.
func (s *Service) secretsFor(c Connection, in *SaveConnectionInput) (openSecrets, error) {
	var out openSecrets
	sec := s.store.secrets()
	switch c.PasswordMode {
	case PasswordSave:
		if in != nil && !in.KeepPassword {
			out.password = in.Password
		} else if c.ID != "" {
			v, _, err := sec.Get(secretKeyDB(c.ID))
			if err != nil {
				return out, err
			}
			out.password = v
		}
	case PasswordAsk:
		if in != nil && in.Password != "" {
			out.password = in.Password
		} else {
			s.mu.Lock()
			v, ok := s.asked[c.ID]
			s.mu.Unlock()
			if !ok {
				return out, ErrPasswordRequired
			}
			out.password = v
		}
	}
	if c.SSH.Enabled {
		if in != nil && !in.KeepSSHSecret {
			out.sshSecret = in.SSHSecret
		} else if c.ID != "" {
			v, _, err := sec.Get(secretKeySSH(c.ID))
			if err != nil {
				return out, err
			}
			out.sshSecret = v
		}
	}
	return out, nil
}

// TestConnection connects with the dialog's values and reports each step: the SSH tunnel,
// the database login, server version, round trip time and whether the link is encrypted.
func (s *Service) TestConnection(in SaveConnectionInput) (*TestResult, error) {
	c := in.Connection
	if err := normalize(&c); err != nil {
		return nil, err
	}
	res := &TestResult{Steps: []TestStep{}}
	fail := func(step string, start time.Time, err error) (*TestResult, error) {
		msg := friendlyError(err).Error()
		res.Steps = append(res.Steps, TestStep{Name: step, Detail: msg, Ms: time.Since(start).Milliseconds()})
		res.Error = msg
		res.Hint = hintFor(err, c)
		return res, nil
	}
	if c.ID != "" {
		// Editing: use the saved connection's id for its secrets.
		s.store.mu.Lock()
		conns, err := s.store.load()
		s.store.mu.Unlock()
		if err != nil {
			return nil, err
		}
		if findConn(conns, c.ID) < 0 {
			c.ID = ""
		}
	}
	if c.PasswordMode == PasswordAsk && in.Password == "" {
		in.KeepPassword = true
	}
	sec, err := s.secretsFor(c, &in)
	if errors.Is(err, ErrPasswordRequired) {
		sec.password, err = "", nil
		if c.ID != "" {
			// Ask-every-time without a typed password: try the one given this session.
			s.mu.Lock()
			sec.password = s.asked[c.ID]
			s.mu.Unlock()
		}
	}
	if err != nil {
		return nil, err
	}
	keys := s.hostKeys()
	h, err := openHandle(c, sec, keys)
	if err != nil {
		return fail("Database", time.Now(), err)
	}
	defer h.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 2*connectTimeoutOf(c))
	defer cancel()

	if h.tunnel != nil {
		start := time.Now()
		if _, err := h.tunnel.get(ctx); err != nil {
			return fail("SSH", start, err)
		}
		t := h.tunnel.target
		detail := fmt.Sprintf("%s@%s", t.user, t.addr())
		if keys.added != "" {
			detail += " · new host key trusted: " + keys.added
		}
		res.Steps = append(res.Steps, TestStep{Name: "SSH", OK: true, Detail: detail, Ms: time.Since(start).Milliseconds()})
	}
	start := time.Now()
	if err := h.db.PingContext(ctx); err != nil {
		return fail("Database", start, err)
	}
	connectMs := time.Since(start).Milliseconds()
	res.ServerVersion = serverVersion(ctx, h.db, c.Driver)
	res.LatencyMs = roundTrip(ctx, h.db)
	res.Encryption = encryption(ctx, h.db, c)
	res.Steps = append(res.Steps, TestStep{Name: "Database", OK: true, Detail: res.ServerVersion, Ms: connectMs})
	res.OK = true
	return res, nil
}

func roundTrip(ctx context.Context, db *sql.DB) int64 {
	best := int64(-1)
	for range 3 {
		start := time.Now()
		var one int
		if err := db.QueryRowContext(ctx, "SELECT 1").Scan(&one); err != nil {
			return best
		}
		if ms := time.Since(start).Microseconds(); best < 0 || ms < best {
			best = ms
		}
	}
	return (best + 500) / 1000
}

func encryption(ctx context.Context, db *sql.DB, c Connection) string {
	switch c.Driver {
	case "sqlite":
		return "Local file"
	case "postgres":
		var ssl bool
		var version, cipher sql.NullString
		err := db.QueryRowContext(ctx, `SELECT ssl, version, cipher FROM pg_stat_ssl WHERE pid = pg_backend_pid()`).Scan(&ssl, &version, &cipher)
		if err != nil {
			return ""
		}
		if !ssl {
			return "Not encrypted"
		}
		return strings.TrimSpace(version.String + " " + cipher.String)
	case "mysql":
		var name, version string
		if err := db.QueryRowContext(ctx, `SHOW SESSION STATUS LIKE 'Ssl_version'`).Scan(&name, &version); err != nil {
			return ""
		}
		if version == "" {
			return "Not encrypted"
		}
		var cipher string
		_ = db.QueryRowContext(ctx, `SHOW SESSION STATUS LIKE 'Ssl_cipher'`).Scan(&name, &cipher)
		return strings.TrimSpace(version + " " + cipher)
	}
	return ""
}

// Unlock checks the password of an "ask every time" connection and keeps it in memory until
// Scarp quits or the connection is disconnected.
func (s *Service) Unlock(id, password string) error {
	s.store.mu.Lock()
	conns, err := s.store.load()
	s.store.mu.Unlock()
	if err != nil {
		return err
	}
	i := findConn(conns, id)
	if i < 0 {
		return fmt.Errorf("connection %s not found", id)
	}
	c := conns[i]
	sec, err := s.secretsFor(c, &SaveConnectionInput{Password: password, KeepPassword: true, KeepSSHSecret: true})
	if err != nil && !errors.Is(err, ErrPasswordRequired) {
		return err
	}
	sec.password = password
	h, err := s.connect(c, sec)
	if err != nil {
		return err
	}
	s.mu.Lock()
	s.asked[id] = password
	old := s.pools[poolKey(id, "")]
	s.pools[poolKey(id, "")] = h
	s.mu.Unlock()
	old.Close()
	return nil
}

// CloseAll closes every open connection pool (app shutdown).
func (s *Service) CloseAll() {
	s.mu.Lock()
	pools := s.pools
	s.pools = map[string]*handle{}
	cancels := s.inflight
	s.inflight = map[string]context.CancelFunc{}
	s.asked = map[string]string{}
	sessions := s.sessions
	s.sessions = map[string]*session{}
	s.mu.Unlock()
	for _, ss := range sessions {
		ss.mu.Lock()
		ss.drop()
		ss.mu.Unlock()
	}
	for _, cancel := range cancels {
		cancel()
	}
	for _, h := range pools {
		h.Close()
	}
}

// Disconnect closes the pooled connections of a saved connection and forgets an
// "ask every time" password.
func (s *Service) Disconnect(id string) {
	s.mu.Lock()
	delete(s.asked, id)
	s.mu.Unlock()
	s.closePool(id)
}

// Connected lists the ids of connections with an open pool.
func (s *Service) Connected() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	ids := map[string]bool{}
	for k := range maps.Keys(s.pools) {
		id, _, _ := strings.Cut(k, "\x00")
		ids[id] = true
	}
	return slices.Sorted(maps.Keys(ids))
}

// poolKey names the pool of one database of a connection ("" = the connection's own).
func poolKey(id, database string) string { return id + "\x00" + database }

// closePool closes every pool of a connection.
func (s *Service) closePool(id string) {
	s.closeSessionsOn(id, "\x00")
	s.mu.Lock()
	var closing []*handle
	for k, h := range s.pools {
		if strings.HasPrefix(k, id+"\x00") {
			closing = append(closing, h)
			delete(s.pools, k)
		}
	}
	s.mu.Unlock()
	for _, h := range closing {
		h.Close()
	}
}

func (s *Service) connect(c Connection, sec openSecrets) (*handle, error) {
	h, err := openHandle(c, sec, s.hostKeys())
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*connectTimeoutOf(c))
	defer cancel()
	if err := h.db.PingContext(ctx); err != nil {
		h.Close()
		return nil, friendlyError(err)
	}
	return h, nil
}

func (s *Service) pool(id string) (*sql.DB, Connection, error) { return s.poolFor(id, "") }

// poolFor returns the pool for one database of a connection. Postgres needs a separate
// session per database; MySQL gets one too so DATABASE() and unqualified names follow it.
func (s *Service) poolFor(id, database string) (*sql.DB, Connection, error) {
	s.store.mu.Lock()
	conns, err := s.store.load()
	s.store.mu.Unlock()
	if err != nil {
		return nil, Connection{}, err
	}
	i := findConn(conns, id)
	if i < 0 {
		return nil, Connection{}, fmt.Errorf("connection %s not found", id)
	}
	c := conns[i]
	if c.Driver == "sqlite" || database == c.Database {
		database = ""
	}
	key := poolKey(id, database)
	s.mu.Lock()
	h := s.pools[key]
	s.mu.Unlock()
	if h != nil {
		return h.db, c, nil
	}
	sec, err := s.secretsFor(c, nil)
	if err != nil {
		return nil, c, err
	}
	target := c
	if database != "" {
		target.Database = database
	}
	h, err = s.connect(target, sec)
	if err != nil {
		return nil, c, err
	}
	s.mu.Lock()
	if existing := s.pools[key]; existing != nil {
		s.mu.Unlock()
		h.Close()
		return existing.db, c, nil
	}
	s.pools[key] = h
	s.mu.Unlock()
	return h.db, c, nil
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
	if driver == "mysql" && !strings.Contains(strings.ToLower(v), "maria") {
		v = "MySQL " + v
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

// hintFor suggests what to change after a failed connection test.
func hintFor(err error, c Connection) string {
	msg := strings.ToLower(err.Error())
	has := func(subs ...string) bool {
		for _, s := range subs {
			if strings.Contains(msg, s) {
				return true
			}
		}
		return false
	}
	switch {
	case has("host key") && has("changed"):
		return "The SSH server's identity changed. Check with the server's administrator before trusting it."
	case has("ssh-agent"):
		return "Start ssh-agent and add your key (ssh-add), or switch SSH authentication to a key file."
	case has("unable to authenticate", "ssh: handshake failed"):
		return "SSH login failed. Check the SSH user and the key, passphrase or password on the SSH tab."
	case has("passphrase"):
		return "Enter the key passphrase on the SSH tab."
	case has("ssh "):
		if has("connection refused", "timeout", "i/o timeout", "no route") {
			return "The SSH server is not reachable. Check the SSH host and port, and your VPN."
		}
	case has("password authentication failed", "access denied for user", "authentication failed", "password required"):
		return "Check the user name and password."
	case has("no pg_hba.conf entry"):
		if c.SSLMode == "disable" {
			return "The server refuses this client. It may require SSL: set SSL mode to require on the SSL tab."
		}
		return "The server's pg_hba.conf does not allow this user, database or address."
	case has("database") && has("does not exist", "unknown database"):
		return "Check the database name."
	case has("x509", "certificate", "tls: "):
		return "The server certificate was not accepted. Set the CA certificate on the SSL tab, or use a less strict SSL mode."
	case has("server does not support ssl", "ssl is not enabled", "server refused tls"):
		return "The server has no SSL. Set SSL mode to prefer or disable."
	case has("connection refused"):
		return "Nothing listens on this host and port. Is the server running? If it is only reachable from a bastion, use the SSH tab."
	case has("no such host", "unknown host"):
		return "Check the host name. If it only resolves inside a private network, use an SSH tunnel."
	case has("timeout", "deadline exceeded", "timed out"):
		return "The server did not answer in time. Check the host, port, firewall or VPN, or raise the connect timeout on the Advanced tab."
	case has("startup sql"):
		return "Fix the startup SQL on the Advanced tab."
	}
	return ""
}

// ---- schema ----

// GetSchema lists tables and views with their columns.
func (s *Service) GetSchema(id string) ([]SchemaTable, error) { return s.GetSchemaIn(id, "") }

// GetSchemaIn lists tables and views with their columns in one database of a connection
// ("" = the connection's own); the console's autocomplete uses it.
func (s *Service) GetSchemaIn(id, database string) ([]SchemaTable, error) {
	db, c, err := s.poolFor(id, database)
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
		if c.Database == "" && database == "" {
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

// QueryTarget says where a console statement runs: a database of the connection ("" = its
// own) and, for Postgres, a schema put first on search_path ("" = unchanged).
type QueryTarget struct {
	Database string `json:"database"`
	Schema   string `json:"schema"`
}

// RunQuery executes one SQL statement. Read-only connections run it inside a read-only
// transaction that is always rolled back.
func (s *Service) RunQuery(id, queryID, statement string, maxRows int) (*QueryResult, error) {
	return s.RunQueryIn(id, QueryTarget{}, queryID, statement, maxRows)
}

// RunQueryIn executes one SQL statement in the given database and schema.
func (s *Service) RunQueryIn(id string, target QueryTarget, queryID, statement string, maxRows int) (*QueryResult, error) {
	statement = strings.TrimSpace(statement)
	statement = strings.TrimSpace(strings.TrimSuffix(statement, ";"))
	if statement == "" {
		return nil, errors.New("nothing to run")
	}
	if maxRows <= 0 {
		maxRows = defaultMaxRows
	}
	maxRows = min(maxRows, hardMaxRows)
	db, c, err := s.poolFor(id, target.Database)
	if err != nil {
		return nil, err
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
	var res *QueryResult
	err = withSession(ctx, db, c, target.Schema, func(q queryer) error {
		var err error
		res, err = runStatement(ctx, q, statement, maxRows, c.ReadOnly)
		return err
	})
	if err != nil {
		return nil, queryError(ctx, err, queryTimeoutOf(c))
	}
	return res, nil
}

type queryer interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	ExecContext(context.Context, string, ...any) (sql.Result, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

// withSession runs fn on one pooled session: with the schema first on search_path (Postgres)
// and inside a read-only transaction that is rolled back for read-only connections.
func withSession(ctx context.Context, db *sql.DB, c Connection, schema string, fn func(queryer) error) error {
	conn, err := db.Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()
	if schema != "" && c.Driver == "postgres" {
		if _, err := conn.ExecContext(ctx, "SET search_path TO "+quotePG(schema)+", public"); err != nil {
			return err
		}
		defer func() {
			// Back to the session default before the connection returns to the pool.
			if _, err := conn.ExecContext(context.WithoutCancel(ctx), "RESET search_path"); err != nil {
				_ = conn.Raw(func(any) error { return driver.ErrBadConn })
			}
		}()
	}
	if c.ReadOnly && c.Driver != "sqlite" {
		tx, err := conn.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
		if err != nil {
			return err
		}
		defer func() { _ = tx.Rollback() }()
		return fn(tx)
	}
	return fn(conn)
}

func runStatement(ctx context.Context, q queryer, statement string, maxRows int, readOnly bool) (*QueryResult, error) {
	start := time.Now()
	res := &QueryResult{Columns: []string{}, ColumnTypes: []string{}, Rows: [][]*string{}, RowsAffected: -1, ReadOnly: readOnly, Clipped: []int{}}
	if !returnsRows(statement) {
		r, err := q.ExecContext(ctx, statement)
		if err != nil {
			return nil, err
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
		return nil, err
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
			var clipped bool
			row[i], clipped = formatValue(v)
			if clipped {
				res.Clipped = append(res.Clipped, len(res.Rows)*len(cols)+i)
			}
		}
		res.Rows = append(res.Rows, row)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	res.DurationMs = time.Since(start).Milliseconds()
	return res, nil
}

func queryError(ctx context.Context, err error, timeout time.Duration) error {
	if errors.Is(ctx.Err(), context.Canceled) {
		return errors.New("query cancelled")
	}
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return fmt.Errorf("query timed out after %s (change the limit on the connection's Advanced tab)", timeout)
	}
	return err
}

// formatValue renders a scanned value as text; clipped is true when the text is not the
// whole value (binary shown as hex, or cut at maxCellChars).
func formatValue(v any) (out *string, clipped bool) {
	var s string
	switch t := v.(type) {
	case nil:
		return nil, false
	case []byte:
		if utf8.Valid(t) {
			s = string(t)
		} else {
			clipped = true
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
		clipped = true
	}
	return &s, clipped
}
