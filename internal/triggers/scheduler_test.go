package triggers

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/runnelhq/runnel/internal/model"
)

// fake records the runs the scheduler starts and decides which are still running.
type fake struct {
	mu      sync.Mutex
	started []string // trigger names
	params  []map[string]string
	clients []string
	// requests are the starts as given (http).
	requests []StartRequest
	running  map[string]bool
	logs     []string
	fail     error
}

func (f *fake) start(t *model.Trigger, r StartRequest) (Started, error) {
	params, client := r.Params, r.Client
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.fail != nil {
		return Started{}, f.fail
	}
	id := fmt.Sprintf("run-%d", len(f.started)+1)
	f.started = append(f.started, t.Name)
	f.params = append(f.params, params)
	f.clients = append(f.clients, client)
	f.requests = append(f.requests, r)
	f.running[id] = true
	return Started{ID: id}, nil
}

func (f *fake) isRunning(id string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.running[id]
}

func (f *fake) log(msg string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.logs = append(f.logs, msg)
}

func (f *fake) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.started)
}

func setup(t testing.TB, triggers map[string]string) (string, *fake, *Scheduler, *time.Time) {
	t.Helper()
	dir := t.TempDir()
	files := map[string]string{
		"project.yaml":                "kind: Project\napiVersion: runnel/v1\nname: p\n",
		"workflows/job.workflow.yaml": "kind: Workflow\napiVersion: runnel/v1\nparameters:\n  - { name: FILE }\n  - { name: FILES, type: json }\nactions:\n  - { id: start, type: core.start }\n",
	}
	for name, content := range triggers {
		files["triggers/"+name] = content
	}
	for name, content := range files {
		write(t, dir, name, content)
	}
	f := &fake{running: map[string]bool{}}
	now := time.Date(2026, 11, 20, 10, 0, 30, 0, time.UTC)
	s := New(Options{Dir: dir, Start: f.start, Running: f.isRunning, Log: f.log, Now: func() time.Time { return now }})
	s.Reload()
	return dir, f, s, &now
}

