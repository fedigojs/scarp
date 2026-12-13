package database

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
)

// ClientLaunch is how to start a database's own command-line client (psql, mysql,
// sqlite3) for a saved connection. Env carries the password, so a launch never leaves Go.
type ClientLaunch struct {
	Program string
	Args    []string
	Env     []string
	// Close stops what the launch needs while the client runs (an SSH port forward).
	Close func()
}

// clientPrograms names the client of each driver and how to install it.
var clientPrograms = map[string]struct{ program, install string }{
	"postgres": {"psql", "brew install libpq (or the PostgreSQL client package of your system)"},
	"mysql":    {"mysql", "brew install mysql-client (or the MySQL client package of your system)"},
	"sqlite":   {"sqlite3", "brew install sqlite (or the sqlite3 package of your system)"},
}

// clientDirs are where clients often live outside PATH: keg-only Homebrew formulas
// (libpq, mysql-client, versioned postgresql@N), Postgres.app, DBngin, MacPorts and the
// versioned folders of Linux packages. Globs are expanded, newest version first.
func clientDirs() []string {
	var globs []string
	if runtime.GOOS == "darwin" {
		home, _ := os.UserHomeDir()
		globs = []string{
			"/opt/homebrew/opt/libpq/bin", "/usr/local/opt/libpq/bin",
			"/opt/homebrew/opt/mysql-client/bin", "/usr/local/opt/mysql-client/bin",
			"/opt/homebrew/opt/postgresql@*/bin", "/usr/local/opt/postgresql@*/bin",
			"/opt/homebrew/opt/mysql-client@*/bin", "/usr/local/opt/mysql-client@*/bin",
			"/opt/homebrew/opt/mysql@*/bin", "/usr/local/opt/mysql@*/bin",
			"/opt/homebrew/opt/mariadb/bin", "/usr/local/opt/mariadb/bin",
			"/opt/homebrew/opt/sqlite/bin", "/usr/local/opt/sqlite/bin",
			"/opt/homebrew/bin", "/usr/local/bin",
			"/Applications/Postgres.app/Contents/Versions/latest/bin",
			"/Applications/Postgres.app/Contents/Versions/*/bin",
			filepath.Join(home, "Applications/Postgres.app/Contents/Versions/latest/bin"),
			"/Users/Shared/DBngin/postgresql/*/bin", "/Users/Shared/DBngin/mysql/*/bin",
			"/usr/local/mysql/bin", "/opt/local/bin", "/opt/local/lib/postgresql*/bin",
		}
	} else if runtime.GOOS == "linux" {
		globs = []string{"/usr/lib/postgresql/*/bin", "/usr/pgsql-*/bin"}
	}
	var out []string
	for _, g := range globs {
		if !strings.ContainsAny(g, "*?[") {
			out = append(out, g)
			continue
		}
		m, _ := filepath.Glob(g)
		sort.Sort(sort.Reverse(sort.StringSlice(m))) // newest version first (roughly)
		out = append(out, m...)
	}
	return out
}

// findClient returns the path of a client program, or an error that says how to install it.
func findClient(driver string) (string, error) {
	p, ok := clientPrograms[driver]
	if !ok {
		return "", fmt.Errorf("no command-line client for %s", driver)
	}
	for _, dir := range append(filepath.SplitList(os.Getenv("PATH")), clientDirs()...) {
		cand := filepath.Join(dir, p.program)
		if fi, err := os.Stat(cand); err == nil && !fi.IsDir() && fi.Mode()&0o111 != 0 {
			return cand, nil
		}
	}
	return "", fmt.Errorf("%s was not found in PATH or the usual install folders (Homebrew, Postgres.app, DBngin). Install it with: %s", p.program, p.install)
}

// CheckClient tells whether a connection's command-line client can start: the program is
// installed and the password is known. It returns the program name.
func (s *Service) CheckClient(id string) (string, error) {
	c, _, err := s.connection(id)
	if err != nil {
		return "", err
	}
	if _, err := findClient(c.Driver); err != nil {
		return "", err
	}
	if _, err := s.secretsFor(c, nil); err != nil {
		return "", err
	}
	return clientPrograms[c.Driver].program, nil
}

// ClientLauncher returns the function the terminal uses to start a connection's client.
// It is a plain function, not a method, so the password never becomes a frontend binding.
func ClientLauncher(s *Service) func(id, database string) (*ClientLaunch, error) {
	return s.clientLaunch
}

