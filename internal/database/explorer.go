package database

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
)

// The database explorer: databases → schemas → objects → table details, loaded one level at
// a time as the tree opens.

const explorerTimeout = time.Minute

// DatabaseInfo is one database on the server.
type DatabaseInfo struct {
	Name      string `json:"name"`
	Current   bool   `json:"current"`   // the database the connection opens
	SizeBytes int64  `json:"sizeBytes"` // -1 when unknown
	System    bool   `json:"system"`    // server bookkeeping (mysql, sys, …)
	// Protected says why the database cannot be dropped from Scarp ("" = it can).
	Protected string `json:"protected"`
}

// SchemaInfo is one schema of a Postgres database.
type SchemaInfo struct {
	Name   string `json:"name"`
	Tables int    `json:"tables"`
}

// DbObject is a table, view, function or other object in a schema.
type DbObject struct {
	Name string `json:"name"`
	// Kind: table | view | matview | function | procedure | sequence | type | trigger
	Kind    string `json:"kind"`
	Detail  string `json:"detail"` // function arguments, enum/domain, row estimate
	Comment string `json:"comment"`
	Rows    int64  `json:"rows"` // row estimate for tables, -1 when unknown
	// Ref identifies overloaded routines for GenerateDDL (Postgres: argument types).
	Ref string `json:"ref"`
}

// ColumnInfo is a column of a table or view.
type ColumnInfo struct {
	Name       string `json:"name"`
	Type       string `json:"type"`
	Nullable   bool   `json:"nullable"`
	Default    string `json:"default"`
	PrimaryKey bool   `json:"primaryKey"`
	ForeignKey string `json:"foreignKey"` // "table.column" it references, "" if none
	Comment    string `json:"comment"`
}

// DetailItem is a key, index, foreign key or trigger of a table.
type DetailItem struct {
	Name       string `json:"name"`
	Kind       string `json:"kind"` // primary | unique | check | index | foreign | trigger
	Columns    string `json:"columns"`
	Definition string `json:"definition"`
}

// TableDetails is what a table node shows when opened.
type TableDetails struct {
	Columns     []ColumnInfo `json:"columns"`
	Keys        []DetailItem `json:"keys"`
	Indexes     []DetailItem `json:"indexes"`
	ForeignKeys []DetailItem `json:"foreignKeys"`
	Triggers    []DetailItem `json:"triggers"`
}

// ListDatabases lists the databases on the server (SQLite: just "main").
func (s *Service) ListDatabases(id string) ([]DatabaseInfo, error) {
	db, c, err := s.pool(id)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), explorerTimeout)
	defer cancel()
	out := []DatabaseInfo{}
	switch c.Driver {
	case "sqlite":
		return []DatabaseInfo{{Name: "main", Current: true, SizeBytes: -1}}, nil
	case "postgres":
		rows, err := db.QueryContext(ctx, `
SELECT datname, datname = current_database(),
       CASE WHEN has_database_privilege(datname, 'CONNECT') THEN pg_database_size(oid) ELSE -1 END
FROM pg_database WHERE NOT datistemplate AND datallowconn ORDER BY datname`)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		for rows.Next() {
			var d DatabaseInfo
			if err := rows.Scan(&d.Name, &d.Current, &d.SizeBytes); err != nil {
				return nil, err
			}
			d.Protected = protectedReason(c, d.Name, d.Current)
			out = append(out, d)
		}
		return out, rows.Err()
	default: // mysql
		var current sql.NullString
		_ = db.QueryRowContext(ctx, "SELECT DATABASE()").Scan(&current)
		rows, err := db.QueryContext(ctx, `
SELECT s.SCHEMA_NAME, COALESCE(SUM(t.DATA_LENGTH + t.INDEX_LENGTH), -1)
FROM information_schema.SCHEMATA s LEFT JOIN information_schema.TABLES t ON t.TABLE_SCHEMA = s.SCHEMA_NAME
GROUP BY s.SCHEMA_NAME ORDER BY s.SCHEMA_NAME`)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		for rows.Next() {
			var d DatabaseInfo
			var size sql.NullFloat64
			if err := rows.Scan(&d.Name, &size); err != nil {
				return nil, err
			}
			d.SizeBytes = -1
			if size.Valid {
				d.SizeBytes = int64(size.Float64)
			}
			d.Current = current.Valid && current.String == d.Name
			d.System = isSystemDatabase(c.Driver, d.Name)
			d.Protected = protectedReason(c, d.Name, d.Current)
			out = append(out, d)
		}
		return out, rows.Err()
	}
}

