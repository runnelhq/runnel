package triggers

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/runnelhq/runnel/internal/actions/mail"
	"github.com/runnelhq/runnel/internal/model"
	"github.com/runnelhq/runnel/internal/runs/prepare"
)

const (
	// maxNewMails are the most new mails a look into the folder takes.
	maxNewMails = 100
	// mailTimeout limits a look into the folder with everything that follows.
	mailTimeout = 10 * time.Minute
)

// mailbox is the open mailbox of a mail trigger (mail.Watched; tests use their own).
type mailbox interface {
	List(ctx context.Context, known []string, limit int) ([]mail.Mail, map[string]bool, error)
	There(ctx context.Context, ids []string) (map[string]bool, error)
	CheckTargets(ctx context.Context, folders []string) error
	Move(ctx context.Context, id, folder string) error
	MarkRead(ctx context.Context, id string) error
	Close()
}

// mailWatch is the state of a mail trigger (S102a, ADR 0037). The folder shows what is still
// to be done; only mails that were started are kept here, until they are moved or marked. A
// look into the folder runs in its own goroutine, one at a time, so that a slow server does
// not hold up the other triggers. Scheduler.mu protects the fields.
type mailWatch struct {
	mails       map[string]*mailWork // by id
	busy, again bool                 // a look is running; another one must follow
	checked     bool                 // the folders of moveTo and failedTo are there
	refused     string               // why the last run could not be started (reported once)
	problem     string               // last problem with the mailbox (logged once)
}

type mailStage int

const (
	mailRunning mailStage = iota
	mailWaiting           // its run failed, the next one starts at due
	mailDone              // its run succeeded: to be moved or marked as read
	mailFailed            // its last run failed: to be moved to failedTo
	mailLeft              // its last run failed and there is no failedTo
)

type mailWork struct {
	mail.Mail
	stage    mailStage
	attempts int // failed runs
	due      time.Time
	run      string // the last run
}

func newMailWatch() *mailWatch { return &mailWatch{mails: map[string]*mailWork{}} }

// sameMailbox reports whether a changed trigger file still watches the same folder, so that
// what is known of its mails is kept.
func sameMailbox(a, b *model.Trigger) bool {
	return a.Type == model.TriggerMail && b.Type == model.TriggerMail && a.With.Connection == b.With.Connection &&
		a.MailFolder() == b.MailFolder() && a.Environment == b.Environment
}

func watchOf(t *model.Trigger) mail.Watch {
	return mail.Watch{Folder: t.MailFolder(), From: t.With.From, Subject: t.With.Subject, Attachments: t.With.Attachments,
		Unread: t.MailAfter() == model.MailRead}
}

// openMailbox opens the mailbox of a mail trigger. The project is read anew, so that a changed
// connection or secret counts at once. mask hides the secrets of the connection in messages.
func (s *Scheduler) openMailbox(ctx context.Context, t *model.Trigger) (box mailbox, mask func(string) string, err error) {
	mask = func(msg string) string { return msg }
	p, err := model.LoadProject(s.opts.Dir)
	if p == nil {
		return nil, mask, err
	}
	env := triggerEnvironment(t, p, s.opts.Environment)
	name, err := mailConnection(t, p, env)
	if err != nil {
		return nil, mask, err
	}
	resolve, secrets := prepare.ConnectionResolver(p, env, s.opts.Secrets)
	w, err := mail.OpenWatch(ctx, resolve, name, watchOf(t))
	if err != nil {
		return nil, secrets.String, err
	}
	return w, secrets.String, nil
}

// mailConnection returns the name of the connection, which may be a variable of the
// environment.
func mailConnection(t *model.Trigger, p *model.Project, env *model.Environment) (string, error) {
	name := strings.TrimSpace(t.With.Connection)
	if !model.IsDynamic(name) {
		return name, nil
	}
	name, err := model.ConnectionScope(p, env, nil).Scope.Expand(name)
	if err != nil {
		return "", fmt.Errorf("connection: %w", err)
	}
	return strings.TrimSpace(name), nil
}

// checkMail starts a look into the folder of the mail trigger name, or another one after the
// one that is running. ended: after a run, which counts in s.mails until this returns; other
// looks do not start any more when the server stops.
func (s *Scheduler) checkMail(name string, w *mailWatch, ended bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.checkMailLocked(name, w, ended)
}

// checkMailLocked is checkMail with s.mu held.
func (s *Scheduler) checkMailLocked(name string, w *mailWatch, ended bool) {
	if s.stopped && !ended {
		return
	}
	if w.busy {
		w.again = true
		return
	}
	w.busy = true
	s.mails.Go(func() {
		for s.lookAgain(name, w) {
		}
	})
}

