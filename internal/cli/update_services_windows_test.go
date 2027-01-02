package cli

import (
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/windows"

	"github.com/runnelhq/runnel/internal/history"
	"github.com/runnelhq/runnel/internal/sysinfo"
	"github.com/runnelhq/runnel/internal/update"
	"github.com/runnelhq/runnel/internal/update/updatetest"
)

// brokenProgram passes every check before the exchange. As a service it changes the format
// of its run history (user_version in the header of the SQLite file) and ends.
const brokenProgram = `package main

import (
	"fmt"
	"os"
	"path/filepath"
)

func main() {
	switch {
	case len(os.Args) == 3 && os.Args[1] == "version" && os.Args[2] == "--short":
		fmt.Println("v1.4.0")
	case len(os.Args) > 1 && os.Args[1] == "version":
		fmt.Println("{\"formats\": {\"history\": 2, \"state\": 1}}")
	case len(os.Args) > 1 && os.Args[1] == "validate":
	default:
		for i, arg := range os.Args {
			if arg == "--history-dir" {
				files, _ := filepath.Glob(filepath.Join(os.Args[i+1], "*", "runs.db"))
				for _, name := range files {
					if f, err := os.OpenFile(name, os.O_RDWR, 0); err == nil {
						_, _ = f.WriteAt([]byte{0, 0, 0, 2}, 60)
						_ = f.Close()
					}
				}
			}
		}
		os.Exit(1)
	}
}
`

// TestUpdateRealServices updates a runnel.exe that two running services and a stopped one
// share, returns to the version before, and installs a version that does not start. It
// changes the computer, so it runs like TestService in cmd/runnel only in the CI or with
// RUNNEL_TEST_SERVICE=1 and needs administrator rights.
func TestUpdateRealServices(t *testing.T) {
	switch {
	case os.Getenv("CI") != "true" && os.Getenv("RUNNEL_TEST_SERVICE") != "1":
		t.Skip("installs Windows services; runs in the CI or with RUNNEL_TEST_SERVICE=1")
	case !windows.GetCurrentProcessToken().IsElevated():
		t.Skip("needs administrator rights")
	case testing.Short():
		t.Skip("builds runnel.exe")
	}
	folder, published := t.TempDir(), t.TempDir()
	target := filepath.Join(folder, "runnel.exe")
	build := func(version, source string) []byte {
		exe := filepath.Join(t.TempDir(), "runnel.exe")
		out, err := exec.Command("go", "build", "-ldflags", "-X github.com/runnelhq/runnel/internal/version.Version="+version, "-o", exe, source).CombinedOutput()
		if err != nil {
			t.Fatalf("build %s: %v\n%s", version, err, out)
		}
		data, err := os.ReadFile(exe)
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	const pkg = "github.com/runnelhq/runnel/cmd/runnel"
	if err := os.WriteFile(target, build("v1.2.0", pkg), 0o755); err != nil {
		t.Fatal(err)
	}
	updatetest.WriteArchive(t, published, "v1.3.0", build("v1.3.0", pkg))
	source := filepath.Join(t.TempDir(), "main.go")
	if err := os.WriteFile(source, []byte(brokenProgram), 0o600); err != nil {
		t.Fatal(err)
	}
	updatetest.WriteArchive(t, published, "v1.4.0", build("v1.4.0", source))

	runnel := func(args ...string) {
		t.Helper()
		if out, err := exec.Command(target, args...).CombinedOutput(); err != nil {
			t.Fatalf("runnel %v: %v\n%s", args, err, out)
		}
	}
	ports, histories := map[string]int{}, map[string]string{}
	name := func(s string) string { return fmt.Sprintf("runnel-test-%d-update-%s", os.Getpid(), s) }
	for _, s := range []string{"a", "b", "c"} {
		dir, data := t.TempDir(), t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "project.yaml"), []byte("kind: Project\napiVersion: runnel/v1\nname: update-"+s+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		l, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		ports[s] = l.Addr().(*net.TCPAddr).Port
		_ = l.Close()
		t.Cleanup(func() {
			out, err := exec.Command(target, "service", "uninstall", "--name", name(s)).CombinedOutput()
			if err != nil {
				t.Errorf("uninstall: %v\n%s", err, out)
			}
		})
		histories[s] = filepath.Join(data, "history")
		runnel("service", "install", "--name", name(s), "--account", "LocalSystem", "--start", "manual", "--port", fmt.Sprint(ports[s]),
			"--history-dir", histories[s], "--log-file", filepath.Join(data, "service.log"), dir)
		if s != "c" {
			runnel("service", "start", "--name", name(s))
		}
	}

	u := updater{installed: "v1.2.0", program: func() (string, error) { return target, nil }, services: windowsServices{},
		console: func(io.Reader) bool { return true }, versionOf: update.ProgramVersion, formatsOf: update.ProgramFormats,
		check: update.CheckProject, diskFree: sysinfo.Disk, startWait: serviceStartWait}
	for _, s := range []string{"a", "b"} {
		if err := u.waitFor(t.Context(), service{serviceStatus: serviceStatus{Name: name(s), Options: map[string]string{"port": fmt.Sprint(ports[s])}}}, "v1.2.0"); err != nil {
			t.Fatal(err)
		}
	}
	// check compares what the services answer and that only c is stopped.
	check := func(version string) {
		t.Helper()
		for _, s := range []string{"a", "b"} {
			h, err := u.services.Health(t.Context(), ports[s])
			if err != nil || h.Version != version {
				t.Errorf("service %s: %+v, %v; want version %s", s, h, err, version)
			}
		}
		if st, err := u.services.State(name("c")); err != nil || st != "stopped" {
			t.Errorf("service c: %s, %v", st, err)
		}
		if got, err := update.ProgramVersion(t.Context(), target); err != nil || got != version {
			t.Errorf("program: %s, %v; want %s", got, err, version)
		}
	}
	from := func(version string) []string {
		return []string{"--from", filepath.Join(published, updatetest.ArchiveName(version))}
	}

	if code, out, errOut := runUpdate(t, u, "y\n", from("v1.3.0")...); code != 0 {
		t.Fatalf("update: exit code %d\n%s\n%s", code, out, errOut)
	}
	check("v1.3.0")
	u.installed = "v1.3.0"
	if code, out, errOut := runUpdate(t, u, "y\n", "--rollback"); code != 0 {
		t.Fatalf("rollback: exit code %d\n%s\n%s", code, out, errOut)
	}
	check("v1.2.0")
	u.installed = "v1.2.0"
	code, out, errOut := runUpdate(t, u, "y\n", from("v1.4.0")...)
	if code != 1 || !strings.Contains(errOut, "v1.2.0 is installed and runs as before") {
		t.Errorf("version that does not start: exit code %d\n%s\n%s", code, out, errOut)
	}
	check("v1.2.0")
	// The broken version has changed the histories; the version before has its own again.
	if n := strings.Count(out, "are missing in the run history"); n != 2 {
		t.Errorf("%d histories restored, want 2:\n%s", n, out)
	}
	for _, s := range []string{"a", "b"} {
		files, _ := filepath.Glob(filepath.Join(histories[s], "*", history.FileName))
		if len(files) != 1 {
			t.Fatalf("histories of %s: %v", s, files)
		}
		checkFormat(t, files[0], 1)
		if h, err := u.services.Health(t.Context(), ports[s]); err != nil || !h.History.Writable {
			t.Errorf("history of %s: %+v, %v", s, h, err)
		}
	}
}
