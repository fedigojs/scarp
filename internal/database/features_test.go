package database

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/zalando/go-keyring"
	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"
)

func TestAskEveryTimePassword(t *testing.T) {
	s := newTestService(t)
	c, err := s.SaveConnection(SaveConnectionInput{Connection: Connection{Driver: "postgres", Host: "127.0.0.1", Port: 1, PasswordMode: PasswordAsk}, Password: "x"})
	if err != nil || c.HasPassword {
		t.Fatalf("ask mode must not save a password: %+v %v", c, err)
	}
	if _, ok, _ := s.store.sec.Get(c.ID); ok {
		t.Fatal("ask mode stored a secret")
	}
	if _, err := s.GetSchema(c.ID); !errors.Is(err, ErrPasswordRequired) {
		t.Fatalf("GetSchema = %v, want ErrPasswordRequired", err)
	}
}

func TestDuplicateAndMove(t *testing.T) {
	s := newTestService(t)
	c, err := s.SaveConnection(SaveConnectionInput{
		Connection: Connection{
			Driver: "postgres", Name: "Prod", Env: EnvProduction,
			SSH: SSHTunnel{Enabled: true, Host: "bastion", Auth: SSHAuthPassword},
		},
		Password: "db", SSHSecret: "ssh",
	})
	if err != nil || !c.SSH.HasSecret || c.SSH.Auth != SSHAuthPassword {
		t.Fatalf("save: %+v %v", c, err)
	}
	d, err := s.DuplicateConnection(c.ID)
	if err != nil || d.ID == c.ID || d.Name != "Prod copy" || !d.HasPassword {
		t.Fatalf("duplicate: %+v %v", d, err)
	}
	if v, _, _ := s.store.sec.Get(secretKeySSH(d.ID)); v != "ssh" {
		t.Fatalf("ssh secret not copied: %q", v)
	}
	if err := s.MoveConnection(d.ID, " Clients "); err != nil {
		t.Fatal(err)
	}
	list, _ := s.ListConnections()
	if len(list) != 2 || list[1].Group != "Clients" {
		t.Fatalf("list = %+v", list)
	}
	// Switching SSH to the agent drops the saved SSH secret.
	c.SSH.Auth = SSHAuthAgent
	c2, err := s.SaveConnection(SaveConnectionInput{Connection: *c, KeepPassword: true, KeepSSHSecret: true})
	if err != nil || c2.SSH.HasSecret || !c2.HasPassword {
		t.Fatalf("agent: %+v %v", c2, err)
	}
	if _, ok, _ := s.store.sec.Get(secretKeySSH(c.ID)); ok {
		t.Fatal("ssh secret kept")
	}
	if err := s.DeleteConnection(d.ID); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := s.store.sec.Get(secretKeyDB(d.ID)); ok {
		t.Fatal("secret survived delete")
	}
	if err := normalize(&Connection{Driver: "postgres", Color: "red"}); err == nil {
		t.Fatal("bad color accepted")
	}
	if err := normalize(&Connection{Driver: "postgres", SSH: SSHTunnel{Enabled: true}}); err == nil {
		t.Fatal("ssh without host accepted")
	}
}

type fakeKeyring struct {
	m          map[string]string
	fail       bool
	deleteFail bool // the keychain refuses to remove an item it has
}

func (f *fakeKeyring) Get(_, u string) (string, error) {
	if f.fail {
		return "", errors.New("no keychain")
	}
	if v, ok := f.m[u]; ok {
		return v, nil
	}
	return "", keyring.ErrNotFound
}

func (f *fakeKeyring) Set(_, u, p string) error {
	if f.fail {
		return errors.New("no keychain")
	}
	f.m[u] = p
	return nil
}

func (f *fakeKeyring) Delete(_, u string) error {
	if f.deleteFail {
		return errors.New("user interaction is not allowed")
	}
	if _, ok := f.m[u]; !ok {
		return keyring.ErrNotFound
	}
	delete(f.m, u)
	return nil
}

