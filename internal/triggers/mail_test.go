package triggers

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/runnelhq/runnel/internal/actions/mail"
	"github.com/runnelhq/runnel/internal/model"
)

// mailTest is a scheduler with one mail trigger, a mailbox in memory and runs that end when the
// test says so.
type mailTest struct {
	t   *testing.T
	dir string
	s   *Scheduler

	mu       sync.Mutex
	now      time.Time
	folders  map[string][]string // ids of the mails, the oldest first
	read     map[string]bool
	unread   bool // the trigger only sees unread mails
	down     error
	noMove   error
	targets  []string // folders CheckTargets was asked for
	moves    int
	ids      []string // mail of each run
	starts   []StartRequest
	refuse   error
	runs     map[string]chan string // running runs
	logs     []string
	opened   int
	limits   []int
	onlyThen []string // mails that match the filters; nil: all
}

func mailTriggerSource(with string) string {
	return "kind: Trigger\napiVersion: runnel/v1\ntype: mail\nworkflow: job\nwith:\n  connection: box\n" + with
}

func newMailTest(t *testing.T, with string) *mailTest {
	t.Helper()
	m := &mailTest{t: t, dir: t.TempDir(), now: time.Date(2026, 12, 1, 8, 0, 0, 0, time.UTC),
		folders: map[string][]string{}, read: map[string]bool{}, runs: map[string]chan string{}, unread: strings.Contains(with, "after: read")}
	write(t, m.dir, "project.yaml", "kind: Project\napiVersion: runnel/v1\nname: p\n")
	write(t, m.dir, "connections/box.connection.yaml", "kind: Connection\napiVersion: runnel/v1\ntype: imap\nwith: { host: h, user: u, password: \"${env:P}\" }\n")
	write(t, m.dir, "workflows/job.workflow.yaml", simpleWorkflow)
	write(t, m.dir, "triggers/in.trigger.yaml", mailTriggerSource(with))
	m.s = New(Options{Dir: m.dir, Start: m.start, Running: m.running, Log: m.log, Now: m.time})
	m.s.open = func(context.Context, *model.Trigger) (mailbox, func(string) string, error) {
		m.mu.Lock()
		defer m.mu.Unlock()
		m.opened++
		return m, func(s string) string { return strings.ReplaceAll(s, "hunter2", "***") }, m.down
	}
	m.s.Reload()
	if p := m.s.Problems(); p.HasErrors() {
		t.Fatal(p)
	}
	return m
}

func (m *mailTest) time() time.Time {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.now
}

func (m *mailTest) log(s string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.logs = append(m.logs, s)
}

func (m *mailTest) running(id string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.runs[id] != nil
}

func (m *mailTest) start(_ *model.Trigger, r StartRequest) (Started, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.starts = append(m.starts, r)
	if m.refuse != nil {
		return Started{}, m.refuse
	}
	m.ids = append(m.ids, r.Trigger["mail"].(map[string]any)["id"].(string))
	id := fmt.Sprintf("run-%d", len(m.ids))
	done := make(chan string, 1)
	m.runs[id] = done
	return Started{ID: id, Wait: func(context.Context) (Outcome, bool) { return Outcome{Status: <-done}, true }}, nil
}

// end ends run n (1, 2, …) with status.
func (m *mailTest) end(n int, status string) {
	m.t.Helper()
	m.mu.Lock()
	defer m.mu.Unlock()
	id := fmt.Sprintf("run-%d", n)
	done := m.runs[id]
	if done == nil {
		m.t.Fatalf("%s is not running", id)
	}
	delete(m.runs, id)
	done <- status
}

func (m *mailTest) put(folder string, ids ...string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.folders[folder] = append(m.folders[folder], ids...)
}

func (m *mailTest) set(change func()) {
	m.mu.Lock()
	defer m.mu.Unlock()
	change()
}

