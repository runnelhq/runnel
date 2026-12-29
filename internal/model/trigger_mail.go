package model

import (
	"strings"
	"time"
)

// Triggers of type mail (S102a, ADR 0037): they start their target for each new mail in a
// folder of a mailbox. A mail is done once a run has succeeded; the trigger then moves it or
// marks it as read.

// What happens to a mail after a successful run (with.after).
const (
	MailMove = "move"
	MailRead = "read"
)

// Defaults and limits of mail triggers.
const (
	DefaultMailInterval = time.Minute
	MinMailInterval     = 10 * time.Second
	DefaultMailAttempts = 3
	MaxMailAttempts     = 100
	DefaultMailBackoff  = 5 * time.Minute
	DefaultMailFolder   = "INBOX"
)

// TriggerRetry says how often a mail trigger tries a mail whose run failed.
type TriggerRetry struct {
	Attempts *int          `yaml:"attempts,omitempty" json:"attempts,omitempty" doc:"Runs for a mail in all, the first one included" schema:"default=3"`
	Backoff  Duration      `yaml:"backoff,omitempty" json:"backoff,omitempty" doc:"Wait before the second run" schema:"format=runnel-duration,default=5m"`
	Strategy RetryStrategy `yaml:"strategy,omitempty" json:"strategy,omitempty" doc:"fixed: always wait backoff; exponential: twice as long each time" schema:"enum=fixed|exponential,default=fixed"`
}

// MailFolder returns the folder a mail trigger watches.
func (t *Trigger) MailFolder() string {
	if f := strings.TrimSpace(t.With.Folder); f != "" {
		return f
	}
	return DefaultMailFolder
}

// MailAfter returns move or read.
func (t *Trigger) MailAfter() string {
	if t.With.After == "" {
		return MailMove
	}
	return t.With.After
}

// MailRetry returns how often a mail is tried, with the defaults.
func (t *Trigger) MailRetry() Retry {
	r := Retry{Attempts: DefaultMailAttempts, Backoff: Duration(DefaultMailBackoff.String())}
	if w := t.With.Retry; w != nil {
		if w.Attempts != nil {
			r.Attempts = *w.Attempts
		}
		if w.Backoff != "" {
			r.Backoff = w.Backoff
		}
		r.Strategy = w.Strategy
	}
	return r
}

// checkMail checks the fields of a mail trigger. The connection and the filters are checked
// with the project (triggers.CheckTrigger).
func (t *Trigger) checkMail() Errors {
	s, w := t.src, t.With
	var errs Errors
	add := func(field, format string, args ...any) {
		errs = append(errs, s.errorf("$.with."+field, format, args...))
	}
	if strings.TrimSpace(w.Connection) == "" {
		add("connection", `missing required field "connection" (a connection of type imap or m365)`)
	}
	for _, f := range []struct{ name, value string }{{"folder", w.Folder}, {"from", w.From}, {"subject", w.Subject},
		{"attachments", w.Attachments}, {"moveTo", w.MoveTo}, {"failedTo", w.FailedTo}} {
		if IsDynamic(f.value) {
			add(f.name, "%s: variables and expressions are only supported in connection; use a trigger for each environment instead", f.name)
		}
	}
	if strings.Contains(w.Connection, "{{") {
		add("connection", "expressions {{ … }} are not supported here; use a name or a variable ${…}")
	}
	errs = append(errs, t.checkDuration("interval", w.Interval, false)...)
	if v, err := w.Interval.Value(); err == nil && w.Interval != "" && v >= MinTriggerInterval && v < MinMailInterval {
		add("interval", "interval must be at least %s in a mail trigger", MinMailInterval)
	}
	moveTo, failedTo := strings.TrimSpace(w.MoveTo), strings.TrimSpace(w.FailedTo)
	switch w.After {
	case "", MailMove:
		if moveTo == "" {
			add("moveTo", `missing required field "moveTo" (the folder for mails that are done; or after: read)`)
		}
	case MailRead:
		if moveTo != "" {
			add("moveTo", "moveTo is only used with after: move")
		}
	default:
		add("after", "invalid after %q (expected move or read)", w.After)
	}
	if moveTo != "" && strings.EqualFold(moveTo, t.MailFolder()) {
		add("moveTo", "moveTo is the watched folder: each mail would start runs without end; name another folder")
	}
	if failedTo != "" && strings.EqualFold(failedTo, t.MailFolder()) {
		add("failedTo", "failedTo is the watched folder: a mail that fails would start runs without end; name another folder")
	}
	if failedTo != "" && strings.EqualFold(failedTo, moveTo) {
		add("failedTo", "failedTo is the same folder as moveTo: mails that failed could not be told from those that are done")
	}
	if r := w.Retry; r != nil {
		if r.Attempts != nil && (*r.Attempts < 1 || *r.Attempts > MaxMailAttempts) {
			add("retry.attempts", "attempts must be a number from 1 to %d", MaxMailAttempts)
		}
		if _, err := r.Backoff.Value(); err != nil {
			add("retry.backoff", "backoff: %v", err)
		}
		switch r.Strategy {
		case "", RetryFixed, RetryExponential:
		default:
			add("retry.strategy", "invalid strategy %q (expected fixed or exponential)", r.Strategy)
		}
	}
	return errs
}
