package server

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/runnelhq/runnel/internal/action"
	"github.com/runnelhq/runnel/internal/connection"
	"github.com/runnelhq/runnel/internal/plugin"
	"github.com/runnelhq/runnel/internal/plugin/plugintest"
	"github.com/runnelhq/runnel/internal/server/editing"
	"github.com/runnelhq/runnel/internal/server/plugins"
)

func TestMain(m *testing.M) {
	plugintest.ServeIfPlugin() // the test binary is also the plugin of the tests (S49c)
	os.Exit(m.Run())
}

// addDemoPlugin adds the test binary as plugin demo to the project in dir, trusted in a
// folder of the test, and a connection svc of its type demo.
func addDemoPlugin(t testing.TB, dir, host string) {
	t.Helper()
	writeDemoPlugin(t, dir, host)
	store, err := plugin.DefaultStore()
	if err != nil {
		t.Fatal(err)
	}
	st, err := store.Check(dir, "demo", filepath.Join(dir, "plugins", "demo"))
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Trust(dir, "demo", "1.0.0", st.Hash, false, time.Now()); err != nil {
		t.Fatal(err)
	}
}

// writeDemoPlugin adds the files of the plugin and the connection, without approval.
func writeDemoPlugin(t testing.TB, dir, host string) {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv(plugintest.ModeEnv, "normal")
	cfg := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", cfg)
	t.Setenv("APPDATA", cfg)
	t.Setenv("RUNNEL_TEST_SVC_PASS", "pw-98765")
	writeFile(t, filepath.Join(dir, "plugins", "demo", "demo.plugin.yaml"),
		"kind: Plugin\napiVersion: runnel/v1\nversion: 1.0.0\nnamespace: demo\nexecutable: '"+exe+"'\n")
	writeFile(t, filepath.Join(dir, "connections", "svc.connection.yaml"),
		"kind: Connection\napiVersion: runnel/v1\ntype: demo\nwith:\n  host: "+host+"\n  password: ${secret:env/RUNNEL_TEST_SVC_PASS}\n")
}

// The schema of connection files offers the connection types of trusted plugins, and a
// connection of such a type is tested by its plugin, secrets masked (S49c).
func TestPluginConnection(t *testing.T) {
	dir, s := newProject(t)
	addDemoPlugin(t, dir, "db.example.com")
	rec := do(t, s, "GET", "/api/v1/schemas/connection", "")
	if body := rec.Body.String(); !strings.Contains(body, `"demo"`) || !strings.Contains(body, `"description": "Demo: A demo service"`) {
		t.Errorf("schema: %s", body)
	}
	if res, _ := testConnection(t, s, "svc", ""); !res.OK || res.Message != "connected to db.example.com as *** demo 1.0" {
		t.Errorf("%+v", res)
	}
	// The catalog names the plugin of the type for the help of the editor (E15g).
	var c editing.Catalog
	if err := json.Unmarshal(do(t, s, "GET", "/api/v1/catalog", "").Body.Bytes(), &c); err != nil {
		t.Fatal(err)
	}
	if i := slices.IndexFunc(c.ConnectionTypes, func(d connection.Descriptor) bool { return d.Type == "demo" }); i < 0 || c.ConnectionTypes[i].Plugin != "demo" {
		t.Errorf("connection types %+v", c.ConnectionTypes)
	}
	writeFile(t, filepath.Join(dir, "connections", "svc.connection.yaml"),
		"kind: Connection\napiVersion: runnel/v1\ntype: demo\nwith:\n  host: down\n  password: ${secret:env/RUNNEL_TEST_SVC_PASS}\n")
	if res, _ := testConnection(t, s, "svc", ""); res.OK || res.Message != "login with *** refused" {
		t.Errorf("%+v", res)
	}
}

const countPipeline = `kind: Pipeline
apiVersion: runnel/v1
transforms:
  - id: count
    type: demo.count
    with:
      count: 3
      api: svc
      fields:
        - { name: n, type: int }
  - id: out
    type: core.dummy
links:
  - { from: count, to: out }
`

