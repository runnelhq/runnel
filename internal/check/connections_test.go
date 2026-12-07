package check

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/runnelhq/runnel/internal/actions"
	"github.com/runnelhq/runnel/internal/model"
)

func dbProject(t *testing.T, conn string) string {
	t.Helper()
	dir := t.TempDir()
	writeTestFile(t, filepath.Join(dir, "project.yaml"), "kind: Project\napiVersion: runnel/v1\nname: t\nsecretStore: env\nvariables:\n  DB_FILE: out/test.db\n")
	writeTestFile(t, filepath.Join(dir, "connections", "app.yaml"), conn)
	return dir
}

const appConnection = "kind: Connection\napiVersion: runnel/v1\nname: app\ntype: sqlite\nwith:\n  path: ${DB_FILE}\n"

const dbWorkflow = `kind: Workflow
apiVersion: runnel/v1
name: db
actions:
  - id: start
    type: core.start
  - id: write
    type: db.execute
    with:
      connection: app
      sql: CREATE TABLE IF NOT EXISTS t (n INTEGER)
links:
  - { from: start, to: write }
`

func writeTestFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// Connection files are checked against their type (runnel validate and the editor).
func TestCheckConnection(t *testing.T) {
	for conn, want := range map[string]string{
		appConnection: "",
		strings.Replace(appConnection, "type: sqlite", "type: mysql", 1):            `connections/app.yaml:4:7: unknown connection type "mysql" (available: ftp, ftps, http, m365, postgres, sftp, smtp, sqlite, sqlserver)`,
		strings.Replace(appConnection, "path: ${DB_FILE}", "file: x.db", 1):         `connections/app.yaml:6:9: sqlite connection: unknown field "file"`,
		strings.Replace(appConnection, "path: ${DB_FILE}", "path: ${secret:pw}", 1): `connections/app.yaml:6:9: ${secret:pw} is not allowed here`,
		strings.Replace(appConnection, "path: ${DB_FILE}", "path: ${NOT_SET}", 1):   `warning: variable "NOT_SET" is not defined`,
		strings.Replace(appConnection, "path: ${DB_FILE}", "readOnly: true", 1):     `missing required field "path"`,
	} {
		dir := dbProject(t, conn)
		p, err := model.LoadProject(dir)
		if err != nil {
			t.Fatal(err)
		}
		got := Connections(p, "").Error()
		if want == "" && got != "" || want != "" && !strings.Contains(got, want) {
			t.Errorf("%q:\n%s\nwant %q", conn, got, want)
		}
	}
}

// validate: connections named by actions exist and have a fitting type; names with ${…}
// are checked when the run starts.
func TestCheckConnectionRefs(t *testing.T) {
	dir := dbProject(t, appConnection)
	p, err := model.LoadProject(dir)
	if err != nil {
		t.Fatal(err)
	}
	for wf, want := range map[string]string{
		dbWorkflow: "",
		strings.Replace(dbWorkflow, "connection: app", "connection: other", 1):   `connection "other" not found`,
		strings.Replace(dbWorkflow, "connection: app", "connection: ${CONN}", 1): "the connection is only known when the run starts",
	} {
		w, err := model.ReadWorkflow("w.workflow.yaml", []byte(wf))
		if err != nil {
			t.Fatal(err)
		}
		diags, _ := Workflow(w, nil, WorkflowCheck{Variables: true, Project: p, Registry: actions.Builtin(), Params: map[string]string{"CONN": "app"}})
		got := diags.Error()
		if want == "" && got != "" || want != "" && !strings.Contains(got, want) {
			t.Errorf("%s\nwant %q", got, want)
		}
	}
}

// Switched off certificate checks and unencrypted connections are warnings (ADR 0022).
func TestCheckConnectionWarnings(t *testing.T) {
	for conn, want := range map[string]string{
		"kind: Connection\napiVersion: runnel/v1\nname: app\ntype: sqlserver\nwith:\n  host: db\n  database: d\n  user: u\n  trustServerCertificate: true\n": "connections/app.yaml:9:27: warning: the certificate of the server is not checked",
		"kind: Connection\napiVersion: runnel/v1\nname: app\ntype: sqlserver\nwith:\n  host: db\n  database: d\n  user: u\n  encrypt: \"false\"\n":           "warning: the connection is not encrypted (only the login is)",
		"kind: Connection\napiVersion: runnel/v1\nname: app\ntype: postgres\nwith:\n  host: db\n  database: d\n  user: u\n  sslMode: disable\n":              "warning: the connection is not encrypted",
		"kind: Connection\napiVersion: runnel/v1\nname: app\ntype: postgres\nwith:\n  host: db\n  database: d\n  user: u\n":                                  "",
	} {
		dir := dbProject(t, conn)
		p, err := model.LoadProject(dir)
		if err != nil {
			t.Fatal(err)
		}
		got := Connections(p, "").Error()
		if want == "" && got != "" || want != "" && !strings.Contains(got, want) {
			t.Errorf("%s\nwant %q", got, want)
		}
	}
}
