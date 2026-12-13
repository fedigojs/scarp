package database

import (
	"database/sql"
	"strings"
	"testing"
)

func ptr(s string) *string { return &s }

func TestBuildChangesPreview(t *testing.T) {
	cs := ChangeSet{
		Schema: "shop", Table: "users", KeyColumns: []string{"id"},
		Deletes: []map[string]*string{{"id": ptr("7")}},
		Updates: []RowUpdate{{Key: map[string]*string{"id": ptr("1")}, Set: map[string]CellValue{
			"name": {Text: "O'Brien"}, "note": {Null: true}, "is?": {Text: "$1"},
		}}},
		Inserts: []RowInsert{{Values: map[string]CellValue{"name": {Text: "x"}, "id": {Default: true}}}, {}},
	}
	stmts, err := buildChanges(Connection{Driver: "postgres"}, cs)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, st := range stmts {
		got = append(got, st.preview)
	}
	want := []string{
		`DELETE FROM "shop"."users" WHERE "id" = '7';`,
		`UPDATE "shop"."users" SET "is?" = '$1', "name" = 'O''Brien', "note" = NULL WHERE "id" = '1';`,
		`INSERT INTO "shop"."users" ("name") VALUES ('x');`,
		`INSERT INTO "shop"."users" DEFAULT VALUES;`,
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if stmts[1].sql != `UPDATE "shop"."users" SET "is?" = $1, "name" = $2, "note" = NULL WHERE "id" = $3` {
		t.Fatalf("sql: %s", stmts[1].sql)
	}
	my, err := buildChanges(Connection{Driver: "mysql"}, ChangeSet{
		Table: "t", KeyColumns: []string{"a", "b"},
		Updates: []RowUpdate{{Key: map[string]*string{"a": ptr("1"), "b": nil}, Set: map[string]CellValue{"c?": {Text: "?"}}}},
		Inserts: []RowInsert{{}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if my[0].preview != "UPDATE `t` SET `c?` = '?' WHERE `a` = '1' AND `b` IS NULL;" || my[1].preview != "INSERT INTO `t` () VALUES ();" {
		t.Fatalf("mysql: %q %q", my[0].preview, my[1].preview)
	}
	if _, err := buildChanges(Connection{Driver: "postgres"}, ChangeSet{Table: "t", Deletes: []map[string]*string{{}}}); err == nil {
		t.Fatal("delete without key columns was accepted")
	}
	if _, err := buildChanges(Connection{Driver: "postgres"}, ChangeSet{Table: "t", KeyColumns: []string{"id"}, Deletes: []map[string]*string{{"x": ptr("1")}}}); err == nil {
		t.Fatal("delete without the key value was accepted")
	}
}

func sqliteEditFixture(t *testing.T) (*Service, *Connection) {
	t.Helper()
	s := newTestService(t)
	file := makeSQLite(t)
	db, err := sql.Open("sqlite", "file:"+file)
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		`CREATE TABLE items (id INTEGER PRIMARY KEY, name TEXT NOT NULL, qty INTEGER DEFAULT 1)`,
		`INSERT INTO items (id, name, qty) VALUES (1, 'a', 1), (2, 'b', 2), (3, 'c', 3)`,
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
	return s, c
}

func names(t *testing.T, s *Service, sid string) string {
	t.Helper()
	d, err := s.SessionTableData(sid, TableDataRequest{Table: "items", OrderBy: "id"})
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, r := range d.Rows {
		out = append(out, *r[1])
	}
	return strings.Join(out, ",")
}

func TestApplyTableChangesSQLite(t *testing.T) {
	s, c := sqliteEditFixture(t)
	defer s.CloseAll()
	info, err := s.OpenSession(c.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	sid := info.ID
	defer s.CloseSession(sid)

	res, err := s.ApplyTableChanges(sid, ChangeSet{
		Table: "items", KeyColumns: []string{"id"},
		Deletes: []map[string]*string{{"id": ptr("3")}},
		Updates: []RowUpdate{{Key: map[string]*string{"id": ptr("1")}, Set: map[string]CellValue{"name": {Text: "A"}}}},
		Inserts: []RowInsert{{Values: map[string]CellValue{"name": {Text: "d"}, "qty": {Default: true}}}},
	})
	if err != nil || res.Error != "" || res.Applied != 3 {
		t.Fatalf("apply: %v %+v", err, res)
	}
	if got := names(t, s, sid); got != "A,b,d" {
		t.Fatalf("rows: %s", got)
	}

	// A failing change rolls back the whole batch and points at itself.
	res, err = s.ApplyTableChanges(sid, ChangeSet{
		Table: "items", KeyColumns: []string{"id"},
		Updates: []RowUpdate{
			{Key: map[string]*string{"id": ptr("2")}, Set: map[string]CellValue{"name": {Text: "B"}}},
			{Key: map[string]*string{"id": ptr("99")}, Set: map[string]CellValue{"name": {Text: "?"}}},
		},
	})
	if err != nil || res.Error == "" || res.FailedKind != "update" || res.FailedIndex != 1 {
		t.Fatalf("missing row: %v %+v", err, res)
	}
	if got := names(t, s, sid); got != "A,b,d" {
		t.Fatalf("batch was not rolled back: %s", got)
	}

	// Manual mode: changes stay in the transaction until commit or rollback.
	if _, err := s.SetSessionManual(sid, true); err != nil {
		t.Fatal(err)
	}
	res, _ = s.ApplyTableChanges(sid, ChangeSet{
		Table: "items", KeyColumns: []string{"id"},
		Deletes: []map[string]*string{{"id": ptr("2")}},
	})
	if res.Error != "" || !res.Session.InTx {
		t.Fatalf("manual apply: %+v", res)
	}
	if got := names(t, s, sid); got != "A,d" {
		t.Fatalf("own changes not visible: %s", got)
	}
	if _, err := s.SetSessionManual(sid, false); err == nil {
		t.Fatal("left manual mode with an open transaction")
	}
	if _, err := s.EndTransaction(sid, false); err != nil {
		t.Fatal(err)
	}
	if got := names(t, s, sid); got != "A,b,d" {
		t.Fatalf("rollback: %s", got)
	}
	r, err := s.SessionRun(sid, "", "", "DELETE FROM items WHERE id = 2", 0)
	if err != nil || !r.Session.InTx || r.Session.Pending < 1 {
		t.Fatalf("run in tx: %v %+v", err, r)
	}
	if _, err := s.EndTransaction(sid, true); err != nil {
		t.Fatal(err)
	}
	if got := names(t, s, sid); got != "A,d" {
		t.Fatalf("commit: %s", got)
	}
}

func TestSessionKeepsState(t *testing.T) {
	s, c := sqliteEditFixture(t)
	defer s.CloseAll()
	info, _ := s.OpenSession(c.ID, "")
	defer s.CloseSession(info.ID)
	if _, err := s.SessionRun(info.ID, "", "", "CREATE TEMP TABLE scratch (x int)", 0); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SessionRun(info.ID, "", "", "INSERT INTO scratch VALUES (1)", 0); err != nil {
		t.Fatal(err)
	}
	r, err := s.SessionRun(info.ID, "", "", "SELECT count(*) FROM scratch", 0)
	if err != nil || *r.Result.Rows[0][0] != "1" {
		t.Fatalf("temp table not kept in the session: %v", err)
	}
	s.CloseSession(info.ID)
	if _, err := s.SessionRun(info.ID, "", "", "SELECT 1", 0); err == nil {
		t.Fatal("closed session still runs")
	}
}

func TestApplyTableChangesPostgresLive(t *testing.T) {
	s := newTestService(t)
	c := liveConnection(t, s, "SCARP_TEST_PG")
	defer s.CloseAll()
	for _, q := range []string{
		`DROP TABLE IF EXISTS scarp_edit`,
		`CREATE TABLE scarp_edit (id serial PRIMARY KEY, name text NOT NULL, qty int DEFAULT 5, at timestamptz, flag boolean, data jsonb)`,
		`INSERT INTO scarp_edit (name, qty, at, flag) VALUES ('a', 1, '2026-12-01T10:00:00Z', true), ('b', 2, NULL, false)`,
	} {
		if _, err := s.RunQuery(c.ID, "", q, 0); err != nil {
			t.Fatal(q, err)
		}
	}
	defer func() { _, _ = s.RunQuery(c.ID, "", `DROP TABLE IF EXISTS scarp_edit`, 0) }()
	info, err := s.OpenSession(c.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	sid := info.ID
	defer s.CloseSession(sid)
	page, err := s.SessionTableData(sid, TableDataRequest{Schema: "public", Table: "scarp_edit", OrderBy: "id"})
	if err != nil {
		t.Fatal(err)
	}
	// Values read from the grid go back unchanged as keys and as new values.
	at := page.Rows[0][3]
	res, err := s.ApplyTableChanges(sid, ChangeSet{
		Schema: "public", Table: "scarp_edit", KeyColumns: []string{"id"},
		Updates: []RowUpdate{{Key: map[string]*string{"id": page.Rows[0][0]}, Set: map[string]CellValue{
			"qty": {Text: "42"}, "at": {Text: *at}, "flag": {Text: "false"}, "data": {Text: `{"k": [1, 2]}`},
		}}, {Key: map[string]*string{"id": page.Rows[1][0]}, Set: map[string]CellValue{"qty": {Default: true}}}},
		Inserts: []RowInsert{{Values: map[string]CellValue{"name": {Text: "c"}, "id": {Default: true}}}},
	})
	if err != nil || res.Error != "" {
		t.Fatalf("apply: %v %+v", err, res)
	}
	r, err := s.SessionRun(sid, "", "", `SELECT string_agg(name || ':' || qty || ':' || coalesce(data->>'k', '-'), ',' ORDER BY id) FROM scarp_edit`, 0)
	if err != nil {
		t.Fatal(err)
	}
	if got := *r.Result.Rows[0][0]; got != "a:42:[1, 2],b:5:-,c:5:-" {
		t.Fatalf("rows: %s", got)
	}
	// A bad value fails the batch and, in manual mode, keeps the transaction usable.
	if _, err := s.SetSessionManual(sid, true); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SessionRun(sid, "public", "", `UPDATE scarp_edit SET name = 'x' WHERE id = 1`, 0); err != nil {
		t.Fatal(err)
	}
	res, _ = s.ApplyTableChanges(sid, ChangeSet{
		Schema: "public", Table: "scarp_edit", KeyColumns: []string{"id"},
		Updates: []RowUpdate{{Key: map[string]*string{"id": ptr("2")}, Set: map[string]CellValue{"qty": {Text: "not a number"}}}},
	})
	if res.Error == "" {
		t.Fatal("bad value was accepted")
	}
	if _, err := s.SessionRun(sid, "", "", `SELECT 1`, 0); err != nil {
		t.Fatalf("transaction aborted after a failed statement: %v", err)
	}
	if _, err := s.SessionRun(sid, "", "", `SELECT nonsense_column FROM scarp_edit`, 0); err == nil {
		t.Fatal("bad query succeeded")
	}
	if _, err := s.EndTransaction(sid, true); err != nil {
		t.Fatal(err)
	}
	r, _ = s.SessionRun(sid, "", "", `SELECT name FROM scarp_edit WHERE id = 1`, 0)
	if *r.Result.Rows[0][0] != "x" {
		t.Fatalf("commit lost the update: %s", *r.Result.Rows[0][0])
	}
}

func TestApplyTableChangesMySQLLive(t *testing.T) {
	s := newTestService(t)
	c := liveConnection(t, s, "SCARP_TEST_MYSQL")
	defer s.CloseAll()
	for _, q := range []string{
		"CREATE DATABASE IF NOT EXISTS scarp_edit",
		"DROP TABLE IF EXISTS scarp_edit.items",
		"CREATE TABLE scarp_edit.items (id int AUTO_INCREMENT PRIMARY KEY, name varchar(20) NOT NULL, qty int DEFAULT 5)",
		"INSERT INTO scarp_edit.items (name, qty) VALUES ('a', 1), ('b', 2)",
	} {
		if _, err := s.RunQuery(c.ID, "", q, 0); err != nil {
			t.Fatal(q, err)
		}
	}
	defer func() { _, _ = s.RunQuery(c.ID, "", "DROP DATABASE IF EXISTS scarp_edit", 0) }()
	info, err := s.OpenSession(c.ID, "scarp_edit")
	if err != nil {
		t.Fatal(err)
	}
	defer s.CloseSession(info.ID)
	res, err := s.ApplyTableChanges(info.ID, ChangeSet{
		Schema: "scarp_edit", Table: "items", KeyColumns: []string{"id"},
		Deletes: []map[string]*string{{"id": ptr("1")}},
		Updates: []RowUpdate{{Key: map[string]*string{"id": ptr("2")}, Set: map[string]CellValue{"qty": {Default: true}}}},
		Inserts: []RowInsert{{Values: map[string]CellValue{"name": {Text: "c"}, "qty": {Text: "7"}}}},
	})
	if err != nil || res.Error != "" {
		t.Fatalf("apply: %v %+v", err, res)
	}
	r, err := s.SessionRun(info.ID, "", "", "SELECT GROUP_CONCAT(CONCAT(name, ':', qty) ORDER BY id) FROM items", 0)
	if err != nil {
		t.Fatal(err)
	}
	if got := *r.Result.Rows[0][0]; got != "b:5,c:7" {
		t.Fatalf("rows: %s", got)
	}
}