// isSystemDatabase reports databases hidden unless the user picks them.
func isSystemDatabase(driver, name string) bool {
	return driver == "mysql" && slices.Contains([]string{"mysql", "information_schema", "performance_schema", "sys"}, name)
}

// ListSchemas lists the schemas of a Postgres database (other drivers have none: their
// objects sit right under the database).
func (s *Service) ListSchemas(id, database string) ([]SchemaInfo, error) {
	db, c, err := s.poolFor(id, database)
	if err != nil {
		return nil, err
	}
	if c.Driver != "postgres" {
		return []SchemaInfo{}, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), explorerTimeout)
	defer cancel()
	rows, err := db.QueryContext(ctx, `
SELECT n.nspname,
       (SELECT count(*) FROM pg_class c WHERE c.relnamespace = n.oid AND c.relkind IN ('r', 'p'))
FROM pg_namespace n
WHERE n.nspname NOT LIKE 'pg\_%' AND n.nspname <> 'information_schema'
ORDER BY n.nspname <> 'public', n.nspname`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []SchemaInfo{}
	for rows.Next() {
		var si SchemaInfo
		if err := rows.Scan(&si.Name, &si.Tables); err != nil {
			return nil, err
		}
		out = append(out, si)
	}
	return out, rows.Err()
}

// ListObjects lists tables, views, routines, sequences and types of a schema. For MySQL the
// schema is the database; for SQLite it is "main".
func (s *Service) ListObjects(id, database, schema string) ([]DbObject, error) {
	db, c, err := s.poolFor(id, database)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), explorerTimeout)
	defer cancel()
	switch c.Driver {
	case "postgres":
		return pgObjects(ctx, db, schema)
	case "mysql":
		return mysqlObjects(ctx, db, schema)
	default:
		return sqliteObjects(ctx, db)
	}
}

func scanObjects(rows *sql.Rows, err error) ([]DbObject, error) {
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []DbObject{}
	for rows.Next() {
		var o DbObject
		var detail, comment, ref sql.NullString
		var est sql.NullFloat64
		if err := rows.Scan(&o.Name, &o.Kind, &detail, &comment, &est, &ref); err != nil {
			return nil, err
		}
		o.Detail, o.Comment, o.Rows, o.Ref = detail.String, comment.String, -1, ref.String
		if est.Valid && est.Float64 >= 0 {
			o.Rows = int64(est.Float64)
		}
		out = append(out, o)
	}
	return out, rows.Err()
}

func pgObjects(ctx context.Context, db *sql.DB, schema string) ([]DbObject, error) {
	return scanObjects(db.QueryContext(ctx, `
SELECT c.relname,
       CASE c.relkind WHEN 'v' THEN 'view' WHEN 'm' THEN 'matview' WHEN 'S' THEN 'sequence' ELSE 'table' END,
       CASE c.relkind WHEN 'p' THEN 'partitioned' WHEN 'f' THEN 'foreign' END,
       obj_description(c.oid, 'pg_class'),
       CASE WHEN c.relkind IN ('r', 'p', 'm') AND c.reltuples >= 0 THEN c.reltuples END, NULL
FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
WHERE n.nspname = $1 AND c.relkind IN ('r', 'p', 'v', 'm', 'S', 'f') AND NOT c.relispartition
UNION ALL
SELECT p.proname, CASE p.prokind WHEN 'p' THEN 'procedure' ELSE 'function' END,
       pg_get_function_identity_arguments(p.oid), obj_description(p.oid, 'pg_proc'), NULL, oidvectortypes(p.proargtypes)
FROM pg_proc p JOIN pg_namespace n ON n.oid = p.pronamespace
WHERE n.nspname = $1 AND p.prokind IN ('f', 'p')
  AND NOT EXISTS (SELECT 1 FROM pg_depend d WHERE d.objid = p.oid AND d.deptype = 'e')
UNION ALL
SELECT t.typname, 'type', CASE t.typtype WHEN 'e' THEN 'enum' WHEN 'd' THEN 'domain' WHEN 'r' THEN 'range' ELSE 'composite' END,
       obj_description(t.oid, 'pg_type'), NULL, NULL
FROM pg_type t JOIN pg_namespace n ON n.oid = t.typnamespace
WHERE n.nspname = $1 AND t.typtype IN ('e', 'd', 'r', 'c')
  AND (t.typtype <> 'c' OR (SELECT relkind FROM pg_class WHERE oid = t.typrelid) = 'c')
ORDER BY 2, 1`, schema))
}

