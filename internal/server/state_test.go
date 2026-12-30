package server

import (
	"encoding/json"
	"net/http"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/runnelhq/runnel/internal/actions"
	"github.com/runnelhq/runnel/internal/model"
	"github.com/runnelhq/runnel/internal/runs"
	"github.com/runnelhq/runnel/internal/state"
	"github.com/runnelhq/runnel/internal/triggers"
)

// A run started by a trigger stores its state, one of the editor only reads it (S104a).
func TestRunState(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "demo")
	writeFile(t, filepath.Join(dir, "project.yaml"), "kind: Project\napiVersion: runnel/v1\nname: demo\n")
	writeFile(t, filepath.Join(dir, "workflows", "mark.workflow.yaml"), `kind: Workflow
apiVersion: runnel/v1
parameters:
  - { name: N, type: int, default: "1" }
actions:
  - { id: start, type: core.start }
  - { id: set, type: core.set-state, with: { key: n, value: "{{ params.N }}" } }
links:
  - { from: start, to: set }
`)
	writeFile(t, filepath.Join(dir, "triggers", "hourly.trigger.yaml"), "kind: Trigger\napiVersion: runnel/v1\ntype: interval\nworkflow: mark\nenabled: false\nparams:\n  N: 3\nwith:\n  every: 1h\n")
	s, err := New(Options{Dir: dir, Registry: actions.Builtin(), UI: fstest.MapFS{}, HistoryDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Shutdown(t.Context()); _ = s.Close() })
	stored := func() any {
		t.Helper()
		e, _, err := state.New(state.Config{Dir: s.stateDir}, state.Run{}).Get(t.Context(), "n")
		if err != nil {
			t.Fatal(err)
		}
		return e.Value
	}
	finished := func(d runs.Detail) bool { return d.Status != runs.StatusRunning }
	for _, body := range []string{`{"path": "workflows/mark.workflow.yaml"}`, `{"trigger": "triggers/hourly.trigger.yaml"}`} {
		d := waitRun(t, s, startRun(t, s, body).ID, finished)
		noted := false
		for _, l := range d.Log {
			noted = noted || strings.Contains(l.Message, `state "n" not saved: run from the editor`)
		}
		if d.Status != "succeeded" || !noted || stored() != nil {
			t.Errorf("%s: %+v, log %+v, stored %v", body, d.Run, d.Log, stored())
		}
	}

	// The choice of the run dialog (S104c1).
	for _, c := range []struct {
		state, n string
		stored   any
		log      []string
	}{
		{"read", "7", nil, []string{`state "n" not saved: run from the editor`}},
		{"save", "8", int64(8), []string{`state "n" saved`}},
		{"empty", "9", int64(8), []string{"the run starts with an empty state", `state "n" not saved: run with an empty state`}},
	} {
		d := waitRun(t, s, startRun(t, s, `{"path": "workflows/mark.workflow.yaml", "state": "`+c.state+`", "params": {"N": "`+c.n+`"}}`).ID, finished)
		var log []string
		for _, l := range d.Log {
			if strings.Contains(l.Message, "state") && l.Level != "debug" {
				log = append(log, l.Message)
			}
		}
		if d.Status != "succeeded" || stored() != c.stored || !slices.Equal(log, c.log) {
			t.Errorf("%s: %+v, log %q, stored %v", c.state, d.Run, log, stored())
		}
	}
	for _, body := range []string{`{"path": "workflows/mark.workflow.yaml", "state": "all"}`, `{"trigger": "triggers/hourly.trigger.yaml", "state": "save"}`} {
		if rec := do(t, s, http.MethodPost, "/api/v1/runs", body); rec.Code != http.StatusBadRequest {
			t.Errorf("%s: %d %s", body, rec.Code, rec.Body)
		}
	}

	tr, err := model.ParseTrigger("triggers/night.trigger.yaml", []byte("kind: Trigger\napiVersion: runnel/v1\ntype: cron\nworkflow: mark\nparams:\n  N: 3\nwith: { schedule: \"0 3 * * *\" }\n"))
	if err != nil {
		t.Fatal(err)
	}
	started, err := s.startTrigger(tr, triggers.StartRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if d := waitRun(t, s, started.ID, finished); d.Status != "succeeded" || stored() != int64(3) {
		t.Errorf("trigger: %+v, stored %v", d.Run, stored())
	}
}

