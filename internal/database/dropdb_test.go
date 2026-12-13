package database

import (
	"database/sql"
	"os"
	"strings"
	"testing"
)

func TestProtectedReason(t *testing.T) {
	pg := Connection{Driver: "postgres", Database: "app"}
	cases := []struct {
		c       Connection
		name    string
		current bool
		want    bool
	}{
		{pg, "postgres", false, true},
		{pg, "template1", false, true},
		{pg, "app", false, true},
		{pg, "other", true, true},
		{pg, "femix_test_gw0", false, false},
		{Connection{Driver: "mysql"}, "mysql", false, true},
		{Connection{Driver: "mysql"}, "shop", false, false},
		{Connection{Driver: "sqlite"}, "main", true, true},
	}
	for _, tc := range cases {
		if got := protectedReason(tc.c, tc.name, tc.current) != ""; got != tc.want {
			t.Errorf("%s %q: protected=%v, want %v", tc.c.Driver, tc.name, got, tc.want)
		}
	}
}

func TestDropDatabasesPostgresLive(t *testing.T) {
	s := newTestService(t)
	c := liveConnection(t, s, "SCARP_TEST_PG")
	defer s.CloseAll()
	names := []string{"scarp_drop_a", "scarp_drop_b", "scarp_drop_busy"}
	for _, n := range names {
		_, _ = s.RunQuery(c.ID, "", "DROP DATABASE IF EXISTS "+n+" WITH (FORCE)", 0)
		if _, err := s.RunQuery(c.ID, "", "CREATE DATABASE "+n, 0); err != nil {
			t.Fatal(err)
		}
	}
	defer func() {
		for _, n := range names {
			_, _ = s.RunQuery(c.ID, "", "DROP DATABASE IF EXISTS "+n+" WITH (FORCE)", 0)
		}
	}()
	if err := s.SetDatabaseFilter(c.ID, false, []string{"scarp_drop_a", "scarp_drop_busy"}); err != nil {
		t.Fatal(err)
	}
	// Scarp's own pool on a database must not block the drop.
	if _, err := s.ListSchemas(c.ID, "scarp_drop_a"); err != nil {
		t.Fatal(err)
	}
	// A foreign session keeps scarp_drop_busy in use.
	raw := os.Getenv("SCARP_TEST_PG")
	busyURL := raw[:strings.LastIndex(raw, "/")] + "/scarp_drop_busy"
	other, err := sql.Open("pgx", busyURL+"?sslmode=disable")
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	if err := other.Ping(); err != nil {
		t.Fatal(err)
	}

	res, err := s.DropDatabases(c.ID, []string{"scarp_drop_a", "postgres", "scarp_drop_busy", "scarp_drop_b"}, false)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, r := range res {
		got[r.Name] = r.Error
	}
	if got["scarp_drop_a"] != "" || got["scarp_drop_b"] != "" {
		t.Fatalf("drops failed: %+v", res)
	}
	if !strings.HasPrefix(got["postgres"], "not dropped:") {
		t.Fatalf("postgres was not refused: %+v", res)
	}
	if !strings.Contains(got["scarp_drop_busy"], "Terminate active connections") {
		t.Fatalf("busy database: %q", got["scarp_drop_busy"])
	}
	res, err = s.DropDatabases(c.ID, []string{"scarp_drop_busy"}, true)
	if err != nil || res[0].Error != "" {
		t.Fatalf("forced drop: %v %+v", err, res)
	}
	dbs, _ := s.ListDatabases(c.ID)
	for _, d := range dbs {
		if strings.HasPrefix(d.Name, "scarp_drop_") {
			t.Fatalf("%s still exists", d.Name)
		}
		if d.Name == "postgres" && d.Protected == "" {
			t.Fatal("postgres is not marked protected")
		}
	}
	conns, _ := s.ListConnections()
	for _, cc := range conns {
		if cc.ID == c.ID && len(cc.VisibleDatabases) != 0 {
			t.Fatalf("filter keeps dropped databases: %v", cc.VisibleDatabases)
		}
	}
}

func TestDropDatabasesMySQLLive(t *testing.T) {
	s := newTestService(t)
	c := liveConnection(t, s, "SCARP_TEST_MYSQL")
	defer s.CloseAll()
	for _, q := range []string{"DROP DATABASE IF EXISTS scarp_drop_m", "CREATE DATABASE scarp_drop_m"} {
		if _, err := s.RunQuery(c.ID, "", q, 0); err != nil {
			t.Fatal(err)
		}
	}
	defer func() { _, _ = s.RunQuery(c.ID, "", "DROP DATABASE IF EXISTS scarp_drop_m", 0) }()
	res, err := s.DropDatabases(c.ID, []string{"scarp_drop_m", "mysql"}, false)
	if err != nil {
		t.Fatal(err)
	}
	if res[0].Error != "" || !strings.HasPrefix(res[1].Error, "not dropped:") {
		t.Fatalf("results: %+v", res)
	}
}

func TestDropDatabasesReadOnly(t *testing.T) {
	s := newTestService(t)
	c, err := s.SaveConnection(SaveConnectionInput{Connection: Connection{Driver: "sqlite", File: makeSQLite(t), ReadOnly: true}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.DropDatabases(c.ID, []string{"main"}, false); err == nil {
		t.Fatal("read-only connection allowed a drop")
	}
}
