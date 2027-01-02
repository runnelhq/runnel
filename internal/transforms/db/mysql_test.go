package db

import (
	"context"
	"database/sql"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/shopspring/decimal"

	"github.com/runnelhq/runnel/internal/connection"
	"github.com/runnelhq/runnel/internal/connections"
	"github.com/runnelhq/runnel/internal/record"
	"github.com/runnelhq/runnel/internal/sqldb"
)

// onMySQL runs a test against the servers of RUNNEL_TEST_MYSQL and RUNNEL_TEST_MARIADB
// (host:port:database:user:password, see testServer); sslMode is disable. exec runs a
// statement with parameters.
func onMySQL(t *testing.T, test func(t *testing.T, conn connection.Resolved, db *sql.DB, exec func(stmt string, params map[string]string))) {
	for _, name := range []string{"RUNNEL_TEST_MYSQL", "RUNNEL_TEST_MARIADB"} {
		t.Run(strings.ToLower(strings.TrimPrefix(name, "RUNNEL_TEST_")), func(t *testing.T) {
			conn := testServer(t, name, connections.TypeMySQL, map[string]any{"sslMode": "disable"})
			db, err := sqldb.Open(context.Background(), connections.Builtin(), conn)
			if err != nil {
				t.Fatal(err)
			}
			test(t, conn, db, func(stmt string, params map[string]string) {
				t.Helper()
				q, args, err := sqldb.Statement(conn, stmt, params)
				if err == nil {
					_, err = db.ExecContext(context.Background(), q, args...)
				}
				if err != nil {
					t.Fatalf("%s: %v", stmt, err)
				}
			})
		})
	}
}

// createMySQL creates a table for a test and removes it afterwards.
func createMySQL(t *testing.T, db *sql.DB, table, columns string) {
	t.Helper()
	drop := func() { _, _ = db.ExecContext(context.Background(), "DROP TABLE IF EXISTS "+table) }
	drop()
	if _, err := db.ExecContext(context.Background(), "CREATE TABLE "+table+" ("+columns+") CHARACTER SET utf8mb4"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(drop)
}

// TestMySQLTypes: every column type gives the value of ADR 0022, with and without
// parameters (the server answers in two formats).
func TestMySQLTypes(t *testing.T) {
	onMySQL(t, func(t *testing.T, conn connection.Resolved, db *sql.DB, exec func(string, map[string]string)) {
		ctx := context.Background()
		createMySQL(t, db, "runnel_test", `name VARCHAR(50), amount DECIMAL(30,10), tiny TINYINT(1), bit1 BIT(1), bit64 BIT(64),
			big BIGINT, ubig BIGINT UNSIGNED, uint1 INT UNSIGNED, f FLOAT, g DOUBLE, day DATE, at DATETIME(6), ts TIMESTAMP NULL,
			clock TIME, y YEAR, data JSON, e ENUM('a','b'), s SET('a','b'), txt TEXT, bin BLOB, nothing INT`)
		// One parameter used twice: both places get a ? with its value.
		exec(`INSERT INTO runnel_test VALUES (@name, '12345678901234567890.1234567890', 1, b'1', 18446744073709551615,
			9007199254740993, 18446744073709551615, 5, 3.14, 2.5, '2026-01-02', '2026-01-02 03:04:05.123456', '2026-01-02 03:04:05',
			'-12:00:01', 2026, JSON_OBJECT('who', @name), 'a', 'a,b', 'long', x'00ff', NULL)`, map[string]string{"name": "Müller 😀"})
		exec("INSERT INTO runnel_test (name) VALUES (@name)", map[string]string{"name": "x' OR '1'='1"})
		want := map[string]any{
			"name": "Müller 😀", "amount": decimal.RequireFromString("12345678901234567890.1234567890"),
			"tiny": int64(1), "bit1": int64(1), "bit64": decimal.RequireFromString("18446744073709551615"),
			"big": int64(9007199254740993), "ubig": decimal.RequireFromString("18446744073709551615"), "uint1": int64(5),
			"f": 3.14, "g": 2.5, "day": record.DateOf(time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC)),
			"at": time.Date(2026, 1, 2, 3, 4, 5, 123456000, time.UTC), "ts": time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC),
			"clock": "-12:00:01", "y": int64(2026), "e": "a", "s": "a,b", "txt": "long", "bin": "\x00\xff", "nothing": nil,
		}
		for _, with := range []map[string]any{
			{"sql": "SELECT * FROM runnel_test WHERE txt = 'long'"},
			{"sql": "SELECT * FROM runnel_test WHERE name = @name OR name = @other", "params": map[string]any{"name": "Müller 😀", "other": "nobody"}},
		} {
			recs, err := readResolved(ctx, conn, with)
			if err != nil || len(recs) != 1 {
				t.Fatalf("%v, %v", recs, err)
			}
			for name, w := range want {
				v, _ := recs[0].Get(name)
				if b, ok := v.([]byte); ok {
					v = string(b)
				}
				same := v == w
				switch w := w.(type) {
				case decimal.Decimal:
					d, ok := v.(decimal.Decimal)
					same = ok && d.Equal(w)
				case time.Time:
					at, ok := v.(time.Time)
					same = ok && at.Equal(w)
				}
				if !same {
					t.Errorf("%s = %#v, want %#v", name, v, w)
				}
			}
			if v, _ := recs[0].Get("data"); strings.ReplaceAll(fmt.Sprint(v), " ", "") != `{"who":"Müller😀"}` {
				t.Errorf("data = %#v", v)
			}
		}
	})
}