func mysqlObjects(ctx context.Context, db *sql.DB, schema string) ([]DbObject, error) {
	return scanObjects(db.QueryContext(ctx, `
SELECT TABLE_NAME, CASE WHEN TABLE_TYPE LIKE '%VIEW' THEN 'view' ELSE 'table' END, ENGINE, TABLE_COMMENT, TABLE_ROWS, NULL
FROM information_schema.TABLES WHERE TABLE_SCHEMA = ?
UNION ALL
SELECT ROUTINE_NAME, LOWER(ROUTINE_TYPE), DTD_IDENTIFIER, ROUTINE_COMMENT, NULL, NULL
FROM information_schema.ROUTINES WHERE ROUTINE_SCHEMA = ?
UNION ALL
SELECT TRIGGER_NAME, 'trigger', CONCAT(ACTION_TIMING, ' ', EVENT_MANIPULATION, ' ON ', EVENT_OBJECT_TABLE), NULL, NULL, NULL
FROM information_schema.TRIGGERS WHERE TRIGGER_SCHEMA = ?
ORDER BY 2, 1`, schema, schema, schema))
}

func sqliteObjects(ctx context.Context, db *sql.DB) ([]DbObject, error) {
	return scanObjects(db.QueryContext(ctx, `
SELECT name, type, CASE WHEN type = 'trigger' THEN 'ON ' || tbl_name END, NULL, NULL, NULL FROM sqlite_master
WHERE type IN ('table', 'view', 'trigger') AND name NOT LIKE 'sqlite_%'
ORDER BY type, name`))
}

// GetTableDetails returns columns, keys, indexes, foreign keys and triggers of a table or view.
func (s *Service) GetTableDetails(id, database, schema, table string) (*TableDetails, error) {
	db, c, err := s.poolFor(id, database)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), explorerTimeout)
	defer cancel()
	var d *TableDetails
	switch c.Driver {
	case "postgres":
		d, err = pgDetails(ctx, db, schema, table)
	case "mysql":
		d, err = mysqlDetails(ctx, db, schema, table)
	default:
		d, err = sqliteDetails(ctx, db, table)
	}
	if err != nil {
		return nil, err
	}
	for _, l := range []*[]DetailItem{&d.Keys, &d.Indexes, &d.ForeignKeys, &d.Triggers} {
		if *l == nil {
			*l = []DetailItem{}
		}
	}
	if d.Columns == nil {
		d.Columns = []ColumnInfo{}
	}
	return d, nil
}

func scanItems(rows *sql.Rows, err error) ([]DetailItem, error) {
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []DetailItem{}
	for rows.Next() {
		var it DetailItem
		var cols, def sql.NullString
		if err := rows.Scan(&it.Name, &it.Kind, &cols, &def); err != nil {
			return nil, err
		}
		it.Columns, it.Definition = cols.String, def.String
		out = append(out, it)
	}
	return out, rows.Err()
}