func TestKeychainMigrationAndFallback(t *testing.T) {
	dir := t.TempDir()
	// An older version: password in db-secrets.json, MySQL "true" TLS value.
	if err := writeJSON(filepath.Join(dir, "db-connections.json"), []map[string]any{
		{"id": "a1", "name": "old", "driver": "mysql", "host": "h", "port": 3306, "sslMode": "true"},
	}, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := writeJSON(filepath.Join(dir, "db-secrets.json"), map[string]string{"a1": "pw"}, 0o600); err != nil {
		t.Fatal(err)
	}
	kr := &fakeKeyring{m: map[string]string{}}
	s := NewService()
	s.store.dir = dir
	ks := newKeychainStore(func() (string, error) { return filepath.Join(dir, "db-secrets.json"), nil })
	ks.kr = kr
	s.store.sec = ks
	list, err := s.ListConnections()
	if err != nil || len(list) != 1 {
		t.Fatal(list, err)
	}
	if c := list[0]; !c.HasPassword || c.PasswordMode != PasswordSave || c.SSLMode != "verify-identity" {
		t.Fatalf("migrated = %+v", c)
	}
	if kr.m["a1"] != "pw" {
		t.Fatal("password not moved to the keychain")
	}
	if _, err := os.Stat(filepath.Join(dir, "db-secrets.json")); !os.IsNotExist(err) {
		t.Fatal("db-secrets.json should be gone once empty")
	}

	// Without a keychain, secrets go to the 0600 file.
	kr.fail = true
	ks.cache = map[string]string{}
	if err := ks.Set("b2", "x"); err != nil {
		t.Fatal(err)
	}
	st, err := os.Stat(filepath.Join(dir, "db-secrets.json"))
	if err != nil || st.Mode().Perm() != 0o600 {
		t.Fatalf("fallback file: %v %v", st, err)
	}
	ks.cache = map[string]string{}
	if v, ok, err := ks.Get("b2"); v != "x" || !ok || err != nil {
		t.Fatalf("fallback get = %q %v %v", v, ok, err)
	}
	if err := ks.Delete("b2"); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := ks.Get("b2"); ok {
		t.Fatal("fallback secret survived delete")
	}
}

func TestParseConnectionURL(t *testing.T) {
	cases := []struct {
		in   string
		want Connection
		pw   string
	}{
		{
			"postgres://app:p%40ss@db.example.com:6543/shop?sslmode=verify-full&sslrootcert=/ca.pem&search_path=app&application_name=x&statement_timeout=5000",
			Connection{
				Driver: "postgres", Host: "db.example.com", Port: 6543, User: "app", Database: "shop", SSLMode: "verify-full",
				SSLRootCert: "/ca.pem", DefaultSchema: "app", Params: []Param{{Key: "statement_timeout", Value: "5000"}},
			},
			"p@ss",
		},
		{
			"jdbc:postgresql://h/db?user=u&password=pw&ssl=true",
			Connection{Driver: "postgres", Host: "h", User: "u", Database: "db", SSLMode: "require"},
			"pw",
		},
		{
			"mysql://root:r@127.0.0.1:3307/app?ssl-mode=REQUIRED",
			Connection{Driver: "mysql", Host: "127.0.0.1", Port: 3307, User: "root", Database: "app", SSLMode: "required"},
			"r",
		},
		{
			"user:pw@tcp(localhost:3306)/blog?tls=skip-verify&charset=utf8mb4",
			Connection{
				Driver: "mysql", Host: "localhost", Port: 3306, User: "user", Database: "blog", SSLMode: "required",
				Params: []Param{{Key: "charset", Value: "utf8mb4"}},
			},
			"pw",
		},
		{"sqlite:///Users/me/app.db", Connection{Driver: "sqlite", File: "/Users/me/app.db"}, ""},
	}
	for _, tc := range cases {
		p, err := parseConnectionURL(tc.in)
		if err != nil {
			t.Fatalf("%s: %v", tc.in, err)
		}
		g := p.Connection
		w := tc.want
		if g.Driver != w.Driver || g.Host != w.Host || g.Port != w.Port || g.User != w.User || g.Database != w.Database ||
			g.SSLMode != w.SSLMode || g.SSLRootCert != w.SSLRootCert || g.DefaultSchema != w.DefaultSchema || g.File != w.File ||
			len(g.Params) != len(w.Params) || p.Password != tc.pw {
			t.Errorf("%s:\n got %+v pw=%q\nwant %+v pw=%q", tc.in, g, p.Password, w, tc.pw)
		}
	}
	if _, err := parseConnectionURL("redis://x"); err == nil {
		t.Fatal("redis accepted")
	}
	if _, err := parseConnectionURL("hello"); err == nil {
		t.Fatal("garbage accepted")
	}

	// Round trip.
	c := Connection{Driver: "postgres", Host: "h", Port: 5432, User: "u", Database: "d", SSLMode: "require", DefaultSchema: "s"}
	u := buildConnectionURL(c, "p w")
	p, err := parseConnectionURL(u)
	if err != nil || p.Password != "p w" || p.SSLMode != "require" || p.DefaultSchema != "s" || p.Database != "d" {
		t.Fatalf("round trip %s: %+v %v", u, p, err)
	}
	if u := buildConnectionURL(c, ""); strings.Contains(u, "@h") && strings.Contains(u, ":p") {
		t.Fatalf("password leaked: %s", u)
	}
}

func TestDetectProjectConnections(t *testing.T) {
	root := t.TempDir()
	write := func(name, body string) {
		if err := os.WriteFile(filepath.Join(root, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(".env", "# app\nDATABASE_URL=\"postgres://app:secret@localhost:5432/app_dev\"\nREDIS_URL=redis://x\n"+
		"DB_CONNECTION=mysql\nDB_HOST=127.0.0.1\nDB_PORT=3306\nDB_DATABASE=laravel\nDB_USERNAME=root\nDB_PASSWORD= # none\n")
	write("docker-compose.yml", `services:
  db:
    image: postgres:16
    environment:
      POSTGRES_USER: shop
      POSTGRES_PASSWORD: shoppw
      POSTGRES_DB: shop
    ports:
      - "5433:5432"
  api:
    environment:
      - DATABASE_URL=postgres://shop:shoppw@db:5432/shop
      - OTHER=${FROM_ENV}
`)
	s := newTestService(t)
	if _, err := s.SaveConnection(SaveConnectionInput{Connection: Connection{Driver: "postgres", Host: "localhost", User: "app", Database: "app_dev"}}); err != nil {
		t.Fatal(err)
	}
	found, err := s.DetectProjectConnections(root)
	if err != nil {
		t.Fatal(err)
	}
	byDB := map[string]DetectedConnection{}
	for _, f := range found {
		byDB[f.Driver+"/"+f.Database] = f
	}
	if d := byDB["postgres/app_dev"]; d.Password != "secret" || !d.Exists || !strings.HasPrefix(d.Source, ".env:2 DATABASE_URL") {
		t.Errorf("DATABASE_URL: %+v", d)
	}
	if d := byDB["mysql/laravel"]; d.Host != "127.0.0.1" || d.User != "root" || d.Password != "" || d.PasswordMode != PasswordNone {
		t.Errorf("Laravel: %+v", d)
	}
	if d := byDB["postgres/shop"]; d.Host != "localhost" || d.Port != 5433 || d.Password != "shoppw" {
		t.Errorf("compose: %+v", d)
	}
	if len(found) != 3 {
		t.Errorf("found %d: %+v", len(found), found)
	}
}

func TestReviewStatement(t *testing.T) {
	cases := map[string]bool{
		"DROP TABLE users":                         true,
		"truncate orders":                          true,
		"DELETE FROM users":                        true,
		"delete from users where id = 1":           false,
		"UPDATE users SET name = 'where'":          true,
		"update users set a = 1 -- where x\n":      true,
		"UPDATE users SET a = 1 WHERE id = 2":      false,
		"ALTER TABLE t DROP COLUMN c":              true,
		"ALTER TABLE t ADD COLUMN c int":           false,
		"select * from t; delete from t":           true,
		"WITH x AS (SELECT 1) DELETE FROM t":       true,
		"SELECT 'drop table x'":                    false,
		"/* DROP */ INSERT INTO t VALUES ('DROP')": false,
		// A WHERE in a subquery or a CTE does not limit the rows changed.
		"UPDATE users SET plan = (SELECT id FROM plans WHERE name = 'pro')":            true,
		"WITH old AS (SELECT id FROM t WHERE d < now()) DELETE FROM t":                 true,
		"DELETE FROM t WHERE id IN (SELECT id FROM u WHERE flag)":                      false,
		"UPDATE t SET a = (SELECT max(b) FROM u WHERE u.id = t.id) WHERE t.kind = 'x'": false,
	}
	for q, want := range cases {
		if got := reviewStatement(q) != ""; got != want {
			t.Errorf("reviewStatement(%q) = %v, want %v", q, got, want)
		}
	}
}

func TestHintFor(t *testing.T) {
	c := Connection{SSLMode: "disable"}
	for msg, want := range map[string]string{
		`FATAL: password authentication failed for user "x"`: "user name and password",
		"dial tcp 10.0.0.1:5432: i/o timeout":                "connect timeout",
		"x509: certificate signed by unknown authority":      "CA certificate",
		"no pg_hba.conf entry for host":                      "require",
	} {
		if h := hintFor(errors.New(msg), c); !strings.Contains(h, want) {
			t.Errorf("hintFor(%q) = %q", msg, h)
		}
	}
}

func TestSSHConfigLookup(t *testing.T) {
	p := filepath.Join(t.TempDir(), "config")
	body := "User everyone\nHost bastion prod-*\n  HostName 10.0.0.5\n  Port 2222\n  IdentityFile ~/.ssh/work\nHost *\n  User fallback\n"
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	e := readSSHConfig(p, "prod-db")
	if e.HostName != "10.0.0.5" || e.Port != 2222 || e.User != "everyone" || len(e.IdentityFiles) != 1 {
		t.Fatalf("entry = %+v", e)
	}
	if e := readSSHConfig(p, "other"); e.HostName != "" || e.User != "everyone" {
		t.Fatalf("other = %+v", e)
	}
}

// startSSHServer runs a minimal SSH server that accepts one password and forwards
// direct-tcpip channels.
func startSSHServer(t *testing.T, password string) (addr string, key ssh.Signer) {
	t.Helper()
	_, priv, _ := ed25519.GenerateKey(rand.Reader)
	signer, err := ssh.NewSignerFromKey(priv)
	if err != nil {
		t.Fatal(err)
	}
	cfg := &ssh.ServerConfig{PasswordCallback: func(_ ssh.ConnMetadata, p []byte) (*ssh.Permissions, error) {
		if string(p) == password {
			return nil, nil
		}
		return nil, errors.New("denied")
	}}
	cfg.AddHostKey(signer)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		for {
			nc, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				_, chans, reqs, err := ssh.NewServerConn(nc, cfg)
				if err != nil {
					return
				}
				go ssh.DiscardRequests(reqs)
				for nch := range chans {
					if nch.ChannelType() != "direct-tcpip" {
						_ = nch.Reject(ssh.UnknownChannelType, "no")
						continue
					}
					var m struct {
						Host     string
						Port     uint32
						OrigHost string
						OrigPort uint32
					}
					_ = ssh.Unmarshal(nch.ExtraData(), &m)
					target, err := net.Dial("tcp", net.JoinHostPort(m.Host, strconv.Itoa(int(m.Port))))
					if err != nil {
						_ = nch.Reject(ssh.ConnectionFailed, err.Error())
						continue
					}
					ch, creqs, _ := nch.Accept()
					go ssh.DiscardRequests(creqs)
					go func() { _, _ = io.Copy(ch, target); _ = ch.Close() }()
					go func() { _, _ = io.Copy(target, ch); _ = target.Close() }()
				}
			}()
		}
	}()
	return ln.Addr().String(), signer
}

func TestSSHTunnelForwardsAndPinsHostKey(t *testing.T) {
	t.Setenv("HOME", t.TempDir()) // keep the real ~/.ssh out of it
	echo, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer echo.Close()
	go func() {
		for {
			c, err := echo.Accept()
			if err != nil {
				return
			}
			go func() { _, _ = io.Copy(c, c); _ = c.Close() }()
		}
	}()

	addr, _ := startSSHServer(t, "hunter2")
	host, port, _ := net.SplitHostPort(addr)
	portNum, _ := strconv.Atoi(port)
	keysDir := t.TempDir()
	mk := func(pw string) *sshTunnel {
		target := resolveSSH(SSHTunnel{Enabled: true, Host: host, Port: portNum, User: "me", Auth: SSHAuthPassword}, pw)
		return newSSHTunnel(target, newHostKeys(keysDir), 5*time.Second)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	if _, err := mk("wrong").DialContext(ctx, "tcp", echo.Addr().String()); err == nil {
		t.Fatal("wrong SSH password accepted")
	}
	tun := mk("hunter2")
	conn, err := tun.DialContext(ctx, "tcp", echo.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	_, _ = conn.Write([]byte("ping"))
	buf := make([]byte, 4)
	if _, err := io.ReadFull(conn, buf); err != nil || string(buf) != "ping" {
		t.Fatalf("echo = %q %v", buf, err)
	}
	_ = conn.Close()
	tun.Close()
	if b, _ := os.ReadFile(filepath.Join(keysDir, "known_hosts")); !strings.Contains(string(b), "ssh-ed25519") {
		t.Fatalf("host key not remembered: %q", b)
	}

	// Same port, a new host key: refused.
	otherPub, _, _ := ed25519.GenerateKey(rand.Reader)
	other, _ := ssh.NewPublicKey(otherPub)
	line := knownhosts.Line([]string{knownhosts.Normalize(addr)}, other) + "\n"
	if err := os.WriteFile(filepath.Join(keysDir, "known_hosts"), []byte(line), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err = mk("hunter2").DialContext(ctx, "tcp", echo.Addr().String())
	if err == nil || !strings.Contains(err.Error(), "CHANGED") {
		t.Fatalf("changed host key: %v", err)
	}
}

// Deleting a connection used to ignore a keychain that refused to remove the password: the
// connection was gone and its password stayed in the keychain for good.
func TestDeleteConnectionKeepsItWhenPasswordCannotBeRemoved(t *testing.T) {
	dir := t.TempDir()
	kr := &fakeKeyring{m: map[string]string{}}
	s := NewService()
	s.store.dir = dir
	ks := newKeychainStore(func() (string, error) { return filepath.Join(dir, "db-secrets.json"), nil })
	ks.kr = kr
	s.store.sec = ks
	c, err := s.SaveConnection(SaveConnectionInput{
		Connection: Connection{Name: "prod", Driver: "postgres", Host: "h", Port: 5432, PasswordMode: PasswordSave},
		Password:   "secret",
	})
	if err != nil {
		t.Fatal(err)
	}
	kr.deleteFail = true
	if err := s.DeleteConnection(c.ID); err == nil {
		t.Fatal("delete reported success while the password stayed in the keychain")
	}
	if list, _ := s.ListConnections(); len(list) != 1 {
		t.Fatalf("connection should be kept for a retry, got %d", len(list))
	}
	kr.deleteFail = false
	if err := s.DeleteConnection(c.ID); err != nil {
		t.Fatal(err)
	}
	if len(kr.m) != 0 {
		t.Fatalf("password left in the keychain: %v", kr.m)
	}
}
