package database

import (
	"errors"
	"fmt"
	"net"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/go-sql-driver/mysql"
)

// ParsedConnection is a connection read from a URL. Password is what the URL carried.
type ParsedConnection struct {
	Connection
	Password string `json:"password"`
}

// ParseConnectionURL reads a connection URL into dialog fields. It understands
// postgres://, postgresql://, mysql://, mariadb://, sqlite:// and file: URLs, the same
// with a jdbc: prefix, and Go MySQL DSNs (user:pass@tcp(host:3306)/db).
func (s *Service) ParseConnectionURL(raw string) (*ParsedConnection, error) {
	return parseConnectionURL(raw)
}

func parseConnectionURL(raw string) (*ParsedConnection, error) {
	raw = strings.TrimSpace(raw)
	raw = strings.Trim(raw, `"'`)
	raw = strings.TrimPrefix(raw, "jdbc:")
	if raw == "" {
		return nil, errors.New("paste a connection URL")
	}
	if !strings.Contains(raw, "://") && !strings.HasPrefix(raw, "file:") {
		if strings.Contains(raw, "@tcp(") || strings.Contains(raw, "@unix(") || strings.HasPrefix(raw, "tcp(") {
			return parseMySQLDSN(raw)
		}
		return nil, errors.New("not a connection URL: expected something like postgres://user:password@host:5432/db")
	}
	u, err := url.Parse(raw)
	if err != nil {
		return nil, fmt.Errorf("invalid URL: %w", err)
	}
	out := &ParsedConnection{}
	c := &out.Connection
	switch strings.ToLower(u.Scheme) {
	case "postgres", "postgresql", "pgsql", "psql":
		c.Driver = "postgres"
	case "mysql", "mariadb", "mysqlx":
		c.Driver = "mysql"
	case "sqlite", "sqlite3", "file":
		c.Driver = "sqlite"
		p := u.Path
		if u.Opaque != "" {
			p = u.Opaque
		}
		if u.Host != "" && u.Host != "localhost" {
			p = u.Host + p // sqlite://relative/path: the host is the first path segment
		}
		c.File = p
		c.PasswordMode = PasswordNone
		c.ReadOnly = u.Query().Get("mode") == "ro"
		return out, nil
	default:
		return nil, fmt.Errorf("unsupported URL scheme %q", u.Scheme)
	}
	c.Host = u.Hostname()
	if p := u.Port(); p != "" {
		c.Port, _ = strconv.Atoi(p)
	}
	if strings.Contains(c.Host, ",") {
		c.Host = strings.SplitN(c.Host, ",", 2)[0]
	}
	if u.User != nil {
		c.User = u.User.Username()
		out.Password, _ = u.User.Password()
	}
	c.Database = strings.TrimPrefix(u.Path, "/")
	q := u.Query()
	for key, vals := range q {
		v := vals[len(vals)-1]
		switch strings.ToLower(key) {
		case "user", "username":
			c.User = v
		case "password":
			out.Password = v
		case "host":
			if c.Host == "" || strings.HasPrefix(v, "/") {
				c.Host = v
			}
		case "port":
			c.Port, _ = strconv.Atoi(v)
		case "dbname", "database":
			c.Database = v
		case "sslmode", "ssl-mode", "ssl_mode":
			c.SSLMode = strings.ToLower(strings.ReplaceAll(v, "_", "-"))
		case "ssl":
			if c.SSLMode == "" && (v == "true" || v == "1") {
				c.SSLMode = "require"
			}
		case "tls":
			c.SSLMode = legacyMySQLMode(v)
		case "sslrootcert", "ssl-ca", "sslca":
			c.SSLRootCert = v
		case "sslcert", "ssl-cert":
			c.SSLCert = v
		case "sslkey", "ssl-key":
			c.SSLKey = v
		case "search_path", "currentschema", "schema":
			c.DefaultSchema = v
		case "options":
			if sp, ok := strings.CutPrefix(v, "-csearch_path="); ok {
				c.DefaultSchema = sp
			} else {
				c.Params = append(c.Params, Param{Key: key, Value: v})
			}
		case "connect_timeout", "connecttimeout":
			c.ConnectTimeout, _ = strconv.Atoi(v)
		case "timeout":
			if d, err := parseSeconds(v); err == nil {
				c.ConnectTimeout = d
			}
		case "application_name", "applicationname", "parsetime":
		default:
			c.Params = append(c.Params, Param{Key: key, Value: v})
		}
	}
	if c.Driver == "postgres" && c.SSLMode == "" && q.Get("ssl") == "" {
		c.SSLMode = "prefer"
	}
	if c.Driver == "mysql" {
		c.SSLMode = legacyMySQLMode(c.SSLMode)
	}
	if out.Password != "" {
		c.PasswordMode = PasswordSave
	}
	sortParams(c.Params)
	return out, nil
}

