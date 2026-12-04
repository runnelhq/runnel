package cli

import (
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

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