func pgDetails(ctx context.Context, db *sql.DB, schema, table string) (*TableDetails, error) {
	var oid int64
	err := db.QueryRowContext(ctx, `SELECT c.oid FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
WHERE n.nspname = $1 AND c.relname = $2`, schema, table).Scan(&oid)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("%s.%s not found", schema, table)
	}
	if err != nil {
		return nil, err
	}
	d := &TableDetails{}
	rows, err := db.QueryContext(ctx, `
SELECT a.attname, format_type(a.atttypid, a.atttypmod), NOT a.attnotnull,
       COALESCE(pg_get_expr(ad.adbin, ad.adrelid), ''),
       EXISTS (SELECT 1 FROM pg_index i WHERE i.indrelid = a.attrelid AND i.indisprimary AND a.attnum = ANY (i.indkey)),
       COALESCE((SELECT fc.relname || '.' || fa.attname
                 FROM pg_constraint f
                 JOIN pg_class fc ON fc.oid = f.confrelid
                 JOIN pg_attribute fa ON fa.attrelid = f.confrelid AND fa.attnum = f.confkey[array_position(f.conkey, a.attnum)]
                 WHERE f.contype = 'f' AND f.conrelid = a.attrelid AND a.attnum = ANY (f.conkey) LIMIT 1), ''),
       COALESCE(col_description(a.attrelid, a.attnum), '')
FROM pg_attribute a LEFT JOIN pg_attrdef ad ON ad.adrelid = a.attrelid AND ad.adnum = a.attnum
WHERE a.attrelid = $1 AND a.attnum > 0 AND NOT a.attisdropped
ORDER BY a.attnum`, oid)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var col ColumnInfo
		if err := rows.Scan(&col.Name, &col.Type, &col.Nullable, &col.Default, &col.PrimaryKey, &col.ForeignKey, &col.Comment); err != nil {
			_ = rows.Close()
			return nil, err
		}
		d.Columns = append(d.Columns, col)
	}
	_ = rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	conCols := `(SELECT string_agg(a.attname, ', ' ORDER BY k.n) FROM unnest(c.conkey) WITH ORDINALITY k(attnum, n)
JOIN pg_attribute a ON a.attrelid = c.conrelid AND a.attnum = k.attnum)`
	if d.Keys, err = scanItems(db.QueryContext(ctx, `
SELECT c.conname, CASE c.contype WHEN 'p' THEN 'primary' WHEN 'u' THEN 'unique' WHEN 'x' THEN 'exclude' ELSE 'check' END,
       `+conCols+`, pg_get_constraintdef(c.oid)
FROM pg_constraint c WHERE c.conrelid = $1 AND c.contype IN ('p', 'u', 'c', 'x')
ORDER BY c.contype <> 'p', c.conname`, oid)); err != nil {
		return nil, err
	}
	if d.ForeignKeys, err = scanItems(db.QueryContext(ctx, `
SELECT c.conname, 'foreign', `+conCols+`, pg_get_constraintdef(c.oid)
FROM pg_constraint c WHERE c.conrelid = $1 AND c.contype = 'f' ORDER BY c.conname`, oid)); err != nil {
		return nil, err
	}
	if d.Indexes, err = scanItems(db.QueryContext(ctx, `
SELECT ic.relname, CASE WHEN i.indisprimary THEN 'primary' WHEN i.indisunique THEN 'unique' ELSE 'index' END,
       (SELECT string_agg(pg_get_indexdef(i.indexrelid, k.n::int, true), ', ' ORDER BY k.n)
          FROM generate_series(1, i.indnkeyatts) k(n)),
       pg_get_indexdef(i.indexrelid)
FROM pg_index i JOIN pg_class ic ON ic.oid = i.indexrelid
WHERE i.indrelid = $1 ORDER BY NOT i.indisprimary, ic.relname`, oid)); err != nil {
		return nil, err
	}
	if d.Triggers, err = scanItems(db.QueryContext(ctx, `
SELECT t.tgname, 'trigger', NULL, pg_get_triggerdef(t.oid, true)
FROM pg_trigger t WHERE t.tgrelid = $1 AND NOT t.tgisinternal ORDER BY t.tgname`, oid)); err != nil {
		return nil, err
	}
	return d, nil
}