func (s *Service) clientLaunch(id, database string) (*ClientLaunch, error) {
	c, _, err := s.connection(id)
	if err != nil {
		return nil, err
	}
	bin, err := findClient(c.Driver)
	if err != nil {
		return nil, err
	}
	sec, err := s.secretsFor(c, nil)
	if err != nil {
		return nil, err
	}
	if database == "" {
		database = c.Database
	}
	l := &ClientLaunch{Program: bin, Close: func() {}}
	if c.Driver == "sqlite" {
		l.Args = []string{expandHome(c.File)}
		return l, nil
	}

	host, port := c.Host, c.Port
	if c.SSH.Enabled {
		fwd, err := s.forward(c, sec)
		if err != nil {
			return nil, err
		}
		l.Close = fwd.close
		host, port = "127.0.0.1", fwd.port
	}

	switch c.Driver {
	case "postgres":
		env := map[string]string{
			"PGPORT":            strconv.Itoa(port),
			"PGUSER":            c.User,
			"PGDATABASE":        database,
			"PGSSLMODE":         c.SSLMode,
			"PGSSLROOTCERT":     expandHome(c.SSLRootCert),
			"PGSSLCERT":         expandHome(c.SSLCert),
			"PGSSLKEY":          expandHome(c.SSLKey),
			"PGCONNECT_TIMEOUT": strconv.Itoa(int(connectTimeoutOf(c).Seconds())),
			"PGAPPNAME":         "Scarp psql",
			"PGPASSWORD":        sec.password,
		}
		if c.SSH.Enabled {
			// Connect to the forward but check the certificate against the real host name.
			env["PGHOST"], env["PGHOSTADDR"] = c.Host, host
		} else {
			env["PGHOST"] = host
		}
		if c.DefaultSchema != "" {
			env["PGOPTIONS"] = "-c search_path=" + strings.ReplaceAll(c.DefaultSchema, " ", `\ `)
		}
		for k, v := range env {
			if v != "" {
				l.Env = append(l.Env, k+"="+v)
			}
		}
	case "mysql":
		l.Args = []string{"--host=" + host, "--port=" + strconv.Itoa(port), "--protocol=TCP"}
		if c.User != "" {
			l.Args = append(l.Args, "--user="+c.User)
		}
		if database != "" {
			l.Args = append(l.Args, "--database="+database)
		}
		if sec.password != "" {
			l.Env = append(l.Env, "MYSQL_PWD="+sec.password)
		}
	}
	return l, nil
}

// portForward listens on a local port and carries each connection to the database through
// a dedicated SSH link.
type portForward struct {
	port   int
	ln     net.Listener
	tunnel *sshTunnel
	once   sync.Once
}

func (f *portForward) close() {
	f.once.Do(func() {
		_ = f.ln.Close()
		f.tunnel.Close()
	})
}

func (s *Service) forward(c Connection, sec openSecrets) (*portForward, error) {
	tunnel := newSSHTunnel(resolveSSH(c.SSH, sec.sshSecret), s.hostKeys(), connectTimeoutOf(c))
	// Connect now so a wrong key or host fails here, not inside the client.
	ctx, cancel := context.WithTimeout(context.Background(), 2*connectTimeoutOf(c))
	defer cancel()
	if _, err := tunnel.get(ctx); err != nil {
		tunnel.Close()
		return nil, err
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		tunnel.Close()
		return nil, err
	}
	f := &portForward{port: ln.Addr().(*net.TCPAddr).Port, ln: ln, tunnel: tunnel}
	target := net.JoinHostPort(c.Host, strconv.Itoa(c.Port))
	go func() {
		for {
			local, err := ln.Accept()
			if err != nil {
				if !errors.Is(err, net.ErrClosed) {
					f.close()
				}
				return
			}
			go func() {
				defer local.Close()
				ctx, cancel := context.WithTimeout(context.Background(), connectTimeoutOf(c))
				remote, err := tunnel.DialContext(ctx, "tcp", target)
				cancel()
				if err != nil {
					return
				}
				defer remote.Close()
				done := make(chan struct{}, 2)
				go func() { _, _ = io.Copy(remote, local); done <- struct{}{} }()
				go func() { _, _ = io.Copy(local, remote); done <- struct{}{} }()
				<-done
			}()
		}
	}()
	return f, nil
}
