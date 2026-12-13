// Package database is Scarp's database tool: saved connections (PostgreSQL, MySQL/MariaDB,
// SQLite), a schema browser and a SQL console. Connections are per user, stored in
// <UserConfigDir>/scarp/db-connections.json. Passwords and SSH secrets live in the OS keychain
// (macOS Keychain, Windows Credential Manager, Secret Service); only when no keychain is
// available do they fall back to db-secrets.json (0600). Secrets are never sent to the WebView.
package database

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"scarp/internal/fsutil"
)

// Environments a connection can be tagged with.
const (
	EnvNone       = ""
	EnvDev        = "dev"
	EnvTest       = "test"
	EnvStaging    = "staging"
	EnvProduction = "production"
)

// How the database password is kept.
const (
	PasswordSave = "save" // in the keychain
	PasswordAsk  = "ask"  // asked once per app session, kept in memory only
	PasswordNone = "none" // no password (trust, peer or certificate authentication)
)

// SSH authentication methods.
const (
	SSHAuthAgent    = "agent"
	SSHAuthKey      = "key"
	SSHAuthPassword = "password"
)

// SSHTunnel describes an SSH jump host the database is reached through.
type SSHTunnel struct {
	Enabled bool   `json:"enabled"`
	Host    string `json:"host"` // host name or a Host alias from ~/.ssh/config
	Port    int    `json:"port"` // 0 = from ~/.ssh/config or 22
	User    string `json:"user"` // "" = from ~/.ssh/config or the OS user
	Auth    string `json:"auth"` // agent | key | password
	KeyFile string `json:"keyFile"`
	// HasSecret is true when the SSH password or the key passphrase is saved in the keychain.
	HasSecret bool `json:"hasSecret"`
}

// Param is one extra driver parameter.
type Param struct {
	Key   string `json:"key"`
	Value string `json:"value"`
}

// Connection is a saved connection, without its secrets.
type Connection struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Group    string `json:"group"`
	Driver   string `json:"driver"` // "postgres" | "mysql" | "sqlite"
	Env      string `json:"env"`    // "" | dev | test | staging | production
	Color    string `json:"color"`  // "#rrggbb"; "" = the environment's color
	Host     string `json:"host"`
	Port     int    `json:"port"`
	User     string `json:"user"`
	Database string `json:"database"`
	File     string `json:"file"` // sqlite database file

	PasswordMode string `json:"passwordMode"` // save | ask | none
	HasPassword  bool   `json:"hasPassword"`  // a password is saved in the keychain

	// SSL. postgres: disable | allow | prefer | require | verify-ca | verify-full;
	// mysql: disabled | preferred | required | verify-ca | verify-identity.
	SSLMode     string `json:"sslMode"`
	SSLRootCert string `json:"sslRootCert"` // CA certificate (PEM)
	SSLCert     string `json:"sslCert"`     // client certificate (PEM)
	SSLKey      string `json:"sslKey"`      // client key (PEM)

	SSH SSHTunnel `json:"ssh"`

	ConnectTimeout  int     `json:"connectTimeout"`  // seconds
	QueryTimeout    int     `json:"queryTimeout"`    // seconds
	DefaultRowLimit int     `json:"defaultRowLimit"` // rows shown per query
	DefaultSchema   string  `json:"defaultSchema"`   // postgres search_path
	StartupSQL      string  `json:"startupSql"`      // run on every new session
	Params          []Param `json:"params"`          // extra driver parameters

	// Which databases the explorer shows: all, the listed ones, or (both empty) the
	// connection's database, or all when it has none.
	ShowAllDatabases bool     `json:"showAllDatabases"`
	VisibleDatabases []string `json:"visibleDatabases"`

	ReadOnly bool `json:"readOnly"`
	// ConfirmDestructive asks before DROP, TRUNCATE and UPDATE/DELETE without WHERE.
	ConfirmDestructive bool `json:"confirmDestructive"`
}

// SaveConnectionInput is what the connection dialog sends.
type SaveConnectionInput struct {
	Connection
	Password     string `json:"password"`
	KeepPassword bool   `json:"keepPassword"` // editing: leave the saved password as is
	// SSHSecret is the SSH password or the key passphrase.
	SSHSecret     string `json:"sshSecret"`
	KeepSSHSecret bool   `json:"keepSshSecret"`
}