// lookAgain does one look and reports whether another one must follow.
func (s *Scheduler) lookAgain(name string, w *mailWatch) bool {
	if e := s.mailEntry(name, w); e != nil {
		s.look(e, w)
		s.mu.Lock()
		if e.runs() {
			e.next = w.next(s.opts.Now(), e.t.PollInterval())
		}
		s.mu.Unlock()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	w.busy, w.again = w.again, false
	return w.busy
}

// mailEntry returns the trigger as last loaded; nil if it is gone or watches another folder.
func (s *Scheduler) mailEntry(name string, w *mailWatch) *entry {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, e := range s.entries {
		if e.t.Name == name && e.mails == w {
			return e
		}
	}
	return nil
}

// next returns when to look again: after the interval, or when a mail is due before that.
func (w *mailWatch) next(now time.Time, interval time.Duration) time.Time {
	next := now.Add(interval)
	for _, m := range w.mails {
		if m.stage == mailWaiting && m.due.After(now) && m.due.Before(next) {
			next = m.due
		}
	}
	return next
}

// ids returns the mails in one of the stages.
func (w *mailWatch) ids(stages ...mailStage) []string {
	var out []string
	for _, id := range slices.Sorted(maps.Keys(w.mails)) {
		if slices.Contains(stages, w.mails[id].stage) {
			out = append(out, id)
		}
	}
	return out
}

// look puts away the mails whose runs have ended and starts runs for the next ones.
func (s *Scheduler) look(e *entry, w *mailWatch) {
	s.mu.Lock()
	filing := w.ids(mailDone, mailFailed)
	starting := e.runs() && !s.stopped && (e.t.OverlapMode() == model.OverlapAllow || len(w.ids(mailRunning)) == 0)
	s.mu.Unlock()
	if len(filing) == 0 && !starting {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), mailTimeout)
	defer cancel()
	box, mask, err := s.open(ctx, e.t)
	if err == nil {
		defer box.Close()
		err = s.lookInto(ctx, e, w, box, starting)
	}
	s.mailProblem(e, w, err, mask)
}

func (s *Scheduler) lookInto(ctx context.Context, e *entry, w *mailWatch, box mailbox, starting bool) error {
	s.mu.Lock()
	known := slices.Collect(maps.Keys(w.mails))
	s.mu.Unlock()
	var found []mail.Mail
	var there map[string]bool
	if starting {
		limit := maxNewMails
		if e.t.OverlapMode() == model.OverlapSkip {
			limit = 1 // the next one follows when its run has ended
		}
		var err error
		if found, there, err = box.List(ctx, known, limit); err != nil {
			return err
		}
	}
	if err := s.forget(ctx, w, box, known, there); err != nil {
		return err
	}
	filed := s.fileMails(ctx, e, w, box)
	if !starting || ctx.Err() != nil {
		return filed
	}
	s.mu.Lock()
	checked := w.checked
	s.mu.Unlock()
	if !checked {
		var folders []string
		for _, f := range []string{e.t.With.MoveTo, e.t.With.FailedTo} {
			if f = strings.TrimSpace(f); f != "" {
				folders = append(folders, f)
			}
		}
		if err := box.CheckTargets(ctx, folders); err != nil {
			return err // otherwise mails would be processed and never put away
		}
		s.mu.Lock()
		w.checked = true
		s.mu.Unlock()
	}
	s.startMails(e, w, found)
	return filed
}

// forget drops the mails that are no longer in the folder: the run or someone else moved or
// deleted them. A mail put back later starts anew. there are those the list has shown; one it
// has not (e.g. read in the meantime) still gets its next run.
func (s *Scheduler) forget(ctx context.Context, w *mailWatch, box mailbox, known []string, there map[string]bool) error {
	s.mu.Lock()
	var ask []string
	for _, id := range known {
		if !there[id] && w.mails[id].stage != mailRunning {
			ask = append(ask, id)
		}
	}
	s.mu.Unlock()
	if len(ask) == 0 {
		return nil
	}
	left, err := box.There(ctx, ask)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, id := range ask {
		if !left[id] {
			delete(w.mails, id)
		}
	}
	return nil
}

// fileMails moves or marks the mails whose runs have ended. If that fails for one, only this
// is tried again at the next look, not its run.
func (s *Scheduler) fileMails(ctx context.Context, e *entry, w *mailWatch, box mailbox) error {
	s.mu.Lock()
	done, failed := w.ids(mailDone), w.ids(mailFailed)
	s.mu.Unlock()
	var first error
	file := func(id string, do func() error) bool {
		err := do()
		s.mu.Lock()
		defer s.mu.Unlock()
		if err != nil {
			w.checked = false // perhaps the folder is gone
			if first == nil {
				first = fmt.Errorf("the mail of run %s was not put away: %w", w.mails[id].run, err)
			}
			return false
		}
		delete(w.mails, id)
		return true
	}
	for _, id := range done {
		file(id, func() error {
			if e.t.MailAfter() == model.MailRead {
				return box.MarkRead(ctx, id)
			}
			return box.Move(ctx, id, strings.TrimSpace(e.t.With.MoveTo))
		})
	}
	target := strings.TrimSpace(e.t.With.FailedTo)
	for _, id := range failed {
		s.mu.Lock()
		m := *w.mails[id]
		if target == "" { // failedTo was removed in the meantime
			w.mails[id].stage = mailLeft
		}
		s.mu.Unlock()
		if target != "" && file(id, func() error { return box.Move(ctx, id, target) }) {
			s.opts.Warn(fmt.Sprintf("trigger %q: run %s failed, the last of %d for its mail; the mail was moved to %s", e.t.Name, m.run, m.attempts, target))
		}
	}
	return first
}

