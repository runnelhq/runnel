package db

import (
	"context"
	"testing"

	"github.com/runnelhq/runnel/internal/connection"
	"github.com/runnelhq/runnel/internal/connections"
	"github.com/runnelhq/runnel/internal/sqldb"
)

// TestParamTypes passes the numbers and booleans of expressions (params of db.query and
// db.execute) to the servers of the CI, also to text columns.
func TestParamTypes(t *testing.T) {
	t.Run("postgres", func(t *testing.T) { checkParamTypes(t, postgresConnection(t), "BOOLEAN") })
	t.Run("sqlserver", func(t *testing.T) { checkParamTypes(t, sqlServerConnection(t), "BIT") })
	for _, name := range []string{"RUNNEL_TEST_MYSQL", "RUNNEL_TEST_MARIADB"} {
		t.Run(name, func(t *testing.T) {
			checkParamTypes(t, testServer(t, name, connections.TypeMySQL, map[string]any{"sslMode": "disable"}), "BOOLEAN")
		})
	}
}

func checkParamTypes(t *testing.T, conn connection.Resolved, boolean string) {
	ctx := context.Background()
	db, err := sqldb.Open(ctx, connections.Builtin(), conn)
	if err != nil {
		t.Fatal(err)
	}
	run := func(stmt string, params map[string]any) {
		t.Helper()
		q, args, err := sqldb.Statement(conn, stmt, params)
		if err == nil {
			_, err = db.ExecContext(ctx, q, args...)
		}
		if err != nil {
			t.Fatalf("%s: %v", stmt, err)
		}
	}
	run("DROP TABLE IF EXISTS runnel_params", nil)
	run("CREATE TABLE runnel_params (id INT, code VARCHAR(20), amount DECIMAL(10,2), paid "+boolean+")", nil)
	t.Cleanup(func() { _, _ = db.ExecContext(ctx, "DROP TABLE IF EXISTS runnel_params") })
	insert := "INSERT INTO runnel_params (id, code, amount, paid) VALUES (@id, @code, @amount, @paid)"
	run(insert, map[string]any{"id": 1, "code": 5, "amount": 5.5, "paid": true})
	run(insert, map[string]any{"id": 2.0, "code": 0, "amount": 7, "paid": false})
	run(insert, map[string]any{"id": 3, "code": nil, "amount": nil, "paid": nil})
	for _, tt := range []struct {
		where string
		value any
		want  int
	}{
		{"id = @v", int64(2), 1},
		{"code = @v", 5, 1},
		{"code = @v", 0, 1},
		{"amount > @v", 5.25, 2},
		{"amount > @v", 6, 1},
		{"paid = @v", true, 1},
		{"id > @v + 1", 0, 2},
		{"code IS NULL AND amount IS NULL AND paid IS NULL AND id = @v", 3, 1},
		{"code = @v", nil, 0},
	} {
		q, args, err := sqldb.Statement(conn, "SELECT COUNT(*) FROM runnel_params WHERE "+tt.where, map[string]any{"v": tt.value})
		if err != nil {
			t.Fatal(err)
		}
		var n int
		if err := db.QueryRowContext(ctx, q, args...).Scan(&n); err != nil || n != tt.want {
			t.Errorf("%s with %v: %d, %v, want %d", tt.where, tt.value, n, err, tt.want)
		}
	}
}
