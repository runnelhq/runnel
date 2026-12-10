package db

import (
	"context"
	"fmt"
	"os"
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

// testServer reads host:port:database:user:password of a database server from the
// environment variable name. The test job of .github/workflows/ci.yml starts the
// servers in containers on Linux and sets RUNNEL_TEST_DATABASES=required, so there a
// missing variable fails the test instead of skipping it; elsewhere (locally, in the
// release workflow) the test is skipped.
func testServer(t *testing.T, name, typ string, with map[string]any) connection.Resolved {
	t.Helper()
	spec := os.Getenv(name)
	if spec == "" {
		if os.Getenv("RUNNEL_TEST_DATABASES") == "required" {
			t.Fatalf("%s is missing in the CI", name)
		}
		t.Skipf("%s is not set (host:port:database:user:password)", name)
	}
	f := strings.SplitN(spec, ":", 5)
	if len(f) != 5 {
		t.Fatalf("%s: expected host:port:database:user:password", name)
	}
	with["host"], with["port"], with["database"], with["user"], with["password"] = f[0], f[1], f[2], f[3], f[4]
	return connection.Resolved{Name: "test", Type: typ, With: with}
}

// sqlServerConnection is the SQL Server of RUNNEL_TEST_SQLSERVER; the container of the
// CI has a self-signed certificate, hence trustServerCertificate.
func sqlServerConnection(t *testing.T) connection.Resolved {
	t.Helper()
	return testServer(t, "RUNNEL_TEST_SQLSERVER", connections.TypeSQLServer, map[string]any{"trustServerCertificate": true})
}

// TestSQLServer (W55): parameters @name, also used twice and with umlauts, DECIMAL as an
// exact number, DATE, DATETIMEOFFSET, BIT and UNIQUEIDENTIFIER as text like in SSMS.
func TestSQLServer(t *testing.T) {
	checkSQLServerTypes(t, sqlServerConnection(t))
}

// checkSQLServerTypes writes and reads the table of TestSQLServer through conn; it is
// shared with TestSQLServerWindows.
func checkSQLServerTypes(t *testing.T, conn connection.Resolved) {
	ctx := context.Background()
	db, err := sqldb.Open(ctx, connections.Builtin(), conn)
	if err != nil {
		t.Fatal(err)
	}
	exec := func(stmt string, params map[string]string) {
		t.Helper()
		q, args, err := sqldb.Statement(conn, stmt, params)
		if err == nil {
			_, err = db.ExecContext(ctx, q, args...)
		}
		if err != nil {
			t.Fatalf("%s: %v", stmt, err)
		}
	}
	exec("DROP TABLE IF EXISTS runnel_test", nil)
	exec(`CREATE TABLE runnel_test (id INT IDENTITY PRIMARY KEY, name NVARCHAR(50), amount DECIMAL(12,2), day DATE,
		at DATETIMEOFFSET, paid BIT, ref UNIQUEIDENTIFIER DEFAULT NEWID(), fixed UNIQUEIDENTIFIER)`, nil)
	t.Cleanup(func() { _, _ = db.ExecContext(ctx, "DROP TABLE IF EXISTS runnel_test") })
	exec(`INSERT INTO runnel_test (name, amount, day, at, paid, fixed)
		SELECT @name, @amount, @day, @at, @paid, '6F1C1D3E-6B0E-4D5E-9A3C-2B1F0E9D8C7B' WHERE @name <> ''`,
		map[string]string{"name": "Müller – Größe", "amount": "19.99", "day": "2026-11-23", "at": "2026-11-23T08:30:00Z", "paid": "true"})
	exec("INSERT INTO runnel_test (name) VALUES (@name)", map[string]string{"name": "x' OR '1'='1"})

	recs, err := readResolved(ctx, conn, map[string]any{"sql": "SELECT name, amount, day, at, paid, ref, fixed FROM runnel_test WHERE name = @name OR name = @other ORDER BY id",
		"params": map[string]any{"name": "Müller – Größe", "other": "nobody"}})
	if err != nil || len(recs) != 1 {
		t.Fatalf("%v, %v", recs, err)
	}
	r := recs[0]
	if v, _ := r.Get("amount"); !v.(decimal.Decimal).Equal(decimal.RequireFromString("19.99")) {
		t.Errorf("amount = %#v", v)
	}
	for name, want := range map[string]record.Type{"name": record.String, "day": record.DateType, "at": record.DateTime, "paid": record.Bool, "ref": record.String} {
		if v, _ := r.Get(name); record.TypeOf(v) != want {
			t.Errorf("%s = %#v (%s), want %s", name, v, record.TypeOf(v), want)
		}
	}
	if v, _ := r.Get("fixed"); v != "6F1C1D3E-6B0E-4D5E-9A3C-2B1F0E9D8C7B" {
		t.Errorf("fixed = %#v, want the GUID as SSMS shows it", v)
	}
	if v, _ := r.Get("ref"); len(v.(string)) != 36 {
		t.Errorf("ref = %#v", v)
	}
}

// TestSQLServerUpsert (W56, W57): db.upsert inserts and then changes a row (MERGE),
// db.table-output reports the duplicate key to the error link, db.lookup finds the row
// and gives the default for a missing one.
func TestSQLServerUpsert(t *testing.T) {
	conn := sqlServerConnection(t)
	ctx := context.Background()
	db, err := sqldb.Open(ctx, connections.Builtin(), conn)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, "DROP TABLE IF EXISTS runnel_upsert; CREATE TABLE runnel_upsert (id INT PRIMARY KEY, customer NVARCHAR(50), amount DECIMAL(10,2), day DATE)"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = db.ExecContext(ctx, "DROP TABLE IF EXISTS runnel_upsert") })
	rec := func(customer, amount string) record.Record {
		r := order(1, customer, amount)
		r.Set("day", record.DateOf(time.Date(2026, 11, 23, 0, 0, 0, 0, time.UTC)))
		return r
	}
	for _, r := range []record.Record{rec("Ada", "9.99"), rec("Grace", "19.99")} {
		if _, _, _, err := write(t, upsertDefinition, conn, map[string]any{"table": "runnel_upsert", "keys": []any{"id"}}, false, r); err != nil {
			t.Fatal(err)
		}
	}
	if n := count(t, conn, "SELECT COUNT(*) FROM runnel_upsert"); n != 1 {
		t.Errorf("rows after two upserts: %d", n)
	}
	recs, err := readResolved(ctx, conn, map[string]any{"sql": "SELECT customer, amount FROM runnel_upsert"})
	if err != nil || len(recs) != 1 {
		t.Fatalf("%v, %v", recs, err)
	}
	if v, _ := recs[0].Get("customer"); v != "Grace" {
		t.Errorf("customer = %#v", v)
	}
	if v, _ := recs[0].Get("amount"); !v.(decimal.Decimal).Equal(decimal.RequireFromString("19.99")) {
		t.Errorf("amount = %#v", v)
	}

	// db.table-output with the same key: without an error link the pipeline fails, with
	// one the record goes there with _error.
	if _, _, _, err := write(t, tableOutputDefinition, conn, map[string]any{"table": "runnel_upsert"}, false, rec("Ada", "1")); err == nil {
		t.Error("table-output with a duplicate key succeeded")
	}
	_, failed, _, err := write(t, tableOutputDefinition, conn, map[string]any{"table": "runnel_upsert"}, true, rec("Ada", "1"))
	if err != nil || len(failed) != 1 {
		t.Fatalf("table-output with error link: %v, %v", failed, err)
	}
	if v, _ := failed[0].Get("_error"); !strings.Contains(v.(string), "PRIMARY KEY") {
		t.Errorf("_error = %#v", v)
	}

	// db.lookup: the row for id 1, the default for id 2.
	looked, _, _, err := write(t, lookupDefinition, conn, map[string]any{"table": "runnel_upsert",
		"keys": []any{map[string]any{"field": "id"}}, "return": []any{map[string]any{"column": "amount", "as": "total", "default": 0}}},
		false, order(1, "x", "0"), order(2, "Nobody", "0"))
	if err != nil || len(looked) != 2 {
		t.Fatalf("lookup: %v, %v", looked, err)
	}
	if v, _ := looked[0].Get("total"); !v.(decimal.Decimal).Equal(decimal.RequireFromString("19.99")) {
		t.Errorf("lookup id 1: %#v", v)
	}
	if v, _ := looked[1].Get("total"); v == nil {
		t.Errorf("lookup id 2 without default: %#v", looked[1])
	}

	// W57: notFound: error sends the record without a row to the error link with _error;
	// the pipeline succeeds.
	looked, failed, _, err = write(t, lookupDefinition, conn, map[string]any{"table": "runnel_upsert", "notFound": "error",
		"keys": []any{map[string]any{"field": "customer"}}, "return": []any{map[string]any{"column": "amount", "as": "total"}}},
		true, order(1, "Grace", "0"), order(2, "Nobody", "0"))
	if err != nil || len(looked) != 1 || len(failed) != 1 {
		t.Fatalf("lookup with notFound: error: passed %v, failed %v, %v", looked, failed, err)
	}
	if v, _ := failed[0].Get("_error"); !strings.Contains(v.(string), "no row in runnel_upsert matches") || !strings.Contains(v.(string), "Nobody") {
		t.Errorf("_error = %#v", v)
	}
}

