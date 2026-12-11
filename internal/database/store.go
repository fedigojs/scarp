// Package database is Scarp's database tool: saved connections (PostgreSQL, MySQL/MariaDB,
// SQLite), a schema browser and a SQL console. Connections are per user, stored in
// <UserConfigDir>/scarp/db-connections.json; passwords are kept apart in db-secrets.json (0600)
// and never sent back to the WebView.
package database

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"scarp/internal/fsutil"
)

// Connection is a saved connection, without its password.
type Connection struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Driver      string `json:"driver"` // "postgres" | "mysql" | "sqlite"
	Host        string `json:"host"`
	Port        int    `json:"port"`
	User        string `json:"user"`
	Database    string `json:"database"`
	SSLMode     string `json:"sslMode"` // postgres: disable | prefer | require | verify-full; mysql: false | true | skip-verify | preferred
	File        string `json:"file"`    // sqlite database file
	ReadOnly    bool   `json:"readOnly"`
	HasPassword bool   `json:"hasPassword"`
}

// SaveConnectionInput is what the connection dialog sends.
type SaveConnectionInput struct {
	Connection
	Password     string `json:"password"`
	KeepPassword bool   `json:"keepPassword"` // editing: leave the stored password as is
}

type store struct {
	mu  sync.Mutex
	dir string // config dir; "" = os.UserConfigDir()/scarp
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

func (st *store) paths() (string, string, error) {
	b, err := st.base()
	if err != nil {
		return "", "", err
	}
	return filepath.Join(b, "db-connections.json"), filepath.Join(b, "db-secrets.json"), nil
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

func (st *store) load() ([]Connection, map[string]string, error) {
	connPath, secretPath, err := st.paths()
	if err != nil {
		return nil, nil, err
	}
	var conns []Connection
	if err := readJSON(connPath, &conns); err != nil {
		return nil, nil, fmt.Errorf("db-connections.json: %w", err)
	}
	secrets := map[string]string{}
	if err := readJSON(secretPath, &secrets); err != nil {
		return nil, nil, fmt.Errorf("db-secrets.json: %w", err)
	}
	if conns == nil {
		conns = []Connection{}
	}
	for i := range conns {
		conns[i].HasPassword = secrets[conns[i].ID] != ""
	}
	return conns, secrets, nil
}

func (st *store) save(conns []Connection, secrets map[string]string) error {
	connPath, secretPath, err := st.paths()
	if err != nil {
		return err
	}
	clean := make([]Connection, len(conns))
	for i, c := range conns {
		c.HasPassword = false
		clean[i] = c
	}
	if err := writeJSON(connPath, clean, 0o600); err != nil {
		return err
	}
	return writeJSON(secretPath, secrets, 0o600)
}

func newID() string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

func normalize(c *Connection) error {
	c.Name = strings.TrimSpace(c.Name)
	c.Host = strings.TrimSpace(c.Host)
	c.User = strings.TrimSpace(c.User)
	c.Database = strings.TrimSpace(c.Database)
	c.File = strings.TrimSpace(c.File)
	switch c.Driver {
	case "postgres":
		if c.Port == 0 {
			c.Port = 5432
		}
		if c.SSLMode == "" {
			c.SSLMode = "prefer"
		}
	case "mysql":
		if c.Port == 0 {
			c.Port = 3306
		}
		if c.SSLMode == "" {
			c.SSLMode = "preferred"
		}
	case "sqlite":
		if c.File == "" {
			return errors.New("choose a SQLite database file")
		}
	default:
		return fmt.Errorf("unsupported driver %q", c.Driver)
	}
	if c.Driver != "sqlite" && c.Host == "" {
		c.Host = "localhost"
	}
	if c.Port < 0 || c.Port > 65535 {
		return fmt.Errorf("invalid port %d", c.Port)
	}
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
