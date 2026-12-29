package check

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/runnelhq/runnel/internal/actions"
	"github.com/runnelhq/runnel/internal/model"
	"github.com/runnelhq/runnel/internal/transforms"
)

// envProject is a project with the environments dev, prod and test and the connections
// app (sqlite), partner-ftp and partner-smb; CONN of each environment is given.
func envProject(t *testing.T, dev, prod, test string) *model.Project {
	t.Helper()
	dir := t.TempDir()
	const v1 = "apiVersion: runnel/v1\n"
	files := map[string]string{
		"project.yaml":                "kind: Project\n" + v1 + "name: p\nvariables:\n  PREFIX: partner\n  FROM_MACHINE: ${env:RUNNEL_TEST_CONN}\n",
		"app.connection.yaml":         "kind: Connection\n" + v1 + "type: sqlite\nwith: { path: a.db }\n",
		"partner-ftp.connection.yaml": "kind: Connection\n" + v1 + "type: ftps\nwith: { host: h, user: u }\n",
		"partner-smb.connection.yaml": "kind: Connection\n" + v1 + "type: smb\nwith: { host: h, share: s, user: u }\n",
	}
	for name, conn := range map[string]string{"dev": dev, "prod": prod, "test": test} {
		text := "kind: Environment\n" + v1
		if conn != "" {
			text += "variables:\n  CONN: " + conn + "\n"
		}
		files[name+".environment.yaml"] = text
	}
	for name, text := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	p, err := model.LoadProject(dir)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// validate: a connection named by variables is checked in every environment (E57).
func TestConnectionPerEnvironment(t *testing.T) {
	const at = `w.workflow.yaml:7:55: warning: action "l": `
	const later = at + "the connection is only known when the run starts; it is checked then"
	unknown := func(env, name string) string {
		return at + env + `: connection "` + name + `" not found (no file ` + name + ".connection.yaml in the project; connections: app, partner-ftp, partner-smb)"
	}
	const wrongType = `connection "app" is of type sqlite; transfer.list needs sftp or ftps or ftp or m365 or smb or s3 or webdav`
	for _, c := range []struct {
		name, conn, dev, prod, test, only, want string
	}{
		{"other types", "${CONN}", "partner-ftp", "partner-smb", "partner-ftp", "", ""},
		{"part of the name", "${PREFIX}-${CONN}", "ftp", "smb", "ftp", "", ""},
		{"typo in one", "${CONN}", "partner-ftp", "partner-smbb", "partner-ftp", "", unknown(`environment "prod"`, "partner-smbb")},
		{"typo in two", "${CONN}", "nope", "partner-smb", "nope", "", unknown(`environments "dev", "test"`, "nope")},
		{"only the environment asked for", "${CONN}", "partner-ftp", "partner-smbb", "partner-ftp", "dev", ""},
		{"wrong type", "${CONN}", "app", "partner-smb", "partner-ftp", "", at + `environment "dev": ` + wrongType},
		{"undefined, reported once", "${CONN}", "", "partner-smb", "partner-ftp", "", `w.workflow.yaml:7:55: warning: variable "CONN" is not defined in environment "dev"`},
		{"default", "${CONN:-partner-ftp}", "", "partner-smb", "partner-ftp", "", ""},
		{"parameter", "${PARAM}", "x", "x", "x", "", later},
		{"expression", "{{ params.PARAM }}", "x", "x", "x", "", later},
		{"variable of the machine", "${FROM_MACHINE}", "x", "x", "x", "", later},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := envProject(t, c.dev, c.prod, c.test)
			w, err := model.ReadWorkflow("w.workflow.yaml", []byte("kind: Workflow\napiVersion: runnel/v1\nparameters: [{ name: PARAM, default: app }]\nactions:\n  - id: start\n    type: core.start\n"+
				"  - { id: l, type: transfer.list, with: { connection: \""+c.conn+"\", folder: / } }\nlinks:\n  - { from: start, to: l }\n"))
			if err != nil {
				t.Fatal(err)
			}
			diags, err := Workflow(w, nil, WorkflowCheck{Variables: true, Project: p, Env: c.only, Registry: actions.Builtin()})
			if err != nil {
				t.Fatal(err)
			}
			if got := diags.Error(); got != c.want {
				t.Errorf("got  %s\nwant %s", got, c.want)
			}
		})
	}
}

// With an m365 connection http.input takes only addresses relative to Graph, as
// http.request does (S108a).
func TestM365InPipeline(t *testing.T) {
	dir := dbProject(t, "kind: Connection\napiVersion: runnel/v1\ntype: m365\nwith:\n  tenant: contoso.onmicrosoft.com\n  clientId: app\n  clientSecret: ${secret:m365}\n")
	p, err := model.LoadProject(dir)
	if err != nil {
		t.Fatal(err)
	}
	for url, want := range map[string]string{
		"users":                                  "",
		"https://graph.microsoft.com/v1.0/users": `p.pipeline.yaml:4:62: transform "q": connection "app": with an m365 connection, url is a path relative to Microsoft Graph`,
	} {
		pl, err := model.ReadPipeline("p.pipeline.yaml", []byte("kind: Pipeline\napiVersion: runnel/v1\ntransforms:\n  - { id: q, type: http.input, with: { connection: app, url: \""+url+"\" } }\n"))
		if err != nil {
			t.Fatal(err)
		}
		if got := Pipeline(pl, nil, transforms.Builtin(), p, "", "").Error(); (want == "" && got != "") || !strings.Contains(got, want) {
			t.Errorf("%s: got %s, want %s", url, got, want)
		}
	}
}

// The same in pipelines, where nothing else reports a variable that is not defined.
func TestConnectionPerEnvironmentPipeline(t *testing.T) {
	p := envProject(t, "app", "partner-smb", "")
	pl, err := model.ReadPipeline("p.pipeline.yaml", []byte("kind: Pipeline\napiVersion: runnel/v1\ntransforms:\n  - { id: q, type: db.table-input, with: { connection: \"${CONN}\", sql: SELECT 1 AS a } }\n"))
	if err != nil {
		t.Fatal(err)
	}
	const at = `p.pipeline.yaml:4:56: warning: transform "q": environment `
	want := at + `"prod": connection "partner-smb" is of type smb; db.table-input needs sqlite or sqlserver or postgres or mysql` + "\n" +
		at + `"test": the connection is not known: variable "CONN" is not defined`
	if got := Pipeline(pl, nil, transforms.Builtin(), p, "", "").Error(); got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
	if got := Pipeline(pl, nil, transforms.Builtin(), p, "dev", "").Error(); got != "" {
		t.Errorf("dev: %s", got)
	}
}