// The editor lists, changes and deletes the values (S104c2).
func TestStateAPI(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "demo")
	writeFile(t, filepath.Join(dir, "project.yaml"), "kind: Project\napiVersion: runnel/v1\nname: demo\n")
	s, err := New(Options{Dir: dir, Registry: actions.Builtin(), UI: fstest.MapFS{}, HistoryDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Shutdown(t.Context()); _ = s.Close() })
	call := func(method, target, body string, status int, want ...string) {
		t.Helper()
		rec := do(t, s, method, "/api/v1/state"+target, body)
		if rec.Code != status {
			t.Errorf("%s %s: %d %s, want %d", method, target, rec.Code, rec.Body, status)
		}
		for _, w := range want {
			if !strings.Contains(rec.Body.String(), w) {
				t.Errorf("%s %s: %s, want %s", method, target, rec.Body, w)
			}
		}
	}
	rev := func(key string) string {
		t.Helper()
		v, ok, err := state.Lookup(t.Context(), s.stateDir, "prod", key)
		if !ok || err != nil {
			t.Fatal(ok, err)
		}
		return strconv.FormatInt(v.Rev, 10)
	}
	call(http.MethodGet, "", "", 200, `"values": []`)
	call(http.MethodPut, "/n?environment=prod", `{"text":"1","rev":1}`, 404)

	put := func(key string, value any) {
		t.Helper()
		v, err := state.NewValue("prod", key, value, time.Now())
		if err == nil {
			err = state.Put(t.Context(), s.stateDir, []state.Value{v})
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	put("n", int64(9007199254740993))
	put("long", strings.Repeat("ä", 300))
	call(http.MethodGet, "", "", 200, `"text": "9007199254740993"`, `"truncated": true`, `"text": "`+strings.Repeat("ä", 200)+`"`)
	call(http.MethodGet, "/long?environment=prod", "", 200, strings.Repeat("ä", 300))
	call(http.MethodGet, "/n", "", 404) // of another environment
	call(http.MethodGet, "/a%20b", "", 400, "invalid key")

	seen := rev("n")
	call(http.MethodPut, "/n?environment=prod", `{"text":"x","rev":`+seen+`}`, 400, "x")
	call(http.MethodPut, "/n?environment=prod", `{"text":"1","rev":`+seen+`,"type":"string"}`, 400, "unknown field")
	call(http.MethodPut, "/n?environment=prod", `{"text":"`+strings.Repeat("x", maxStateBody)+`"}`, 413)
	call(http.MethodPut, "/long?environment=prod", `{"text":"`+strings.Repeat("x", state.MaxValueBytes+1)+`","rev":`+rev("long")+`}`, 400, "more than 65536")
	call(http.MethodPut, "/n?environment=prod", `{"text":"5","rev":`+seen+`}`, 200, `"text": "5"`, `"type": "int"`)
	// The value is another one now.
	call(http.MethodPut, "/n?environment=prod", `{"text":"6","rev":`+seen+`}`, 409, codeStateChanged)
	call(http.MethodDelete, "/n?environment=prod&rev="+seen, "", 409, codeStateChanged)
	call(http.MethodDelete, "/n?environment=prod", "", 400)
	call(http.MethodGet, "/n?environment=prod", "", 200, `"text": "5"`)
	if rec := do(t, s, http.MethodDelete, "/api/v1/state/n?environment=prod&rev="+rev("n"), "", "Origin", "https://example.com"); rec.Code != http.StatusForbidden {
		t.Errorf("other origin: %d", rec.Code)
	}
	call(http.MethodDelete, "/n?environment=prod&rev="+rev("n"), "", 204)
	call(http.MethodDelete, "/n?environment=prod&rev=1", "", 404)
}

// The list says which steps use a key, also one without a value, and what is odd (S165).
func TestStateKeysAPI(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "demo")
	writeFile(t, filepath.Join(dir, "project.yaml"), "kind: Project\napiVersion: runnel/v1\nname: demo\n")
	s, err := New(Options{Dir: dir, Registry: actions.Builtin(), UI: fstest.MapFS{}, HistoryDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Shutdown(t.Context()); _ = s.Close() })
	list := func() (used bool, keys map[string]stateKey) {
		t.Helper()
		var got struct {
			Keys []stateKey
			Used bool
		}
		rec := do(t, s, http.MethodGet, "/api/v1/state", "")
		if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || rec.Code != http.StatusOK {
			t.Fatal(rec.Code, err)
		}
		keys = map[string]stateKey{}
		for _, k := range got.Keys {
			keys[k.Key] = k
		}
		return got.Used, keys
	}
	if used, keys := list(); used || len(keys) != 0 {
		t.Fatalf("empty project: %v %+v", used, keys)
	}

	const head = "kind: Workflow\napiVersion: runnel/v1\nactions:\n"
	writeFile(t, filepath.Join(dir, "a.workflow.yaml"), head+
		"  - { id: since, type: core.get-state, with: { key: orders.chagned, type: datetime } }\n"+
		"  - { id: note, type: core.set-state, with: { values: [{ key: orders.changed, value: 1 }, { key: etag, value: 1 }] } }\n")
	writeFile(t, filepath.Join(dir, "b.workflow.yaml"), head+
		"  - { id: tag, type: core.set-state, with: { key: etag, value: 1 } }\n"+
		"  - { id: load, type: core.set-state, with: { key: \"load.{{ row }}\", value: 1 } }\n"+
		"  - { id: seen, type: core.get-state, with: { key: load.items } }\n"+
		"  - { id: hand, type: core.get-state, with: { key: by-hand } }\n")
	for _, key := range []string{"load.customers", "old", "by-hand"} {
		v, err := state.NewValue("prod", key, "x", time.Now())
		if err == nil {
			err = state.Put(t.Context(), s.stateDir, []state.Value{v})
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	used, keys := list()
	if !used || len(keys) != 7 {
		t.Fatalf("%v %+v", used, keys)
	}
	for key, want := range map[string]struct {
		hint       stateKeyHint
		suggestion string
		uses       []stateKeyUse
	}{
		"orders.chagned": {hintNeverSet, "orders.changed", []stateKeyUse{{Path: "a.workflow.yaml", Step: "since"}}},
		"orders.changed": {"", "", []stateKeyUse{{Path: "a.workflow.yaml", Step: "note", Set: true}}},
		"etag":           {hintSetTwice, "", []stateKeyUse{{Path: "a.workflow.yaml", Step: "note", Set: true}, {Path: "b.workflow.yaml", Step: "tag", Set: true}}},
		"load.customers": {"", "", []stateKeyUse{{Path: "b.workflow.yaml", Step: "load", Set: true, Computed: true}}},
		"load.items":     {"", "", []stateKeyUse{{Path: "b.workflow.yaml", Step: "load", Set: true, Computed: true}, {Path: "b.workflow.yaml", Step: "seen"}}},
		"old":            {"", "", []stateKeyUse{}},
		"by-hand":        {"", "", []stateKeyUse{{Path: "b.workflow.yaml", Step: "hand"}}},
	} {
		if k := keys[key]; k.Hint != want.hint || k.Suggestion != want.suggestion || !slices.Equal(k.Uses, want.uses) {
			t.Errorf("%s: %+v", key, k)
		}
	}
	if keys["orders.chagned"].Type != "datetime" {
		t.Errorf("type: %+v", keys["orders.chagned"])
	}
}
