package database

import (
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestExplorerSQLite(t *testing.T) {
	s := newTestService(t)
	file := makeSQLite(t)
	db, err := sql.Open("sqlite", "file:"+file)
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		`CREATE TABLE posts (id INTEGER PRIMARY KEY, user_id INTEGER REFERENCES users(id) ON DELETE CASCADE, title TEXT)`,
		`CREATE INDEX posts_user ON posts(user_id)`,
		`CREATE TRIGGER posts_touch AFTER INSERT ON posts BEGIN SELECT 1; END`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	_ = db.Close()
	c, err := s.SaveConnection(SaveConnectionInput{Connection: Connection{Driver: "sqlite", File: file}})
	if err != nil {
		t.Fatal(err)
	}
	dbs, err := s.ListDatabases(c.ID)
	if err != nil || len(dbs) != 1 || dbs[0].Name != "main" {
		t.Fatalf("databases = %+v %v", dbs, err)
	}
	objs, err := s.ListObjects(c.ID, "", "main")
	if err != nil {
		t.Fatal(err)
	}
	kinds := map[string]string{}
	for _, o := range objs {
		kinds[o.Name] = o.Kind
	}
	if kinds["users"] != "table" || kinds["names"] != "view" || kinds["posts_touch"] != "trigger" {
		t.Fatalf("objects = %+v", objs)
	}
	d, err := s.GetTableDetails(c.ID, "", "main", "posts")
	if err != nil {
		t.Fatal(err)
	}
	if len(d.Columns) != 3 || d.Columns[1].ForeignKey != "users.id" || len(d.Indexes) != 1 || len(d.Triggers) != 1 || len(d.ForeignKeys) != 1 {
		t.Fatalf("details = %+v", d)
	}
	page, err := s.GetTableData(c.ID, TableDataRequest{Table: "users", OrderBy: "name", Desc: true, Limit: 2, Count: true, Where: "id > 0"})
	if err != nil {
		t.Fatal(err)
	}
	if page.Total != 3 || len(page.Rows) != 2 || !page.Truncated || *page.Rows[0][1] != "cid" {
		t.Fatalf("page = %+v", page)
	}
	page2, err := s.GetTableData(c.ID, TableDataRequest{Table: "users", OrderBy: "name", Desc: true, Limit: 2, Offset: 2})
	if err != nil || len(page2.Rows) != 1 || page2.Truncated || page2.Total != -1 {
		t.Fatalf("page2 = %+v %v", page2, err)
	}
	if _, err := s.GetTableData(c.ID, TableDataRequest{Table: "users", Where: "1=1; DROP TABLE users"}); err == nil {
		t.Fatal("a second statement in the filter was accepted")
	}
	ddl, err := s.GenerateDDL(c.ID, "", "main", "posts", "table", "")
	if err != nil || !strings.Contains(ddl, "CREATE TABLE posts") || !strings.Contains(ddl, "CREATE INDEX posts_user") {
		t.Fatalf("ddl = %q %v", ddl, err)
	}
}

func TestDetectInSubfolders(t *testing.T) {
	root := t.TempDir()
	for _, d := range []string{"fem.backend", "node_modules/pkg", ".venv"} {
		if err := os.MkdirAll(filepath.Join(root, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	body := "# Database (local Docker PostgreSQL)\nDB_NAME=fem_prod_1109\nDB_USER=postgres\nDB_PASSWORD=postgres\nDB_HOST=localhost\nDB_PORT=5432\n"
	for _, p := range []string{"fem.backend/.env", "node_modules/pkg/.env", ".venv/.env"} {
		if err := os.WriteFile(filepath.Join(root, p), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	found := detectInProject(root)
	if len(found) != 1 {
		t.Fatalf("found = %+v", found)
	}
	f := found[0]
	if f.Driver != "postgres" || f.Database != "fem_prod_1109" || f.User != "postgres" || f.Password != "postgres" ||
		f.Port != 5432 || !strings.HasPrefix(f.Source, "fem.backend/.env:5") || f.Name != "fem_prod_1109 (fem.backend)" {
		t.Fatalf("found = %+v", f)
	}
}

// Live tests: SCARP_TEST_PG=postgres://postgres@127.0.0.1:5432/postgres and
// SCARP_TEST_MYSQL=mysql://root@127.0.0.1:3306/ run the explorer against real servers.

func liveConnection(t *testing.T, s *Service, env string) *Connection {
	t.Helper()
	raw := os.Getenv(env)
	if raw == "" {
		t.Skipf("%s not set", env)
	}
	p, err := parseConnectionURL(raw)
	if err != nil {
		t.Fatal(err)
	}
	p.SSLMode = map[string]string{"postgres": "disable", "mysql": "disabled"}[p.Driver]
	c, err := s.SaveConnection(SaveConnectionInput{Connection: p.Connection, Password: p.Password})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestExplorerPostgresLive(t *testing.T) {
	s := newTestService(t)
	c := liveConnection(t, s, "SCARP_TEST_PG")
	defer s.CloseAll()
	setup := []string{
		`DROP DATABASE IF EXISTS scarp_explorer`,
		`CREATE DATABASE scarp_explorer`,
	}
	for _, q := range setup {
		if _, err := s.RunQuery(c.ID, "", q, 0); err != nil {
			t.Fatal(q, err)
		}
	}
	defer func() {
		s.closePool(c.ID)
		_, _ = s.RunQuery(c.ID, "", `DROP DATABASE IF EXISTS scarp_explorer`, 0)
	}()
	target := QueryTarget{Database: "scarp_explorer"}
	for _, q := range []string{
		`CREATE SCHEMA shop`,
		`CREATE TYPE shop.status AS ENUM ('new', 'paid')`,
		`CREATE TABLE shop.users (id serial PRIMARY KEY, email text NOT NULL UNIQUE, note text DEFAULT 'x')`,
		`COMMENT ON TABLE shop.users IS 'People'`,
		`CREATE TABLE shop.orders (id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY, user_id int NOT NULL REFERENCES shop.users(id) ON DELETE CASCADE, status shop.status, total numeric(10,2) CHECK (total >= 0))`,
		`CREATE INDEX orders_user ON shop.orders (user_id)`,
		`CREATE VIEW shop.paid AS SELECT * FROM shop.orders WHERE status = 'paid'`,
		`CREATE MATERIALIZED VIEW shop.stats AS SELECT count(*) AS n FROM shop.orders`,
		`CREATE SEQUENCE shop.invoice_no START 100`,
		`CREATE FUNCTION shop.touch() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RETURN NEW; END $$`,
		`CREATE TRIGGER orders_touch BEFORE UPDATE ON shop.orders FOR EACH ROW EXECUTE FUNCTION shop.touch()`,
		`CREATE FUNCTION shop.add(a int, b int) RETURNS int LANGUAGE sql AS 'SELECT a + b'`,
		`INSERT INTO shop.users (email) SELECT 'u' || g || '@x' FROM generate_series(1, 25) g`,
		`CREATE TABLE public.plain (id int)`,
	} {
		if _, err := s.RunQueryIn(c.ID, target, "", q, 0); err != nil {
			t.Fatal(q, err)
		}
	}

	dbs, err := s.ListDatabases(c.ID)
	if err != nil {
		t.Fatal(err)
	}
	var found bool
	for _, d := range dbs {
		if d.Name == "scarp_explorer" {
			found = d.SizeBytes > 0 && !d.Current
		}
	}
	if !found {
		t.Fatalf("databases = %+v", dbs)
	}
	schemas, err := s.ListSchemas(c.ID, "scarp_explorer")
	if err != nil || len(schemas) != 2 || schemas[0].Name != "public" || schemas[1].Name != "shop" || schemas[1].Tables != 2 {
		t.Fatalf("schemas = %+v %v", schemas, err)
	}
	objs, err := s.ListObjects(c.ID, "scarp_explorer", "shop")
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, o := range objs {
		got[o.Kind+":"+o.Name] = o.Detail
	}
	for _, want := range []string{"table:users", "table:orders", "view:paid", "matview:stats", "sequence:invoice_no", "function:touch", "function:add", "type:status"} {
		if _, ok := got[want]; !ok {
			t.Errorf("missing %s in %v", want, got)
		}
	}
	if got["function:add"] != "a integer, b integer" || got["type:status"] != "enum" {
		t.Errorf("details: %v", got)
	}

	d, err := s.GetTableDetails(c.ID, "scarp_explorer", "shop", "orders")
	if err != nil {
		t.Fatal(err)
	}
	if len(d.Columns) != 4 || !d.Columns[0].PrimaryKey || d.Columns[1].ForeignKey != "users.id" || d.Columns[2].Type != "shop.status" {
		t.Fatalf("columns = %+v", d.Columns)
	}
	if len(d.Keys) != 2 || d.Keys[0].Kind != "primary" || len(d.ForeignKeys) != 1 || !strings.Contains(d.ForeignKeys[0].Definition, "ON DELETE CASCADE") ||
		len(d.Indexes) != 2 || len(d.Triggers) != 1 {
		t.Fatalf("details = %+v", d)
	}

	page, err := s.GetTableData(c.ID, TableDataRequest{Database: "scarp_explorer", Schema: "shop", Table: "users", OrderBy: "id", Desc: true, Limit: 10, Offset: 10, Count: true, Where: "email LIKE 'u%'"})
	if err != nil || page.Total != 25 || len(page.Rows) != 10 || *page.Rows[0][0] != "15" || !page.Truncated {
		t.Fatalf("page = %+v %v", page, err)
	}

	// Schema switch: unqualified names resolve in the chosen schema, and the session is reset.
	r, err := s.RunQueryIn(c.ID, QueryTarget{Database: "scarp_explorer", Schema: "shop"}, "", "SELECT count(*) FROM users", 0)
	if err != nil || *r.Rows[0][0] != "25" {
		t.Fatalf("schema switch: %+v %v", r, err)
	}
	for range 6 { // more than the pool size: every session must be back on the default path
		r, err = s.RunQueryIn(c.ID, target, "", "SHOW search_path", 0)
		if err != nil || strings.Contains(*r.Rows[0][0], "shop") {
			t.Fatalf("search_path leaked: %+v %v", r, err)
		}
	}

	for kind, name := range map[string]string{"table": "orders", "view": "paid", "matview": "stats", "sequence": "invoice_no", "type": "status"} {
		ddl, err := s.GenerateDDL(c.ID, "scarp_explorer", "shop", name, kind, "")
		if err != nil || !strings.HasPrefix(ddl, "CREATE") {
			t.Errorf("%s ddl = %q %v", kind, ddl, err)
		}
	}
	ddl, _ := s.GenerateDDL(c.ID, "scarp_explorer", "shop", "users", "table", "")
	if !strings.Contains(ddl, `"email" text NOT NULL`) || !strings.Contains(ddl, "UNIQUE (email)") || !strings.Contains(ddl, "COMMENT ON TABLE") {
		t.Errorf("users ddl = %s", ddl)
	}
	if ddl, err := s.GenerateDDL(c.ID, "scarp_explorer", "shop", "add", "function", "integer, integer"); err != nil || !strings.Contains(ddl, "CREATE OR REPLACE FUNCTION shop.add") {
		t.Errorf("function ddl = %q %v", ddl, err)
	}
	// Recreating the table from its DDL works.
	ddl, _ = s.GenerateDDL(c.ID, "scarp_explorer", "shop", "orders", "table", "")
	for _, q := range []string{
		"ALTER TABLE shop.orders RENAME TO orders_old", "ALTER INDEX shop.orders_user RENAME TO orders_user_old",
		"ALTER TABLE shop.orders_old RENAME CONSTRAINT orders_pkey TO op", "ALTER TABLE shop.orders_old RENAME CONSTRAINT orders_user_id_fkey TO of",
		"ALTER TABLE shop.orders_old RENAME CONSTRAINT orders_total_check TO oc", "DROP TRIGGER orders_touch ON shop.orders_old",
	} {
		if _, err := s.RunQueryIn(c.ID, target, "", q, 0); err != nil {
			t.Fatal(q, err)
		}
	}
	for _, st := range splitSQL(ddl) {
		if _, err := s.RunQueryIn(c.ID, target, "", st, 0); err != nil {
			t.Fatalf("replaying DDL %q: %v", st, err)
		}
	}
}

func TestExplorerMySQLLive(t *testing.T) {
	s := newTestService(t)
	c := liveConnection(t, s, "SCARP_TEST_MYSQL")
	defer s.CloseAll()
	for _, q := range []string{
		"DROP DATABASE IF EXISTS scarp_explorer",
		"CREATE DATABASE scarp_explorer",
		"CREATE TABLE scarp_explorer.users (id int AUTO_INCREMENT PRIMARY KEY, email varchar(100) NOT NULL UNIQUE)",
		"CREATE TABLE scarp_explorer.orders (id int PRIMARY KEY, user_id int, KEY by_user (user_id), CONSTRAINT fk_user FOREIGN KEY (user_id) REFERENCES scarp_explorer.users(id))",
		"CREATE VIEW scarp_explorer.v AS SELECT id FROM scarp_explorer.users",
		"CREATE FUNCTION scarp_explorer.one() RETURNS int DETERMINISTIC RETURN 1",
		"INSERT INTO scarp_explorer.users (email) VALUES ('a'), ('b'), ('c')",
	} {
		if _, err := s.RunQuery(c.ID, "", q, 0); err != nil {
			t.Fatal(q, err)
		}
	}
	defer func() { _, _ = s.RunQuery(c.ID, "", "DROP DATABASE IF EXISTS scarp_explorer", 0) }()
	dbs, err := s.ListDatabases(c.ID)
	if err != nil {
		t.Fatal(err)
	}
	sys := 0
	seen := false
	for _, d := range dbs {
		if d.System {
			sys++
		}
		seen = seen || d.Name == "scarp_explorer"
	}
	if !seen || sys < 3 {
		t.Fatalf("databases = %+v", dbs)
	}
	objs, err := s.ListObjects(c.ID, "scarp_explorer", "scarp_explorer")
	if err != nil || len(objs) != 4 {
		t.Fatalf("objects = %+v %v", objs, err)
	}
	d, err := s.GetTableDetails(c.ID, "scarp_explorer", "scarp_explorer", "orders")
	if err != nil || d.Columns[1].ForeignKey != "users.id" || len(d.ForeignKeys) != 1 || len(d.Indexes) != 2 || d.Keys[0].Kind != "primary" {
		t.Fatalf("details = %+v %v", d, err)
	}
	page, err := s.GetTableData(c.ID, TableDataRequest{Database: "scarp_explorer", Schema: "scarp_explorer", Table: "users", OrderBy: "email", Desc: true, Limit: 2, Count: true})
	if err != nil || page.Total != 3 || *page.Rows[0][1] != "c" {
		t.Fatalf("page = %+v %v", page, err)
	}
	// The console follows the chosen database.
	r, err := s.RunQueryIn(c.ID, QueryTarget{Database: "scarp_explorer"}, "", "SELECT count(*) FROM users", 0)
	if err != nil || *r.Rows[0][0] != "3" {
		t.Fatalf("database switch: %+v %v", r, err)
	}
	for kind, name := range map[string]string{"table": "orders", "view": "v", "function": "one"} {
		ddl, err := s.GenerateDDL(c.ID, "scarp_explorer", "scarp_explorer", name, kind, "")
		if err != nil || !strings.HasPrefix(ddl, "CREATE") {
			t.Errorf("%s ddl = %q %v", kind, ddl, err)
		}
	}
}
