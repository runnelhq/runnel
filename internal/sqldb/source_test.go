package sqldb

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/shopspring/decimal"

	"github.com/runnelhq/runnel/internal/connection"
	"github.com/runnelhq/runnel/internal/connections"
	"github.com/runnelhq/runnel/internal/paths"
)

func conn(typ string, with map[string]any) connection.Resolved {
	return connection.Resolved{Name: "db", Type: typ, With: with}
}

// The data sources of SQL Server and PostgreSQL: TLS on and checked by default, the
// password escaped, the timeout in seconds.
func TestSource(t *testing.T) {
	reg := connections.Builtin()
	for _, tt := range []struct {
		c      connection.Resolved
		driver string
		want   []string
	}{
		{conn(connections.TypeSQLServer, map[string]any{"host": "db01", "port": 1433, "database": "ERP", "user": "runnel", "password": "p@ss:/?"}),
			"sqlserver", []string{"sqlserver://runnel:p%40ss%3A%2F%3F@db01:1433?", "database=ERP", "encrypt=true", "TrustServerCertificate=false", "connection+timeout=30", "app+name=Runnel"}},
		{conn(connections.TypeSQLServer, map[string]any{"host": "db01", "instance": "SQLEXPRESS", "database": "ERP", "user": "u", "encrypt": "strict", "trustServerCertificate": true, "timeout": "5s"}),
			"sqlserver", []string{"sqlserver://u:@db01/SQLEXPRESS?", "encrypt=strict", "TrustServerCertificate=true", "connection+timeout=5"}},
		{conn(connections.TypePostgres, map[string]any{"host": "pg", "database": "shop", "user": "runnel", "password": "s3cret"}),
			"pgx", []string{"postgres://runnel:s3cret@pg:5432/shop?", "sslmode=verify-full", "connect_timeout=30", "application_name=Runnel"}},
		{conn(connections.TypePostgres, map[string]any{"host": "pg", "port": "6543", "database": "shop", "user": "u", "sslMode": "require"}),
			"pgx", []string{"@pg:6543/shop?", "sslmode=require"}},
		{conn(connections.TypeMySQL, map[string]any{"host": "my", "database": "a/b", "user": "runnel", "password": "p@ss:/?"}),
			"mysql", []string{"runnel:p@ss:/?@tcp(my:3306)/a%2Fb?", "tls=true", "timeout=30s", "clientFoundRows=true", "time_zone=%27%2B00%3A00%27"}},
		{conn(connections.TypeMySQL, map[string]any{"host": "::1", "port": "3307", "database": "d", "user": "u", "sslMode": "verify-ca", "timeout": "5s"}),
			"mysql", []string{"u@tcp([::1]:3307)/d?", "tls=runnel-verify-ca", "timeout=5s"}},
		{conn(connections.TypeMySQL, map[string]any{"host": "my", "database": "d", "user": "u", "sslMode": "require"}), "mysql", []string{"tls=skip-verify"}},
		{conn(connections.TypeMySQL, map[string]any{"host": "my", "database": "d", "user": "u", "sslMode": "disable"}), "mysql", []string{"tls=false"}},
	} {
		driver, dsn, err := source(context.Background(), reg, tt.c)
		if err != nil || driver != tt.driver {
			t.Errorf("%v: %s, %v", tt.c.With, driver, err)
			continue
		}
		for _, w := range tt.want {
			if !strings.Contains(dsn, w) {
				t.Errorf("%s: missing %q", dsn, w)
			}
		}
	}
	for c, want := range map[*connection.Resolved]string{
		new(conn(connections.TypeSQLServer, map[string]any{"host": "h", "port": "1433", "instance": "X", "database": "d", "user": "u"})): "give either port or instance, not both",
		new(conn(connections.TypePostgres, map[string]any{"host": "h", "port": "99999", "database": "d", "user": "u"})):                  `invalid port "99999"`,
		new(conn(connections.TypePostgres, map[string]any{"host": "h", "database": "d", "user": "u", "timeout": "10ms"})):                "timeout: invalid duration",
		new(conn(connections.TypePostgres, map[string]any{"host": "h", "database": "d"})):                                                `missing required field "user"`,
		new(conn(connections.TypeMySQL, map[string]any{"host": "h", "port": "0", "database": "d", "user": "u"})):                         `invalid port "0"`,
		new(conn(connections.TypeMySQL, map[string]any{"host": "h", "database": "d", "user": "u:v", "password": "x"})):                   "user must not contain a colon",
		// connectTimeout is timeout since R5b.
		new(conn(connections.TypeSQLServer, map[string]any{"host": "h", "database": "d", "connectTimeout": "5s"})): `connection db: unknown field "connectTimeout"`,
	} {
		if _, _, err := source(context.Background(), reg, *c); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%v: %v, want %q", c.With, err, want)
		}
	}
	// Without a user: the Windows account Runnel runs as – only on Windows.
	_, dsn, err := source(context.Background(), reg, conn(connections.TypeSQLServer, map[string]any{"host": "h", "database": "d"}))
	if runtime.GOOS == "windows" {
		if err != nil || strings.Contains(dsn, "@") {
			t.Errorf("windows authentication: %s, %v", dsn, err)
		}
	} else if err == nil || !strings.Contains(err.Error(), "Windows authentication works only on Windows") {
		t.Errorf("windows authentication elsewhere: %v", err)
	}
}

