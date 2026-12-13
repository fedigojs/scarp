package database

import (
	"strings"
	"testing"
)

// Submit from the table grid: all or nothing, also inside an open manual transaction, and no
// change may hit a row other than the one edited.

func applyOK(t *testing.T, s *Service, sid string, cs ChangeSet) {
	t.Helper()
	res, err := s.ApplyTableChanges(sid, cs)
	if err != nil || res.Error != "" {
		t.Fatalf("apply: %v %+v", err, res)
	}
}

func scalar(t *testing.T, s *Service, sid, q string) string {
	t.Helper()
	r, err := s.SessionRun(sid, "", "", q, 0)
	if err != nil {
		t.Fatalf("%s: %v", q, err)
	}
	if v := r.Result.Rows[0][0]; v != nil {
		return *v
	}
	return "NULL"
}

// failMidBatch submits a good change followed by a bad one and checks that neither landed, and
// that in manual mode the work done earlier in the transaction is still there.
func failMidBatch(t *testing.T, s *Service, sid, schema, table, list string) {
	t.Helper()
	before := scalar(t, s, sid, list)
	res, err := s.ApplyTableChanges(sid, ChangeSet{
		Schema: schema, Table: table, KeyColumns: []string{"id"},
		Deletes: []map[string]*string{{"id": ptr("1")}},
		Updates: []RowUpdate{{Key: map[string]*string{"id": ptr("2")}, Set: map[string]CellValue{"name": {Text: "changed"}}}},
		Inserts: []RowInsert{{Values: map[string]CellValue{"name": {Null: true}}}}, // NOT NULL: fails last
	})
	if err != nil || res.Error == "" || res.FailedKind != "insert" || res.FailedIndex != 0 || res.Applied != 0 {
		t.Fatalf("want a failed insert and nothing applied, got %v %+v", err, res)
	}
	if got := scalar(t, s, sid, list); got != before {
		t.Fatalf("partial submit left changes behind: %s -> %s", before, got)
	}
}

