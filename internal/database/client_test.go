package database

import (
	"errors"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"testing"
)

func TestClientLaunchSQLiteAndMissingProgram(t *testing.T) {
	s, c := sqliteEditFixture(t)
	defer s.CloseAll()
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	_, err := s.CheckClient(c.ID)
	if len(clientDirs()) == 0 && (err == nil || !strings.Contains(err.Error(), "sqlite3 was not found")) {
		t.Fatalf("missing client: %v", err)
	}
	if err := os.WriteFile(dir+"/sqlite3", []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if name, err := s.CheckClient(c.ID); err != nil || name != "sqlite3" {
		t.Fatalf("check: %q %v", name, err)
	}
	l, err := s.clientLaunch(c.ID, "")
	if err != nil || l.Program != dir+"/sqlite3" || len(l.Args) != 1 || l.Args[0] != c.File {
		t.Fatalf("launch: %+v %v", l, err)
	}
}

func TestClientLaunchAskPassword(t *testing.T) {
	s := newTestService(t)
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	_ = os.WriteFile(dir+"/psql", []byte("#!/bin/sh\n"), 0o755)
	c, err := s.SaveConnection(SaveConnectionInput{Connection: Connection{Driver: "postgres", Host: "db", User: "u", PasswordMode: PasswordAsk}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.CheckClient(c.ID); !errors.Is(err, ErrPasswordRequired) {
		t.Fatalf("locked: %v", err)
	}
	s.asked[c.ID] = "pw"
	l, err := s.clientLaunch(c.ID, "other")
	if err != nil {
		t.Fatal(err)
	}
	env := strings.Join(l.Env, "\n")
	for _, want := range []string{"PGPASSWORD=pw", "PGHOST=db", "PGPORT=5432", "PGUSER=u", "PGDATABASE=other"} {
		if !strings.Contains(env, want) {
			t.Fatalf("env lacks %s:\n%s", want, env)
		}
	}
	for _, a := range l.Args {
		if strings.Contains(a, "pw") {
			t.Fatal("password on the command line")
		}
	}
}

// TestPsqlThroughSSHLive runs the real psql through Scarp's SSH port forward.
func TestPsqlThroughSSHLive(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	s := newTestService(t)
	c := liveConnection(t, s, "SCARP_TEST_PG")
	defer s.CloseAll()
	if _, err := findClient("postgres"); err != nil {
		t.Skip(err)
	}
	addr, _ := startSSHServer(t, "hunter2")
	host, port, _ := strings.Cut(addr, ":")
	pn, _ := strconv.Atoi(port)
	c.SSH = SSHTunnel{Enabled: true, Host: host, Port: pn, User: "me", Auth: SSHAuthPassword}
	c, err := s.SaveConnection(SaveConnectionInput{Connection: *c, KeepPassword: true, SSHSecret: "hunter2"})
	if err != nil {
		t.Fatal(err)
	}
	for _, db := range []string{"", "template1"} {
		l, err := s.clientLaunch(c.ID, db)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(strings.Join(l.Env, " "), "PGHOSTADDR=127.0.0.1") {
			t.Fatalf("not forwarded: %v", l.Env)
		}
		cmd := exec.Command(l.Program, append(l.Args, "-Atc", "SELECT current_database()")...)
		cmd.Env = append(os.Environ(), l.Env...)
		out, err := cmd.CombinedOutput()
		l.Close()
		want := db
		if want == "" {
			want = c.Database
		}
		if err != nil || strings.TrimSpace(string(out)) != want {
			t.Fatalf("psql: %v %s", err, out)
		}
	}
}

func TestClientDirsFindsVersionedFolders(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("checks the Linux folders")
	}
	if _, err := os.Stat("/usr/lib/postgresql"); err != nil {
		t.Skip("no versioned postgres folders")
	}
	for _, d := range clientDirs() {
		if strings.Contains(d, "*") {
			t.Fatalf("glob not expanded: %s", d)
		}
	}
	t.Setenv("PATH", t.TempDir())
	if p, err := findClient("postgres"); err != nil || !strings.HasPrefix(p, "/usr/lib/postgresql/") {
		t.Fatalf("versioned psql: %q %v", p, err)
	}
}
