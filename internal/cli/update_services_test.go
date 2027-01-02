package cli

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/runnelhq/runnel/internal/history"
	"github.com/runnelhq/runnel/internal/server/health"
	"github.com/runnelhq/runnel/internal/server/project"
	"github.com/runnelhq/runnel/internal/update"
	"github.com/runnelhq/runnel/internal/winsvc"
)

// fakeServices are Windows services that run the program in the file Exe of each: its text
// is the version they answer with.
type fakeServices struct {
	list               []winsvc.Info
	listErr, rightsErr error
	stopErr            map[string]error
	// broken are the versions no service starts with; problems what a version reports.
	broken   []string
	problems map[string]health.Report
	silent   bool // no service answers
	calls    []string
}

func (f *fakeServices) List() ([]winsvc.Info, error) { return f.list, f.listErr }
func (f *fakeServices) CheckRights() error           { return f.rightsErr }

func (f *fakeServices) find(name string) *winsvc.Info {
	return &f.list[slices.IndexFunc(f.list, func(i winsvc.Info) bool { return i.Name == name })]
}

func (f *fakeServices) version(i *winsvc.Info) string {
	data, _ := os.ReadFile(i.Exe)
	return string(data)
}

func (f *fakeServices) State(name string) (string, error) { return f.find(name).State, nil }

func (f *fakeServices) Start(name string) error {
	i := f.find(name)
	f.calls = append(f.calls, "start "+name+" "+f.version(i))
	if i.State == "running" {
		return errors.New("already running")
	}
	if !slices.Contains(f.broken, f.version(i)) {
		i.State = "running"
	}
	return nil
}

func (f *fakeServices) Stop(name string, _ time.Duration, _ func(string)) error {
	f.calls = append(f.calls, "stop "+name)
	if err := f.stopErr[name]; err != nil {
		return err
	}
	i := f.find(name)
	if i.State == "stopped" {
		return fmt.Errorf("%s: %w", name, winsvc.ErrNotRunning)
	}
	i.State = "stopped"
	return nil
}

func (f *fakeServices) Health(_ context.Context, port int) (*health.Report, error) {
	for i := range f.list {
		if s := &f.list[i]; servicePortOf(statusOf(*s, "")) == port && s.State == "running" && !f.silent {
			h := f.problems[f.version(s)]
			h.Version = f.version(s)
			return &h, nil
		}
	}
	return nil, errors.New("not reachable")
}

// withServices is withProgram with the services orders and flows (running) and old
// (stopped), and one of another program.
func withServices(t *testing.T) (updater, *fakeServices, string) {
	t.Helper()
	u, program, _ := withProgram(t)
	f := &fakeServices{}
	for i, name := range []string{"flows", "old", "orders", "other"} {
		dir := t.TempDir()
		info := installed(name, "running", dir, "--port", fmt.Sprint(7400+i), "--history-dir", filepath.Join(dir, "history"))
		info.Exe = program
		switch name {
		case "old":
			info.State = "stopped"
		case "other":
			info.Exe = program + "-other"
		}
		f.list = append(f.list, info)
	}
	u.services = f
	return u, f, program
}

func (f *fakeServices) checkStates(t *testing.T) {
	t.Helper()
	for _, i := range f.list {
		if want := map[bool]string{true: "stopped", false: "running"}[i.Name == "old"]; i.State != want {
			t.Errorf("service %s is %s, want %s", i.Name, i.State, want)
		}
	}
}

func TestUpdateWithServices(t *testing.T) {
	u, f, program := withServices(t)
	var checked []string
	u.check = func(_ context.Context, program, dir, _ string) (update.ProjectCheck, error) {
		version, err := os.ReadFile(program)
		checked = append(checked, string(version)+" "+dir)
		return update.ProjectCheck{}, err
	}
	code, out, errOut := runUpdate(t, u, "y\n", "--json")
	var res updateResult
	if err := json.Unmarshal([]byte(out), &res); err != nil || code != 0 || !slices.Equal(res.Restarted, []string{"flows", "orders"}) {
		t.Fatalf("exit code %d, %v\n%s\n%s", code, err, out, errOut)
	}
	for _, want := range []string{"flows (running, is stopped and started again; 0 runs in progress)", "old (stopped, stays so)"} {
		if !strings.Contains(errOut, want) {
			t.Errorf("output lacks %q:\n%s", want, errOut)
		}
	}
	if strings.Contains(errOut, "other (") || len(checked) != 6 {
		t.Errorf("the service of another program counts: checked %q\n%s", checked, errOut)
	}
	if want := []string{"stop flows", "stop orders", "start flows v1.3.0", "start orders v1.3.0"}; !slices.Equal(f.calls, want) {
		t.Errorf("calls %q, want %q", f.calls, want)
	}
	f.checkStates(t)
	checkPrograms(t, program, "v1.3.0", "v1.2.0")

	u.installed = "v1.3.0"
	if code, out, errOut := runUpdate(t, u, "y\n", "--rollback"); code != 0 {
		t.Errorf("rollback: exit code %d\n%s\n%s", code, out, errOut)
	}
	f.checkStates(t)
	checkPrograms(t, program, "v1.2.0", "v1.3.0")
}