type store struct {
	mu  sync.Mutex
	dir string // config dir; "" = os.UserConfigDir()/scarp
	// sec holds the secrets; nil = the OS keychain with a file fallback in dir.
	sec      secretStore
	migrated bool
}

func (st *store) base() (string, error) {
	if st.dir != "" {
		return st.dir, nil
	}
	d, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(d, "scarp"), nil
}

func (st *store) connPath() (string, error) {
	b, err := st.base()
	if err != nil {
		return "", err
	}
	return filepath.Join(b, "db-connections.json"), nil
}

func (st *store) secrets() secretStore {
	if st.sec == nil {
		st.sec = newKeychainStore(func() (string, error) {
			b, err := st.base()
			if err != nil {
				return "", err
			}
			return filepath.Join(b, "db-secrets.json"), nil
		})
	}
	return st.sec
}

func readJSON(path string, v any) error {
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if len(strings.TrimSpace(string(b))) == 0 {
		return nil
	}
	return json.Unmarshal(b, v)
}

func writeJSON(path string, v any, perm os.FileMode) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	if err := fsutil.WriteFileAtomic(path, append(b, '\n'), perm); err != nil {
		return err
	}
	return os.Chmod(path, perm)
}

// load reads the saved connections. The first call moves passwords that older versions kept
// in db-secrets.json into the keychain.
func (st *store) load() ([]Connection, error) {
	connPath, err := st.connPath()
	if err != nil {
		return nil, err
	}
	var conns []Connection
	if err := readJSON(connPath, &conns); err != nil {
		return nil, fmt.Errorf("db-connections.json: %w", err)
	}
	if conns == nil {
		conns = []Connection{}
	}
	if !st.migrated {
		st.migrated = true
		if changed := st.migrate(conns); changed {
			if err := writeJSON(connPath, conns, 0o600); err != nil {
				return nil, err
			}
		}
	}
	return conns, nil
}

// migrate upgrades connections saved by older versions: sets the password mode, maps the old
// MySQL TLS values, and moves file-kept passwords into the keychain.
func (st *store) migrate(conns []Connection) bool {
	changed := false
	ks, _ := st.secrets().(*keychainStore)
	for i := range conns {
		c := &conns[i]
		if c.PasswordMode == "" {
			c.PasswordMode = PasswordSave
			changed = true
		}
		if old := c.SSLMode; c.Driver == "mysql" {
			if m := legacyMySQLMode(old); m != old {
				c.SSLMode = m
				changed = true
			}
		}
		if ks != nil {
			if v, ok := ks.fileValue(c.ID); ok {
				c.HasPassword = v != ""
				changed = true
				ks.promote(c.ID)
			}
		}
	}
	return changed
}

func (st *store) save(conns []Connection) error {
	connPath, err := st.connPath()
	if err != nil {
		return err
	}
	return writeJSON(connPath, conns, 0o600)
}

func secretKeyDB(id string) string  { return id }
func secretKeySSH(id string) string { return id + ":ssh" }

func newID() string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

var (
	postgresSSLModes = []string{"disable", "allow", "prefer", "require", "verify-ca", "verify-full"}
	mysqlSSLModes    = []string{"disabled", "preferred", "required", "verify-ca", "verify-identity"}
	envs             = []string{EnvNone, EnvDev, EnvTest, EnvStaging, EnvProduction}
)

// legacyMySQLMode maps the go-sql-driver "tls" values older versions saved.
func legacyMySQLMode(m string) string {
	switch strings.ToLower(m) {
	case "false", "disable", "disabled":
		return "disabled"
	case "", "preferred", "prefer":
		return "preferred"
	case "skip-verify", "required", "require":
		return "required"
	case "true", "verify-identity", "verify-full":
		return "verify-identity"
	case "verify-ca":
		return "verify-ca"
	}
	return m
}

