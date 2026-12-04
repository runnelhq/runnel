package cli

import (
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/spf13/pflag"

	"github.com/runnelhq/runnel/internal/winsvc"
)

func TestServiceConfig(t *testing.T) {
	o := installOptions{name: "runnel-import", account: "localservice", start: "delayed", port: 7301, stopTimeout: 45 * time.Second, listener: listenerOptions{Address: "0.0.0.0:7302", TLS: "auto"}}
	c, err := serviceConfig(o, `D:\flows`, `C:\Tools\runnel.exe`)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"service", "run", "--name", "runnel-import", "--port", "7301", "--stop-timeout", "45s", "--triggers", "0.0.0.0:7302", "--triggers-tls", "auto", `D:\flows`}
	if !slices.Equal(c.Args, want) || c.Exe != `C:\Tools\runnel.exe` || c.Account != winsvc.AccountLocalService ||
		c.TLSDir != winsvc.TLSDir() || c.DisplayName != "Runnel (runnel-import)" || c.Description != `Runnel server for the project D:\flows (http://127.0.0.1:7301)` {
		t.Errorf("config %+v", c)
	}
	// The editor only with --editor (B1 of the threat model).
	o.editor = true
	if c, err := serviceConfig(o, `D:\flows`, "runnel.exe"); err != nil || !slices.Contains(c.Args, "--editor") {
		t.Errorf("--editor: %v %q", err, c.Args)
	}
	o.editor = false
	// The environment must exist in the project (ADR 0031).
	project := triggerProject(t, nil)
	writeFile(t, filepath.Join(project, "environments", "prod.yaml"), "kind: Environment\napiVersion: runnel/v1\nname: prod\n")
	o.environment = "prod"
	if c, err := serviceConfig(o, project, "runnel.exe"); err != nil || !slices.Contains(c.Args, "--environment") || !slices.Contains(c.Args, "prod") {
		t.Errorf("--environment: %v %q", err, c.Args)
	}
	o.environment = "stage"
	if _, err := serviceConfig(o, project, "runnel.exe"); err == nil || !strings.Contains(err.Error(), `environment "stage" not found (available: prod)`) {
		t.Errorf("--environment stage: %v", err)
	}
	o.environment = ""
	if editPort(7300) != 7310 || editPort(65530) != 65520 {
		t.Errorf("edit ports %d %d", editPort(7300), editPort(65530))
	}
	for _, c := range []struct {
		change func(*installOptions)
		want   string
	}{
		{func(o *installOptions) { o.name = "my service" }, `invalid service name "my service"`},
		{func(o *installOptions) { o.start = "boot" }, `invalid start type "boot" (expected auto, delayed or manual)`},
		{func(o *installOptions) { o.port = 0 }, "invalid --port 0 (expected 1–65535)"},
		{func(o *installOptions) { o.stopTimeout = -time.Second }, "invalid --stop-timeout -1s"},
		{func(o *installOptions) { o.listener = listenerOptions{Address: "0.0.0.0:7301"} }, "listens on the network: use HTTPS"},
	} {
		bad := o
		c.change(&bad)
		if _, err := serviceConfig(bad, `D:\flows`, "runnel.exe"); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("got %v, want %q", err, c.want)
		}
	}
}

func TestServiceNotOnWindows(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the service commands change the system on Windows; tested by hand (TESTPLAN W48)")
	}
	code, _, errOut := run(t, "service", "status")
	if code != 1 || !strings.Contains(errOut, "runnel service is only available on Windows") {
		t.Errorf("exit code %d, stderr %q", code, errOut)
	}
}

// The page of the service without the editor (E37) proposes commands with the flags the
// service runs with: editing next to it, and installing it again with --editor.
func TestServicePageCommands(t *testing.T) {
	cmd := newServiceRunCommand()
	if err := cmd.ParseFlags([]string{"--name", "orders", "--port", "7400", "--triggers", "0.0.0.0:7301", "--triggers-tls", "auto", "--editor", "--environment", "prod"}); err != nil {
		t.Fatal(err)
	}
	p := servicePage("orders", 7400, `D:\flows\my orders`, "prod", cmd.Flags())
	if p.Name != "orders" ||
		p.Edit != `runnel serve --no-triggers --port 7410 --environment prod "D:\flows\my orders"` ||
		p.Uninstall != "runnel service uninstall --name orders" ||
		p.Install != `runnel service install --environment prod --name orders --port 7400 --triggers 0.0.0.0:7301 --triggers-tls auto --editor "D:\flows\my orders"` {
		t.Errorf("%+v", p)
	}
	p = servicePage("runnel", DefaultPort, `D:\flows\orders`, "", newServiceRunCommand().Flags())
	if p.Edit != `runnel serve --no-triggers --port 7310 D:\flows\orders` || p.Uninstall != "runnel service uninstall" ||
		p.Install != `runnel service install --editor D:\flows\orders` {
		t.Errorf("%+v", p)
	}
}

// The install command of the page repeats the flags of "service run", so install must know them all.
func TestServiceRunFlagsInstallable(t *testing.T) {
	install := newServiceInstallCommand().Flags()
	newServiceRunCommand().Flags().VisitAll(func(f *pflag.Flag) {
		if install.Lookup(f.Name) == nil {
			t.Errorf("--%s of service run is no flag of service install", f.Name)
		}
	})
}