func write(t testing.TB, dir, name, content string) {
	t.Helper()
	p := filepath.Join(dir, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// cronTrigger is the text of a cron trigger; its name is the name of its file.
func cronTrigger(_, schedule, extra string) string {
	return fmt.Sprintf("kind: Trigger\napiVersion: runnel/v1\ntype: cron\nworkflow: job\nwith:\n  schedule: %q\n  timezone: UTC\n%s",
		schedule, extra)
}

// Runs start when they are due, once per due time; the clock is simulated.
func TestSchedulerStartsDueRuns(t *testing.T) {
	_, f, s, now := setup(t, map[string]string{"every.trigger.yaml": cronTrigger("every", "*/15 * * * *", "")})
	next := s.Tick(*now)
	if f.count() != 0 || !next.Equal(time.Date(2026, 11, 20, 10, 15, 0, 0, time.UTC)) {
		t.Fatalf("before: %d runs, next %v", f.count(), next)
	}
	// Due: one run; the next time is a quarter of an hour later.
	*now = next
	next = s.Tick(*now)
	if f.count() != 1 || !next.Equal(time.Date(2026, 11, 20, 10, 30, 0, 0, time.UTC)) {
		t.Fatalf("at 10:15: %d runs, next %v", f.count(), next)
	}
	// Waking late (e.g. after sleep of the computer): missed times count once.
	f.running = map[string]bool{}
	*now = time.Date(2026, 11, 20, 11, 20, 0, 0, time.UTC)
	next = s.Tick(*now)
	if f.count() != 2 || !next.Equal(time.Date(2026, 11, 20, 11, 30, 0, 0, time.UTC)) {
		t.Fatalf("late: %d runs, next %v", f.count(), next)
	}
	list := s.List()
	if len(list) != 1 || list[0].Last == nil || list[0].Last.RunID != "run-2" || list[0].File != "triggers/every.trigger.yaml" || !list[0].Next.Equal(next) {
		t.Errorf("list %+v", list)
	}
}

// overlap: skip does not start a run while the previous one runs; allow does.
func TestSchedulerOverlap(t *testing.T) {
	_, f, s, now := setup(t, map[string]string{
		"skip.trigger.yaml":  cronTrigger("skip", "* * * * *", ""),
		"allow.trigger.yaml": cronTrigger("allow", "* * * * *", "  overlap: allow\n"),
	})
	*now = time.Date(2026, 11, 20, 10, 1, 0, 0, time.UTC)
	s.Tick(*now)
	*now = time.Date(2026, 11, 20, 10, 2, 0, 0, time.UTC)
	s.Tick(*now) // both runs of 10:01 still run
	if got := strings.Join(f.started, ","); got != "allow,skip,allow" {
		t.Errorf("started %s", got)
	}
	var skip Info
	for _, i := range s.List() {
		if i.Name == "skip" {
			skip = i
		}
	}
	if skip.Last == nil || !skip.Last.Skipped || !strings.Contains(strings.Join(f.logs, "\n"), `trigger "skip": skipped, the previous run run-2 is still running (overlap: skip)`) {
		t.Errorf("skip: %+v, logs %v", skip.Last, f.logs)
	}
	// Once it has ended, the next time starts a run again.
	f.running = map[string]bool{}
	*now = time.Date(2026, 11, 20, 10, 3, 0, 0, time.UTC)
	s.Tick(*now)
	if f.count() != 5 {
		t.Errorf("after the end: %v", f.started)
	}
}

// Disabled triggers and triggers with problems do not start runs; a failed start is recorded.
func TestSchedulerDisabledAndProblems(t *testing.T) {
	_, f, s, now := setup(t, map[string]string{
		"off.trigger.yaml":     cronTrigger("off", "* * * * *", "") + "enabled: false\n",
		"missing.trigger.yaml": strings.Replace(cronTrigger("missing", "* * * * *", ""), "workflow: job", "workflow: none", 1),
		"on.trigger.yaml":      cronTrigger("on", "* * * * *", ""),
	})
	if p := s.Problems(); len(p) != 1 || !strings.Contains(p.Error(), `missing.trigger.yaml:4:11: unknown workflow "none"`) {
		t.Errorf("problems %v", p)
	}
	if !strings.Contains(strings.Join(f.logs, "\n"), "triggers: 1 active, 1 disabled, 1 with problems") {
		t.Errorf("logs %v", f.logs)
	}
	f.fail = fmt.Errorf("limit reached")
	*now = time.Date(2026, 11, 20, 10, 1, 0, 0, time.UTC)
	s.Tick(*now)
	list := s.List()
	if len(list) != 2 || list[0].Name != "off" || list[0].Enabled || !list[0].Next.IsZero() || list[1].Last == nil || list[1].Last.Error != "limit reached" {
		t.Errorf("list %+v", list)
	}
}

// A warning in a file of the project (requires of a plugin in a development build) keeps
// no trigger from starting; only errors do.
func TestSchedulerProjectWarning(t *testing.T) {
	dir, f, s, now := setup(t, map[string]string{"every.trigger.yaml": cronTrigger("every", "* * * * *", "")})
	write(t, dir, "plugins/hello/hello.plugin.yaml", "kind: Plugin\napiVersion: runnel/v1\nversion: 1.0.0\nrequires: \">=1.0\"\nnamespace: hello\nexecutable: x\n")
	s.Reload()
	if p := s.Problems(); len(p) != 0 {
		t.Errorf("problems %v", p)
	}
	*now = time.Date(2026, 11, 20, 10, 1, 0, 0, time.UTC)
	s.Tick(*now)
	if f.count() != 1 {
		t.Errorf("%d runs, logs %v", f.count(), f.logs)
	}
}

// A project folder that fills up is reported once a day in the server log; too many files
// are an error of the triggers, and Folder tells it.
func TestSchedulerFolder(t *testing.T) {
	defer func(n int) { model.MaxProjectEntries = n }(model.MaxProjectEntries)
	model.MaxProjectEntries = 20
	dir, f, s, now := setup(t, nil)
	warnings := func() (n int) {
		for _, l := range f.logs {
			if strings.Contains(l, "of them in archive/; no run starts beyond 20") {
				n++
			}
		}
		return n
	}
	if size, err := s.Folder(); err != nil || size.Entries != 3 || warnings() != 0 {
		t.Fatalf("size %+v, %v, logs %v", size, err, f.logs)
	}
	for i := range 10 {
		write(t, dir, fmt.Sprintf("archive/%d.csv", i), "")
	}
	for range 3 { // a data file changes no trigger, but the size is read again
		if s.changed() {
			t.Error("a data file reloads the triggers")
		}
	}
	if size, err := s.Folder(); err != nil || size.Entries != 14 || warnings() != 1 {
		t.Errorf("size %+v, %v, logs %v", size, err, f.logs)
	}
	*now = now.Add(24 * time.Hour)
	s.changed()
	if warnings() != 2 {
		t.Errorf("a day later: %v", f.logs)
	}
	for i := range 10 {
		write(t, dir, fmt.Sprintf("archive/b%d.csv", i), "")
	}
	if !s.changed() {
		t.Error("too many files do not reload the triggers")
	}
	s.Reload()
	if _, err := s.Folder(); !errors.Is(err, model.ErrTooManyEntries) || warnings() != 2 || len(s.Problems()) != 1 {
		t.Errorf("too many files: %v, problems %v, logs %v", err, s.Problems(), f.logs)
	}
}

// Changed trigger files are picked up: a new schedule applies from now on.
func TestSchedulerReload(t *testing.T) {
	dir, f, s, now := setup(t, map[string]string{"t.trigger.yaml": cronTrigger("t", "0 12 * * *", "")})
	write(t, dir, "triggers/t.trigger.yaml", cronTrigger("t", "0 11 * * *", ""))
	// The modification time may not change within the resolution of the file system.
	if err := os.Chtimes(filepath.Join(dir, "triggers/t.trigger.yaml"), time.Now().Add(time.Minute), time.Now().Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if !s.changed() {
		t.Fatal("the change was not noticed")
	}
	s.Reload()
	if next := s.Tick(*now); !next.Equal(time.Date(2026, 11, 20, 11, 0, 0, 0, time.UTC)) || f.count() != 0 {
		t.Errorf("next %v", next)
	}
}

// Trigger files are found in any folder of the project (ADR 0032): a new one in another
// folder, a moved one and a second one with a used name are noticed on reload.
func TestSchedulerTriggersAnywhere(t *testing.T) {
	dir, f, s, now := setup(t, map[string]string{"t.trigger.yaml": cronTrigger("t", "0 12 * * *", "")})
	write(t, dir, "crm/import/nightly.trigger.yaml", cronTrigger("nightly", "0 11 * * *", ""))
	if !s.changed() {
		t.Fatal("the new trigger was not noticed")
	}
	s.Reload()
	names := func() string {
		var out []string
		for _, tr := range s.List() {
			out = append(out, tr.Name+"="+tr.File)
		}
		return strings.Join(out, " ")
	}
	if got := names(); got != "nightly=crm/import/nightly.trigger.yaml t=triggers/t.trigger.yaml" {
		t.Errorf("triggers %s", got)
	}
	*now = time.Date(2026, 11, 20, 11, 0, 0, 0, time.UTC)
	if s.Tick(*now); f.count() != 1 || f.started[0] != "nightly" {
		t.Errorf("runs %v", f.started)
	}

	// Moved to another folder: the same trigger, found at its new place.
	if err := os.Rename(filepath.Join(dir, "crm", "import", "nightly.trigger.yaml"), filepath.Join(dir, "nightly.trigger.yaml")); err != nil {
		t.Fatal(err)
	}
	s.Reload()
	if got := names(); got != "nightly=nightly.trigger.yaml t=triggers/t.trigger.yaml" {
		t.Errorf("after the move: %s", got)
	}

	// A second trigger with the same name: neither runs, both files are named.
	write(t, dir, "other/nightly.trigger.yaml", cronTrigger("nightly", "0 13 * * *", ""))
	s.Reload()
	if got := names(); got != "t=triggers/t.trigger.yaml" {
		t.Errorf("with a duplicate: %s", got)
	}
	var msgs []string
	for _, p := range s.Problems() {
		msgs = append(msgs, p.Error())
	}
	if got := strings.Join(msgs, "\n"); !strings.Contains(got, `nightly.trigger.yaml: trigger name "nightly" is also used by other/nightly.trigger.yaml`) ||
		!strings.Contains(got, `other/nightly.trigger.yaml: trigger name "nightly" is also used by nightly.trigger.yaml`) {
		t.Errorf("problems:\n%s", got)
	}
	// Hidden folders and plugin folders are left out.
	write(t, dir, ".backup/x.trigger.yaml", cronTrigger("x", "0 1 * * *", ""))
	write(t, dir, "plugins/iban/iban.plugin.yaml", "kind: Plugin\n")
	write(t, dir, "plugins/iban/y.trigger.yaml", cronTrigger("y", "0 1 * * *", ""))
	s.Reload()
	if got := names(); got != "t=triggers/t.trigger.yaml" {
		t.Errorf("hidden or in a plugin: %s", got)
	}
}

func intervalTrigger(_, every, extra string) string {
	return fmt.Sprintf("kind: Trigger\napiVersion: runnel/v1\ntype: interval\nworkflow: job\nwith:\n  every: %s\n%s", every, extra)
}

func fileTrigger(_, extra string) string {
	return fmt.Sprintf("kind: Trigger\napiVersion: runnel/v1\ntype: file\nworkflow: job\nwith:\n  folder: inbox\n  pattern: \"*.csv\"\n  param: FILE\n%s", extra)
}

// An interval trigger runs first one interval after the start, then at each interval;
// reloading an unchanged trigger keeps its next time.
func TestSchedulerInterval(t *testing.T) {
	start := time.Date(2026, 11, 20, 10, 0, 30, 0, time.UTC)
	dir, f, s, now := setup(t, map[string]string{"poll.trigger.yaml": intervalTrigger("poll", "10m", "")})
	if next := s.Tick(*now); f.count() != 0 || !next.Equal(start.Add(10*time.Minute)) {
		t.Fatalf("at the start: %d runs, next %v", f.count(), next)
	}
	*now = start.Add(10 * time.Minute)
	if next := s.Tick(*now); f.count() != 1 || !next.Equal(start.Add(20*time.Minute)) {
		t.Fatalf("after one interval: %d runs, next %v", f.count(), next)
	}
	// Another trigger file changes: the interval keeps its time.
	write(t, dir, "triggers/other.trigger.yaml", cronTrigger("other", "0 0 1 1 *", ""))
	*now = start.Add(15 * time.Minute)
	s.Reload()
	if next := s.Tick(*now); !next.Equal(start.Add(20 * time.Minute)) {
		t.Errorf("after reload: next %v", next)
	}
	if list := s.List(); list[1].Schedule != "every 10m" || list[1].Timezone != "" {
		t.Errorf("info %+v", list[1])
	}
}

// pollFiles advances the clock by the poll interval and runs the due checks.
func pollFiles(s *Scheduler, now *time.Time) {
	*now = now.Add(model.DefaultFileInterval)
	s.Tick(*now)
}

// A file trigger starts one run per new file once the file is unchanged over two
// checks; the path is given in the parameter. Changed files count again.
func TestSchedulerFileEach(t *testing.T) {
	dir, f, s, now := setup(t, map[string]string{"in.trigger.yaml": fileTrigger("in", "  overlap: allow\n")})
	inbox := filepath.Join(dir, "inbox")
	write(t, dir, "inbox/b.csv", "1")
	write(t, dir, "inbox/A.CSV", "1")
	write(t, dir, "inbox/c.txt", "1")
	s.Tick(*now) // files there at the start are processed, but first seen
	if f.count() != 0 {
		t.Fatalf("first check: %v", f.started)
	}
	pollFiles(s, now)
	if f.count() != 2 || f.params[0]["FILE"] != filepath.Join(inbox, "A.CSV") || f.params[1]["FILE"] != filepath.Join(inbox, "b.csv") {
		t.Fatalf("second check: %v", f.params)
	}
	pollFiles(s, now)
	if f.count() != 2 {
		t.Fatalf("processed again: %v", f.params)
	}
	// A file still being written waits until it is unchanged.
	write(t, dir, "inbox/d.csv", "1")
	pollFiles(s, now)
	write(t, dir, "inbox/d.csv", "12")
	pollFiles(s, now)
	if f.count() != 2 {
		t.Fatalf("growing file: %v", f.params)
	}
	pollFiles(s, now)
	if f.count() != 3 || f.params[2]["FILE"] != filepath.Join(inbox, "d.csv") {
		t.Fatalf("written file: %v", f.params)
	}
	// A changed file counts as new.
	write(t, dir, "inbox/b.csv", "22")
	pollFiles(s, now)
	pollFiles(s, now)
	if f.count() != 4 || f.params[3]["FILE"] != filepath.Join(inbox, "b.csv") {
		t.Errorf("changed file: %v", f.params)
	}
	last := s.List()[0].Last
	if last == nil || last.RunID != "run-4" || len(last.Files) != 1 || !strings.Contains(strings.Join(f.logs, "\n"), `trigger "in": started workflow job for b.csv, run run-4`) {
		t.Errorf("last %+v, logs %v", last, f.logs)
	}
}

// overlap (skip by default): while a run runs, ready files wait and are started one
// after the other; a rejected start is tried again at the next check, logged once.
func TestSchedulerFileOverlapAndErrors(t *testing.T) {
	dir, f, s, now := setup(t, map[string]string{"in.trigger.yaml": fileTrigger("in", "")})
	write(t, dir, "inbox/a.csv", "1")
	write(t, dir, "inbox/b.csv", "1")
	s.Tick(*now)
	pollFiles(s, now)
	if f.count() != 1 {
		t.Fatalf("one at a time: %v", f.started)
	}
	pollFiles(s, now)
	if f.count() != 1 || !s.List()[0].Last.Skipped {
		t.Fatalf("while running: %v", f.started)
	}
	f.running = map[string]bool{}
	f.fail = fmt.Errorf("limit reached")
	pollFiles(s, now)
	pollFiles(s, now)
	if n := strings.Count(strings.Join(f.logs, "\n"), "limit reached"); n != 1 {
		t.Errorf("logged %d times: %v", n, f.logs)
	}
	f.fail = nil
	pollFiles(s, now)
	if f.count() != 2 || f.params[1]["FILE"] != filepath.Join(dir, "inbox", "b.csv") {
		t.Errorf("after the error: %v", f.params)
	}
}

// mode: batch starts one run for all ready files with their paths as a JSON list;
// existing: ignore leaves the files there at the start alone.
func TestSchedulerFileBatchIgnore(t *testing.T) {
	dir, f, s, now := setup(t, map[string]string{"in.trigger.yaml": strings.Replace(fileTrigger("in", "  mode: batch\n  existing: ignore\n"), "param: FILE", "param: FILES", 1)})
	write(t, dir, "inbox/old.csv", "1")
	s.Tick(*now)
	pollFiles(s, now)
	if f.count() != 0 {
		t.Fatalf("existing file processed: %v", f.params)
	}
	write(t, dir, "inbox/x.csv", "1")
	write(t, dir, "inbox/y.csv", "1")
	pollFiles(s, now)
	pollFiles(s, now)
	var files []string
	if f.count() != 1 || json.Unmarshal([]byte(f.params[0]["FILES"]), &files) != nil || len(files) != 2 || filepath.Base(files[1]) != "y.csv" {
		t.Fatalf("batch: %v", f.params)
	}
	if !strings.Contains(strings.Join(f.logs, "\n"), "for 2 files, run run-1") {
		t.Errorf("logs %v", f.logs)
	}
}

// A missing folder is logged once and watched again once it is there; reloading the
// unchanged trigger keeps the processed files.
func TestSchedulerFileFolderAndReload(t *testing.T) {
	dir, f, s, now := setup(t, map[string]string{"in.trigger.yaml": fileTrigger("in", "")})
	s.Tick(*now)
	pollFiles(s, now)
	if n := strings.Count(strings.Join(f.logs, "\n"), "inbox not found; trying again every 10s"); n != 1 {
		t.Errorf("logged %d times: %v", n, f.logs)
	}
	write(t, dir, "inbox/a.csv", "1")
	pollFiles(s, now)
	pollFiles(s, now)
	if f.count() != 1 || !strings.Contains(strings.Join(f.logs, "\n"), "can be read again") {
		t.Fatalf("after creating the folder: %v %v", f.started, f.logs)
	}
	write(t, dir, "triggers/other.trigger.yaml", cronTrigger("other", "0 0 1 1 *", ""))
	s.Reload()
	pollFiles(s, now)
	pollFiles(s, now)
	if f.count() != 1 {
		t.Errorf("processed again after reload: %v", f.params)
	}
	if info := s.List()[0]; info.Schedule != "new *.csv in inbox" || info.Next.IsZero() {
		t.Errorf("info %+v", info)
	}
}

// history: of a cron trigger goes with its runs (S26c); without it all runs are kept.
func TestSchedulerHistory(t *testing.T) {
	_, f, s, now := setup(t, map[string]string{
		"a.trigger.yaml": cronTrigger("a", "*/15 * * * *", "  history: errors\n"),
		"b.trigger.yaml": cronTrigger("b", "*/15 * * * *", ""),
	})
	*now = s.Tick(*now)
	s.Tick(*now)
	f.mu.Lock()
	defer f.mu.Unlock()
	got := map[string]string{}
	for i, name := range f.started {
		got[name] = f.requests[i].History
	}
	if len(got) != 2 || got["a"] != "errors" || got["b"] != "all" {
		t.Errorf("history %v", got)
	}
}

// A trigger names its workflow (ADR 0032): moving the workflow to another folder is
// noticed and the trigger starts it at its new place; a removed workflow makes the
// trigger a problem.
func TestSchedulerTargetMoved(t *testing.T) {
	dir, _, s, _ := setup(t, map[string]string{"on.trigger.yaml": cronTrigger("on", "* * * * *", "")})
	if list := s.List(); len(list) != 1 || list[0].Workflow != "job" || list[0].Pipeline != "" || list[0].Target != "workflows/job.workflow.yaml" {
		t.Fatalf("list %+v", list)
	}
	if err := os.MkdirAll(filepath.Join(dir, "jobs"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(dir, "workflows", "job.workflow.yaml"), filepath.Join(dir, "jobs", "job.workflow.yaml")); err != nil {
		t.Fatal(err)
	}
	if !s.changed() {
		t.Fatal("the move was not noticed")
	}
	s.Reload()
	if list := s.List(); len(list) != 1 || list[0].Target != "jobs/job.workflow.yaml" {
		t.Errorf("after the move: %+v", list)
	}
	if err := os.Rename(filepath.Join(dir, "jobs", "job.workflow.yaml"), filepath.Join(dir, "jobs", "other.workflow.yaml")); err != nil {
		t.Fatal(err)
	}
	s.Reload()
	if p := s.Problems(); len(s.List()) != 0 || !strings.Contains(p.Error(), `on.trigger.yaml:4:11: unknown workflow "job"`) {
		t.Errorf("after the rename: %+v %v", s.List(), p)
	}
}

// A composite action (ADR 0034) added or changed reloads the triggers, so that their
// checks and runs use it.
func TestSchedulerCompositeActionChanged(t *testing.T) {
	dir, _, s, _ := setup(t, map[string]string{"on.trigger.yaml": cronTrigger("on", "* * * * *", "")})
	file := filepath.Join(dir, "actions", "greet.action.yaml")
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte("label: A\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if !s.changed() {
		t.Fatal("the new composite action was not noticed")
	}
	s.Reload()
	if err := os.WriteFile(file, []byte("label: Changed\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if !s.changed() {
		t.Error("the changed composite action was not noticed")
	}
}

// broken is appended to a file to give it a syntax error.
const broken = "\nbroken: [\n"

const goodJob = "kind: Workflow\napiVersion: runnel/v1\nparameters:\n  - { name: FILE }\n  - { name: FILES, type: json }\nactions:\n  - { id: start, type: core.start }\n"

// poll does what Run does when it looks for changes and reports whether it reloaded.
func poll(s *Scheduler, now *time.Time) bool {
	*now = now.Add(PollInterval)
	changed := s.changed()
	if changed {
		s.Reload()
	}
	return changed
}

// A trigger left out because its target has errors works again once the target is
// repaired; nothing else has to change.
func TestSchedulerTargetRepaired(t *testing.T) {
	dir, _, s, now := setup(t, map[string]string{"on.trigger.yaml": cronTrigger("on", "* * * * *", "")})
	write(t, dir, "workflows/job.workflow.yaml", goodJob+broken)
	s.Reload()
	if len(s.List()) != 0 || len(s.Problems()) != 1 {
		t.Fatalf("broken target: %+v %v", s.List(), s.Problems())
	}
	if poll(s, now) {
		t.Error("reloaded although the problem is the same")
	}
	write(t, dir, "workflows/job.workflow.yaml", goodJob)
	if !poll(s, now) || len(s.List()) != 1 || len(s.Problems()) != 0 {
		t.Errorf("repaired target: %+v %v", s.List(), s.Problems())
	}
}

// The same for a token that is set later.
func TestSchedulerSecretSetLater(t *testing.T) {
	_, _, s, now := setup(t, map[string]string{"hook.trigger.yaml": "kind: Trigger\napiVersion: runnel/v1\ntype: http\nworkflow: job\nwith:\n  method: POST\n  path: /job\n  auth: { token: \"${env:RUNNEL_TEST_LATE_TOKEN}\" }\n"})
	if len(s.List()) != 0 || len(s.Problems()) == 0 {
		t.Fatalf("without the token: %+v %v", s.List(), s.Problems())
	}
	t.Setenv("RUNNEL_TEST_LATE_TOKEN", strings.Repeat("x", 40))
	if !poll(s, now) || len(s.List()) != 1 {
		t.Errorf("with the token: %+v %v", s.List(), s.Problems())
	}
}

// A file trigger left out for a while, because its file or its target has errors, does
// not process its files again, and it does not miss those that came in the meantime.
func TestSchedulerFileKeepsProcessed(t *testing.T) {
	for _, existing := range []string{"process", "ignore"} {
		for _, file := range []string{"triggers/in.trigger.yaml", "workflows/job.workflow.yaml"} {
			t.Run(existing+" "+file, func(t *testing.T) {
				trigger := fileTrigger("in", "  existing: "+existing+"\n")
				dir, f, s, now := setup(t, map[string]string{"in.trigger.yaml": trigger})
				write(t, dir, "inbox/first.txt", "") // the folder
				pollFiles(s, now)
				write(t, dir, "inbox/a.csv", "1")
				for range 3 {
					pollFiles(s, now)
				}
				if f.count() != 1 {
					t.Fatalf("before: %v", f.params)
				}
				good := map[string]string{"triggers/in.trigger.yaml": trigger, "workflows/job.workflow.yaml": goodJob}[file]
				write(t, dir, file, good+broken)
				s.Reload()
				if len(s.List()) != 0 {
					t.Fatalf("still active: %+v", s.List())
				}
				f.running = map[string]bool{}
				write(t, dir, "inbox/b.csv", "2")
				write(t, dir, file, good)
				s.Reload()
				for range 3 {
					pollFiles(s, now)
				}
				if f.count() != 2 || !strings.HasSuffix(f.params[1]["FILE"], "b.csv") {
					t.Errorf("after: %v", f.params)
				}
			})
		}
	}
}

// overlap: skip still knows the running run after the trigger was left out for a while.
func TestSchedulerOverlapAfterProblem(t *testing.T) {
	trigger := cronTrigger("on", "* * * * *", "  overlap: skip\n")
	dir, f, s, now := setup(t, map[string]string{"on.trigger.yaml": trigger})
	*now = now.Add(time.Minute)
	s.Tick(*now)
	write(t, dir, "triggers/on.trigger.yaml", trigger+broken)
	s.Reload()
	write(t, dir, "triggers/on.trigger.yaml", trigger)
	s.Reload()
	*now = now.Add(time.Minute)
	s.Tick(*now)
	if l := s.List(); f.count() != 1 || len(l) != 1 || l[0].Last == nil || !l[0].Last.Skipped {
		t.Errorf("%d runs, %+v", f.count(), l)
	}
}

// A removed trigger is forgotten: the same name later is a new trigger.
func TestSchedulerRemovedIsForgotten(t *testing.T) {
	trigger := fileTrigger("in", "")
	dir, f, s, now := setup(t, map[string]string{"in.trigger.yaml": trigger})
	write(t, dir, "inbox/a.csv", "1")
	for range 3 {
		pollFiles(s, now)
	}
	if err := os.Remove(filepath.Join(dir, "triggers", "in.trigger.yaml")); err != nil {
		t.Fatal(err)
	}
	s.Reload()
	write(t, dir, "triggers/in.trigger.yaml", trigger)
	s.Reload()
	f.running = map[string]bool{}
	for range 3 {
		pollFiles(s, now)
	}
	if f.count() != 2 {
		t.Errorf("runs: %v", f.params)
	}
}

// A request that is read while the triggers are loaded again counts for
// maxConcurrentRuns.
func TestHTTPLimitAcrossReload(t *testing.T) {
	_, _, s, _ := setup(t, map[string]string{"hook.trigger.yaml": "kind: Trigger\napiVersion: runnel/v1\ntype: http\nworkflow: job\nwith:\n  method: POST\n  path: /job\n  auth: none\n  maxConcurrentRuns: 1\n"})
	before := s.entries[0]
	s.Reload()
	if _, herr := s.http.start(before, StartRequest{}); herr != nil {
		t.Fatal(herr)
	}
	if _, herr := s.http.start(s.entries[0], StartRequest{}); herr == nil || herr.status != 429 {
		t.Errorf("a second run was started: %+v", herr)
	}
}