// List implements mailbox like the others below.
func (m *mailTest) List(_ context.Context, known []string, limit int) (out []mail.Mail, there map[string]bool, err error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.limits = append(m.limits, limit)
	there = map[string]bool{}
	for i, id := range m.folders["INBOX"] {
		switch {
		case m.unread && m.read[id] || m.onlyThen != nil && !slices.Contains(m.onlyThen, id):
		case slices.Contains(known, id):
			there[id] = true
		case len(out) < limit:
			out = append(out, mail.Mail{ID: id, Received: m.now.Add(time.Duration(i-1000) * time.Hour), Data: map[string]any{"id": id, "subject": "about " + id}})
		}
	}
	return out, there, nil
}

func (m *mailTest) There(_ context.Context, ids []string) (map[string]bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := map[string]bool{}
	for _, id := range ids {
		if slices.Contains(m.folders["INBOX"], id) {
			out[id] = true
		}
	}
	return out, nil
}

func (m *mailTest) CheckTargets(_ context.Context, folders []string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.targets = append(m.targets, folders...)
	for _, f := range folders {
		if _, ok := m.folders[f]; !ok {
			return fmt.Errorf("folder %q does not exist", f)
		}
	}
	return nil
}

func (m *mailTest) Move(_ context.Context, id, folder string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.moves++
	if m.noMove != nil {
		return m.noMove
	}
	m.folders["INBOX"] = slices.DeleteFunc(m.folders["INBOX"], func(s string) bool { return s == id })
	m.folders[folder] = append(m.folders[folder], id)
	return nil
}

func (m *mailTest) MarkRead(_ context.Context, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.read[id] = true
	return nil
}

func (m *mailTest) Close() {}

// settle waits until no look into the folder is running.
func (m *mailTest) settle() {
	m.t.Helper()
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(time.Millisecond) {
		m.s.mu.Lock()
		w := m.s.entries[0].mails
		idle := w == nil || !w.busy
		if w != nil {
			for _, x := range w.mails { // a run that has ended, but was not noticed yet
				idle = idle && (x.stage != mailRunning || m.running(x.run))
			}
		}
		m.s.mu.Unlock()
		if idle {
			return
		}
		if time.Now().After(deadline) {
			m.t.Fatal("the scheduler is still busy")
		}
	}
}

// pass moves the clock and lets the scheduler look if it is time.
func (m *mailTest) pass(d time.Duration) {
	m.t.Helper()
	m.set(func() { m.now = m.now.Add(d) })
	m.s.Tick(m.time())
	m.settle()
}

// want checks the mails of the runs so far and the mails in the folders ("INBOX=b Done=a").
func (m *mailTest) want(ids, folders string) {
	m.t.Helper()
	m.mu.Lock()
	defer m.mu.Unlock()
	if got := strings.Join(m.ids, " "); got != ids {
		m.t.Errorf("runs for %q, want %q", got, ids)
	}
	for f := range strings.FieldsSeq(folders) {
		name, want, _ := strings.Cut(f, "=")
		if got := strings.Join(m.folders[name], ","); got != want {
			m.t.Errorf("%s has %q, want %q", name, got, want)
		}
	}
}

// logged returns how many messages contain text.
func (m *mailTest) logged(text string) (n int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, l := range m.logs {
		if strings.Contains(l, text) {
			n++
		}
	}
	return n
}

// Each mail starts one run, the oldest first, and the next one follows right after it; a mail
// is moved when its run has succeeded.
func TestMailTrigger(t *testing.T) {
	m := newMailTest(t, "  moveTo: Done\n")
	m.put("INBOX", "a", "b")
	m.put("Done")
	m.pass(0)
	m.pass(5 * time.Minute) // a is running
	m.want("a", "INBOX=a,b Done=")
	if r := m.starts[0]; r.Trigger["mail"].(map[string]any)["subject"] != "about a" || r.History != model.HistoryAll {
		t.Errorf("%+v", r)
	}
	m.end(1, "succeeded")
	m.settle()
	m.want("a b", "INBOX=b Done=a")
	m.end(2, "succeeded")
	m.settle()
	m.pass(time.Minute)
	m.want("a b", "INBOX= Done=a,b")
	m.put("INBOX", "a") // put back
	m.pass(30 * time.Second)
	m.want("a b", "")
	m.pass(30 * time.Second)
	m.want("a b a", "")
	if n := m.logged("about") + m.logged("skipped"); n != 0 {
		t.Errorf("logs %q", m.logs)
	}
}