// Whatever fails: the services run with the version before.
func TestUpdateWithServicesFails(t *testing.T) {
	trigger := func(files ...string) health.Report {
		var h health.Report
		for _, f := range files {
			h.Scheduler.Problems = append(h.Scheduler.Problems, project.Problem{File: f})
		}
		return h
	}
	for _, tc := range []struct {
		name   string
		change func(u *updater, f *fakeServices)
		calls  int // 0: no service was touched
		want   []string
	}{
		{"new version does not run", func(_ *updater, f *fakeServices) { f.broken = []string{"v1.3.0"} }, 8,
			[]string{"it has stopped", "v1.2.0 is installed and runs as before (flows, orders)"}},
		{"new problems", func(_ *updater, f *fakeServices) {
			f.problems = map[string]health.Report{"v1.2.0": trigger("triggers/a.trigger.yaml"),
				"v1.3.0": trigger("triggers/a.trigger.yaml", "triggers/b.trigger.yaml")}
		}, 8, []string{"not loaded: triggers/b.trigger.yaml", "runs as before"}},
		{"service does not stop", func(_ *updater, f *fakeServices) {
			f.stopErr = map[string]error{"orders": errors.New("orders has not stopped")}
		}, 4, []string{"orders has not stopped", "runs as before"}},
		{"errors only with the new version", func(u *updater, _ *fakeServices) {
			u.check = func(_ context.Context, program, _, _ string) (update.ProjectCheck, error) {
				if strings.Contains(program, "runnel-new") {
					return update.ProjectCheck{Files: []string{"workflows/a.workflow.yaml"}}, nil
				}
				return update.ProjectCheck{}, nil
			}
		}, 0, []string{"v1.3.0 finds errors in the project of service flows that v1.2.0 does not find: workflows/a.workflow.yaml", "v1.2.0 is unchanged"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			u, f, program := withServices(t)
			tc.change(&u, f)
			code, out, errOut := runUpdate(t, u, "y\n")
			if code != 1 || len(f.calls) != tc.calls {
				t.Errorf("exit code %d, calls %q\n%s\n%s", code, f.calls, out, errOut)
			}
			for _, want := range tc.want {
				if !strings.Contains(errOut, want) {
					t.Errorf("output lacks %q:\n%s", want, errOut)
				}
			}
			f.checkStates(t)
			checkPrograms(t, program, "v1.2.0", "")
		})
	}
}

// Problems the version before had as well do not stop the update, nor does a service that
// did not answer before.
func TestUpdateWithKnownProblems(t *testing.T) {
	for name, change := range map[string]func(f *fakeServices, u *updater){
		"same trigger": func(f *fakeServices, u *updater) {
			var h health.Report
			h.Scheduler.Problems = []project.Problem{{File: "triggers/a.trigger.yaml"}}
			f.problems = map[string]health.Report{"v1.2.0": h, "v1.3.0": h}
			u.check = func(context.Context, string, string, string) (update.ProjectCheck, error) {
				return update.ProjectCheck{Files: []string{"triggers/a.trigger.yaml"}}, nil
			}
		},
		"no answer before": func(f *fakeServices, u *updater) {
			f.silent = true
			formats := u.formatsOf
			u.services = answersLater{f}
			u.formatsOf = formats
		},
	} {
		t.Run(name, func(t *testing.T) {
			u, f, program := withServices(t)
			change(f, &u)
			if code, out, errOut := runUpdate(t, u, "y\n"); code != 0 {
				t.Errorf("exit code %d\n%s\n%s", code, out, errOut)
			}
			checkPrograms(t, program, "v1.3.0", "v1.2.0")
		})
	}
}

// answersLater are services that answer only after they were started again.
type answersLater struct{ *fakeServices }

func (a answersLater) Start(name string) error {
	a.silent = false
	return a.fakeServices.Start(name)
}

