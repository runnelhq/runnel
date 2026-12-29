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
	writeTestFile(t, filepath.Join(dir, "connections", "app.connection.yaml"), conn)
	return dir
}

const appConnection = "kind: Connection\napiVersion: runnel/v1\ntype: sqlite\nwith:\n  path: ${DB_FILE}\n"

const dbWorkflow = `kind: Workflow
apiVersion: runnel/v1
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
		strings.Replace(appConnection, "type: sqlite", "type: oracle", 1):           `connections/app.connection.yaml:3:7: unknown connection type "oracle" (available: ftp, ftps, http, imap, local, m365, mysql, postgres, s3, sftp, smb, smtp, sqlite, sqlserver, webdav)`,
		strings.Replace(appConnection, "path: ${DB_FILE}", "file: x.db", 1):         `connections/app.connection.yaml:5:9: sqlite connection: unknown field "file"`,
		strings.Replace(appConnection, "path: ${DB_FILE}", "path: ${secret:pw}", 1): `connections/app.connection.yaml:5:9: ${secret:pw} is not allowed here`,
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
		"kind: Connection\napiVersion: runnel/v1\ntype: sqlserver\nwith:\n  host: db\n  database: d\n  user: u\n  trustServerCertificate: true\n": "connections/app.connection.yaml:8:27: warning: the certificate of the server is not checked",
		"kind: Connection\napiVersion: runnel/v1\ntype: sqlserver\nwith:\n  host: db\n  database: d\n  user: u\n  encrypt: \"false\"\n":           "warning: the connection is not encrypted (only the login is)",
		"kind: Connection\napiVersion: runnel/v1\ntype: postgres\nwith:\n  host: db\n  database: d\n  user: u\n  sslMode: disable\n":              "warning: the connection is not encrypted",
		"kind: Connection\napiVersion: runnel/v1\ntype: mysql\nwith:\n  host: db\n  database: d\n  user: u\n  sslMode: require\n":                 "warning: the certificate of the server is not checked",
		"kind: Connection\napiVersion: runnel/v1\ntype: mysql\nwith:\n  host: db\n  database: d\n  user: u\n":                                     "",
		"kind: Connection\napiVersion: runnel/v1\ntype: postgres\nwith:\n  host: db\n  database: d\n  user: u\n":                                  "",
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

// An m365 connection without a library serves http.request; transfer actions warn, a full
// address in http.request is an error (S94).
func TestCheckM365Use(t *testing.T) {
	const graph = "kind: Connection\napiVersion: runnel/v1\ntype: m365\nwith:\n  tenant: contoso.onmicrosoft.com\n  clientId: app\n  clientSecret: ${secret:m365}\n"
	const wf = `kind: Workflow
apiVersion: runnel/v1
actions:
  - id: start
    type: core.start
  - id: step
    type: STEP
    with:
      connection: app
      WITH
links:
  - { from: start, to: step }
`
	for _, c := range []struct{ conn, step, with, want string }{
		{graph, "http.request", "url: sites/contoso.sharepoint.com:/sites/finance:/drives", ""},
		{graph, "http.request", "url: \"{{ params.url }}\"", ""},
		{graph, "http.request", "url: https://graph.microsoft.com/beta/users", `w.workflow.yaml:10:12: action "step": connection "app": with an m365 connection, url is a path relative to Microsoft Graph`},
		{graph, "transfer.list", "folder: /", `w.workflow.yaml:9:19: warning: action "step": connection "app": the connection names no library: transfer actions need site (SharePoint) or user (OneDrive) in it`},
		{graph + "  site: contoso.sharepoint.com/sites/finance\n", "transfer.list", "folder: /", ""},
		{graph + "  user: ${M365_USER}\n", "transfer.list", "folder: /", ""},
		{graph, "http.request", "url: \"{{ connection.site }}/drives\"", `w.workflow.yaml:10:12: action "step": connection "app": connection.site: the connection has no site`},
		{graph, "http.request", "url: \"{{ connection.drive }}/root\"", `connection.drive: the connection has neither site nor user`},
		{graph + "  user: a@contoso.com\n", "http.request", "url: \"{{ connection.drive }}/root\"", ""},
		{graph + "  site: contoso.sharepoint.com/sites/finance\n", "http.request", "url: \"{{ connection.site }}/drives\"", ""},
		{"kind: Connection\napiVersion: runnel/v1\ntype: http\nwith:\n  baseUrl: https://api.example.com/\n", "http.request", "url: \"{{ connection.site }}\"", `connection is only available with a connection of type m365, not http`},
		{graph, "mail.send", "to: ops@example.com\n      subject: x", `w.workflow.yaml:9:19: action "step": connection "app": the mail has no sender: set from in the action or in the connection`},
		{graph, "mail.send", "from: reports@contoso.com\n      to: ops@example.com\n      subject: x", ""},
		{graph + "  from: Reports <reports@contoso.com>\n", "mail.send", "to: ops@example.com\n      subject: x", ""},
		{graph, "mail.list", "folder: INBOX", `w.workflow.yaml:9:19: action "step": connection "app": the connection names no mailbox: set mailbox in it`},
		{graph + "  mailbox: invoices@contoso.com\n", "mail.list", "folder: INBOX", ""},
	} {
		dir := dbProject(t, c.conn)
		p, err := model.LoadProject(dir)
		if err != nil {
			t.Fatal(err)
		}
		if got := Connections(p, "").Error(); strings.Contains(got, "site") {
			t.Errorf("connection without a library warns: %s", got)
		}
		src := strings.NewReplacer("STEP", c.step, "WITH", c.with).Replace(wf)
		w, err := model.ReadWorkflow("w.workflow.yaml", []byte(src))
		if err != nil {
			t.Fatal(err)
		}
		diags, _ := Workflow(w, nil, WorkflowCheck{Variables: true, Project: p, Registry: actions.Builtin(), Params: map[string]string{"url": "x"}})
		got := diags.Error()
		if c.want == "" && got != "" || c.want != "" && !strings.Contains(got, c.want) {
			t.Errorf("%s %s:\n%s\nwant %q", c.step, c.with, got, c.want)
		}
	}
}
