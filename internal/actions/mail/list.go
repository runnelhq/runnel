package mail

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"path"
	"strings"
	"time"

	"github.com/runnelhq/runnel/internal/action"
	"github.com/runnelhq/runnel/internal/model"
	"github.com/runnelhq/runnel/internal/record"
)

const (
	defaultListTimeout = 10 * time.Minute
	defaultMaxMessages = 100
	limitMaxMessages   = 1000
)

// mail.list lists the mails of a folder of a mailbox, oldest first (S101a). It reads only
// the headers and the structure of the mails and never marks one as read. Output: a list;
// the id of an entry is for the other mail actions.
var listDefinition = action.Definition{
	Type:        "mail.list",
	Category:    action.CategoryNetwork,
	Reach:       action.Outside,
	Label:       "List Mails",
	Description: "Lists the mails of a mailbox folder, oldest first, with sender, subject and attachments; the mails stay unread",
	Example:     "connection: invoices\nfolder: INBOX\nattachments: \"*.pdf\"\n",
	Config:      listAction{},
	New:         newList,
	Reference: action.Reference{
		Outputs: []action.OutputField{
			{Name: "output[].id", Type: "string", Description: "Text that finds the mail again; it changes when the mail is moved"},
			{Name: "output[].messageId", Type: "string", Description: "Message-ID set by the sender, empty without one; not always unique"},
			{Name: "output[].from", Type: "string", Description: "Address of the sender; anyone can forge it"},
			{Name: "output[].fromName", Type: "string", Description: "Name of the sender, free text"},
			{Name: "output[].to", Type: "list", Description: "Addresses of the recipients"},
			{Name: "output[].cc", Type: "list", Description: "Addresses of the recipients of a copy"},
			{Name: "output[].subject", Type: "string", Description: "Subject on one line"},
			{Name: "output[].received", Type: "datetime", Description: "Time the mail arrived on the server; the list is sorted by it, oldest first"},
			{Name: "output[].read", Type: "boolean", Description: "true if the mail is marked as read"},
			{Name: "output[].size", Type: "integer", Description: "Size of the mail in bytes"},
			{Name: "output[].attachments[].name", Type: "string", Description: "File name set by the sender"},
			{Name: "output[].attachments[].size", Type: "integer", Description: "Size in bytes, estimated from the encoded size"},
			{Name: "output[].attachments[].type", Type: "string", Description: "Media type set by the sender, e.g. application/pdf"},
		},
		Errors: "Fails when the folder does not exist (the message names those of the mailbox), the connection fails (certificate or sign-in refused, no answer within its timeout), or more than 100,000 mails must be checked. No matching mail is not an error: the list is empty.",
		Limits: []string{
			"At most maxMessages mails (default 100, at most 1,000): the oldest; the log names the number of all matches.",
			"Subject, names and addresses are cut to 1,000 characters; of a mail at most 1,000 addresses each in to and cc and 1,000 parts are read.",
			"timeout limits the listing (default 10m).",
		},
	},
}

type listAction struct {
	Connection  string `json:"connection" doc:"Connection of the mailbox (the name of a file <name>.connection.yaml)" schema:"required,connection=imap,example=invoices"`
	Folder      string `json:"folder" doc:"Folder of the mailbox; subfolders with /, e.g. INBOX/Invoices" schema:"default=INBOX,example=INBOX"`
	Include     string `json:"include" doc:"Which mails: all, or only unread or read ones. Someone who opens a mail marks it as read, so prefer all and move the mails that are done to another folder" schema:"enum=all|unread|read,default=all"`
	From        string `json:"from" doc:"Only mails from this address, or from a domain with @example.com. A filter, no protection: anyone can forge a sender" schema:"example=@example.com"`
	Subject     string `json:"subject" doc:"Only mails with this text in the subject, ignoring case" schema:"example=Invoice"`
	Since       string `json:"since" doc:"Only mails that arrived on the server at this time or later: a date like 2026-12-01 or a time like 2026-12-01T08:00:00, also from an expression" schema:"example=2026-12-01"`
	Attachments string `json:"attachments" doc:"Only mails with an attachment whose name matches, with wildcards and ignoring case, e.g. *.pdf; * for any attachment. Pictures inside the text do not count" schema:"example=*.pdf"`
	MaxMessages *int   `json:"maxMessages" doc:"Largest number of mails in the output, at most 1000; if more match, the oldest come first" schema:"default=100"`
	Timeout     string `json:"timeout" doc:"Longest time for the listing, e.g. 1m; the timeout of the action limits all together" schema:"format=runnel-duration,default=10m"`
}

