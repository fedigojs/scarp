package database

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/go-sql-driver/mysql"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
	sqlite "modernc.org/sqlite"
)

const (
	defaultConnectTimeout = 10 * time.Second
	defaultQueryTimeout   = 5 * time.Minute
)

func connectTimeoutOf(c Connection) time.Duration {
	if c.ConnectTimeout > 0 {
		return time.Duration(c.ConnectTimeout) * time.Second
	}
	return defaultConnectTimeout
}

func queryTimeoutOf(c Connection) time.Duration {
	if c.QueryTimeout > 0 {
		return time.Duration(c.QueryTimeout) * time.Second
	}
	return defaultQueryTimeout
}

// secrets a connection needs at open time.
type openSecrets struct {
	password  string
	sshSecret string
}

// handle is an open connection pool plus the SSH tunnel under it.
type handle struct {
	db     *sql.DB
	tunnel *sshTunnel
}

func (h *handle) Close() {
	if h == nil {
		return
	}
	if h.db != nil {
		_ = h.db.Close()
	}
	if h.tunnel != nil {
		h.tunnel.Close()
	}
}

func expandHome(p string) string {
	if p == "~" || strings.HasPrefix(p, "~/") {
		if h, err := os.UserHomeDir(); err == nil {
			return filepath.Join(h, strings.TrimPrefix(p, "~"))
		}
	}
	return p
}

// openHandle builds the pool for c. Nothing is dialed yet; the first ping connects.
func openHandle(c Connection, sec openSecrets, keys *hostKeys) (*handle, error) {
	h := &handle{}
	if c.SSH.Enabled && c.Driver != "sqlite" {
		h.tunnel = newSSHTunnel(resolveSSH(c.SSH, sec.sshSecret), keys, connectTimeoutOf(c))
	}
	connector, err := buildConnector(c, sec.password, h.tunnel)
	if err != nil {
		h.Close()
		return nil, err
	}
	if stmts := splitSQL(c.StartupSQL); len(stmts) > 0 {
		connector = startupConnector{Connector: connector, stmts: stmts}
	}
	h.db = sql.OpenDB(connector)
	h.db.SetMaxOpenConns(4)
	h.db.SetMaxIdleConns(2)
	h.db.SetConnMaxIdleTime(5 * time.Minute)
	return h, nil
}

func buildConnector(c Connection, password string, tunnel *sshTunnel) (driver.Connector, error) {
	switch c.Driver {
	case "postgres":
		cfg, err := pgx.ParseConfig(postgresURL(c, password))
		if err != nil {
			return nil, fmt.Errorf("connection settings: %w", err)
		}
		if tunnel != nil {
			cfg.DialFunc = tunnel.DialContext
			// Resolve names on the SSH host: the database is often only known there.
			cfg.LookupFunc = func(_ context.Context, host string) ([]string, error) { return []string{host}, nil }
		}
		if c.DefaultSchema != "" {
			cfg.RuntimeParams["search_path"] = c.DefaultSchema
		}
		return stdlib.GetConnector(*cfg), nil
	case "mysql":
		cfg, err := mysqlConfig(c, password)
		if err != nil {
			return nil, err
		}
		if tunnel != nil {
			cfg.DialFunc = tunnel.DialContext
		}
		return mysql.NewConnector(cfg)
	case "sqlite":
		dsn, err := sqliteDSN(c)
		if err != nil {
			return nil, err
		}
		return dsnConnector{drv: &sqlite.Driver{}, dsn: dsn}, nil
	}
	return nil, fmt.Errorf("unsupported driver %q", c.Driver)
}

func postgresURL(c Connection, password string) string {
	u := &url.URL{Scheme: "postgres", Host: net.JoinHostPort(c.Host, strconv.Itoa(c.Port)), Path: "/" + c.Database}
	if password != "" {
		u.User = url.UserPassword(c.User, password)
	} else if c.User != "" {
		u.User = url.User(c.User)
	}
	q := url.Values{}
	q.Set("sslmode", c.SSLMode)
	for k, v := range map[string]string{"sslrootcert": c.SSLRootCert, "sslcert": c.SSLCert, "sslkey": c.SSLKey} {
		if v != "" {
			q.Set(k, expandHome(v))
		}
	}
	q.Set("connect_timeout", strconv.Itoa(int(connectTimeoutOf(c).Seconds())))
	q.Set("application_name", "Scarp")
	for _, p := range c.Params {
		q.Set(p.Key, p.Value)
	}
	u.RawQuery = q.Encode()
	return u.String()
}