func parseSeconds(v string) (int, error) {
	if n, err := strconv.Atoi(v); err == nil {
		return n, nil
	}
	d, err := time.ParseDuration(v)
	return int(d.Seconds()), err
}

func parseMySQLDSN(raw string) (*ParsedConnection, error) {
	cfg, err := mysql.ParseDSN(raw)
	if err != nil {
		return nil, fmt.Errorf("invalid MySQL DSN: %w", err)
	}
	out := &ParsedConnection{Password: cfg.Passwd}
	c := &out.Connection
	c.Driver = "mysql"
	c.User = cfg.User
	c.Database = cfg.DBName
	host, port, err := net.SplitHostPort(cfg.Addr)
	if err != nil {
		host = cfg.Addr
	}
	c.Host = host
	c.Port, _ = strconv.Atoi(port)
	c.SSLMode = legacyMySQLMode(cfg.TLSConfig)
	if cfg.Timeout > 0 {
		c.ConnectTimeout = int(cfg.Timeout.Seconds())
	}
	if _, query, ok := strings.Cut(raw, "?"); ok {
		q, _ := url.ParseQuery(query)
		for k, vals := range q {
			switch strings.ToLower(k) {
			case "tls", "timeout", "parsetime":
			default:
				c.Params = append(c.Params, Param{Key: k, Value: vals[len(vals)-1]})
			}
		}
	}
	sortParams(c.Params)
	return out, nil
}

// BuildConnectionURL renders the dialog fields as a URL. The password is only included when
// the caller passes the one typed in the dialog; saved passwords never leave the keychain.
func (s *Service) BuildConnectionURL(c Connection, password string) (string, error) {
	if err := normalize(&c); err != nil {
		return "", err
	}
	return buildConnectionURL(c, password), nil
}

func buildConnectionURL(c Connection, password string) string {
	if c.Driver == "sqlite" {
		return "sqlite://" + (&url.URL{Path: c.File}).EscapedPath()
	}
	u := &url.URL{Scheme: c.Driver, Host: net.JoinHostPort(c.Host, strconv.Itoa(c.Port)), Path: "/" + c.Database}
	if c.Driver == "postgres" {
		u.Scheme = "postgresql"
	}
	if password != "" {
		u.User = url.UserPassword(c.User, password)
	} else if c.User != "" {
		u.User = url.User(c.User)
	}
	q := url.Values{}
	if c.Driver == "postgres" && c.SSLMode != "prefer" {
		q.Set("sslmode", c.SSLMode)
	}
	if c.Driver == "mysql" && c.SSLMode != "preferred" {
		q.Set("ssl-mode", strings.ToUpper(strings.ReplaceAll(c.SSLMode, "-", "_")))
	}
	for k, v := range map[string]string{"sslrootcert": c.SSLRootCert, "sslcert": c.SSLCert, "sslkey": c.SSLKey} {
		if v != "" {
			q.Set(k, v)
		}
	}
	if c.ConnectTimeout > 0 {
		q.Set("connect_timeout", strconv.Itoa(c.ConnectTimeout))
	}
	if c.DefaultSchema != "" {
		q.Set("search_path", c.DefaultSchema)
	}
	for _, p := range c.Params {
		q.Set(p.Key, p.Value)
	}
	u.RawQuery = q.Encode()
	return u.String()
}

func sortParams(p []Param) { sort.Slice(p, func(i, j int) bool { return p[i].Key < p[j].Key }) }
