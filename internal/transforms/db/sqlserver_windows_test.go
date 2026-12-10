package db

import (
	"context"
	"os"
	"strings"
	"testing"

	"github.com/runnelhq/runnel/internal/connection"
	"github.com/runnelhq/runnel/internal/connections"
	"github.com/runnelhq/runnel/internal/sqldb"
)

// TestSQLServerWindows (W55): SQL Server Express on Windows with the Windows account of the
// test (no user), a named instance through the SQL Server Browser and the self-signed
// certificate SQL Server makes itself. RUNNEL_TEST_SQLSERVER_WINDOWS is host:instance; the
// job "SQL Server (Windows)" of .github/workflows/ci.yml installs the server and sets
// RUNNEL_TEST_DATABASES=required, so there a missing variable fails the test.
func TestSQLServerWindows(t *testing.T) {
	spec := os.Getenv("RUNNEL_TEST_SQLSERVER_WINDOWS")
	if spec == "" {
		if os.Getenv("RUNNEL_TEST_DATABASES") == "required" {
			t.Fatal("RUNNEL_TEST_SQLSERVER_WINDOWS is missing in the CI")
		}
		t.Skip("RUNNEL_TEST_SQLSERVER_WINDOWS is not set (host:instance)")
	}
	host, instance, ok := strings.Cut(spec, ":")
	if !ok {
		t.Fatal("RUNNEL_TEST_SQLSERVER_WINDOWS: expected host:instance")
	}
	conn := func(trust bool) connection.Resolved {
		return connection.Resolved{Name: "erp", Type: connections.TypeSQLServer, With: map[string]any{
			"host": host, "instance": instance, "database": "tempdb", "trustServerCertificate": trust,
		}}
	}
	ctx := context.Background()

	// Without trustServerCertificate the self-signed certificate is refused.
	if _, err := sqldb.Check(ctx, conn(false)); err == nil || !strings.Contains(err.Error(), "certificate") {
		t.Errorf("untrusted certificate: %v, want an error about the certificate", err)
	}

	trusted := conn(true)
	if _, err := sqldb.Check(ctx, trusted); err != nil {
		t.Fatal(err)
	}
	// The Windows account of the test signed in (DOMAIN\name), not a SQL Server login.
	db, err := sqldb.Open(ctx, connections.Builtin(), trusted)
	if err != nil {
		t.Fatal(err)
	}
	var login string
	if err := db.QueryRowContext(ctx, "SELECT SYSTEM_USER").Scan(&login); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(login, `\`) {
		t.Errorf("signed in as %q, want a Windows account", login)
	}
	checkSQLServerTypes(t, trusted)
}