// A mail whose run fails is tried again after the wait, others do not wait for it; after the
// last attempt it goes to failedTo.
func TestMailTriggerRetry(t *testing.T) {
	m := newMailTest(t, "  moveTo: Done\n  failedTo: Failed\n  retry: { attempts: 3, backoff: 2m, strategy: exponential }\n")
	m.put("INBOX", "a", "b")
	m.put("Done")
	m.put("Failed")
	m.pass(0)
	m.end(1, "failed")
	m.settle()
	m.want("a b", "INBOX=a,b")
	m.end(2, "succeeded")
	m.settle()
	m.pass(119 * time.Second)
	m.want("a b", "INBOX=a Done=b")
	m.pass(time.Second)
	m.want("a b a", "")
	m.end(3, "cancelled")
	m.settle()
	m.pass(239 * time.Second)
	m.want("a b a", "")
	m.pass(time.Second)
	m.want("a b a a", "INBOX=a")
	m.end(4, "failed")
	m.settle()
	m.want("a b a a", "INBOX= Failed=a")
	if m.logged("run run-4 failed, the last of 3 for its mail; the mail was moved to Failed") != 1 {
		t.Errorf("logs %q", m.logs)
	}
	// Put back, it starts with the first attempt.
	m.set(func() { m.folders["INBOX"], m.folders["Failed"] = []string{"a"}, nil })
	m.pass(time.Minute)
	m.end(5, "failed")
	m.settle()
	m.want("a b a a a", "INBOX=a Failed=")
}

// Without failedTo a mail is left out after the last attempt; another trigger file with the
// same folder does not change that.
func TestMailTriggerLeftOut(t *testing.T) {
	m := newMailTest(t, "  moveTo: Done\n  retry: { attempts: 1 }\n")
	m.put("INBOX", "a", "b")
	m.put("Done")
	m.pass(0)
	m.end(1, "failed")
	m.settle()
	m.end(2, "succeeded")
	m.settle()
	m.pass(time.Hour)
	write(t, m.dir, "triggers/in.trigger.yaml", mailTriggerSource("  moveTo: Done\n  retry: { attempts: 5 }\n"))
	m.s.Reload()
	m.pass(time.Hour)
	m.want("a b", "INBOX=a Done=b")
	if m.logged("the mail stays in INBOX and is left out until the server starts again") != 1 {
		t.Errorf("logs %q", m.logs)
	}
}

// The run has succeeded, but the mail cannot be moved: only that is tried again.
func TestMailTriggerMoveFails(t *testing.T) {
	m := newMailTest(t, "  moveTo: Done\n")
	m.put("INBOX", "a")
	m.put("Done")
	m.pass(0)
	m.set(func() { m.noMove = errors.New("over quota") })
	m.end(1, "succeeded")
	m.settle()
	m.pass(time.Minute)
	m.pass(time.Minute)
	m.want("a", "INBOX=a")
	if m.moves != 3 || m.logged("the mail of run run-1 was not put away: over quota; trying again every 1m") != 1 {
		t.Errorf("%d moves, logs %q", m.moves, m.logs)
	}
	m.set(func() { m.noMove = nil })
	m.pass(time.Minute)
	m.pass(time.Minute)
	m.want("a", "INBOX= Done=a")
	if m.logged("the mailbox works again") != 1 {
		t.Errorf("logs %q", m.logs)
	}
}

// The workflow has moved the mail itself: it is done.
func TestMailTriggerMovedByRun(t *testing.T) {
	for _, status := range []string{"succeeded", "failed"} {
		m := newMailTest(t, "  moveTo: Done\n")
		m.put("INBOX", "a")
		m.put("Done")
		m.pass(0)
		m.set(func() { m.folders["INBOX"], m.folders["Other"] = nil, []string{"a"} })
		m.end(1, status)
		m.settle()
		m.pass(time.Hour)
		m.want("a", "INBOX= Done= Other=a")
		if m.moves != 0 || len(m.s.entries[0].mails.mails) != 0 || m.logged("not put away") != 0 {
			t.Errorf("%s: %d moves, logs %q", status, m.moves, m.logs)
		}
	}
}

