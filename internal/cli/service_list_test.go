package cli

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/runnelhq/runnel/internal/server"
	"github.com/runnelhq/runnel/internal/winsvc"
)

func installed(name, state, dir string, args ...string) winsvc.Info {
	return winsvc.Info{Name: name, State: state, Start: winsvc.StartDelayed, Account: `NT AUTHORITY\LocalService`, Exe: "runnel.exe",
		Args: append(append([]string{"service", "run", "--name", name}, args...), dir)}
}

func TestProjectServices(t *testing.T) {
	dir, other := t.TempDir(), t.TempDir()
	list := func(infos ...winsvc.Info) func() ([]winsvc.Info, error) {
		return func() ([]winsvc.Info, error) { return infos, nil }
	}
	find := func(c serveConfig, infos ...winsvc.Info) server.Services {
		t.Helper()
		found, err := projectServices(list(infos...), c)(dir, "My orders")
		if err != nil {
			t.Fatal(err)
		}
		return found
	}

	// Only the services of this project, however their command line writes the folder.
	found := find(serveConfig{Port: 7310, Service: &server.ServicePage{Name: "orders"}},
		installed("runnel", "running", other),
		installed("orders", "running", filepath.Join(dir, "x", ".."), "--port", "7400", "--environment", "prod"),
		installed("orders-test", "stopped", dir+string(filepath.Separator), "--log-file", "test.log"))
	if len(found.Services) != 2 || found.Setup != nil {
		t.Fatalf("found %+v", found)
	}
	if a := found.Services[0]; a.Name != "orders" || a.Port != 7400 || a.Environment != "prod" || !a.Own || a.State != "running" || a.Account != "LocalService" ||
		a.StopCommand != "runnel service stop --name orders" || !strings.HasSuffix(a.Log, "orders.log") {
		t.Errorf("orders: %+v", a)
	}
	if b := found.Services[1]; b.Port != DefaultPort || b.Own || b.StartCommand != "runnel service start --name orders-test" || b.Log != "test.log" {
		t.Errorf("orders-test: %+v", b)
	}

	// Without a service: a name and ports that are free, for the command to install one.
	for _, c := range []struct {
		conf  serveConfig
		infos []winsvc.Info
		want  server.ServiceSetup
	}{
		{serveConfig{Port: 7310}, nil, server.ServiceSetup{Name: "runnel", Port: 7300, ListenerPort: 7301}},
		{serveConfig{Port: 7300, Environment: "prod"}, nil, server.ServiceSetup{Name: "runnel", Port: 7310, ListenerPort: 7301, Environment: "prod"}},
		{serveConfig{Port: 7310}, []winsvc.Info{installed("runnel", "stopped", other)},
			server.ServiceSetup{Name: "My-orders", Port: 7320, ListenerPort: 7321}},
		{serveConfig{Port: 7500}, []winsvc.Info{installed("runnel", "running", other, "--triggers", "0.0.0.0:7321"), installed("my-ORDERS", "running", other, "--port", "7310")},
			server.ServiceSetup{Name: "My-orders-2", Port: 7330, ListenerPort: 7331}},
	} {
		found := find(c.conf, c.infos...)
		c.want.Dir = dir
		if len(found.Services) != 0 || found.Setup == nil || *found.Setup != c.want {
			t.Errorf("got %+v, want %+v", found.Setup, c.want)
		}
	}

	_, err := projectServices(func() ([]winsvc.Info, error) { return nil, winsvc.ErrNotSupported }, serveConfig{})(dir, "orders")
	if !errors.Is(err, winsvc.ErrNotSupported) {
		t.Errorf("error %v", err)
	}
}