// TestSQLServerConcurrentUpsert (W56): several runs upsert the same new key at the same
// time. The lock of the upsert (UPDLOCK, SERIALIZABLE) lets them wait for each other:
// one row, no deadlock and no duplicate key.
func TestSQLServerConcurrentUpsert(t *testing.T) {
	conn := sqlServerConnection(t)
	ctx := context.Background()
	db, err := sqldb.Open(ctx, connections.Builtin(), conn)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, "DROP TABLE IF EXISTS runnel_totals; CREATE TABLE runnel_totals (customer NVARCHAR(50) PRIMARY KEY, id INT, amount DECIMAL(10,2))"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = db.ExecContext(ctx, "DROP TABLE IF EXISTS runnel_totals") })
	const runs = 8
	for round := range 5 {
		customer := fmt.Sprintf("Kunde %d", round)
		errs := make(chan error, runs)
		var wg sync.WaitGroup
		for i := range runs {
			wg.Go(func() {
				_, _, _, err := write(t, upsertDefinition, conn, map[string]any{"table": "runnel_totals", "keys": []any{"customer"}},
					false, order(int64(i), customer, fmt.Sprintf("%d.50", i)))
				errs <- err
			})
		}
		wg.Wait()
		close(errs)
		for err := range errs {
			if err != nil {
				t.Errorf("%s: %v", customer, err)
			}
		}
	}
	if n := count(t, conn, "SELECT COUNT(*) FROM runnel_totals"); n != 5 {
		t.Errorf("rows: %d, want one per customer", n)
	}
}