func TestSubmitIsAllOrNothingSQLite(t *testing.T) {
	s, c := sqliteEditFixture(t)
	defer s.CloseAll()
	info, err := s.OpenSession(c.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	sid := info.ID
	defer s.CloseSession(sid)
	list := "SELECT group_concat(id || ':' || name, ',') FROM (SELECT * FROM items ORDER BY id)"

	failMidBatch(t, s, sid, "", "items", list)

	// Manual mode: earlier work in the transaction survives a failed submit.
	if _, err := s.SetSessionManual(sid, true); err != nil {
		t.Fatal(err)
	}
	applyOK(t, s, sid, ChangeSet{
		Table: "items", KeyColumns: []string{"id"},
		Updates: []RowUpdate{{Key: map[string]*string{"id": ptr("3")}, Set: map[string]CellValue{"name": {Text: "kept"}}}},
	})
	failMidBatch(t, s, sid, "", "items", list)
	if got := scalar(t, s, sid, "SELECT name FROM items WHERE id = 3"); got != "kept" {
		t.Fatalf("earlier change in the transaction was lost: %s", got)
	}
	if _, err := s.EndTransaction(sid, true); err != nil {
		t.Fatal(err)
	}
	if got := scalar(t, s, sid, list); got != "1:a,2:b,3:kept" {
		t.Fatalf("after commit: %s", got)
	}
}

func TestSubmitKeepsNullEmptyAndTextApartSQLite(t *testing.T) {
	s, c := sqliteEditFixture(t)
	defer s.CloseAll()
	info, _ := s.OpenSession(c.ID, "")
	sid := info.ID
	defer s.CloseSession(sid)
	if _, err := s.SessionRun(sid, "", "", "CREATE TABLE notes (id INTEGER PRIMARY KEY, body TEXT)", 0); err != nil {
		t.Fatal(err)
	}
	applyOK(t, s, sid, ChangeSet{Table: "notes", KeyColumns: []string{"id"}, Inserts: []RowInsert{
		{Values: map[string]CellValue{"id": {Text: "1"}, "body": {Text: ""}}},
		{Values: map[string]CellValue{"id": {Text: "2"}, "body": {Null: true}}},
		{Values: map[string]CellValue{"id": {Text: "3"}, "body": {Text: "NULL"}}},
		{Values: map[string]CellValue{"id": {Text: "4"}, "body": {Text: "emoji 🚀 'quote' \"dq\" \\ ;--"}}},
	}})
	got := scalar(t, s, sid, "SELECT group_concat(id || '=' || quote(body), '|') FROM (SELECT * FROM notes ORDER BY id)")
	want := `1=''|2=NULL|3='NULL'|4='emoji 🚀 ''quote'' "dq" \ ;--'`
	if got != want {
		t.Fatalf("values:\n got %s\nwant %s", got, want)
	}
}

func TestSubmitRefusesKeyMatchingSeveralRowsSQLite(t *testing.T) {
	s, c := sqliteEditFixture(t)
	defer s.CloseAll()
	info, _ := s.OpenSession(c.ID, "")
	sid := info.ID
	defer s.CloseSession(sid)
	for _, q := range []string{
		"CREATE TABLE tags (code TEXT, label TEXT)",
		"INSERT INTO tags VALUES (NULL, 'x'), (NULL, 'y'), ('a', 'z')",
	} {
		if _, err := s.SessionRun(sid, "", "", q, 0); err != nil {
			t.Fatal(err)
		}
	}
	// A key with NULL matches both NULL rows: nothing may be deleted.
	res, _ := s.ApplyTableChanges(sid, ChangeSet{
		Table: "tags", KeyColumns: []string{"code"},
		Deletes: []map[string]*string{{"code": nil}},
	})
	if res.Error == "" || !strings.Contains(res.Error, "2 rows") {
		t.Fatalf("want a refusal, got %+v", res)
	}
	if got := scalar(t, s, sid, "SELECT count(*) FROM tags"); got != "3" {
		t.Fatalf("rows deleted anyway: %s left", got)
	}
}

func TestSubmitLive(t *testing.T) {
	for _, env := range []string{"SCARP_TEST_PG", "SCARP_TEST_MYSQL"} {
		t.Run(env, func(t *testing.T) {
			s := newTestService(t)
			c := liveConnection(t, s, env)
			defer s.CloseAll()
			schema, table, setup := "public", "scarp_submit", []string{
				"DROP TABLE IF EXISTS scarp_submit",
				"CREATE TABLE scarp_submit (id int PRIMARY KEY, name varchar(20) NOT NULL, qty int)",
			}
			if c.Driver == "mysql" {
				schema = "scarp_submit"
				setup = []string{
					"DROP DATABASE IF EXISTS scarp_submit",
					"CREATE DATABASE scarp_submit",
					"CREATE TABLE scarp_submit.scarp_submit (id int PRIMARY KEY, name varchar(20) NOT NULL, qty int)",
				}
				defer func() { _, _ = s.RunQuery(c.ID, "", "DROP DATABASE IF EXISTS scarp_submit", 0) }()
			} else {
				defer func() { _, _ = s.RunQuery(c.ID, "", "DROP TABLE IF EXISTS scarp_submit", 0) }()
			}
			for _, q := range append(setup, "INSERT INTO "+qualify(c.Driver, schema, table)+" VALUES (1, 'a', 1), (2, 'b', 2), (3, 'c', 3)") {
				if _, err := s.RunQuery(c.ID, "", q, 0); err != nil {
					t.Fatal(q, err)
				}
			}
			info, err := s.OpenSession(c.ID, map[string]string{"mysql": "scarp_submit"}[c.Driver])
			if err != nil {
				t.Fatal(err)
			}
			sid := info.ID
			defer s.CloseSession(sid)
			q := qualify(c.Driver, schema, table)
			list := "SELECT string_agg(id || ':' || name || ':' || coalesce(qty::text, '-'), ',' ORDER BY id) FROM " + q
			if c.Driver == "mysql" {
				list = "SELECT GROUP_CONCAT(CONCAT(id, ':', name, ':', IFNULL(qty, '-')) ORDER BY id) FROM " + q
			}

			// Saving a cell with the value it already has is not "row not found".
			applyOK(t, s, sid, ChangeSet{
				Schema: schema, Table: table, KeyColumns: []string{"id"},
				Updates: []RowUpdate{{Key: map[string]*string{"id": ptr("1")}, Set: map[string]CellValue{"name": {Text: "a"}}}},
			})

			failMidBatch(t, s, sid, schema, table, list)

			if _, err := s.SetSessionManual(sid, true); err != nil {
				t.Fatal(err)
			}
			applyOK(t, s, sid, ChangeSet{
				Schema: schema, Table: table, KeyColumns: []string{"id"},
				Updates: []RowUpdate{{Key: map[string]*string{"id": ptr("3")}, Set: map[string]CellValue{"qty": {Null: true}}}},
			})
			failMidBatch(t, s, sid, schema, table, list)
			if _, err := s.SessionRun(sid, "", "", "SELECT 1", 0); err != nil {
				t.Fatalf("transaction unusable after a failed submit: %v", err)
			}
			if _, err := s.EndTransaction(sid, true); err != nil {
				t.Fatal(err)
			}
			if got := scalar(t, s, sid, list); got != "1:a:1,2:b:2,3:c:-" {
				t.Fatalf("after commit: %s", got)
			}
		})
	}
}