// Without the folders of moveTo and failedTo nothing starts.
func TestMailTriggerFolders(t *testing.T) {
	m := newMailTest(t, "  moveTo: Done\n  failedTo: Failed\n")
	m.put("INBOX", "a")
	m.put("Done")
	m.pass(0)
	m.pass(time.Minute)
	m.want("", "INBOX=a")
	if m.logged(`trigger "in": folder "Failed" does not exist; trying again every 1m`) != 1 {
		t.Errorf("logs %q", m.logs)
	}
	if last := m.s.List()[0].Last; last == nil || !strings.Contains(last.Error, "Failed") {
		t.Errorf("%+v", last)
	}
	m.put("Failed")
	m.pass(time.Minute)
	m.want("a", "")
	n := len(m.targets)
	m.end(1, "succeeded")
	m.settle()
	m.pass(time.Minute)
	if len(m.targets) != n {
		t.Error("the folders are checked at each look")
	}
}

// A mailbox that cannot be reached is reported once; the trigger goes on.
func TestMailTriggerUnreachable(t *testing.T) {
	m := newMailTest(t, "  moveTo: Done\n  interval: 30s\n")
	m.put("INBOX", "a")
	m.put("Done")
	for port := range 3 { // the port of the own side differs
		m.set(func() { m.down = fmt.Errorf("connection box: read 127.0.0.1:%d hunter2: refused", 4000+port) })
		m.pass(30 * time.Second)
	}
	if m.opened != 3 || m.logged("refused; trying again every 30s") != 1 || m.logged("hunter2") != 0 {
		t.Errorf("%d looks, logs %q", m.opened, m.logs)
	}
	m.set(func() { m.down = nil })
	m.pass(30 * time.Second)
	m.want("a", "")
}

// A run that cannot start is no attempt; its reason is logged once, also between runs that
// start.
func TestMailTriggerNotStarted(t *testing.T) {
	m := newMailTest(t, "  moveTo: Done\n  overlap: allow\n  retry: { attempts: 1 }\n")
	m.put("INBOX", "a", "b", "c")
	m.put("Done")
	m.set(func() { m.refuse = errors.New("too many runs") })
	m.pass(0)
	m.pass(time.Minute)
	if len(m.starts) != 2 || m.starts[0].Before != "" || m.starts[1].Before != "too many runs" || m.logged("too many runs") != 1 {
		t.Errorf("starts %+v, logs %q", m.starts, m.logs)
	}
	m.want("", "INBOX=a,b,c")
	m.set(func() { m.refuse = nil })
	m.pass(time.Minute)
	m.want("a b c", "")
	if slices.Max(m.limits) != maxNewMails {
		t.Errorf("limits %v", m.limits)
	}
	// All ended at the same time.
	m.end(2, "succeeded")
	m.end(1, "succeeded")
	m.end(3, "failed")
	m.settle()
	m.pass(time.Minute)
	m.want("a b c", "INBOX=c")
}

// after: read marks the mails and sees only unread ones.
func TestMailTriggerRead(t *testing.T) {
	m := newMailTest(t, "  after: read\n  folder: INBOX\n")
	m.put("INBOX", "a", "b")
	m.pass(0)
	m.set(func() { m.read["a"] = true }) // someone opens it while its run fails
	m.end(1, "failed")
	m.settle()
	m.end(2, "succeeded")
	m.settle()
	m.pass(5 * time.Minute)
	m.want("a b a", "INBOX=a,b")
	if !m.read["b"] || m.moves != 0 {
		t.Errorf("read %v, %d moves", m.read, m.moves)
	}
}

