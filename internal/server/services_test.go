package server

import (
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/runnelhq/runnel/internal/actions"
	"github.com/runnelhq/runnel/internal/winsvc"
)

func TestServices(t *testing.T) {
	dir, _ := newRunProject(t)
	trigger := "kind: Trigger\napiVersion: runnel/v1\ntype: cron\nworkflow: wait\nwith:\n  schedule: \"0 6 * * *\"\n"
	if err := os.WriteFile(filepath.Join(dir, "daily.trigger.yaml"), []byte(trigger), 0o600); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(dir, "hook.trigger.yaml"), "kind: Trigger\napiVersion: runnel/v1\ntype: http\nworkflow: wait\nwith:\n  method: POST\n  path: /hook\n  auth: none\n")
	get := func(services func(dir, project string) (Services, error), off bool) (int, string) {
		t.Helper()
		s, err := New(Options{Dir: dir, Registry: actions.Builtin(), HistoryDir: t.TempDir(), Services: services, NoTriggers: off, TemplatesURL: "off"})
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = s.Close() }()
		s.triggers.Reload()
		w := pageRequest(s.Handler(), http.MethodGet, APIPrefix+"/services", "")
		return w.Code, strings.Join(strings.Fields(w.Body.String()), "")
	}
	answer := func(found Services, err error) func(string, string) (Services, error) {
		return func(got, _ string) (Services, error) {
			if got != dir {
				t.Errorf("folder %s, want %s", got, dir)
			}
			return found, err
		}
	}
	one := func(state string) Services {
		return Services{Services: []Service{{Name: "runnel", State: state, Port: 7300}}}
	}
	for name, c := range map[string]struct {
		services func(string, string) (Services, error)
		off      bool
		code     int
		want     string
	}{
		"other system": {answer(Services{}, winsvc.ErrNotSupported), false, 200, `{"supported":false,"services":[]}`},
		"no lookup":    {nil, false, 200, `{"supported":false,"services":[]}`},
		"none": {answer(Services{Setup: &ServiceSetup{Dir: "d", Name: "runnel", Port: 7300, ListenerPort: 7301}}, nil), true, 200,
			`{"supported":true,"services":[],"setup":{"dir":"d","name":"runnel","port":7300,"listenerPort":7301,"httpTriggers":true}}`},
		"next to it": {answer(one("running"), nil), true, 200, `"stopCommand":""}]}`},
		"twice":      {answer(one("running"), nil), false, 200, `"triggers":"twice"}`},
		"stopped":    {answer(one("stopped"), nil), true, 200, `"triggers":"none"}`},
	} {
		if code, body := get(c.services, c.off); code != c.code || !strings.HasSuffix(body, c.want) {
			t.Errorf("%s: %d %s", name, code, body)
		}
	}
	// Details of an error stay in the log of the server.
	if code, body := get(answer(Services{}, errors.New(`access of CORP refused`)), true); code != 500 || strings.Contains(body, "CORP") {
		t.Errorf("error: %d %s", code, body)
	}
}

func TestTriggerNotice(t *testing.T) {
	svc := func(state, env string, own bool) Service { return Service{State: state, Environment: env, Own: own} }
	for name, c := range map[string]struct {
		services []Service
		off      bool
		env      string
		want     string
	}{
		"no service":             {nil, true, "", ""},
		"own service":            {[]Service{svc("running", "", true)}, false, "", ""},
		"other environment":      {[]Service{svc("running", "prod", false)}, false, "dev", ""},
		"same environment":       {[]Service{svc("running", "prod", false)}, false, "prod", noticeTwice},
		"all environments":       {[]Service{svc("running", "", false)}, false, "dev", noticeTwice},
		"stopped, editor starts": {[]Service{svc("stopped", "", false)}, false, "", ""},
		"starting":               {[]Service{svc("starting", "", false)}, true, "", ""},
		"one of two":             {[]Service{svc("stopped", "", false), svc("running", "", false)}, true, "", ""},
	} {
		if got := triggerNotice(c.services, c.off, c.env); got != c.want {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
}