func normalize(c *Connection) error {
	c.Name = strings.TrimSpace(c.Name)
	c.Group = strings.TrimSpace(c.Group)
	c.Host = strings.TrimSpace(c.Host)
	c.User = strings.TrimSpace(c.User)
	c.Database = strings.TrimSpace(c.Database)
	c.File = strings.TrimSpace(c.File)
	c.SSLRootCert = strings.TrimSpace(c.SSLRootCert)
	c.SSLCert = strings.TrimSpace(c.SSLCert)
	c.SSLKey = strings.TrimSpace(c.SSLKey)
	c.DefaultSchema = strings.TrimSpace(c.DefaultSchema)
	c.StartupSQL = strings.TrimSpace(c.StartupSQL)
	c.Color = strings.TrimSpace(c.Color)
	switch c.Driver {
	case "postgres":
		if c.Port == 0 {
			c.Port = 5432
		}
		if c.SSLMode == "" {
			c.SSLMode = "prefer"
		}
		if !slices.Contains(postgresSSLModes, c.SSLMode) {
			return fmt.Errorf("unknown SSL mode %q", c.SSLMode)
		}
	case "mysql":
		if c.Port == 0 {
			c.Port = 3306
		}
		c.SSLMode = legacyMySQLMode(c.SSLMode)
		if !slices.Contains(mysqlSSLModes, c.SSLMode) {
			return fmt.Errorf("unknown SSL mode %q", c.SSLMode)
		}
		c.DefaultSchema = ""
	case "sqlite":
		if c.File == "" {
			return errors.New("choose a SQLite database file")
		}
		c.SSLMode, c.SSLRootCert, c.SSLCert, c.SSLKey = "", "", "", ""
		c.SSH = SSHTunnel{}
		c.PasswordMode = PasswordNone
		c.DefaultSchema = ""
	default:
		return fmt.Errorf("unsupported driver %q", c.Driver)
	}
	if c.Driver != "sqlite" && c.Host == "" {
		c.Host = "localhost"
	}
	if c.Port < 0 || c.Port > 65535 {
		return fmt.Errorf("invalid port %d", c.Port)
	}
	switch c.PasswordMode {
	case "":
		c.PasswordMode = PasswordSave
	case PasswordSave, PasswordAsk, PasswordNone:
	default:
		return fmt.Errorf("unknown password mode %q", c.PasswordMode)
	}
	if !slices.Contains(envs, c.Env) {
		return fmt.Errorf("unknown environment %q", c.Env)
	}
	if c.Color != "" && !isHexColor(c.Color) {
		return fmt.Errorf("invalid color %q: use #rrggbb", c.Color)
	}
	if err := normalizeSSH(&c.SSH); err != nil {
		return err
	}
	if c.ConnectTimeout < 0 || c.ConnectTimeout > 600 {
		return errors.New("connect timeout must be between 1 and 600 seconds")
	}
	if c.QueryTimeout < 0 || c.QueryTimeout > 24*3600 {
		return errors.New("query timeout must be at most 24 hours")
	}
	if c.DefaultRowLimit < 0 || c.DefaultRowLimit > hardMaxRows {
		return fmt.Errorf("row limit must be at most %d", hardMaxRows)
	}
	params := c.Params[:0:0]
	for _, p := range c.Params {
		p.Key = strings.TrimSpace(p.Key)
		if p.Key == "" {
			continue
		}
		if strings.ContainsAny(p.Key, "=&?/ ") {
			return fmt.Errorf("invalid parameter name %q", p.Key)
		}
		params = append(params, p)
	}
	c.Params = params
	if c.Name == "" {
		switch c.Driver {
		case "sqlite":
			c.Name = filepath.Base(c.File)
		default:
			c.Name = fmt.Sprintf("%s@%s", c.Database, c.Host)
		}
	}
	return nil
}

func normalizeSSH(t *SSHTunnel) error {
	t.Host = strings.TrimSpace(t.Host)
	t.User = strings.TrimSpace(t.User)
	t.KeyFile = strings.TrimSpace(t.KeyFile)
	if !t.Enabled {
		return nil
	}
	if t.Host == "" {
		return errors.New("enter the SSH host")
	}
	if t.Port < 0 || t.Port > 65535 {
		return fmt.Errorf("invalid SSH port %d", t.Port)
	}
	switch t.Auth {
	case "":
		t.Auth = SSHAuthAgent
	case SSHAuthAgent, SSHAuthKey, SSHAuthPassword:
	default:
		return fmt.Errorf("unknown SSH authentication %q", t.Auth)
	}
	return nil
}

func isHexColor(s string) bool {
	if len(s) != 7 || s[0] != '#' {
		return false
	}
	_, err := hex.DecodeString(s[1:])
	return err == nil
}
