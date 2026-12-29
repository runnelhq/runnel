package mail

import (
	"context"
	"fmt"
	"log/slog"
	"strings"

	"github.com/runnelhq/runnel/internal/action"
	"github.com/runnelhq/runnel/internal/format"
)

const (
	defaultMaxContent = 10 << 20
	limitMaxContent   = 50 << 20
)

// mail.read reads one mail from mail.list with its content as text and as HTML (S101d). The
// mail stays unread. Output: an entry of mail.list with text and html.
var readDefinition = action.Definition{
	Type:        "mail.read",
	Category:    action.CategoryNetwork,
	Reach:       action.Outside,
	Label:       "Read Mail",
	Description: "Reads the content of a mail from mail.list as text and as HTML; the mail stays unread",
	Example:     "connection: invoices\nmessage: \"{{ params.MAIL }}\"\n",
	Config:      readAction{},
	New:         newRead,
	Reference: action.Reference{
		Outputs: append([]action.OutputField{
			{Name: "output.text", Type: "string", Description: "Content as text; if the mail has only HTML, made from it: a line for each paragraph and table row, cells separated by tabs"},
			{Name: "output.html", Type: "string", Description: "Content as HTML as the sender wrote it, empty if there is none. Do not show it in a web page unchecked: anyone can send a mail"},
		}, mailFields("output")...),
		Errors: "Fails when the mail is gone (deleted, with imap also moved, since mail.list), its content is larger than maxSize or damaged, or the connection fails.",
		Limits: []string{
			"maxSize limits the content without attachments (default 10MB, at most 50MB), timeout the action (default 10m).",
			"The content is converted to UTF-8. Encrypted mails are not decrypted.",
			"With m365, Exchange keeps only one form of the content: if it is HTML, text is made from it. The application needs the permission Mail.Read for the mailbox.",
		},
	},
}

type readAction struct {
	Connection string `json:"connection" doc:"Connection of the mailbox (the name of a file <name>.connection.yaml)" schema:"required,connection=imap|m365,example=invoices"`
	Message    string `json:"message" doc:"The mail: the id from the output of mail.list" schema:"required,example={{ row.id }}"`
	MaxSize    string `json:"maxSize" doc:"Largest content without attachments, e.g. 500KB, at most 50MB; a larger one fails the action" schema:"default=10MB"`
	Timeout    string `json:"timeout" doc:"Longest time for reading, e.g. 1m; the timeout of the action limits all together" schema:"format=runnel-duration,default=10m"`
}

func newRead(with map[string]any) (action.Action, error) {
	a := &readAction{}
	if err := action.DecodeConfig(with, a); err != nil {
		return nil, err
	}
	if _, err := contentSize(fixed(a.MaxSize)); err != nil {
		return nil, err
	}
	_, err := timeoutOf(fixed(a.Timeout))
	return a, err
}

func contentSize(s string) (int64, error) {
	n, err := format.ParseSize("maxSize", s, defaultMaxContent)
	if err == nil && n > limitMaxContent {
		err = fmt.Errorf("maxSize: %q is more than %s", s, sizeText(limitMaxContent))
	}
	return n, err
}

func (a *readAction) Execute(ctx context.Context, ec *action.ExecContext) (action.Result, error) {
	maxSize, err := contentSize(a.MaxSize)
	if err != nil {
		return action.Result{}, err
	}
	timeout, err := timeoutOf(a.Timeout)
	if err != nil {
		return action.Result{}, err
	}
	var mail content
	err = withMailbox(ctx, ec, a.Connection, timeout, "reading the mail", func(ctx context.Context, box mailbox) error {
		mail, err = box.read(ctx, strings.TrimSpace(a.Message), maxSize)
		return err
	})
	if err != nil {
		return action.Result{}, err
	}
	if mail.cut {
		ec.Logf(slog.LevelWarn, "the mail has more than %d addresses or parts: the rest of them is not in the output", maxAddresses)
	}
	if mail.links {
		ec.Logf(slog.LevelInfo, "the mail has links to files in the cloud: links are not in attachments")
	}
	ec.Logf(slog.LevelInfo, "read a mail with %d characters of text", len([]rune(mail.text)))
	out := mail.output()
	out["text"], out["html"] = mail.text, mail.html
	return action.Result{Output: out}, nil
}

// content is a mail with its content.
type content struct {
	mailInfo
	text, html string
	cut, links bool // as in listing
}

// errContentSize is a mail with a content larger than maxSize.
func errContentSize(maxSize int64) error {
	return fmt.Errorf("the content of the mail is larger than maxSize (%s)", sizeText(maxSize))
}
