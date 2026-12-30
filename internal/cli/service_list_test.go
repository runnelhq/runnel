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
	if len(found.Services) != 2 || found.Install != "" || found.Start != "" {
		t.Fatalf("found %+v", found)
	}
	if a := found.Services[0]; a.Name != "orders" || a.Port != 7400 || a.Environment != "prod" || !a.Own || a.State != "running" || a.Account != "LocalService" ||
		a.StopCommand != "runnel service stop --name orders" || !strings.HasSuffix(a.Log, "orders.log") {
		t.Errorf("orders: %+v", a)
	}
	if b := found.Services[1]; b.Port != DefaultPort || b.Own || b.StartCommand != "runnel service start --name orders-test" || b.Log != "test.log" {
		t.Errorf("orders-test: %+v", b)
	}

	// Without a service: the command to install one, with a free name, port and listener.
	for _, c := range []struct {
		conf           serveConfig
		infos          []winsvc.Info
		install, start string
	}{
		{serveConfig{Port: 7310}, nil, "runnel service install " + dir, "runnel service start"},
		{serveConfig{Port: 7300, Environment: "prod"}, nil, "runnel service install --port 7310 --environment prod " + dir, "runnel service start"},
		{serveConfig{Port: 7310}, []winsvc.Info{installed("runnel", "stopped", other)},
			"runnel service install --name My-orders --port 7320 --triggers 127.0.0.1:7321 " + dir, "runnel service start --name My-orders"},
		{serveConfig{Port: 7500}, []winsvc.Info{installed("runnel", "running", other), installed("my-ORDERS", "running", other, "--port", "7310")},
			"runnel service install --name My-orders-2 --port 7320 --triggers 127.0.0.1:7321 " + dir, "runnel service start --name My-orders-2"},
	} {
		found := find(c.conf, c.infos...)
		if len(found.Services) != 0 || found.Install != c.install || found.Start != c.start {
			t.Errorf("got %+v, want %q and %q", found, c.install, c.start)
		}
	}

	_, err := projectServices(func() ([]winsvc.Info, error) { return nil, winsvc.ErrNotSupported }, serveConfig{})(dir, "orders")
	if !errors.Is(err, winsvc.ErrNotSupported) {
		t.Errorf("error %v", err)
	}
}