// "Detect fields" of a transform of a plugin asks the plugin (transform.detectFields)
// with its connection resolved, compares with fields: and masks secrets in errors (S50b).
func TestPluginDetectFields(t *testing.T) {
	s := pipelineServer(t)
	addDemoPlugin(t, s.proj.Dir, "db.example.com")
	rec := do(t, s, "POST", "/api/v1/pipelines/fields", fieldsBody(t, countPipeline, "count"))
	if rec.Code != http.StatusOK {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	var res struct {
		Source []struct{ Name, Value string }
		Fields []struct {
			Name, Type, State, Note string
			Selected                bool
		}
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
		t.Fatal(err)
	}
	// The plugin gets the connection with its secret; this test plugin shows it.
	if len(res.Source) != 1 || res.Source[0].Value != "svc db.example.com pw-98765" {
		t.Errorf("source %+v", res.Source)
	}
	if len(res.Fields) != 2 || res.Fields[0].State != "listed" || !res.Fields[0].Selected || res.Fields[1].State != "new" || res.Fields[1].Note != "limit 1000" {
		t.Errorf("fields %+v", res.Fields)
	}
	rec = do(t, s, "POST", "/api/v1/pipelines/fields", fieldsBody(t, strings.Replace(countPipeline, "api: svc", "api: nope", 1), "count"))
	expect(t, rec, http.StatusUnprocessableEntity, `connection \"nope\"`)
}

type pluginsBody struct {
	Plugins  []plugins.Info `json:"plugins"`
	CanTrust bool           `json:"canTrust"`
}

func getPlugins(t *testing.T, s *Server) pluginsBody {
	t.Helper()
	rec := do(t, s, "GET", "/api/v1/plugins", "")
	var b pluginsBody
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &b) != nil || len(b.Plugins) != 1 {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	return b
}

func postPlugin(t *testing.T, s *Server, action, body string) plugins.Info {
	t.Helper()
	rec := do(t, s, "POST", "/api/v1/plugins/demo/"+action, body)
	var p plugins.Info
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &p) != nil {
		t.Fatalf("%s: %d %s", action, rec.Code, rec.Body)
	}
	return p
}

// GET /plugins lists the plugins with their state, types once trusted and their uses;
// POST …/trust approves the plugin as shown (hash), …/untrust takes it back, …/reload
// checks and describes it again (S52a).
func TestPluginsAPI(t *testing.T) {
	dir, s := newProject(t)
	writeDemoPlugin(t, dir, "db.example.com")
	writeFile(t, filepath.Join(dir, "workflows", "check.workflow.yaml"),
		"kind: Workflow\napiVersion: runnel/v1\nactions:\n  - id: start\n    type: core.start\n  - id: say\n    type: demo.echo\n    with:\n      text: hi\nlinks:\n  - { from: start, to: say }\n")

	b := getPlugins(t, s)
	p := b.Plugins[0]
	if !b.CanTrust || p.State != plugins.StateNotTrusted || p.Hash == "" || p.Files != 1 || p.Types != nil || p.User != nil || p.Folder != "plugins/demo" || p.Program == "" {
		t.Fatalf("not trusted: %+v", p)
	}
	uses := map[string]bool{}
	for _, u := range p.Uses {
		uses[u.Kind+" "+u.ID+" "+u.Type+" "+u.File] = true
	}
	if !uses["action say demo.echo workflows/check.workflow.yaml"] || !uses["connection svc demo connections/svc.connection.yaml"] || len(p.Uses) != 2 {
		t.Errorf("uses %+v", p.Uses)
	}

	// Trust only as shown: without hash or with another one it is refused.
	expect(t, do(t, s, "POST", "/api/v1/plugins/demo/trust", `{}`), http.StatusBadRequest, "hash is missing")
	expect(t, do(t, s, "POST", "/api/v1/plugins/demo/trust", `{"hash":"0000"}`), http.StatusConflict, "changed since it was shown")
	expect(t, do(t, s, "POST", "/api/v1/plugins/demo/trust", `{"hash":`), http.StatusBadRequest, "invalid request")
	p = postPlugin(t, s, "trust", `{"hash":"`+p.Hash+`"}`)
	if p.State != plugins.StateTrusted || p.User == nil || !p.User.Current || p.User.Version != "1.0.0" || p.Types == nil {
		t.Fatalf("trusted: %+v", p)
	}
	if len(p.Types.Actions) != 1 || p.Types.Actions[0].Type != "demo.echo" || len(p.Types.Transforms) != 2 || len(p.Types.ConnectionTypes) != 1 {
		t.Errorf("types %+v", p.Types)
	}

	// A change of a file voids the approval.
	writeFile(t, filepath.Join(dir, "plugins", "demo", "extra.txt"), "x")
	p = getPlugins(t, s).Plugins[0]
	if p.State != plugins.StateChanged || p.User == nil || p.User.Current || p.Types != nil || p.Files != 2 {
		t.Fatalf("changed: %+v", p)
	}
	p = postPlugin(t, s, "trust", `{"hash":"`+p.Hash+`"}`)

	// A plugin that cannot start; reload tries again.
	t.Setenv(plugintest.ModeEnv, "v2")
	if p = postPlugin(t, s, "reload", ""); p.State != plugins.StateError || !strings.Contains(p.Message, "protocol version 2 is not supported") {
		t.Fatalf("error: %+v", p)
	}
	t.Setenv(plugintest.ModeEnv, "normal")
	if p = getPlugins(t, s).Plugins[0]; p.State != plugins.StateError {
		t.Errorf("cached: %+v", p)
	}
	if p = postPlugin(t, s, "reload", ""); p.State != plugins.StateTrusted {
		t.Errorf("reloaded: %+v", p)
	}

	if p = postPlugin(t, s, "untrust", ""); p.State != plugins.StateNotTrusted || p.User != nil {
		t.Errorf("untrusted: %+v", p)
	}

	// Refusals.
	expect(t, do(t, s, "POST", "/api/v1/plugins/nope/trust", `{"hash":"x"}`), http.StatusNotFound, `plugin \"nope\" not found`)
	expect(t, do(t, s, "POST", "/api/v1/plugins/demo/trust", `{"hash":"x"}`, "Origin", "http://evil.example"), http.StatusForbidden, "other origins")
	expect(t, do(t, s, "GET", "/api/v1/plugins", "", "Origin", "http://evil.example"), http.StatusForbidden, "other origins")
}

