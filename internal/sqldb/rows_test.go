package sqldb

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/shopspring/decimal"

	"github.com/runnelhq/runnel/internal/connections"
)

// testTable opens a new SQLite database with the table t.
func testTable(t *testing.T) *sql.DB {
	t.Helper()
	db, err := Open(context.Background(), connections.Builtin(), conn(connections.TypeSQLite, map[string]any{"path": filepath.Join(t.TempDir(), "t.db")}))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(context.Background(), "CREATE TABLE t (id INTEGER PRIMARY KEY, name TEXT, amount DECIMAL(10,2))"); err != nil {
		t.Fatal(err)
	}
	return db
}

// content returns the rows of t as text, e.g. "1 a 2.5".
func content(t *testing.T, db *sql.DB) string {
	t.Helper()
	rows, err := Query(context.Background(), db, "app", "SELECT id, name, amount FROM t ORDER BY id", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		v, err := rows.Values()
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, strings.TrimSpace(fmt.Sprintln(v...)))
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return strings.Join(out, "; ")
}

func TestQuery(t *testing.T) {
	db, ctx := testTable(t), context.Background()
	if _, err := db.ExecContext(ctx, "INSERT INTO t VALUES (1, 'a', 2.5)"); err != nil {
		t.Fatal(err)
	}
	rows, err := Query(ctx, db, "app", "SELECT id, amount AS total FROM t WHERE id = @id", []any{sql.Named("id", 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	if got := strings.Join(rows.Names(), " "); got != "id total" || !rows.Next() {
		t.Fatalf("names %q", got)
	}
	v, err := rows.Values()
	if d, ok := v[1].(decimal.Decimal); err != nil || v[0] != int64(1) || !ok || d.String() != "2.5" {
		t.Errorf("%#v, %v", v, err)
	}
	if rows.Next() || rows.Err() != nil {
		t.Errorf("more rows or %v", rows.Err())
	}
	for stmt, want := range map[string]string{
		"SELECT id, name AS id FROM t": `the query returns the column "id" twice; give one of them another name with AS`,
		"SELECT nothing FROM t":        "connection app: ",
	} {
		if _, err := Query(ctx, db, "app", stmt, nil); err == nil || !strings.HasPrefix(err.Error(), want) {
			t.Errorf("%s: %v", stmt, err)
		}
	}
}

// A prepared statement may return a column twice, e.g. db.lookup under two names.
func TestQueryPrepared(t *testing.T) {
	db, ctx := testTable(t), context.Background()
	if _, err := db.ExecContext(ctx, "INSERT INTO t VALUES (1, 'a', 2.5)"); err != nil {
		t.Fatal(err)
	}
	stmt, err := db.PrepareContext(ctx, "SELECT name, name FROM t WHERE id = ?")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = stmt.Close() }()
	for id, found := range map[int]bool{1: true, 2: false} {
		rows, err := QueryPrepared(ctx, stmt, []any{id})
		if err != nil {
			t.Fatal(err)
		}
		if rows.Next() != found || rows.Err() != nil {
			t.Errorf("id %d: %v", id, rows.Err())
		}
		if found {
			if v, err := rows.Values(); err != nil || len(v) != 2 || v[0] != "a" || v[1] != "a" {
				t.Errorf("%v, %v", v, err)
			}
		}
		rows.Close()
	}
}

func TestTargetWrite(t *testing.T) {
	split := ansi
	split.splitUpsert = true // as SQL Server, without its lock
	for name, d := range map[string]Dialect{"one statement": ansi, "split": split} {
		t.Run(name, func(t *testing.T) {
			db, ctx := testTable(t), context.Background()
			write := func(target Target, columns []string, rows ...[]any) error {
				target.DB, target.Dialect, target.Table, target.Timeout = db, d, "t", time.Minute
				return target.Write(ctx, len(rows), func(i int) (Row, error) { return Row{Columns: columns, Values: rows[i]}, nil })
			}
			check := func(step, want string, err error) {
				t.Helper()
				if got := content(t, db); err != nil || got != want {
					t.Errorf("%s: %q, %v", step, got, err)
				}
			}
			all := []string{"id", "name", "amount"}
			check("insert", "1 a 1; 2 b 2", write(Target{}, all, []any{1, "a", 1}, []any{2, "b", 2}))
			key := []string{"id"}
			check("upsert", "1 A 10; 2 b 2; 3 c 3", write(Target{Keys: key}, all, []any{1, "A", 10}, []any{3, "c", 3}))
			check("some columns", "1 A 11; 2 b 2; 3 c 3", write(Target{Keys: key, Update: []string{"amount"}}, all, []any{1, "x", 11}))
			check("keys only", "1 A 11; 2 b 2; 3 c 3; 4 <nil> <nil>", write(Target{Keys: key}, key, []any{1}, []any{4}))
		})
	}
}

// A failing row undoes the rows before it; messages name the table or the time limit.
func TestTargetWriteFails(t *testing.T) {
	db, ctx := testTable(t), context.Background()
	columns := []string{"id"}
	target := Target{DB: db, Dialect: ansi, Table: "t", Timeout: time.Minute}
	err := target.Write(ctx, 2, func(int) (Row, error) { return Row{Columns: columns, Values: []any{1}}, nil })
	if err == nil || !strings.HasPrefix(err.Error(), "t: ") {
		t.Errorf("same key twice: %v", err)
	}
	broken := errors.New("broken")
	err = target.Write(ctx, 2, func(i int) (Row, error) {
		if i == 1 {
			return Row{}, broken
		}
		return Row{Columns: columns, Values: []any{1}}, nil
	})
	if !errors.Is(err, broken) || err.Error() != "t: broken" {
		t.Errorf("error of row: %v", err)
	}
	err = target.Write(ctx, 1, func(int) (Row, error) {
		return Row{Columns: columns, Values: []any{map[string]any{"f": func() {}}}}, nil
	})
	if err == nil || !strings.HasPrefix(err.Error(), "t: field id: ") {
		t.Errorf("value: %v", err)
	}
	target.Timeout = 0 // over at once, also where the clock has coarse steps (Windows)
	err = target.Write(ctx, 1, func(int) (Row, error) { return Row{Columns: columns, Values: []any{1}}, nil })
	if err == nil || err.Error() != "writing to t took longer than 0s" {
		t.Errorf("timeout: %v", err)
	}
	if got := content(t, db); got != "" {
		t.Errorf("rows stayed: %q", got)
	}
}