func mysqlDetails(ctx context.Context, db *sql.DB, schema, table string) (*TableDetails, error) {
	d := &TableDetails{}
	rows, err := db.QueryContext(ctx, `
SELECT c.COLUMN_NAME, c.COLUMN_TYPE, c.IS_NULLABLE = 'YES', COALESCE(c.COLUMN_DEFAULT, ''), c.COLUMN_KEY = 'PRI',
       COALESCE((SELECT CONCAT(k.REFERENCED_TABLE_NAME, '.', k.REFERENCED_COLUMN_NAME) FROM information_schema.KEY_COLUMN_USAGE k
                 WHERE k.TABLE_SCHEMA = c.TABLE_SCHEMA AND k.TABLE_NAME = c.TABLE_NAME AND k.COLUMN_NAME = c.COLUMN_NAME
                   AND k.REFERENCED_TABLE_NAME IS NOT NULL LIMIT 1), ''),
       c.COLUMN_COMMENT
FROM information_schema.COLUMNS c WHERE c.TABLE_SCHEMA = ? AND c.TABLE_NAME = ? ORDER BY c.ORDINAL_POSITION`, schema, table)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var col ColumnInfo
		if err := rows.Scan(&col.Name, &col.Type, &col.Nullable, &col.Default, &col.PrimaryKey, &col.ForeignKey, &col.Comment); err != nil {
			_ = rows.Close()
			return nil, err
		}
		d.Columns = append(d.Columns, col)
	}
	_ = rows.Close()
	if len(d.Columns) == 0 {
		return nil, fmt.Errorf("%s.%s not found", schema, table)
	}
	if d.Keys, err = scanItems(db.QueryContext(ctx, `
SELECT tc.CONSTRAINT_NAME, LOWER(REPLACE(tc.CONSTRAINT_TYPE, ' KEY', '')),
       (SELECT GROUP_CONCAT(k.COLUMN_NAME ORDER BY k.ORDINAL_POSITION SEPARATOR ', ') FROM information_schema.KEY_COLUMN_USAGE k
        WHERE k.CONSTRAINT_SCHEMA = tc.CONSTRAINT_SCHEMA AND k.CONSTRAINT_NAME = tc.CONSTRAINT_NAME AND k.TABLE_NAME = tc.TABLE_NAME), NULL
FROM information_schema.TABLE_CONSTRAINTS tc
WHERE tc.TABLE_SCHEMA = ? AND tc.TABLE_NAME = ? AND tc.CONSTRAINT_TYPE IN ('PRIMARY KEY', 'UNIQUE', 'CHECK')
ORDER BY tc.CONSTRAINT_TYPE <> 'PRIMARY KEY', tc.CONSTRAINT_NAME`, schema, table)); err != nil {
		return nil, err
	}
	if d.ForeignKeys, err = scanItems(db.QueryContext(ctx, `
SELECT k.CONSTRAINT_NAME, 'foreign', GROUP_CONCAT(k.COLUMN_NAME ORDER BY k.ORDINAL_POSITION SEPARATOR ', '),
       CONCAT('REFERENCES ', MAX(k.REFERENCED_TABLE_NAME), ' (', GROUP_CONCAT(k.REFERENCED_COLUMN_NAME ORDER BY k.ORDINAL_POSITION SEPARATOR ', '), ')')
FROM information_schema.KEY_COLUMN_USAGE k
WHERE k.TABLE_SCHEMA = ? AND k.TABLE_NAME = ? AND k.REFERENCED_TABLE_NAME IS NOT NULL
GROUP BY k.CONSTRAINT_NAME ORDER BY k.CONSTRAINT_NAME`, schema, table)); err != nil {
		return nil, err
	}
	if d.Indexes, err = scanItems(db.QueryContext(ctx, `
SELECT INDEX_NAME, CASE WHEN INDEX_NAME = 'PRIMARY' THEN 'primary' WHEN MAX(NON_UNIQUE) = 0 THEN 'unique' ELSE 'index' END,
       GROUP_CONCAT(COLUMN_NAME ORDER BY SEQ_IN_INDEX SEPARATOR ', '), MAX(INDEX_TYPE)
FROM information_schema.STATISTICS WHERE TABLE_SCHEMA = ? AND TABLE_NAME = ?
GROUP BY INDEX_NAME ORDER BY INDEX_NAME <> 'PRIMARY', INDEX_NAME`, schema, table)); err != nil {
		return nil, err
	}
	if d.Triggers, err = scanItems(db.QueryContext(ctx, `
SELECT TRIGGER_NAME, 'trigger', NULL, CONCAT(ACTION_TIMING, ' ', EVENT_MANIPULATION)
FROM information_schema.TRIGGERS WHERE EVENT_OBJECT_SCHEMA = ? AND EVENT_OBJECT_TABLE = ? ORDER BY TRIGGER_NAME`, schema, table)); err != nil {
		return nil, err
	}
	return d, nil
}