// Without plugins the list is empty.
func TestPluginsEmpty(t *testing.T) {
	_, s := newProject(t)
	expect(t, do(t, s, "GET", "/api/v1/plugins", ""), http.StatusOK, `"plugins": []`)
}

// BenchmarkPlugins lists a trusted plugin with a program of 20 MB in its folder, as the
// editor does on every visit of the explorer (S52a).
func BenchmarkPlugins(b *testing.B) {
	dir, s := newProject(b)
	writeFile(b, filepath.Join(dir, "plugins", "demo", "bin", "demo.exe"), strings.Repeat("x", 20<<20))
	addDemoPlugin(b, dir, "db.example.com")
	b.ReportAllocs()
	for b.Loop() {
		rec := do(b, s, "GET", "/api/v1/plugins", "")
		if rec.Code != http.StatusOK {
			b.Fatal(rec.Body)
		}
	}
}

// plugin.yaml has the kind plugin in the tree and is checked by /validate (S52b1).
func TestPluginFile(t *testing.T) {
	dir, s := newProject(t)
	writeDemoPlugin(t, dir, "db.example.com")
	expect(t, do(t, s, "GET", "/api/v1/projects/current/tree", ""), http.StatusOK, `"kind": "plugin"`)
	expect(t, do(t, s, "POST", "/api/v1/validate", `{"path":"plugins/demo/demo.plugin.yaml"}`), http.StatusOK, `"errors": 0`)
	bad := `{"path":"plugins/demo/demo.plugin.yaml","content":"kind: Plugin\napiVersion: runnel/v1\nversion: 1\nnamespace: demo\nexecutable: x\n"}`
	rec := do(t, s, "POST", "/api/v1/validate", bad)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"severity": "error"`) || !strings.Contains(rec.Body.String(), "SemVer") {
		t.Errorf("%d %s", rec.Code, rec.Body)
	}
}

// A plugin with composite actions only: GET /plugins shows what they use before the
// plugin is trusted, read from the files (S129b).
func TestPluginsAPIComposite(t *testing.T) {
	dir, s := newProject(t)
	cfg := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", cfg)
	t.Setenv("APPDATA", cfg)
	writeFile(t, filepath.Join(dir, "plugins", "demo", "demo.plugin.yaml"), "kind: Plugin\napiVersion: runnel/v1\nversion: 1.0.0\nnamespace: demo\n")
	writeFile(t, filepath.Join(dir, "plugins", "demo", "actions", "query.action.yaml"), `apiVersion: runnel/v1
kind: Action
label: Query
with:
  db: { format: connection, connectionTypes: [sqlite] }
actions:
  - { id: start, type: core.start }
  - { id: q, type: db.execute, with: { connection: "{{ with.db }}", sql: select 1 } }
  - { id: run, type: shell.run, with: { program: tool.exe } }
links:
  - { from: start, to: q }
  - { from: q, to: run }
`)
	p := getPlugins(t, s).Plugins[0]
	if p.State != plugins.StateNotTrusted || p.Executable != nil || p.Program != "" || p.Composite == nil {
		t.Fatalf("plugin %+v", p)
	}
	if c := p.Composite; strings.Join(c.Types, ",") != "core.start,db.execute,shell.run" || strings.Join(c.Highlighted, ",") != "shell.run" ||
		len(c.Hosts) != 0 || !c.CallerHosts || c.Files != 1 {
		t.Errorf("composite %+v", c)
	}
	// Once trusted, the catalog names the file of the block for the editor, and /validate
	// reports its problems as runnel validate does, also those beyond its own fields (S129c).
	expect(t, do(t, s, "POST", "/api/v1/plugins/demo/trust", mustJSON(t, map[string]string{"hash": p.Hash})), http.StatusOK, `"trusted"`)
	var cat editing.Catalog
	if err := json.Unmarshal(do(t, s, "GET", "/api/v1/catalog", "").Body.Bytes(), &cat); err != nil {
		t.Fatal(err)
	}
	if i := slices.IndexFunc(cat.Actions, func(d action.Descriptor) bool { return d.Type == "demo.query" }); i < 0 || cat.Actions[i].File != "plugins/demo/actions/query.action.yaml" {
		t.Errorf("actions %+v", cat.Actions)
	}
	// GET /plugins names the file of the composite action among its types (S129d).
	if p = getPlugins(t, s).Plugins[0]; p.Types == nil || len(p.Types.Actions) != 1 || p.Types.Actions[0].File != "plugins/demo/actions/query.action.yaml" {
		t.Errorf("types %+v", p.Types)
	}
	expect(t, do(t, s, "POST", "/api/v1/validate", `{"path":"plugins/demo/actions/query.action.yaml"}`), http.StatusOK, `"errors": 0`)
	writeFile(t, filepath.Join(dir, "plugins", "demo", "actions", "query.action.yaml"), "apiVersion: runnel/v1\nkind: Action\nlabel: Query\nactions:\n  - { id: start, type: core.start }\n  - { id: x, type: no.such }\nlinks:\n  - { from: start, to: x }\n")
	writeFile(t, filepath.Join(dir, "plugins", "demo", "demo.plugin.yaml"), "kind: Plugin\napiVersion: runnel/v1\nversion: 1.0.0\nnamespace: demo\n")
	p = getPlugins(t, s).Plugins[0]
	expect(t, do(t, s, "POST", "/api/v1/plugins/demo/trust", mustJSON(t, map[string]string{"hash": p.Hash})), http.StatusOK, `"trusted"`)
	expect(t, do(t, s, "POST", "/api/v1/validate", `{"path":"plugins/demo/actions/query.action.yaml"}`), http.StatusOK, "type no.such is not allowed in a composite action of a plugin")
}

// Steps of composite actions of the project count as uses of a plugin, those of its own
// composite actions do not.
func TestPluginsUsesInComposite(t *testing.T) {
	dir, s := newProject(t)
	writeDemoPlugin(t, dir, "db.example.com")
	block := "apiVersion: runnel/v1\nkind: Action\nlabel: Say\nactions:\n  - { id: start, type: core.start }\n  - { id: say, type: demo.echo, with: { text: hi } }\nlinks:\n  - { from: start, to: say }\n"
	writeFile(t, filepath.Join(dir, "actions", "say.action.yaml"), block)
	writeFile(t, filepath.Join(dir, "plugins", "demo", "actions", "own.action.yaml"), block)
	var got []string
	for _, u := range getPlugins(t, s).Plugins[0].Uses {
		got = append(got, u.File+" "+u.Kind+" "+u.ID+" "+u.Type)
	}
	if strings.Join(got, ", ") != "actions/say.action.yaml action say demo.echo, connections/svc.connection.yaml connection svc demo" {
		t.Errorf("uses %v", got)
	}
}

// When not all files were searched, the uses may be incomplete: the answer says so.
func TestPluginsUsesTruncated(t *testing.T) {
	dir, s := newProject(t)
	writeDemoPlugin(t, dir, "db.example.com")
	if getPlugins(t, s).Plugins[0].Truncated {
		t.Error("truncated in a small project")
	}
	defer func(n int) { s.proj.ScanFiles = n }(s.proj.ScanFiles)
	s.proj.ScanFiles = 1
	if !getPlugins(t, s).Plugins[0].Truncated {
		t.Error("the limit of the search is not reported")
	}
}

// approvalsFile returns the file of the user's approvals, which writeDemoPlugin moved to
// a folder of the test.
func approvalsFile(t *testing.T) string {
	t.Helper()
	store, err := plugin.DefaultStore()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(store.User), 0o700); err != nil {
		t.Fatal(err)
	}
	return store.User
}

// A damaged file of approvals: no plugin counts as trusted, nothing is approved and the
// file stays as it is.
func TestPluginsApprovalsDamaged(t *testing.T) {
	dir, s := newProject(t)
	addDemoPlugin(t, dir, "db.example.com")
	file := approvalsFile(t)
	writeFile(t, file, "not json")
	p := getPlugins(t, s).Plugins[0]
	if p.State != plugins.StateError || !strings.Contains(p.Message, "the plugin cannot be checked") || p.Types != nil || p.User != nil {
		t.Errorf("list: %+v", p)
	}
	expect(t, do(t, s, "POST", "/api/v1/plugins/demo/trust", `{"hash":"sha256:x"}`), http.StatusUnprocessableEntity, "the plugin cannot be checked")
	expect(t, do(t, s, "POST", "/api/v1/plugins/demo/untrust", ""), http.StatusInternalServerError, "the approval cannot be removed")
	if data, err := os.ReadFile(file); err != nil || string(data) != "not json" {
		t.Errorf("file changed: %q %v", data, err)
	}
}

// An approval that cannot be saved or removed is an error, and the plugin keeps its state.
func TestPluginsApprovalsNotWritten(t *testing.T) {
	dir, s := newProject(t)
	writeDemoPlugin(t, dir, "db.example.com")
	lock := approvalsFile(t) + ".lock"
	if err := os.Mkdir(lock, 0o700); err != nil { // a folder in place of the lock file
		t.Fatal(err)
	}
	trust := `{"hash":"` + getPlugins(t, s).Plugins[0].Hash + `"}`
	expect(t, do(t, s, "POST", "/api/v1/plugins/demo/trust", trust), http.StatusInternalServerError, "the approval cannot be saved")
	if p := getPlugins(t, s).Plugins[0]; p.State != plugins.StateNotTrusted {
		t.Errorf("after trust: %+v", p)
	}
	if err := os.Remove(lock); err != nil {
		t.Fatal(err)
	}
	postPlugin(t, s, "trust", trust)
	if err := os.Remove(lock); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(lock, 0o700); err != nil {
		t.Fatal(err)
	}
	expect(t, do(t, s, "POST", "/api/v1/plugins/demo/untrust", ""), http.StatusInternalServerError, "the approval cannot be removed")
	if p := getPlugins(t, s).Plugins[0]; p.State != plugins.StateTrusted {
		t.Errorf("after untrust: %+v", p)
	}
}

// Without a configuration folder there are no approvals to read.
func TestPluginsNoConfigFolder(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("os.UserConfigDir fails differently per system")
	}
	dir, s := newProject(t)
	writeDemoPlugin(t, dir, "db.example.com")
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("HOME", "")
	expect(t, do(t, s, "GET", "/api/v1/plugins", ""), http.StatusInternalServerError, "the approvals of plugins cannot be read")
	for _, action := range []string{"trust", "untrust", "reload"} {
		expect(t, do(t, s, "POST", "/api/v1/plugins/demo/"+action, `{"hash":"x"}`), http.StatusInternalServerError, "the approvals of plugins cannot be read")
	}
}

// A plugin with a link in its folder is refused: what the link leads to could change
// without notice.
func TestPluginsWithLink(t *testing.T) {
	dir, s := newProject(t)
	writeDemoPlugin(t, dir, "db.example.com")
	if err := os.Symlink(filepath.Join(dir, "project.yaml"), filepath.Join(dir, "plugins", "demo", "link")); err != nil {
		t.Skip("links cannot be made here: ", err)
	}
	if p := getPlugins(t, s).Plugins[0]; p.State != plugins.StateError || !strings.Contains(p.Message, "link is a link or a special file") {
		t.Errorf("list: %+v", p)
	}
	expect(t, do(t, s, "POST", "/api/v1/plugins/demo/trust", `{"hash":"x"}`), http.StatusUnprocessableEntity, "link is a link or a special file")
}

// The uses come from the files, also of pipelines; a damaged file does not hide the others.
func TestPluginsUsesDamagedFile(t *testing.T) {
	dir, s := newProject(t)
	writeDemoPlugin(t, dir, "db.example.com")
	writeFile(t, filepath.Join(dir, "workflows", "broken.workflow.yaml"), "kind: Workflow\nactions: [\n")
	writeFile(t, filepath.Join(dir, "pipelines", "p.pipeline.yaml"), "kind: Pipeline\napiVersion: runnel/v1\ntransforms:\n  - { id: read, type: demo.rows }\n  - { id: other, type: core.log }\n")
	var got []string
	for _, u := range getPlugins(t, s).Plugins[0].Uses {
		got = append(got, u.Kind+" "+u.ID+" "+u.Type)
	}
	slices.Sort(got)
	if strings.Join(got, ", ") != "connection svc demo, transform read demo.rows" {
		t.Errorf("uses %v", got)
	}
}
