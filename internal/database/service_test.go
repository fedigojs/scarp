package database

import (
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func newTestService(t *testing.T) *Service {
	t.Helper()
	s := NewService()
	s.store.dir = t.TempDir()
	return s
}

func makeSQLite(t *testing.T) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "app.db")
	db, err := sql.Open("sqlite", "file:"+p)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, q := range []string{
		`CREATE TABLE users (id INTEGER PRIMARY KEY, name TEXT NOT NULL, avatar BLOB, created_at TEXT)`,
		`CREATE VIEW names AS SELECT name FROM users`,
		`INSERT INTO users (name, avatar) VALUES ('ann', x'00ff10'), ('bob', NULL), ('cid', NULL)`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	return p
}

func TestConnectionStoreKeepsPasswordsApart(t *testing.T) {
	s := newTestService(t)
	c, err := s.SaveConnection(SaveConnectionInput{
		Connection: Connection{Driver: "postgres", Host: "db.local", User: "app", Database: "shop"},
		Password:   "s3cret",
	})
	if err != nil {
		t.Fatal(err)
	}
	if c.ID == "" || c.Port != 5432 || c.SSLMode != "prefer" || c.Name != "shop@db.local" || !c.HasPassword {
		t.Fatalf("saved = %+v", c)
	}
	raw, _ := os.ReadFile(filepath.Join(s.store.dir, "db-connections.json"))
	if strings.Contains(string(raw), "s3cret") {
		t.Fatal("password leaked into db-connections.json")
	}
	st, _ := os.Stat(filepath.Join(s.store.dir, "db-secrets.json"))
	if st.Mode().Perm() != 0o600 {
		t.Fatalf("secrets mode = %v", st.Mode().Perm())
	}

	// Editing with KeepPassword leaves the secret in place; an empty password removes it.
	c.Name = "Shop"
	c2, err := s.SaveConnection(SaveConnectionInput{Connection: *c, KeepPassword: true})
	if err != nil || !c2.HasPassword || c2.Name != "Shop" {
		t.Fatalf("keep: %+v %v", c2, err)
	}
	c3, _ := s.SaveConnection(SaveConnectionInput{Connection: *c2})
	if c3.HasPassword {
		t.Fatal("password should be removed")
	}
	list, _ := s.ListConnections()
	if len(list) != 1 {
		t.Fatalf("list = %+v", list)
	}
	if err := s.DeleteConnection(c.ID); err != nil {
		t.Fatal(err)
	}
	if list, _ := s.ListConnections(); len(list) != 0 {
		t.Fatal("not deleted")
	}
}

func TestSQLiteSchemaAndQueries(t *testing.T) {
	s := newTestService(t)
	file := makeSQLite(t)
	if v, err := s.TestConnection(SaveConnectionInput{Connection: Connection{Driver: "sqlite", File: file}}); err != nil || !strings.HasPrefix(v, "SQLite ") {
		t.Fatalf("test connection: %q %v", v, err)
	}
	c, err := s.SaveConnection(SaveConnectionInput{Connection: Connection{Driver: "sqlite", File: file}})
	if err != nil {
		t.Fatal(err)
	}

	schema, err := s.GetSchema(c.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(schema) != 2 || schema[1].Name != "users" || schema[0].Kind != "view" {
		t.Fatalf("schema = %+v", schema)
	}
	users := schema[1]
	if len(users.Columns) != 4 || !users.Columns[0].PrimaryKey || users.Columns[1].Nullable {
		t.Fatalf("columns = %+v", users.Columns)
	}

	res, err := s.RunQuery(c.ID, "q1", "-- comment\nSELECT id, name, avatar FROM users ORDER BY id;", 2)
	if err != nil {
		t.Fatal(err)
	}
	if res.Kind != "rows" || len(res.Rows) != 2 || !res.Truncated || res.Columns[1] != "name" {
		t.Fatalf("res = %+v", res)
	}
	if *res.Rows[0][1] != "ann" || !strings.HasPrefix(*res.Rows[0][2], "0x00ff10") || res.Rows[1][2] != nil {
		t.Fatalf("values = %v %v %v", *res.Rows[0][1], res.Rows[0][2], res.Rows[1][2])
	}

	ex, err := s.RunQuery(c.ID, "", "UPDATE users SET name = upper(name) WHERE id > 1", 0)
	if err != nil || ex.Kind != "exec" || ex.RowsAffected != 2 {
		t.Fatalf("exec = %+v %v", ex, err)
	}
	ret, err := s.RunQuery(c.ID, "", "INSERT INTO users (name) VALUES ('dan') RETURNING id", 0)
	if err != nil || ret.Kind != "rows" || len(ret.Rows) != 1 {
		t.Fatalf("returning = %+v %v", ret, err)
	}
	if _, err := s.RunQuery(c.ID, "", "SELEC nonsense", 0); err == nil {
		t.Fatal("expected SQL error")
	}

	// Read-only connections refuse writes.
	c.ReadOnly = true
	if _, err := s.SaveConnection(SaveConnectionInput{Connection: *c}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.RunQuery(c.ID, "", "DELETE FROM users", 0); err == nil {
		t.Fatal("read-only connection allowed a DELETE")
	}
	if r, err := s.RunQuery(c.ID, "", "SELECT count(*) FROM users", 0); err != nil || *r.Rows[0][0] != "4" {
		t.Fatalf("read-only select: %+v %v", r, err)
	}
	s.Disconnect(c.ID)
}

func TestReturnsRows(t *testing.T) {
	cases := map[string]bool{
		"select 1": true,
		"  /* x */ WITH a AS (SELECT 1) SELECT * FROM a": true,
		"-- c\nshow tables":                      true,
		"EXPLAIN ANALYZE SELECT 1":               true,
		"insert into t values (1)":               false,
		"delete from t where id = 1 returning *": true,
		"create table x (id int)":                false,
		"PRAGMA table_info(x)":                   true,
	}
	for q, want := range cases {
		if got := returnsRows(q); got != want {
			t.Errorf("returnsRows(%q) = %v, want %v", q, got, want)
		}
	}
}

func TestOpenDBBuildsDSNs(t *testing.T) {
	for _, c := range []Connection{
		{Driver: "postgres", Host: "h", Port: 5432, User: "u@x", Database: "d", SSLMode: "require"},
		{Driver: "mysql", Host: "h", Port: 3306, User: "u", Database: "d", SSLMode: "preferred"},
	} {
		db, err := openDB(c, "p:/@ss")
		if err != nil {
			t.Fatalf("%s: %v", c.Driver, err)
		}
		_ = db.Close()
	}
	if _, err := openDB(Connection{Driver: "sqlite", File: "relative.db"}, ""); err == nil {
		t.Fatal("relative sqlite path should be rejected")
	}
	if err := normalize(&Connection{Driver: "oracle"}); err == nil {
		t.Fatal("unknown driver should be rejected")
	}
}