// startMails starts runs for new mails and those that are due again, the oldest first. A run
// that cannot be started does not count as an attempt: it is tried again at the next look, and
// the reason is reported once until all runs of a look start again.
func (s *Scheduler) startMails(e *entry, w *mailWatch, found []mail.Mail) {
	now := s.opts.Now()
	s.mu.Lock()
	var next []*mailWork
	for _, id := range w.ids(mailWaiting) {
		if m := w.mails[id]; !m.due.After(now) {
			next = append(next, m)
		}
	}
	for _, m := range found {
		next = append(next, &mailWork{Mail: m})
	}
	s.mu.Unlock()
	slices.SortStableFunc(next, func(x, y *mailWork) int { return x.Received.Compare(y.Received) })
	for _, m := range next {
		s.mu.Lock()
		req := StartRequest{History: e.t.HistoryMode(), Trigger: map[string]any{"mail": m.Data}, Before: w.refused}
		stop := s.stopped
		s.mu.Unlock()
		if stop {
			return
		}
		run, ok := s.start(e, now, req, nil)
		s.mu.Lock()
		if ok {
			m.stage, m.run = mailRunning, run.ID
			w.mails[m.ID] = m
			s.mails.Add(1)
		} else {
			w.refused = e.last.Error
		}
		s.mu.Unlock()
		if !ok {
			return
		}
		go func() {
			defer s.mails.Done()
			out, _ := run.Wait(context.Background())
			s.mailEnded(e.t.Name, w, m, out)
		}()
		if e.t.OverlapMode() == model.OverlapSkip {
			break
		}
	}
	if len(next) > 0 {
		s.mu.Lock()
		w.refused = ""
		s.mu.Unlock()
	}
}

// mailEnded decides what happens to a mail whose run has ended, and looks into the folder. The
// new stage and that look come together: in between, the trigger would seem to be idle.
func (s *Scheduler) mailEnded(name string, w *mailWatch, m *mailWork, out Outcome) {
	e := s.mailEntry(name, w)
	s.mu.Lock()
	stage, due, attempts := mailDone, m.due, m.attempts
	switch {
	case out.Status == model.StatusSucceeded:
	case s.cancelling || e == nil:
		// The run may have been cancelled because the server stops: the mail stays, the next
		// start finds it.
		stage, due = mailWaiting, s.opts.Now()
	default:
		attempts++
		retry := e.t.MailRetry()
		switch {
		case attempts < retry.Attempts:
			stage, due = mailWaiting, s.opts.Now().Add(retry.Wait(attempts+1))
		case strings.TrimSpace(e.t.With.FailedTo) != "":
			stage = mailFailed
		default:
			stage = mailLeft
		}
	}
	s.mu.Unlock()
	if stage == mailLeft {
		s.opts.Warn(fmt.Sprintf("trigger %q: run %s failed, the last of %d for its mail; the mail stays in %s and is left out until the server starts again (set failedTo to move such mails)",
			name, m.run, attempts, e.t.MailFolder()))
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	m.stage, m.due, m.attempts = stage, due, attempts
	s.checkMailLocked(name, w, true)
}

// digits differ in the same problem, e.g. the port of a connection.
var digits = regexp.MustCompile(`\d+`)

// mailProblem notes a problem with the mailbox; it is logged once until it changes or is gone
// (nil).
func (s *Scheduler) mailProblem(e *entry, w *mailWatch, err error, mask func(string) string) {
	msg := ""
	if errors.Is(err, context.DeadlineExceeded) {
		err = fmt.Errorf("no answer from the mailbox within %s", mailTimeout)
	}
	if err != nil {
		msg = mask(err.Error())
	}
	kind := digits.ReplaceAllString(msg, "0")
	s.mu.Lock()
	before := w.problem
	w.problem = kind
	if kind != before && msg != "" {
		e.last = &Fired{Time: s.opts.Now(), Error: msg}
	}
	s.mu.Unlock()
	switch {
	case kind == before:
	case msg == "":
		s.opts.Log(fmt.Sprintf("trigger %q: the mailbox works again", e.t.Name))
	default:
		s.opts.Warn(fmt.Sprintf("trigger %q: %s; trying again every %s", e.t.Name, msg, e.t.PollInterval()))
	}
}

// StopMails starts no more runs for mails. With cancel, runs that end from now on may have been
// cancelled by the shutdown: their mails stay where they are, and the next start finds them.
func (s *Scheduler) StopMails(cancel bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.stopped = true
	s.cancelling = s.cancelling || cancel
}

// SettleMails waits until the mails whose runs have ended are moved or marked, or ctx is done.
// Call it after StopMails and the end of the runs: otherwise the next start would process the
// mails again.
func (s *Scheduler) SettleMails(ctx context.Context) {
	done := make(chan struct{})
	go func() {
		s.mails.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-ctx.Done():
	}
}