// historyOf creates the run history of a service in the given format and returns its file.
func historyOf(t *testing.T, info winsvc.Info, format int) string {
	t.Helper()
	st := statusOf(info, "")
	dir, err := history.ProjectDir(st.Options["history-dir"], st.Project)
	if err != nil {
		t.Fatal(err)
	}
	h, err := history.Open(t.Context(), dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := h.Close(); err != nil {
		t.Fatal(err)
	}
	setFormat(t, h.Path(), format)
	return h.Path()
}

func setFormat(t *testing.T, path string, format int) {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.ExecContext(t.Context(), fmt.Sprintf("PRAGMA user_version = %d", format))
	if err = errors.Join(err, db.Close()); err != nil {
		t.Fatal(err)
	}
}

func checkFormat(t *testing.T, path string, want int) {
	t.Helper()
	if got, err := history.FileFormat(t.Context(), path); err != nil || got != want {
		t.Errorf("format %d, %v; want %d", got, err, want)
	}
	if left, _ := filepath.Glob(path + ".*"); len(left) > 0 {
		t.Errorf("left: %v", left)
	}
}

// migrating are services whose version v1.3.0 writes the history at path in format 2.
type migrating struct {
	*fakeServices
	t    *testing.T
	path string
}

func (m migrating) Start(name string) error {
	if i := m.find(name); i.Name == "flows" && m.version(i) == "v1.3.0" {
		setFormat(m.t, m.path, 2)
	}
	return m.fakeServices.Start(name)
}

// A version that changes the format of a file: the update works, and if the version does
// not run, the version before can read its files again.
func TestUpdateChangesFormat(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(u *updater, f *fakeServices, path string)
		code   int
		format int
		want   string
	}{
		{"works", func(*updater, *fakeServices, string) {}, 0, 2, "--rollback does not return to it"},
		{"does not run", func(_ *updater, f *fakeServices, _ string) { f.broken = []string{"v1.3.0"} }, 1, 1, "are missing in the run history"},
		{"not enough space", func(u *updater, _ *fakeServices, _ string) {
			u.diskFree = func(string) (uint64, uint64, error) { return 50 << 20, 1 << 40, nil }
		}, 1, 1, "not enough space to back up"},
		{"backup fails", func(_ *updater, _ *fakeServices, path string) {
			// A folder with a file in it cannot be replaced by the copy.
			if err := os.MkdirAll(filepath.Join(path+".before-update", "x"), 0o700); err != nil {
				t.Fatal(err)
			}
		}, 1, 1, "cannot back up"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			u, f, program := withServices(t)
			path := historyOf(t, f.list[0], 1)
			tc.change(&u, f, path)
			u.services = migrating{f, t, path}
			u.formatsOf = func(context.Context, string) (update.Formats, error) {
				return update.Formats{History: 2, State: 1}, nil
			}
			code, out, errOut := runUpdate(t, u, "y\n")
			if code != tc.code || !strings.Contains(out+errOut, tc.want) {
				t.Errorf("exit code %d\n%s\n%s", code, out, errOut)
			}
			f.checkStates(t)
			if code == 0 {
				checkPrograms(t, program, "v1.3.0", "v1.2.0")
			} else {
				checkPrograms(t, program, "v1.2.0", "")
			}
			if tc.name == "backup fails" {
				_ = os.RemoveAll(path + ".before-update")
			}
			checkFormat(t, path, tc.format)
		})
	}
}

// A version that cannot read a file of a service is not installed.
func TestUpdateOlderFormat(t *testing.T) {
	u, f, program := withServices(t)
	path := historyOf(t, f.list[1], 2) // also of a stopped service
	code, out, errOut := runUpdate(t, u, "y\n")
	if code != 1 || !strings.Contains(errOut, "cannot read the run history of service old") || len(f.calls) > 0 {
		t.Errorf("exit code %d, calls %q\n%s\n%s", code, f.calls, out, errOut)
	}
	checkPrograms(t, program, "v1.2.0", "")
	checkFormat(t, path, 2)
}

// Without a running service, nothing is stopped or started.
func TestUpdateWithStoppedService(t *testing.T) {
	u, f, program := withServices(t)
	f.list = f.list[1:2]
	if code, out, errOut := runUpdate(t, u, "y\n"); code != 0 || len(f.calls) > 0 {
		t.Errorf("exit code %d, calls %q\n%s\n%s", code, f.calls, out, errOut)
	}
	checkPrograms(t, program, "v1.3.0", "v1.2.0")
}