// The server stops: mails of runs that have ended are still put away, those of cancelled runs
// stay for the next start, and no more runs start.
func TestMailTriggerShutdown(t *testing.T) {
	m := newMailTest(t, "  moveTo: Done\n  failedTo: Failed\n  overlap: allow\n  retry: { attempts: 1 }\n")
	m.put("INBOX", "a", "b", "c")
	m.put("Done")
	m.put("Failed")
	m.pass(0)
	m.put("INBOX", "d")
	m.s.StopMails(false)
	m.end(1, "failed")
	m.settle()
	m.s.StopMails(true)
	m.end(2, "succeeded")
	m.end(3, "cancelled")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	m.s.SettleMails(ctx)
	if ctx.Err() != nil {
		t.Fatal("not settled")
	}
	m.pass(time.Hour)
	m.want("a b c", "INBOX=c,d Done=b Failed=a")
}

// A trigger that is disabled or removed during a run starts nothing more; disabled, it still
// puts the mail away.
func TestMailTriggerDisabled(t *testing.T) {
	m := newMailTest(t, "  moveTo: Done\n")
	m.put("INBOX", "a", "b")
	m.put("Done")
	m.pass(0)
	write(t, m.dir, "triggers/in.trigger.yaml", strings.Replace(mailTriggerSource("  moveTo: Done\n"), "with:", "enabled: false\nwith:", 1))
	m.s.Reload()
	m.end(1, "succeeded")
	m.settle()
	m.want("a", "INBOX=b Done=a")
	if !m.s.Tick(m.time()).IsZero() {
		t.Error("a disabled trigger has a next time")
	}
}

func TestCheckMailTrigger(t *testing.T) {
	dir := project(t, map[string]string{
		"workflows/job.workflow.yaml":        simpleWorkflow,
		"connections/box.connection.yaml":    "kind: Connection\napiVersion: runnel/v1\ntype: imap\nwith: { host: h, user: u, password: \"${env:P}\" }\n",
		"connections/graph.connection.yaml":  "kind: Connection\napiVersion: runnel/v1\ntype: m365\nwith: { tenant: t, clientId: c, clientSecret: \"${env:P}\", site: x.sharepoint.com }\n",
		"connections/db.connection.yaml":     "kind: Connection\napiVersion: runnel/v1\ntype: sqlite\nwith: { path: x.db }\n",
		"environments/dev.environment.yaml":  "kind: Environment\napiVersion: runnel/v1\nvariables: { MAILBOX: box }\n",
		"environments/prod.environment.yaml": "kind: Environment\napiVersion: runnel/v1\nvariables: { MAILBOX: db }\n",
	})
	p, err := model.LoadProject(dir)
	if p == nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ old, new, env, want string }{
		{"box", "box", "", ""},
		{"box", "nobox", "", `6:15: error: connection "nobox" not found`},
		{"box", "db", "", "connection db has type sqlite, not imap or m365"},
		{"box", "graph", "", "connection graph names no mailbox: set mailbox in it"},
		{"box", "${MAILBOX}", "dev", ""},
		{"box", "${MAILBOX}", "prod", "connection db has type sqlite"},
		{"box", "${NOPE}", "dev", "connection: "},
		{"moveTo: Done", "after: read", "", "warning: after: read only sees unread mails"},
		{"moveTo: Done", "moveTo: Done\n  from: Ada", "", "from: "},
		{"moveTo: Done", "moveTo: Done\n  attachments: \"[\"", "", "attachments: "},
	} {
		src := strings.Replace(mailTriggerSource("  moveTo: Done\n"), c.old, c.new, 1)
		tr, err := model.ParseTrigger("triggers/in.trigger.yaml", []byte(src))
		if err != nil {
			t.Fatal(err)
		}
		errs := CheckTrigger(tr, p, blocksOf(t, dir), nil, c.env)
		if c.want == "" && len(errs) > 0 || c.want != "" && !strings.Contains(fmt.Sprint(errs), strings.TrimPrefix(c.want, "6:15: error: ")) && !strings.Contains(fmt.Sprint(errs), c.want) {
			t.Errorf("%s: %v", c.new, errs)
		}
	}
}
