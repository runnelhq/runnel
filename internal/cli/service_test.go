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

// Installing again changes the service instead of failing (S85); the password is asked
// for only for a new service, a changed account or with --update-password.
func TestPlanInstall(t *testing.T) {
	o := installOptions{name: "runnel", account: "LocalService", start: "delayed", port: DefaultPort, stopTimeout: DefaultStopTimeout}
	c, err := serviceConfig(o, `D:\flows`, `C:\Tools\runnel.exe`)
	if err != nil {
		t.Fatal(err)
	}
	if changes, ask, err := planInstall(nil, c, false); err != nil || changes != nil || ask {
		t.Errorf("new: %v %v %v", changes, ask, err)
	}
	cur := winsvc.Info{Name: "runnel", DisplayName: c.DisplayName, Description: c.Description, Start: "delayed", Account: winsvc.AccountLocalService,
		Exe: c.Exe, Args: slices.Clone(c.Args), Command: "runnel.exe service run …", State: "running"}
	if changes, ask, err := planInstall(&cur, c, true); err != nil || len(changes) != 0 || ask {
		t.Errorf("same: %v %v %v", changes, ask, err)
	}
	user := c
	user.Account = `CORP\svc-runnel`
	if changes, ask, err := planInstall(&cur, user, false); err != nil || strings.Join(changes, ",") != "account" || !ask {
		t.Errorf("other account: %v %v %v", changes, ask, err)
	}
	cur.Account = user.Account
	if changes, ask, _ := planInstall(&cur, user, false); len(changes) != 0 || ask {
		t.Errorf("same user: %v %v", changes, ask)
	}
	if changes, ask, _ := planInstall(&cur, user, true); strings.Join(changes, ",") != "password" || !ask {
		t.Errorf("--update-password: %v %v", changes, ask)
	}
	if needsRestart([]string{"description", "start", "display name"}) || !needsRestart([]string{"start", "options"}) || !needsRestart([]string{"password"}) {
		t.Error("needsRestart")
	}
	other := winsvc.Info{Name: "runnel", Command: `C:\Other\app.exe --serve`, Args: []string{"--serve"}}
	if _, _, err := planInstall(&other, c, false); err == nil || !strings.Contains(err.Error(), `service "runnel" is installed but does not run runnel (C:\Other\app.exe --serve); choose another --name`) {
		t.Errorf("other program: %v", err)
	}
}

// service status --json reads the project and the options from the command line.
func TestStatusOf(t *testing.T) {
	info := winsvc.Info{Name: "orders", DisplayName: "Runnel (orders)", State: "running", Start: "delayed", Account: winsvc.AccountLocalService,
		Command: "…", Exe: `C:\Tools\runnel.exe`,
		Args: []string{"service", "run", "--name", "orders", "--port", "7400", "--environment", "prod", "--editor", "--future-flag", `D:\flows\orders`}}
	st := statusOf(info, `C:\ProgramData\runnel\logs`)
	if st.Project != `D:\flows\orders` || st.Options["port"] != "7400" || st.Options["environment"] != "prod" || st.Options["editor"] != "true" ||
		st.Options["name"] != "orders" || len(st.Options) != 4 || st.Program != `C:\Tools\runnel.exe` || st.Log != filepath.Join(`C:\ProgramData\runnel\logs`, "orders.log") {
		t.Errorf("%+v", st)
	}
	info.Args = append(info.Args[:len(info.Args)-1], "--log-file", `E:\logs\o.log`, `D:\flows\orders`)
	if st := statusOf(info, ""); st.Log != `E:\logs\o.log` {
		t.Errorf("log %q", st.Log)
	}
	if st := statusOf(winsvc.Info{Name: "x", Args: []string{"service", "run"}}, ""); st.Project != "" || len(st.Options) != 0 {
		t.Errorf("no arguments: %+v", st)
	}
	if st := statusOf(winsvc.Info{Name: "x", Args: []string{"--serve"}}, ""); st.Project != "" || st.Options != nil {
		t.Errorf("other program: %+v", st)
	}
}

// The result of install tells whether something changed and what to do next.
func TestPrintInstall(t *testing.T) {
	o := installOptions{name: "orders", account: "LocalService", start: "delayed", port: 7400, stopTimeout: DefaultStopTimeout}
	c, err := serviceConfig(o, `D:\flows`, `C:\Tools\runnel.exe`)
	if err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		res  installResult
		want []string
	}{
		{installResult{Project: `D:\flows`, Created: true, Changed: true, State: "stopped"},
			[]string{`Installed service orders for the project D:\flows`, "Start it with: runnel service start --name orders"}},
		{installResult{Project: `D:\flows`, State: "running"}, []string{`Service orders for the project D:\flows is up to date, nothing changed`}},
		{installResult{Project: `D:\flows`, Changed: true, Changes: []string{"options"}, Restarted: true, State: "running"},
			[]string{`Changed service orders for the project D:\flows: options`, "Restarted the service; it runs with the new settings"}},
		{installResult{Project: `D:\flows`, Changed: true, Changes: []string{"account"}, State: "running"},
			[]string{"still runs with the old settings (--no-restart)"}},
		{installResult{Project: `D:\flows`, Changed: true, Changes: []string{"description"}, State: "running"},
			[]string{`Changed service orders for the project D:\flows: description`}},
	} {
		var b strings.Builder
		printInstall(&b, o, c, tt.res)
		for _, w := range tt.want {
			if !strings.Contains(b.String(), w) {
				t.Errorf("%+v: output lacks %q:\n%s", tt.res, w, b.String())
			}
		}
		if !tt.res.Created && tt.res.State == "running" && strings.Contains(b.String(), "Start it with") {
			t.Errorf("running service told to start:\n%s", b.String())
		}
	}
}