func sqliteDetails(ctx context.Context, db *sql.DB, table string) (*TableDetails, error) {
	d := &TableDetails{}
	q := quoteSQLiteIdent(table)
	rows, err := db.QueryContext(ctx, "PRAGMA table_info("+q+")")
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var cid, notNull, pk int
		var col ColumnInfo
		var dflt sql.NullString
		if err := rows.Scan(&cid, &col.Name, &col.Type, &notNull, &dflt, &pk); err != nil {
			_ = rows.Close()
			return nil, err
		}
		col.Nullable, col.PrimaryKey, col.Default = notNull == 0, pk > 0, dflt.String
		d.Columns = append(d.Columns, col)
		if pk > 0 {
			d.Keys = append(d.Keys, DetailItem{Name: "PRIMARY KEY", Kind: "primary", Columns: col.Name})
		}
	}
	_ = rows.Close()
	if len(d.Columns) == 0 {
		return nil, fmt.Errorf("%s not found", table)
	}
	fks, err := db.QueryContext(ctx, "PRAGMA foreign_key_list("+q+")")
	if err != nil {
		return nil, err
	}
	for fks.Next() {
		var id, seq int
		var refTable, from string
		var to, onUpdate, onDelete, match sql.NullString
		if err := fks.Scan(&id, &seq, &refTable, &from, &to, &onUpdate, &onDelete, &match); err != nil {
			_ = fks.Close()
			return nil, err
		}
		def := "REFERENCES " + refTable + " (" + to.String + ")"
		if onDelete.String != "" && onDelete.String != "NO ACTION" {
			def += " ON DELETE " + onDelete.String
		}
		d.ForeignKeys = append(d.ForeignKeys, DetailItem{Name: "fk_" + strconv.Itoa(id), Kind: "foreign", Columns: from, Definition: def})
		for i := range d.Columns {
			if d.Columns[i].Name == from {
				d.Columns[i].ForeignKey = refTable + "." + to.String
			}
		}
	}
	_ = fks.Close()
	if d.Indexes, err = scanItems(db.QueryContext(ctx, `
SELECT il.name, CASE WHEN il."unique" THEN 'unique' ELSE 'index' END,
       (SELECT group_concat(ii.name, ', ') FROM pragma_index_info(il.name) ii), m.sql
FROM pragma_index_list(?) il LEFT JOIN sqlite_master m ON m.type = 'index' AND m.name = il.name
ORDER BY il.name`, table)); err != nil {
		return nil, err
	}
	if d.Triggers, err = scanItems(db.QueryContext(ctx, `
SELECT name, 'trigger', NULL, sql FROM sqlite_master WHERE type = 'trigger' AND tbl_name = ? ORDER BY name`, table)); err != nil {
		return nil, err
	}
	return d, nil
}

// ---- table data ----

// TableDataRequest asks for one page of a table's rows.
type TableDataRequest struct {
	Database string `json:"database"`
	Schema   string `json:"schema"`
	Table    string `json:"table"`
	// Where is an SQL condition typed by the user, without the WHERE keyword.
	Where   string `json:"where"`
	OrderBy string `json:"orderBy"` // column name, "" = natural order
	Desc    bool   `json:"desc"`
	Offset  int    `json:"offset"`
	Limit   int    `json:"limit"`
	Count   bool   `json:"count"` // also count matching rows
}

// TableData is one page of rows.
type TableData struct {
	QueryResult
	Total     int64  `json:"total"` // -1 when not counted
	Statement string `json:"statement"`
}

// GetTableData reads a page of a table or view, with an optional filter and sort.
func (s *Service) GetTableData(id string, req TableDataRequest) (*TableData, error) {
	db, c, err := s.poolFor(id, req.Database)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), queryTimeoutOf(c))
	defer cancel()
	var out *TableData
	err = withSession(ctx, db, c, "", func(q queryer) error {
		var err error
		out, err = readTablePage(ctx, q, c, req)
		return err
	})
	if err != nil {
		return nil, queryError(ctx, err, queryTimeoutOf(c))
	}
	return out, nil
}

// readTablePage builds and runs the page query of GetTableData on one session.
func readTablePage(ctx context.Context, q queryer, c Connection, req TableDataRequest) (*TableData, error) {
	if req.Limit <= 0 {
		req.Limit = defaultMaxRows
	}
	req.Limit = min(req.Limit, hardMaxRows)
	req.Offset = max(req.Offset, 0)
	from := qualify(c.Driver, req.Schema, req.Table)
	cond, err := whereClause(req.Where)
	if err != nil {
		return nil, err
	}
	stmt := "SELECT * FROM " + from + cond
	if req.OrderBy != "" {
		stmt += " ORDER BY " + quoteIdent(c.Driver, req.OrderBy)
		if req.Desc {
			stmt += " DESC"
		}
	}
	// One extra row tells whether there is a next page.
	stmt += fmt.Sprintf(" LIMIT %d OFFSET %d", req.Limit+1, req.Offset)

	res, err := runStatement(ctx, q, stmt, req.Limit, c.ReadOnly)
	if err != nil {
		return nil, err
	}
	out := &TableData{QueryResult: *res, Total: -1, Statement: stmt}
	if req.Count {
		if err := q.QueryRowContext(ctx, "SELECT count(*) FROM "+from+cond).Scan(&out.Total); err != nil {
			out.Total = -1
		}
	}
	return out, nil
}

