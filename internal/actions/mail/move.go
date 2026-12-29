package mail

import (
	"context"
	"errors"
	"log/slog"
	"strings"

	"github.com/runnelhq/runnel/internal/action"
)

// mail.move moves mails from mail.list to another folder of the mailbox (S101b2). It creates
// no folder and never removes a mail that did not arrive there. Output: the new ids.
var moveDefinition = action.Definition{
	Type:        "mail.move",
	Category:    action.CategoryNetwork,
	Reach:       action.Outside,
	Label:       "Move Mails",
	Description: "Moves mails from mail.list to another folder of the mailbox, e.g. when they are done; output: their new ids",
	Example:     "connection: invoices\nmessages: \"{{ map(results.new.output, .id) }}\"\ntarget: INBOX/Done\n",
	Config:      moveAction{},
	New:         newMove,
	Reference: action.Reference{
		Outputs: []action.OutputField{{Name: "output", Type: "list", Description: "Ids of the mails after the move: new ones with imap, the same with m365. Without those the server does not name (see the log)"}},
		Errors: "Fails when the target folder does not exist (the message names those of the mailbox; none is created), a mail is gone (deleted, with imap also moved, since mail.list; checked before the first move), " +
			"the connection fails, or the server can move mails only by removing also others marked for deletion (without MOVE and UIDPLUS). No mails are not an error.",
		Limits: []string{
			"At most 1,000 mails.",
			"timeout limits the action (default 10m).",
			"With m365 the application needs the permission Mail.ReadWrite for the mailbox.",
			"There is no action to delete mails: move them to the trash folder.",
		},
	},
}

type moveAction struct {
	Connection string `json:"connection" doc:"Connection of the mailbox (the name of a file <name>.connection.yaml)" schema:"required,connection=imap|m365,example=invoices"`
	Messages   any    `json:"messages" doc:"The mails: the id of one from the output of mail.list, or a list of them, e.g. map(results.new.output, .id)" schema:"required"`
	Target     string `json:"target" doc:"Folder of the mailbox to move them to; subfolders with /, e.g. INBOX/Done. It must exist" schema:"required,example=INBOX/Done"`
	Timeout    string `json:"timeout" doc:"Longest time for all mails, e.g. 1m; the timeout of the action limits all together" schema:"format=runnel-duration,default=10m"`
}

func newMove(with map[string]any) (action.Action, error) {
	a := &moveAction{}
	if err := action.DecodeConfig(with, a); err != nil {
		return nil, err
	}
	_, err := timeoutOf(fixed(a.Timeout))
	return a, err
}

func (a *moveAction) Execute(ctx context.Context, ec *action.ExecContext) (action.Result, error) {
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
	target := strings.TrimSpace(a.Target)
	if target == "" {
		return action.Result{}, errors.New("no target folder given")
	}
	var done moved
	if len(ids) > 0 {
		err = withMailbox(ctx, ec, a.Connection, timeout, "moving the mails", func(ctx context.Context, box mailbox) error {
			done, err = box.move(ctx, ids, target)
			return err
		})
	}
	out := action.Result{Output: make([]any, len(done.ids))}
	for i, id := range done.ids {
		out.Output.([]any)[i] = id
	}
	if err != nil {
		return out, err
	}
	if len(done.ids) < done.count {
		ec.Logf(slog.LevelWarn, "the server does not name the new ids of %d moved %s; list them again with mail.list", done.count-len(done.ids), plural(done.count-len(done.ids), "mail"))
	}
	ec.Logf(slog.LevelInfo, "moved %d %s to %s", done.count, plural(done.count, "mail"), target)
	return out, nil
}