// A date without a value (0000-00-00) is empty; one with only some parts stays text
// instead of becoming another date.
func TestMySQLZeroDates(t *testing.T) {
	onMySQL(t, func(t *testing.T, conn connection.Resolved, db *sql.DB, _ func(string, map[string]string)) {
		ctx := context.Background()
		createMySQL(t, db, "runnel_test", "id INT, day DATE, at DATETIME")
		c, err := db.Conn(ctx)
		if err != nil {
			t.Fatal(err)
		}
		for _, stmt := range []string{"SET @mode = @@sql_mode", "SET sql_mode = ''",
			"INSERT INTO runnel_test VALUES (1, '0000-00-00', '0000-00-00'), (2, '2024-00-00', '2024-05-00 10:00:00')", "SET sql_mode = @mode"} {
			if _, err := c.ExecContext(ctx, stmt); err != nil {
				t.Fatal(err)
			}
		}
		_ = c.Close()
		recs, err := readResolved(ctx, conn, map[string]any{"sql": "SELECT day, at FROM runnel_test ORDER BY id"})
		if err != nil || len(recs) != 2 {
			t.Fatalf("%v, %v", recs, err)
		}
		for i, want := range [][2]any{{nil, nil}, {"2024-00-00", "2024-05-00 10:00:00"}} {
			day, _ := recs[i].Get("day")
			at, _ := recs[i].Get("at")
			if day != want[0] || at != want[1] {
				t.Errorf("%#v, %#v, want %v", day, at, want)
			}
		}
	})
}

// TestMySQLUpsert: db.upsert inserts and changes rows, also when nothing changes; the
// keys need a unique index, and another unique index is an error of the record.
func TestMySQLUpsert(t *testing.T) {
	onMySQL(t, func(t *testing.T, conn connection.Resolved, db *sql.DB, _ func(string, map[string]string)) {
		ctx := context.Background()
		createMySQL(t, db, "runnel_upsert", "id INT PRIMARY KEY, customer VARCHAR(50) UNIQUE, amount DECIMAL(10,2), day DATE, at TIMESTAMP NULL, paid BOOLEAN, tags JSON")
		at := time.Date(2026, 7, 1, 8, 30, 0, 0, time.FixedZone("", 7200))
		rec := func(id int64, customer, amount string) record.Record {
			r := order(id, customer, amount)
			r.Set("day", record.DateOf(at))
			r.Set("at", at)
			r.Set("paid", true)
			r.Set("tags", []any{"a"})
			return r
		}
		with := func() map[string]any { return map[string]any{"table": "runnel_upsert", "keys": []any{"id"}} }
		for _, r := range []record.Record{rec(1, "Ada", "1.50"), rec(1, "Grace", "2.50"), rec(1, "Grace", "2.50")} {
			if _, _, _, err := write(t, upsertDefinition, conn, with(), false, r); err != nil {
				t.Fatal(err)
			}
		}
		recs, err := readResolved(ctx, conn, map[string]any{"sql": "SELECT customer, amount, day, at, paid FROM runnel_upsert"})
		if err != nil || len(recs) != 1 {
			t.Fatalf("%v, %v", recs, err)
		}
		if v, _ := recs[0].Get("customer"); v != "Grace" {
			t.Errorf("customer = %#v", v)
		}
		if v, _ := recs[0].Get("at"); !v.(time.Time).Equal(at) {
			t.Errorf("at = %v, want %v", v, at)
		}
		if v, _ := recs[0].Get("paid"); v != int64(1) {
			t.Errorf("paid = %#v", v)
		}

		// Grace belongs to row 1: the record fails, row 1 stays, the other record is written.
		passed, failed, _, err := write(t, upsertDefinition, conn, with(), true, rec(2, "Grace", "9"), rec(3, "Linus", "3"))
		if err != nil || len(passed) != 1 || len(failed) != 1 {
			t.Fatalf("other unique index: %v, %v, %v", passed, failed, err)
		}
		if v, _ := failed[0].Get("_error"); !strings.Contains(fmt.Sprint(v), "Duplicate entry 'Grace'") {
			t.Errorf("_error = %v", v)
		}
		if n := count(t, conn, "SELECT COUNT(*) FROM runnel_upsert WHERE id = 1 AND amount = 2.5"); n != 1 {
			t.Error("row 1 was changed")
		}

		// Without a unique index on the keys nothing is written.
		_, _, _, err = write(t, upsertDefinition, conn, map[string]any{"table": "runnel_upsert", "keys": []any{"amount"}}, true, rec(4, "Edsger", "4"))
		if err == nil || !strings.Contains(err.Error(), "runnel_upsert has no unique index on the keys (amount)") {
			t.Errorf("missing index: %v", err)
		}
		_, _, _, err = write(t, upsertDefinition, conn, map[string]any{"table": "runnel_missing", "keys": []any{"id"}}, false, rec(4, "Edsger", "4"))
		if err == nil || !strings.HasPrefix(err.Error(), "runnel_missing: ") {
			t.Errorf("missing table: %v", err)
		}

		// db.lookup on the same table.
		looked, _, _, err := write(t, lookupDefinition, conn, map[string]any{"table": "runnel_upsert",
			"keys": []any{map[string]any{"field": "id"}}, "return": []any{map[string]any{"column": "customer", "as": "who"}}}, false, order(1, "x", "0"))
		if err != nil || len(looked) != 1 {
			t.Fatalf("lookup: %v, %v", looked, err)
		}
		if v, _ := looked[0].Get("who"); v != "Grace" {
			t.Errorf("lookup: %v", v)
		}
	})
}

