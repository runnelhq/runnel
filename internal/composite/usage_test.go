package composite

import (
	"encoding/json"
	"testing"

	"github.com/runnelhq/runnel/internal/actions"
	"github.com/runnelhq/runnel/internal/model"
)

// Uses lists the types of the inner steps, marks those that run programs or code or
// work with files and finds the hosts written in the files (S129b).
func TestUses(t *testing.T) {
	upload := parse(t, "upload.action.yaml", `label: Upload
with:
  path: { required: true }
actions:
  - { id: start, type: core.start }
  - { id: zip, type: archive.zip, with: { source: "{{ with.path }}", target: out.zip } }
  - { id: put, type: http.request, with: { url: "https://Graph.Microsoft.com/v1.0/{{ with.path }}" } }
  - { id: get, type: http.request, with: { url: "https://graph.microsoft.com/v1.0/me" } }
links:
  - { from: start, to: zip }
  - { from: zip, to: put }
  - { from: put, to: get }
`)
	query := parse(t, "query.action.yaml", `label: Query
with:
  db: { format: connection, connectionTypes: [sqlite] }
actions:
  - { id: start, type: core.start }
  - { id: q, type: db.execute, with: { connection: "{{ with.db }}", sql: select 1 } }
  - { id: s, type: core.script, with: { code: "return {}" } }
links:
  - { from: start, to: q }
  - { from: q, to: s }
`)
	u := Uses([]*model.CompositeAction{upload}, actions.Builtin())
	got, _ := json.Marshal(u)
	want := `{"types":["archive.zip","core.start","http.request"],"highlighted":["archive.zip"],"hosts":["graph.microsoft.com"],"callerHosts":false,"files":1}`
	if string(got) != want {
		t.Errorf("upload:\n got %s\nwant %s", got, want)
	}

	u = Uses([]*model.CompositeAction{upload, query}, actions.Builtin())
	got, _ = json.Marshal(u)
	want = `{"types":["archive.zip","core.script","core.start","db.execute","http.request"],"highlighted":["archive.zip","core.script"],"hosts":["graph.microsoft.com"],"callerHosts":true,"files":2}`
	if string(got) != want {
		t.Errorf("both:\n got %s\nwant %s", got, want)
	}

	// Without a registry no field is known to name a connection.
	if u := Uses([]*model.CompositeAction{query}, nil); u.CallerHosts || len(u.Hosts) != 0 {
		t.Errorf("without registry: %+v", u)
	}
	if u := Uses(nil, nil); u.Types == nil || u.Highlighted == nil || u.Hosts == nil {
		t.Errorf("empty lists must not be null: %+v", u)
	}
}

// An address whose host is an expression comes from the caller.
func TestUsesCallerHost(t *testing.T) {
	for _, url := range []string{"{{ with.url }}", "https://{{ with.host }}/api", "/relative/to/connection"} {
		c := parse(t, "call.action.yaml", `label: Call
actions:
  - { id: start, type: core.start }
  - { id: get, type: http.request, with: { url: "`+url+`" } }
links:
  - { from: start, to: get }
`)
		if u := Uses([]*model.CompositeAction{c}, actions.Builtin()); !u.CallerHosts || len(u.Hosts) != 0 {
			t.Errorf("%s: %+v", url, u)
		}
	}
}

func TestFixedHost(t *testing.T) {
	for in, want := range map[string]string{
		"https://graph.microsoft.com/v1.0/{{ with.path }}": "graph.microsoft.com",
		"HTTP://Example.COM:8080?q={{ with.q }}":           "example.com",
		"https://api.example.com#x":                        "api.example.com",
		"https://user@host.example.com/a":                  "host.example.com",
		"https://[::1]:8443/a":                             "::1",
		"https://{{ with.host }}/a":                        "",
		"https://api.{{ with.region }}.example.com/a":      "",
		"ftp://example.com/a":                              "",
		"/v1.0/me":                                         "",
		"{{ with.url }}":                                   "",
		"":                                                 "",
	} {
		if got := fixedHost(in); got != want {
			t.Errorf("fixedHost(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestHighlighted(t *testing.T) {
	for typ, want := range map[string]bool{"shell.run": true, "shell.powershell": true, "core.script": true, "file.copy": true,
		"archive.unzip": true, "core.log": false, "http.request": false, "db.execute": false, "core.start": false} {
		if Highlighted(typ) != want {
			t.Errorf("Highlighted(%s) = %v", typ, !want)
		}
	}
}