// PostgreSQL has no named arguments: @name becomes $1, $2 …, the same name the same number.
func TestStatementPostgres(t *testing.T) {
	pg := conn(connections.TypePostgres, nil)
	stmt, args, err := Statement(pg, "SELECT * FROM t WHERE a = @a AND b = @b OR a2 = @a AND x = '@a' -- @b", map[string]string{"a": "1", "b": "2"})
	if err != nil || stmt != "SELECT * FROM t WHERE a = $1 AND b = $2 OR a2 = $1 AND x = '@a' -- @b" || len(args) != 2 || args[0] != "1" || args[1] != "2" {
		t.Errorf("%q %v %v", stmt, args, err)
	}
	// Other databases keep the statement and get named arguments.
	stmt, args, err = Statement(conn(connections.TypeSQLServer, nil), "SELECT @a", map[string]string{"a": "1"})
	if err != nil || stmt != "SELECT @a" || len(args) != 1 {
		t.Errorf("%q %v %v", stmt, args, err)
	}
	// MySQL: ? without a number, so a name used twice is passed twice.
	stmt, args, err = Statement(conn(connections.TypeMySQL, nil), "SELECT `@x` FROM t WHERE a = @a AND b = @b OR c = @a", map[string]string{"a": "1", "b": "2"})
	if err != nil || stmt != "SELECT `@x` FROM t WHERE a = ? AND b = ? OR c = ?" || !slices.Equal(args, []any{"1", "2", "1"}) {
		t.Errorf("%q %v %v", stmt, args, err)
	}
	// PostgreSQL and MySQL get numbers and booleans as text, SQL Server as they are.
	typed := map[string]any{"a": 5, "b": 5.5, "c": true}
	for typ, want := range map[string][]any{
		connections.TypePostgres:  {"5", "5.5", "true"},
		connections.TypeMySQL:     {"5", "5.5", "1"},
		connections.TypeSQLServer: {sql.Named("a", int64(5)), sql.Named("b", 5.5), sql.Named("c", true)},
	} {
		if _, args, err := Statement(conn(typ, nil), "SELECT @a, @b, @c", typed); err != nil || !slices.Equal(args, want) {
			t.Errorf("%s: %#v %v", typ, args, err)
		}
	}
	if _, _, err := Statement[any](pg, "SELECT @a", nil); err == nil {
		t.Error("missing parameter")
	}
}

// valueOf is value for a declared type.
func valueOf(v any, declared string) any { return value(v, columnKind(declared)) }

