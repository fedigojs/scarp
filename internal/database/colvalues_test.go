package database

import (
	"fmt"
	"strings"
	"testing"
)

func valuesText(v *ColumnValues) string {
	var out []string
	for _, x := range v.Values {
		s := "NULL"
		if x.Value != nil {
			s = *x.Value
		}
		out = append(out, fmt.Sprintf("%s:%d", s, x.Count))
	}
	return strings.Join(out, ",")
}

// checkColumnValues runs the same checks on any driver; the table must exist in the session.
func checkColumnValues(t *testing.T, s *Service, sid, schema, table string) {
	t.Helper()
	req := ColumnValuesRequest{Schema: schema, Table: table, Column: "status"}
	v, err := s.SessionColumnValues(sid, req)
	if err != nil {
		t.Fatal(err)
	}
	if got := valuesText(v); got != "new:3,done:2,Old_%:1,NULL:1" {
		t.Fatalf("values = %s", got)
	}
	if v.More {
		t.Fatal("more set without more values")
	}

	req.Limit = 2
	if v, _ = s.SessionColumnValues(sid, req); !v.More || len(v.Values) != 2 {
		t.Fatalf("limit: %+v", v)
	}

	// Search is case-insensitive and treats % and _ as plain text.
	req.Limit, req.Search = 0, "D_%"
	if v, err = s.SessionColumnValues(sid, req); err != nil || valuesText(v) != "Old_%:1" {
		t.Fatalf("search: %v %v", err, v)
	}

	req.Search, req.Where = "", "qty > 1"
	if v, err = s.SessionColumnValues(sid, req); err != nil || valuesText(v) != "new:2,done:1,NULL:1" {
		t.Fatalf("where: %v %v", err, valuesText(v))
	}

	req = ColumnValuesRequest{Schema: schema, Table: table, Column: "qty", Range: true}
	if v, err = s.SessionColumnValues(sid, req); err != nil || *v.Min != "1" || *v.Max != "9" {
		t.Fatalf("range: %v %+v", err, v)
	}

	// A value read back works as a literal in a filter.
	req = ColumnValuesRequest{Schema: schema, Table: table, Column: "at", Range: true}
	if v, err = s.SessionColumnValues(sid, req); err != nil || v.Min == nil {
		t.Fatalf("date range: %v %+v", err, v)
	}
	d, err := s.SessionTableData(sid, TableDataRequest{Schema: schema, Table: table, Where: "at = " + quoteLiteral(*v.Min)})
	if err != nil || len(d.Rows) != 1 {
		t.Fatalf("value as literal %q: %v %v", *v.Min, err, d)
	}

	if _, err = s.SessionColumnValues(sid, ColumnValuesRequest{Schema: schema, Table: table, Column: "status", Where: "1=1; DROP TABLE x"}); err == nil {
		t.Fatal("two statements accepted")
	}
}

var colValuesRows = []string{
	`('new', 1, '2026-12-01 10:00:00')`, `('new', 2, '2026-12-02 10:00:00')`, `('new', 3, '2026-12-03 10:00:00')`,
	`('done', 1, '2026-12-04 10:00:00')`, `('done', 4, '2026-12-05 10:00:00')`, `(NULL, 9, '2026-12-06 10:00:00')`,
	`('Old_%', 1, '2026-12-07 10:00:00')`,
}

func TestColumnValuesSQLite(t *testing.T) {
	s, c := sqliteEditFixture(t)
	defer s.CloseAll()
	info, err := s.OpenSession(c.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	defer s.CloseSession(info.ID)
	for _, q := range []string{
		`CREATE TABLE cv (id INTEGER PRIMARY KEY, status TEXT, qty INTEGER, at DATETIME)`,
		`INSERT INTO cv (status, qty, at) VALUES ` + strings.Join(colValuesRows, ", "),
	} {
		if _, err := s.SessionRun(info.ID, "", "", q, 0); err != nil {
			t.Fatal(q, err)
		}
	}
	checkColumnValues(t, s, info.ID, "", "cv")
}

func TestColumnValuesLive(t *testing.T) {
	for _, env := range []string{"SCARP_TEST_PG", "SCARP_TEST_MYSQL"} {
		t.Run(env, func(t *testing.T) {
			s := newTestService(t)
			c := liveConnection(t, s, env)
			defer s.CloseAll()
			typ, schema, db := "timestamptz", "public", ""
			if c.Driver == "mysql" {
				typ, schema, db = "datetime", "scarp_cv", "scarp_cv"
				if _, err := s.RunQuery(c.ID, "", "CREATE DATABASE IF NOT EXISTS scarp_cv", 0); err != nil {
					t.Fatal(err)
				}
				defer func() { _, _ = s.RunQuery(c.ID, "", "DROP DATABASE IF EXISTS scarp_cv", 0) }()
			}
			info, err := s.OpenSession(c.ID, db)
			if err != nil {
				t.Fatal(err)
			}
			defer s.CloseSession(info.ID)
			tbl := qualify(c.Driver, schema, "scarp_cv")
			for _, q := range []string{
				`DROP TABLE IF EXISTS ` + tbl,
				`CREATE TABLE ` + tbl + ` (id int, status varchar(20), qty int, at ` + typ + `)`,
				`INSERT INTO ` + tbl + ` (status, qty, at) VALUES ` + strings.Join(colValuesRows, ", "),
			} {
				if _, err := s.SessionRun(info.ID, "", "", q, 0); err != nil {
					t.Fatal(q, err)
				}
			}
			defer func() { _, _ = s.SessionRun(info.ID, "", "", `DROP TABLE IF EXISTS `+tbl, 0) }()
			checkColumnValues(t, s, info.ID, schema, "scarp_cv")
		})
	}
}