func mysqlConfig(c Connection, password string) (*mysql.Config, error) {
	cfg := mysql.NewConfig()
	cfg.User = c.User
	cfg.Passwd = password
	cfg.Net = "tcp"
	cfg.Addr = net.JoinHostPort(c.Host, strconv.Itoa(c.Port))
	cfg.DBName = c.Database
	cfg.ParseTime = true
	// Rows affected = rows matched, not rows changed: saving a grid cell with the value it
	// already has must not look like "the row was not found".
	cfg.ClientFoundRows = true
	cfg.Timeout = connectTimeoutOf(c)
	if len(c.Params) > 0 {
		// Let the driver parse extra parameters exactly as it would from a DSN.
		q := url.Values{}
		for _, p := range c.Params {
			q.Set(p.Key, p.Value)
		}
		dsn := cfg.FormatDSN()
		sep := "?"
		if strings.Contains(dsn, "?") {
			sep = "&"
		}
		parsed, err := mysql.ParseDSN(dsn + sep + q.Encode())
		if err != nil {
			return nil, fmt.Errorf("driver parameters: %w", err)
		}
		cfg = parsed
	}
	tlsCfg, name, err := mysqlTLS(c)
	if err != nil {
		return nil, err
	}
	cfg.TLS = tlsCfg
	cfg.TLSConfig = name
	cfg.AllowFallbackToPlaintext = c.SSLMode == "preferred"
	return cfg, nil
}

// mysqlTLS maps the libmysql-style ssl-mode to the go-sql-driver TLS settings.
func mysqlTLS(c Connection) (*tls.Config, string, error) {
	switch c.SSLMode {
	case "disabled":
		return nil, "false", nil
	case "preferred":
		if c.SSLRootCert == "" && c.SSLCert == "" {
			return nil, "preferred", nil
		}
	}
	cfg := &tls.Config{MinVersion: tls.VersionTLS12}
	if c.SSLCert != "" || c.SSLKey != "" {
		if c.SSLCert == "" || c.SSLKey == "" {
			return nil, "", errors.New("a client certificate needs both the certificate and the key file")
		}
		pair, err := tls.LoadX509KeyPair(expandHome(c.SSLCert), expandHome(c.SSLKey))
		if err != nil {
			return nil, "", fmt.Errorf("client certificate: %w", err)
		}
		cfg.Certificates = []tls.Certificate{pair}
	}
	var roots *x509.CertPool
	if c.SSLRootCert != "" {
		pem, err := os.ReadFile(expandHome(c.SSLRootCert))
		if err != nil {
			return nil, "", fmt.Errorf("CA certificate: %w", err)
		}
		roots = x509.NewCertPool()
		if !roots.AppendCertsFromPEM(pem) {
			return nil, "", errors.New("CA certificate: no PEM certificates found in the file")
		}
	}
	cfg.RootCAs = roots
	switch c.SSLMode {
	case "preferred", "required":
		cfg.InsecureSkipVerify = true //nolint:gosec // these modes encrypt without verifying, by definition (libmysql semantics)
	case "verify-ca":
		// Check the chain, not the host name: VerifyConnection below does the CA check.
		cfg.InsecureSkipVerify = true //nolint:gosec // replaced by VerifyConnection
		cfg.VerifyConnection = func(cs tls.ConnectionState) error {
			if len(cs.PeerCertificates) == 0 {
				return errors.New("the server sent no certificate")
			}
			opts := x509.VerifyOptions{Roots: roots, Intermediates: x509.NewCertPool()}
			for _, ic := range cs.PeerCertificates[1:] {
				opts.Intermediates.AddCert(ic)
			}
			_, err := cs.PeerCertificates[0].Verify(opts)
			return err
		}
	case "verify-identity":
		cfg.ServerName = c.Host
	}
	return cfg, "", nil
}