// Values SQL Server returns as bytes: DECIMAL and MONEY as text, UNIQUEIDENTIFIER in
// its byte order.
func TestValueBytes(t *testing.T) {
	if v := valueOf([]byte("1234.5600"), "MONEY"); !v.(decimal.Decimal).Equal(decimal.RequireFromString("1234.56")) {
		t.Errorf("money = %#v", v)
	}
	g := []byte{0x3e, 0x1d, 0x1c, 0x6f, 0x0e, 0x6b, 0x5e, 0x4d, 0x9a, 0x3c, 0x2b, 0x1f, 0x0e, 0x9d, 0x8c, 0x7b}
	if v := valueOf(g, "UNIQUEIDENTIFIER"); v != "6F1C1D3E-6B0E-4D5E-9A3C-2B1F0E9D8C7B" {
		t.Errorf("guid = %#v", v)
	}
	if v := valueOf([]byte{1, 2}, "VARBINARY"); string(v.([]byte)) != "\x01\x02" {
		t.Errorf("binary = %#v", v)
	}
}

// Only the types of engines are databases; others fail before any driver is used.
func TestEngines(t *testing.T) {
	if got := Types(); !slices.Equal(got, []string{connections.TypeMySQL, connections.TypePostgres, connections.TypeSQLite, connections.TypeSQLServer}) {
		t.Errorf("types %v", got)
	}
	for _, typ := range Types() {
		e := engines[typ]
		if e.driver == "" || e.source == nil || e.version == "" || e.dialect.mark == nil {
			t.Errorf("%s: incomplete engine", typ)
		}
	}
	c := conn(connections.TypeSFTP, nil)
	if _, err := Open(context.Background(), connections.Builtin(), c); err == nil || !strings.Contains(err.Error(), "is not a database") {
		t.Errorf("open %v", err)
	}
	if _, err := Check(context.Background(), c); err == nil || !strings.Contains(err.Error(), "is not a database") {
		t.Errorf("check %v", err)
	}
	// Other types get standard SQL.
	if d := DialectOf("other"); d.Quote("s.t") != `"s"."t"` || d.Placeholder(2) != "?" || d.SplitUpsert() {
		t.Errorf("dialect of other types")
	}
	if d := DialectOf(connections.TypeSQLite); d.Update("t", []string{"k"}, []string{"v"}) != `UPDATE "t" SET "v" = ? WHERE "k" = ?` {
		t.Errorf("update without lock: %s", d.Update("t", []string{"k"}, []string{"v"}))
	}
}

// Close ends the pools; a later Open opens the database again.
func TestClose(t *testing.T) {
	ctx := paths.WithBase(context.Background(), t.TempDir())
	c := conn(connections.TypeSQLite, map[string]any{"path": "a.db"})
	db, err := Open(ctx, connections.Builtin(), c)
	if err != nil {
		t.Fatal(err)
	}
	Close()
	if err := db.PingContext(ctx); err == nil || !strings.Contains(err.Error(), "closed") {
		t.Errorf("after Close: %v", err)
	}
	again, err := Open(ctx, connections.Builtin(), c)
	if err != nil || again == db {
		t.Fatalf("open again: %v", err)
	}
	if err := again.PingContext(ctx); err != nil {
		t.Error(err)
	}
}

// A folder like C# is part of the path, not the end of it.
func TestSQLiteSpecialPath(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "C#", "50%20off.db")
	db, err := Open(context.Background(), connections.Builtin(), conn(connections.TypeSQLite, map[string]any{"path": path}))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	if _, err := db.ExecContext(context.Background(), "CREATE TABLE t (a)"); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(path); err != nil || info.Size() == 0 {
		t.Errorf("the database is not at its path: %v", err)
	}
}

// Exact numbers in objects and lists stay numbers in the JSON text.
func TestArgJSON(t *testing.T) {
	got, err := Arg(map[string]any{"price": decimal.RequireFromString("19.99"), "list": []any{decimal.RequireFromString("1.5")}})
	if err != nil || got != `{"list":[1.5],"price":19.99}` {
		t.Errorf("%v, %v", got, err)
	}
}
