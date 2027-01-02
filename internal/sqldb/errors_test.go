package sqldb

import (
	"context"
	"database/sql"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/runnelhq/runnel/internal/connections"
)

// A server that ends each connection at once: every error names the connection, none the
// password, and nothing hangs.
func TestBrokenConnection(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Close() }()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			_ = c.Close()
		}
	}()
	_, port, err := net.SplitHostPort(ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	for _, typ := range []string{connections.TypeMySQL, connections.TypePostgres, connections.TypeSQLServer} {
		c := conn(typ, map[string]any{"host": "127.0.0.1", "port": port, "database": "d", "user": "u", "password": "pa55-word", "timeout": "5s"})
		db, err := Open(ctx, connections.Builtin(), c)
		if err != nil {
			t.Fatal(err)
		}
		_, checkErr := Check(ctx, c)
		_, queryErr := Query(ctx, db, "db", "SELECT 1", nil)
		for what, err := range map[string]error{"check": checkErr, "query": queryErr} {
			if err == nil || !strings.HasPrefix(err.Error(), "connection db: ") || strings.Contains(err.Error(), "pa55-word") {
				t.Errorf("%s: %s: %v", typ, what, err)
			}
		}
		target := Target{DB: db, Dialect: DialectOf(typ), Table: "orders", Keys: []string{"id"}, Timeout: 10 * time.Second}
		// The databases that are asked about the table first report it there.
		if err := target.Prepare(ctx); (err != nil) != (typ == connections.TypeMySQL) || (err != nil && !strings.HasPrefix(err.Error(), "orders: ")) {
			t.Errorf("%s: prepare: %v", typ, err)
		}
		err = target.Write(ctx, 1, func(int) (Row, error) { return Row{Columns: []string{"id"}, Values: []any{1}}, nil })
		if err == nil || !strings.HasPrefix(err.Error(), "orders: ") || strings.Contains(err.Error(), "pa55-word") {
			t.Errorf("%s: write: %v", typ, err)
		}
	}
}

// Fields with errors stop a connection before any server is asked.
func TestOpenRejects(t *testing.T) {
	for typ, with := range map[string]map[string]any{
		connections.TypeMySQL:     {"host": "h", "database": "d", "user": "u", "timeout": "10ms"},
		connections.TypePostgres:  {"host": "h", "database": "d", "user": "u", "port": "x"},
		connections.TypeSQLServer: {"host": "h", "database": "d", "user": "u", "port": "x"},
		connections.TypeSQLite:    {"file": "a.db"},
	} {
		if _, err := Open(t.Context(), connections.Builtin(), conn(typ, with)); err == nil || !strings.HasPrefix(err.Error(), "connection db: ") {
			t.Errorf("%s: open: %v", typ, err)
		}
		if _, err := Check(t.Context(), conn(typ, with)); err == nil || !strings.HasPrefix(err.Error(), "connection db: ") {
			t.Errorf("%s: check: %v", typ, err)
		}
	}
}

// A file that is no SQLite database, and a folder that cannot be made.
func TestSQLiteDamaged(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a.db")
	if err := os.WriteFile(path, []byte(strings.Repeat("this is not a database\n", 200)), 0o600); err != nil {
		t.Fatal(err)
	}
	if v, err := Check(t.Context(), conn(connections.TypeSQLite, map[string]any{"path": path})); err == nil || !strings.HasPrefix(err.Error(), "connection db: ") {
		t.Errorf("check: %q, %v", v, err)
	}
	below := conn(connections.TypeSQLite, map[string]any{"path": filepath.Join(path, "sub", "b.db")})
	if _, err := Open(t.Context(), connections.Builtin(), below); err == nil || !strings.HasPrefix(err.Error(), "connection db: ") {
		t.Errorf("folder below a file: %v", err)
	}
}

// A statement that fails while its rows are read ends with the error, not as if there
// were no more rows.
func TestRowsFail(t *testing.T) {
	db := testTable(t)
	if _, err := db.ExecContext(t.Context(), `INSERT INTO t VALUES (1, '{"a":1}', 1), (2, 'no JSON', 2)`); err != nil {
		t.Fatal(err)
	}
	const stmt = "SELECT json_extract(name, '$.a') AS a FROM t ORDER BY id"
	prepared, err := db.PrepareContext(t.Context(), stmt)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = prepared.Close() }()
	for name, query := range map[string]func() (*Rows, error){
		"connection app: ": func() (*Rows, error) { return Query(t.Context(), db, "app", stmt, nil) },
		"":                 func() (*Rows, error) { return QueryPrepared(t.Context(), prepared, nil) },
	} {
		rows, err := query()
		if err != nil {
			t.Fatal(err)
		}
		n := 0
		for rows.Next() {
			if _, err := rows.Values(); err != nil {
				t.Error(err)
			}
			n++
		}
		if err := rows.Err(); n != 1 || err == nil || !strings.HasPrefix(err.Error(), name) || !strings.Contains(err.Error(), "malformed JSON") {
			t.Errorf("%q: %d rows, %v", name, n, err)
		}
		rows.Close()
		if _, err := rows.Values(); err == nil {
			t.Error("values of closed rows")
		}
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := QueryPrepared(t.Context(), prepared, nil); err == nil {
		t.Error("query of a closed database")
	}
}