// whereClause turns a condition typed by the user into " WHERE (...)", or "" when it is
// empty. It refuses more than one statement.
func whereClause(where string) (string, error) {
	where = strings.TrimSpace(where)
	where = strings.TrimSpace(strings.TrimPrefix(strings.TrimPrefix(where, "WHERE "), "where "))
	if where == "" {
		return "", nil
	}
	if strings.Contains(where, ";") && len(splitSQL(where)) > 1 {
		return "", errors.New("the filter must be a single condition")
	}
	return " WHERE (" + where + ")", nil
}

// ---- DDL ----

// GenerateDDL returns the CREATE statement of an object. ref is DbObject.Ref (a Postgres
// routine's argument types).
func (s *Service) GenerateDDL(id, database, schema, name, kind, ref string) (string, error) {
	db, c, err := s.poolFor(id, database)
	if err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(context.Background(), explorerTimeout)
	defer cancel()
	switch c.Driver {
	case "postgres":
		return pgDDL(ctx, db, schema, name, kind, ref)
	case "mysql":
		return mysqlDDL(ctx, db, schema, name, kind)
	default:
		var ddl sql.NullString
		if err := db.QueryRowContext(ctx, "SELECT sql FROM sqlite_master WHERE name = ?", name).Scan(&ddl); err != nil {
			return "", err
		}
		out := ddl.String + ";"
		rows, err := db.QueryContext(ctx, "SELECT sql FROM sqlite_master WHERE type IN ('index', 'trigger') AND tbl_name = ? AND sql IS NOT NULL ORDER BY type, name", name)
		if err == nil {
			defer rows.Close()
			for rows.Next() {
				var x string
				if rows.Scan(&x) == nil {
					out += "\n\n" + x + ";"
				}
			}
		}
		return out, nil
	}
}

func pgDDL(ctx context.Context, db *sql.DB, schema, name, kind, args string) (string, error) {
	qn := quotePG(schema) + "." + quotePG(name)
	var out string
	switch kind {
	case "view", "matview":
		var def string
		if err := db.QueryRowContext(ctx, "SELECT pg_get_viewdef(to_regclass($1)::oid, true)", qn).Scan(&def); err != nil {
			return "", err
		}
		head := "CREATE OR REPLACE VIEW "
		if kind == "matview" {
			head = "CREATE MATERIALIZED VIEW "
		}
		return head + qn + " AS\n" + strings.TrimRight(def, " ;\n") + ";", nil
	case "function", "procedure":
		err := db.QueryRowContext(ctx, "SELECT pg_get_functiondef(to_regprocedure($1)::oid)", qn+"("+args+")").Scan(&out)
		return strings.TrimRight(out, "\n") + ";", err
	case "sequence":
		var start, inc, minv, maxv, cache int64
		var cycle bool
		err := db.QueryRowContext(ctx, `SELECT start_value, increment_by, min_value, max_value, cache_size, cycle
FROM pg_sequences WHERE schemaname = $1 AND sequencename = $2`, schema, name).Scan(&start, &inc, &minv, &maxv, &cache, &cycle)
		if err != nil {
			return "", err
		}
		out = fmt.Sprintf("CREATE SEQUENCE %s\n    START WITH %d\n    INCREMENT BY %d\n    MINVALUE %d\n    MAXVALUE %d\n    CACHE %d", qn, start, inc, minv, maxv, cache)
		if cycle {
			out += "\n    CYCLE"
		}
		return out + ";", nil
	case "type":
		var labels sql.NullString
		err := db.QueryRowContext(ctx, `SELECT string_agg(quote_literal(e.enumlabel), ', ' ORDER BY e.enumsortorder)
FROM pg_enum e WHERE e.enumtypid = to_regtype($1)::oid`, qn).Scan(&labels)
		if err != nil {
			return "", err
		}
		if labels.Valid {
			return "CREATE TYPE " + qn + " AS ENUM (" + labels.String + ");", nil
		}
		var base string
		if err := db.QueryRowContext(ctx, `SELECT format_type(t.typbasetype, t.typtypmod) FROM pg_type t WHERE t.oid = to_regtype($1)::oid AND t.typtype = 'd'`, qn).Scan(&base); err == nil {
			return "CREATE DOMAIN " + qn + " AS " + base + ";", nil
		}
		return "-- DDL for this type is not generated yet", nil
	}
	// Table: columns, constraints, then the indexes that no constraint owns.
	d, err := pgDetails(ctx, db, schema, name)
	if err != nil {
		return "", err
	}
	var lines []string
	for _, col := range d.Columns {
		l := "    " + quotePG(col.Name) + " " + col.Type
		if col.Default != "" {
			l += " DEFAULT " + col.Default
		}
		if !col.Nullable {
			l += " NOT NULL"
		}
		lines = append(lines, l)
	}
	for _, k := range append(append([]DetailItem{}, d.Keys...), d.ForeignKeys...) {
		lines = append(lines, "    CONSTRAINT "+quotePG(k.Name)+" "+k.Definition)
	}
	out = "CREATE TABLE " + qn + " (\n" + strings.Join(lines, ",\n") + "\n);"
	owned := map[string]bool{}
	for _, k := range d.Keys {
		owned[k.Name] = true
	}
	for _, ix := range d.Indexes {
		if !owned[ix.Name] {
			out += "\n\n" + ix.Definition + ";"
		}
	}
	for _, t := range d.Triggers {
		out += "\n\n" + t.Definition + ";"
	}
	var comment sql.NullString
	if db.QueryRowContext(ctx, "SELECT obj_description(to_regclass($1)::oid, 'pg_class')", qn).Scan(&comment) == nil && comment.String != "" {
		out += "\n\nCOMMENT ON TABLE " + qn + " IS " + quoteLiteral(comment.String) + ";"
	}
	return out, nil
}

