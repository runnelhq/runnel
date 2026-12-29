package mail

import (
	"context"
	"errors"
	"log/slog"

	"github.com/runnelhq/runnel/internal/action"
)

// mail.mark marks mails from mail.list as read or unread and sets or removes their flag
// (S101b2). Output: the number of mails.
var markDefinition = action.Definition{
	Type:        "mail.mark",
	Category:    action.CategoryNetwork,
	Reach:       action.Outside,
	Label:       "Mark Mails",
	Description: "Marks mails from mail.list as read or unread, or with a flag",
	Example:     "connection: invoices\nmessages: \"{{ map(results.new.output, .id) }}\"\nread: true\n",
	Config:      markAction{},
	New:         newMark,
	Reference: action.Reference{
		Outputs: []action.OutputField{{Name: "output", Type: "integer", Description: "Number of the mails, also of those that had the mark already"}},
		Errors:  "Fails when a mail is gone (deleted, with imap also moved, since mail.list; checked before the first change), the user may only read the folder, or the connection fails. No mails are not an error.",
		Limits:  []string{"At most 1,000 mails.", "With m365 the application needs the permission Mail.ReadWrite for the mailbox.", "timeout limits the action (default 10m)."},
	},
}

type markAction struct {
	Connection string `json:"connection" doc:"Connection of the mailbox (the name of a file <name>.connection.yaml)" schema:"required,connection=imap|m365,example=invoices"`
	Messages   any    `json:"messages" doc:"The mails: the id of one from the output of mail.list, or a list of them, e.g. map(results.new.output, .id)" schema:"required"`
	Read       *bool  `json:"read" doc:"true: mark as read; false: as unread; without it, that stays as it is"`
	Flagged    *bool  `json:"flagged" doc:"true: set the flag (in Outlook: follow up); false: remove it; without it, that stays as it is"`
	Timeout    string `json:"timeout" doc:"Longest time for all mails, e.g. 1m; the timeout of the action limits all together" schema:"format=runnel-duration,default=10m"`
}

func newMark(with map[string]any) (action.Action, error) {
	a := &markAction{}
	if err := action.DecodeConfig(with, a); err != nil {
		return nil, err
	}
	if a.Read == nil && a.Flagged == nil {
		return nil, errors.New("nothing to change: set read or flagged")
	}
	_, err := timeoutOf(fixed(a.Timeout))
	return a, err
}

func (a *markAction) Execute(ctx context.Context, ec *action.ExecContext) (action.Result, error) {
	if err := ctx.Err(); err != nil {
		return action.Result{}, err
	}
	ids, err := messageIDs(a.Messages)
	if err != nil {
		return action.Result{}, err
	}
	timeout, err := timeoutOf(a.Timeout)
	if err != nil {
		return action.Result{}, err
	}
	n := 0
	if len(ids) > 0 {
		err = withMailbox(ctx, ec, a.Connection, timeout, "marking the mails", func(ctx context.Context, box mailbox) error {
			n, err = box.mark(ctx, ids, marks{read: a.Read, flagged: a.Flagged})
			return err
		})
	}
	if err != nil {
		return action.Result{Output: int64(n)}, err
	}
	ec.Logf(slog.LevelInfo, "marked %d %s", n, plural(n, "mail"))
	return action.Result{Output: int64(n)}, nil
}