// MySQL takes the number 5 for the text '05' and the text '12-A' for the number 12;
// Runnel must not change or find such a row.
func TestMySQLLooseKeys(t *testing.T) {
	onMySQL(t, func(t *testing.T, conn connection.Resolved, db *sql.DB, exec func(string, map[string]string)) {
		createMySQL(t, db, "runnel_test", "code VARCHAR(20) PRIMARY KEY, nr INT UNIQUE, note VARCHAR(20)")
		exec("INSERT INTO runnel_test VALUES ('05', 12, 'first')", nil)
		rec := func(field string, v any) record.Record {
			return record.New(record.Field{Name: field, Value: v}, record.Field{Name: "note", Value: "new"})
		}
		if _, _, _, err := write(t, upsertDefinition, conn, map[string]any{"table": "runnel_test", "keys": []any{"code"}}, false, rec("code", int64(5))); err != nil {
			t.Fatal(err)
		}
		if n := count(t, conn, "SELECT COUNT(*) FROM runnel_test WHERE (code = '05' AND note = 'first') OR (code = '5' AND note = 'new')"); n != 2 {
			t.Errorf("the number 5 did not become a row of its own")
		}
		lookup := func(field string, v any) ([]record.Record, error) {
			out, _, _, err := write(t, lookupDefinition, conn, map[string]any{"table": "runnel_test",
				"keys": []any{map[string]any{"field": field}}, "return": []any{map[string]any{"column": "note", "as": "found"}}}, false, rec(field, v))
			return out, err
		}
		if out, err := lookup("nr", "12"); err != nil || out[0].Map()["found"] != "first" {
			t.Errorf("text 12: %v, %v", out, err)
		}
		if _, err := lookup("nr", "12-A"); err == nil || !strings.Contains(err.Error(), `"12-A" is not a number, but the column nr is one`) {
			t.Errorf("text 12-A: %v", err)
		}
	})
}

// Parallel upserts of the same new keys, in different order: every key is there once and
// no run fails, neither with a duplicate key nor with a deadlock.
func TestMySQLParallelUpsert(t *testing.T) {
	onMySQL(t, func(t *testing.T, conn connection.Resolved, db *sql.DB, _ func(string, map[string]string)) {
		createMySQL(t, db, "runnel_upsert", "id INT PRIMARY KEY, customer VARCHAR(50), amount DECIMAL(10,2)")
		const writers, keys = 8, 200
		errs := make([]error, writers)
		var wg sync.WaitGroup
		for w := range writers {
			wg.Go(func() {
				var recs []record.Record
				for i := range keys {
					recs = append(recs, order(int64((i*(2*w+1))%keys), fmt.Sprint("writer ", w), "1"))
				}
				if w%2 == 1 {
					slices.Reverse(recs)
				}
				_, _, _, errs[w] = write(t, upsertDefinition, conn, map[string]any{"table": "runnel_upsert", "keys": []any{"id"}, "commitSize": 20}, false, recs...)
			})
		}
		wg.Wait()
		for w, err := range errs {
			if err != nil {
				t.Errorf("writer %d: %v", w, err)
			}
		}
		if n := count(t, conn, "SELECT COUNT(*) FROM runnel_upsert"); n != keys {
			t.Errorf("%d rows, want %d", n, keys)
		}
	})
}

// An upsert into a table or with a key that does not exist ends before the first row, with
// the name of the table.
func TestMySQLUpsertMissing(t *testing.T) {
	onMySQL(t, func(t *testing.T, conn connection.Resolved, db *sql.DB, _ func(string, map[string]string)) {
		createMySQL(t, db, "runnel_test", "id INT PRIMARY KEY")
		for table, want := range map[string]string{"runnel_missing": "runnel_missing: ", "runnel_test": "runnel_test: "} {
			target := sqldb.Target{DB: db, Dialect: sqldb.DialectOf(conn.Type), Table: table, Keys: []string{"id", "nothing"}, Timeout: time.Minute}
			if err := target.Prepare(context.Background()); err == nil || !strings.HasPrefix(err.Error(), want) {
				t.Errorf("%s: %v", table, err)
			}
		}
	})
}