// loose is a dialect for SQLite that reads the types of the keys and writes an upsert as
// two statements, as MySQL.
func loose() Dialect {
	d := ansi
	d.splitUpsert, d.looseKeys = true, true
	return d
}

// The keys of an upsert are read from the table: a missing table or column is an error
// before the first row.
func TestKeysFail(t *testing.T) {
	db := testTable(t)
	for _, target := range []Target{{Table: "nothing", Keys: []string{"id"}}, {Table: "t", Keys: []string{"id", "`x"}}} {
		target.DB, target.Dialect, target.Timeout = db, loose(), time.Minute
		if target.Table == "t" {
			target.Dialect.open, target.Dialect.close = "`", "`" // SQLite takes "x" for a text
		}
		if err := target.Prepare(t.Context()); err == nil || !strings.HasPrefix(err.Error(), target.Table+": ") {
			t.Errorf("%s: %v", target.Table, err)
		}
	}
	d := loose()
	d.unique = func(context.Context, *sql.DB, string) ([][]string, error) { return nil, sql.ErrConnDone }
	target := Target{DB: db, Dialect: d, Table: "t", Keys: []string{"id"}, Timeout: time.Minute}
	if err := target.Prepare(t.Context()); err == nil || !strings.HasPrefix(err.Error(), "t: ") {
		t.Errorf("indexes not readable: %v", err)
	}
}

// An upsert in two statements that fails: in the key, in the change, in the insert, and
// when the row breaks another unique index. The rows before it are undone each time.
func TestSplitUpsertFails(t *testing.T) {
	all := []string{"id", "name", "amount"}
	for name, tt := range map[string]struct {
		setup string
		row   []any
		want  string
	}{
		"text for a number": {"", []any{"12-A", "x", 1}, `"12-A" is not a number, but the column id is one`},
		"update refused":    {"CREATE TRIGGER no BEFORE UPDATE ON t WHEN NEW.name = 'x' BEGIN SELECT RAISE(ABORT, 'refused'); END", []any{1, "x", 1}, "refused"},
		"insert refused":    {"CREATE TRIGGER no BEFORE INSERT ON t WHEN NEW.name = 'x' BEGIN SELECT RAISE(ABORT, 'refused'); END", []any{9, "x", 1}, "refused"},
		"other unique":      {"CREATE UNIQUE INDEX u ON t (name)", []any{9, "a", 1}, "UNIQUE constraint failed: t.name"},
	} {
		t.Run(name, func(t *testing.T) {
			db := testTable(t)
			// The key is declared as in MySQL, where this check matters.
			for _, stmt := range []string{"DROP TABLE t", "CREATE TABLE t (id INT PRIMARY KEY, name TEXT, amount DECIMAL(10,2))", "INSERT INTO t VALUES (1, 'a', 1)", tt.setup} {
				if _, err := db.ExecContext(t.Context(), stmt); err != nil {
					t.Fatal(err)
				}
			}
			target := Target{DB: db, Dialect: loose(), Table: "t", Keys: []string{"id"}, Timeout: time.Minute}
			target.Dialect.duplicate = func(err error) bool { return strings.Contains(err.Error(), "UNIQUE") }
			if err := target.Prepare(t.Context()); err != nil {
				t.Fatal(err)
			}
			rows := [][]any{{2, "b", 2}, tt.row}
			err := target.Write(t.Context(), len(rows), func(i int) (Row, error) { return Row{Columns: all, Values: rows[i]}, nil })
			if err == nil || !strings.HasPrefix(err.Error(), "t: ") || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("error %v, want %q", err, tt.want)
			}
			if got := content(t, db); got != "1 a 1" {
				t.Errorf("rows %q", got)
			}
		})
	}
	// A table that is gone when the rows come.
	db := testTable(t)
	target := Target{DB: db, Dialect: loose(), Table: "gone", Keys: []string{"id"}, Timeout: time.Minute}
	err := target.Write(t.Context(), 1, func(int) (Row, error) { return Row{Columns: all, Values: []any{1, "a", 1}}, nil })
	if err == nil || !strings.HasPrefix(err.Error(), "gone: ") {
		t.Errorf("table missing: %v", err)
	}
}