func mysqlDDL(ctx context.Context, db *sql.DB, schema, name, kind string) (string, error) {
	what := map[string]string{"view": "VIEW", "function": "FUNCTION", "procedure": "PROCEDURE", "trigger": "TRIGGER"}[kind]
	if what == "" {
		what = "TABLE"
	}
	rows, err := db.QueryContext(ctx, "SHOW CREATE "+what+" "+quoteMySQL(schema)+"."+quoteMySQL(name))
	if err != nil {
		return "", err
	}
	defer rows.Close()
	cols, _ := rows.Columns()
	if !rows.Next() {
		return "", fmt.Errorf("%s not found", name)
	}
	vals := make([]sql.NullString, len(cols))
	ptrs := make([]any, len(cols))
	for i := range vals {
		ptrs[i] = &vals[i]
	}
	if err := rows.Scan(ptrs...); err != nil {
		return "", err
	}
	for i, c := range cols {
		if strings.HasPrefix(strings.ToLower(c), "create") || strings.HasPrefix(strings.ToLower(c), "sql original") {
			return vals[i].String + ";", nil
		}
	}
	return vals[len(vals)-1].String + ";", nil
}

// ---- quoting ----

func quotePG(s string) string      { return `"` + strings.ReplaceAll(s, `"`, `""`) + `"` }
func quoteMySQL(s string) string   { return "`" + strings.ReplaceAll(s, "`", "``") + "`" }
func quoteLiteral(s string) string { return "'" + strings.ReplaceAll(s, "'", "''") + "'" }

func quoteIdent(driver, s string) string {
	if driver == "mysql" {
		return quoteMySQL(s)
	}
	return quotePG(s)
}

func qualify(driver, schema, name string) string {
	if schema == "" || driver == "sqlite" {
		return quoteIdent(driver, name)
	}
	return quoteIdent(driver, schema) + "." + quoteIdent(driver, name)
}

// ---- visible databases ----

// SetDatabaseFilter chooses which databases the tree shows: all of them, or the listed ones.
func (s *Service) SetDatabaseFilter(id string, all bool, names []string) error {
	s.store.mu.Lock()
	defer s.store.mu.Unlock()
	conns, err := s.store.load()
	if err != nil {
		return err
	}
	i := findConn(conns, id)
	if i < 0 {
		return fmt.Errorf("connection %s not found", id)
	}
	conns[i].ShowAllDatabases = all
	conns[i].VisibleDatabases = slices.Clip(slices.Compact(slices.Sorted(slices.Values(names))))
	return s.store.save(conns)
}