func newList(with map[string]any) (action.Action, error) {
	a := &listAction{}
	if err := action.DecodeConfig(with, a); err != nil {
		return nil, err
	}
	// Before the run, a field with a placeholder is not known yet.
	fixed := func(s string) string {
		if dynamic(s) {
			return ""
		}
		return s
	}
	check := *a
	check.Include, check.From, check.Since = fixed(a.Include), fixed(a.From), fixed(a.Since)
	check.Attachments, check.Timeout = fixed(a.Attachments), fixed(a.Timeout)
	if _, _, err := check.query(); err != nil {
		return nil, err
	}
	return a, nil
}

// query reads the fields of the action.
func (a *listAction) query() (query, time.Duration, error) {
	fail := func(err error) (query, time.Duration, error) { return query{}, 0, err }
	q := query{folder: strings.TrimSpace(a.Folder), include: a.Include, from: strings.ToLower(strings.TrimSpace(a.From)),
		subject: strings.ToLower(strings.TrimSpace(a.Subject)), attachments: strings.ToLower(strings.TrimSpace(a.Attachments)), max: defaultMaxMessages}
	if q.folder == "" {
		q.folder = "INBOX"
	}
	switch q.include {
	case "":
		q.include = "all"
	case "all", "unread", "read":
	default:
		return fail(fmt.Errorf("invalid include %q (expected all, unread or read)", a.Include))
	}
	if q.from != "" {
		if user, domain, ok := strings.Cut(q.from, "@"); !ok || domain == "" || strings.ContainsAny(user+domain, " <>,;@") {
			return fail(fmt.Errorf("from: %q is not a mail address like ada@example.com or a domain like @example.com", a.From))
		}
	}
	if _, err := path.Match(q.attachments, ""); err != nil {
		return fail(fmt.Errorf("attachments: invalid wildcard pattern %q", a.Attachments))
	}
	if a.MaxMessages != nil {
		q.max = *a.MaxMessages
		if q.max < 1 || q.max > limitMaxMessages {
			return fail(fmt.Errorf("maxMessages: %d is not a number from 1 to %d", q.max, limitMaxMessages))
		}
	}
	var err error
	if q.since, err = parseSince(strings.TrimSpace(a.Since)); err != nil {
		return fail(err)
	}
	timeout := defaultListTimeout
	if strings.TrimSpace(a.Timeout) != "" {
		if timeout, err = model.Duration(a.Timeout).Value(); err != nil || timeout <= 0 {
			return fail(fmt.Errorf("timeout: %q is not a duration like 30s or 10m", a.Timeout))
		}
	}
	return q, timeout, nil
}

// parseSince reads a day or a time; without a time zone the local one applies. Expressions
// give a time as 2026-12-01T08:00:00+01:00.
func parseSince(s string) (time.Time, error) {
	if s == "" {
		return time.Time{}, nil
	}
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t, nil
	}
	for _, layout := range []string{time.DateOnly, "2006-01-02T15:04:05", time.DateTime, "2006-01-02T15:04", "2006-01-02 15:04"} {
		if t, err := record.ParseLocal(layout, s); err == nil {
			return t, nil
		}
	}
	return time.Time{}, fmt.Errorf("since: %q is not a date like 2026-12-01 or a time like 2026-12-01T08:00:00", s)
}

func (a *listAction) Execute(ctx context.Context, ec *action.ExecContext) (action.Result, error) {
	if err := ctx.Err(); err != nil {
		return action.Result{}, err
	}
	q, timeout, err := a.query()
	if err != nil {
		return action.Result{}, err
	}
	limited, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	box, err := openMailbox(limited, ec, a.Connection)
	if err == nil {
		defer box.close()
		var found listing
		if found, err = box.list(limited, q); err == nil {
			a.log(ec, q, found, box.server())
			out := make([]any, len(found.mails))
			for i, m := range found.mails {
				out[i] = m.output()
			}
			return action.Result{Output: out}, nil
		}
	}
	if ctx.Err() == nil && errors.Is(limited.Err(), context.DeadlineExceeded) {
		err = fmt.Errorf("listing %s did not finish within %s (timeout)", q.folder, timeout)
	}
	return action.Result{}, err
}

func (a *listAction) log(ec *action.ExecContext, q query, found listing, server string) {
	if found.cut > 0 {
		ec.Logf(slog.LevelWarn, "%d %s with more than %d addresses or parts: the rest of them is not in the output", found.cut, plural(found.cut, "mail"), maxAddresses)
	}
	n := len(found.mails)
	if found.total > n {
		ec.Logf(slog.LevelInfo, "found %d mails in %s on %s, returned the oldest %d (maxMessages)", found.total, q.folder, server, n)
		return
	}
	ec.Logf(slog.LevelInfo, "found %d %s in %s on %s", n, plural(n, "mail"), q.folder, server)
}