func sqliteDSN(c Connection) (string, error) {
	p := expandHome(c.File)
	if !filepath.IsAbs(p) {
		return "", errors.New("the SQLite file path must be absolute")
	}
	if _, err := os.Stat(p); err != nil {
		return "", fmt.Errorf("SQLite file: %w", err)
	}
	q := url.Values{}
	q.Add("_pragma", "busy_timeout(5000)")
	q.Add("_pragma", "foreign_keys(1)")
	if c.ReadOnly {
		q.Set("mode", "ro")
		q.Add("_pragma", "query_only(1)")
	}
	for _, p := range c.Params {
		q.Add(p.Key, p.Value)
	}
	return "file:" + (&url.URL{Path: p}).EscapedPath() + "?" + q.Encode(), nil
}

type dsnConnector struct {
	drv driver.Driver
	dsn string
}

func (d dsnConnector) Connect(context.Context) (driver.Conn, error) { return d.drv.Open(d.dsn) }
func (d dsnConnector) Driver() driver.Driver                        { return d.drv }

// startupConnector runs the connection's startup SQL on every new session.
type startupConnector struct {
	driver.Connector
	stmts []string
}

func (s startupConnector) Connect(ctx context.Context) (driver.Conn, error) {
	conn, err := s.Connector.Connect(ctx)
	if err != nil {
		return nil, err
	}
	for _, stmt := range s.stmts {
		if err := execRaw(ctx, conn, stmt); err != nil {
			_ = conn.Close()
			return nil, fmt.Errorf("startup SQL %q: %w", shorten(stmt, 60), err)
		}
	}
	return conn, nil
}

func execRaw(ctx context.Context, conn driver.Conn, stmt string) error {
	if ex, ok := conn.(driver.ExecerContext); ok {
		_, err := ex.ExecContext(ctx, stmt, nil)
		if !errors.Is(err, driver.ErrSkip) {
			return err
		}
	}
	st, err := conn.Prepare(stmt)
	if err != nil {
		return err
	}
	defer st.Close()
	//nolint:staticcheck // driver.Stmt.Exec is the fallback when ExecerContext is missing.
	_, err = st.Exec(nil)
	return err
}

func shorten(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}

// splitSQL splits a script into statements, keeping quoted text, comments and Postgres
// dollar-quoted bodies intact.
func splitSQL(script string) []string {
	var out []string
	start := 0
	n := len(script)
	for i := 0; i < n; i++ {
		switch ch := script[i]; {
		case ch == '\'' || ch == '"' || ch == '`':
			for i++; i < n; i++ {
				if script[i] == ch {
					if i+1 < n && script[i+1] == ch {
						i++
						continue
					}
					break
				}
				if script[i] == '\\' && ch != '"' {
					i++
				}
			}
		case ch == '-' && i+1 < n && script[i+1] == '-':
			for i < n && script[i] != '\n' {
				i++
			}
		case ch == '#' && (i == 0 || script[i-1] == '\n' || script[i-1] == ' '):
			for i < n && script[i] != '\n' {
				i++
			}
		case ch == '/' && i+1 < n && script[i+1] == '*':
			if end := strings.Index(script[i+2:], "*/"); end >= 0 {
				i += end + 3
			} else {
				i = n
			}
		case ch == '$':
			j := i + 1
			for j < n && (script[j] == '_' || script[j] >= 'a' && script[j] <= 'z' || script[j] >= 'A' && script[j] <= 'Z' || script[j] >= '0' && script[j] <= '9') {
				j++
			}
			if j < n && script[j] == '$' {
				tag := script[i : j+1]
				if end := strings.Index(script[j+1:], tag); end >= 0 {
					i = j + end + len(tag)
				} else {
					i = n
				}
			}
		case ch == ';':
			if s := strings.TrimSpace(script[start:i]); s != "" && !onlyComments(s) {
				out = append(out, s)
			}
			start = i + 1
		}
	}
	if start < n {
		if s := strings.TrimSpace(script[start:]); s != "" && !onlyComments(s) {
			out = append(out, s)
		}
	}
	return out
}

func onlyComments(s string) bool {
	return strings.TrimSpace(leadingCommentRe.ReplaceAllString(s, "")) == ""
}
