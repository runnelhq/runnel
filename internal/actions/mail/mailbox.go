package mail

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"math"
	"path"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/runnelhq/runnel/internal/action"
	"github.com/runnelhq/runnel/internal/connection"
	"github.com/runnelhq/runnel/internal/connections"
	"github.com/runnelhq/runnel/internal/model"
)

// mailbox is a mailbox a connection opened. Reading never changes it: folders are opened
// read-only and mails stay unread.
type mailbox interface {
	// list returns the mails of a folder that match, oldest first.
	list(ctx context.Context, q query) (listing, error)
	// files returns the attachments of a mail; with inline also pictures inside the text.
	files(ctx context.Context, id string, inline bool) ([]mailFile, error)
	// mark changes the marks of mails and returns how many; move moves them to a folder that
	// exists. Both change nothing if one of the mails is missing.
	mark(ctx context.Context, refs []mailRef, m marks) (int, error)
	move(ctx context.Context, refs []mailRef, target string) (moved, error)
	// server names the server, for the log.
	server() string
	close()
}

// openMailbox connects to the mailbox of a connection and signs in.
func openMailbox(ctx context.Context, ec *action.ExecContext, name string) (mailbox, error) {
	if ec.Connection == nil {
		return nil, connection.ErrNotAvailable
	}
	conn, err := ec.Connection(ctx, name)
	if err != nil {
		return nil, err
	}
	if conn.Type != connections.TypeIMAP {
		return nil, fmt.Errorf("connection %s has type %s, not imap", conn.Name, conn.Type)
	}
	return openIMAP(ctx, conn)
}

// defaultTimeout limits a mail action that reads or changes a mailbox.
const defaultTimeout = 10 * time.Minute

// fixed returns the value of a field for the check before the run: a field with a
// placeholder is not known yet.
func fixed(s string) string {
	if dynamic(s) {
		return ""
	}
	return s
}

func timeoutOf(s string) (time.Duration, error) {
	if strings.TrimSpace(s) == "" {
		return defaultTimeout, nil
	}
	d, err := model.Duration(s).Value()
	if err != nil || d <= 0 {
		return 0, fmt.Errorf("timeout: %q is not a duration like 30s or 10m", s)
	}
	return d, nil
}

// withMailbox opens the mailbox for fn, both within timeout; what names the work.
func withMailbox(ctx context.Context, ec *action.ExecContext, name string, timeout time.Duration, what string, fn func(context.Context, mailbox) error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	limited, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	box, err := openMailbox(limited, ec, name)
	if err == nil {
		defer box.close()
		err = fn(limited, box)
	}
	if err != nil && ctx.Err() == nil && errors.Is(limited.Err(), context.DeadlineExceeded) {
		return fmt.Errorf("%s did not finish within %s (timeout)", what, timeout)
	}
	return err
}

// query selects mails of a folder.
type query struct {
	folder      string // levels separated by /
	include     string // all, unread or read
	from        string // lower case: a whole address or @domain; empty: every sender
	subject     string // lower case: part of the subject; empty: every subject
	since       time.Time
	attachments string // lower case: pattern a name must match; empty: also without attachments
	max         int
}

// matchFrom reports whether one of the senders has the address or domain of the query. Only
// addresses count: the name next to one is free text.
func (q query) matchFrom(addresses []string) bool {
	if q.from == "" {
		return true
	}
	for _, a := range addresses {
		a = strings.ToLower(a)
		if a == q.from || q.from[0] == '@' && strings.HasSuffix(a, q.from) {
			return true
		}
	}
	return false
}

func (q query) matchSubject(subject string) bool {
	return strings.Contains(strings.ToLower(subject), q.subject)
}

func (q query) matchAttachments(list []attachment) bool {
	if q.attachments == "" {
		return true
	}
	for _, a := range list {
		if matchName(q.attachments, a.name) {
			return true
		}
	}
	return false
}

// matchName matches the name of an attachment, ignoring case. A name may contain slashes,
// which a wildcard would not match.
func matchName(pattern, name string) bool {
	ok, err := path.Match(pattern, strings.NewReplacer("/", "_", `\`, "_").Replace(strings.ToLower(name)))
	return err == nil && ok
}

// listing is the result of a query.
type listing struct {
	mails []mailInfo
	total int // mails that match, also those beyond max
	cut   int // mails with more addresses or parts than Runnel reads
}

// mailInfo is what mail.list knows of a mail, without its content.
type mailInfo struct {
	id, messageID, from, fromName, subject string
	to, cc                                 []string
	received                               time.Time
	read                                   bool
	size                                   int64
	attachments                            []attachment
}

type attachment struct {
	name, typ string
	size      int64
}

// marks are the marks to change; nil: as it is.
type marks struct{ read, flagged *bool }

// moved is the result of a move, also of one that failed in between.
type moved struct {
	ids   []string // new ids as far as the server names them
	count int      // mails moved now, without those that were in the folder already
}

// mailFile is an attachment that can be loaded: load writes its content, without the encoding
// for the mail, until to returns an error. maxSize is what to takes.
type mailFile struct {
	attachment
	load func(ctx context.Context, to io.Writer, maxSize int64) error
}

// output is the entry of a mail in the output of mail.list.
func (m mailInfo) output() map[string]any {
	texts := func(list []string) []any {
		out := make([]any, len(list))
		for i, s := range list {
			out[i] = s
		}
		return out
	}
	files := make([]any, len(m.attachments))
	for i, a := range m.attachments {
		files[i] = map[string]any{"name": a.name, "size": a.size, "type": a.typ}
	}
	return map[string]any{
		"id": m.id, "messageId": m.messageID, "from": m.from, "fromName": m.fromName, "to": texts(m.to), "cc": texts(m.cc),
		"subject": m.subject, "received": m.received, "read": m.read, "size": m.size, "attachments": files,
	}
}

// Limits for what a mail may bring into a run: the sender decides on all of it.
const (
	maxAddresses = 1000 // addresses in to and in cc
	maxParts     = 1000 // MIME parts of a mail
	maxPartDepth = 50   // nested MIME parts
)

// mailRef finds a mail again: the folder and the number of the mail in it. The numbers of a
// folder hold only as long as validity stays the same.
type mailRef struct {
	folder   string // as the server names it
	validity uint32
	uid      uint32
}

// messageRefs reads the field messages: the id of a mail or a list of them.
func messageRefs(v any) ([]mailRef, error) {
	var ids []any
	switch v := v.(type) {
	case []any:
		ids = v
	case []string:
		for _, s := range v {
			ids = append(ids, s)
		}
	default:
		ids = []any{v}
	}
	if len(ids) > limitMaxMessages {
		return nil, fmt.Errorf("messages: %d mails, more than %d", len(ids), limitMaxMessages)
	}
	out := make([]mailRef, len(ids))
	for i, id := range ids {
		s, ok := id.(string)
		if !ok {
			return nil, errors.New("messages: expected the id of a mail from mail.list or a list of them, e.g. map(results.new.output, .id)")
		}
		var err error
		if out[i], err = parseMailRef(strings.TrimSpace(s)); err != nil {
			return nil, fmt.Errorf("messages: %w", err)
		}
	}
	return out, nil
}

const mailRefPrefix = "imap1."

// String is the id of a mail in the output: a text without meaning for the user.
func (r mailRef) String() string {
	return fmt.Sprintf("%s%d.%d.%s", mailRefPrefix, r.validity, r.uid, base64.RawURLEncoding.EncodeToString([]byte(r.folder)))
}

// parseMailRef reads the id of a mail.
func parseMailRef(id string) (mailRef, error) {
	bad := errors.New("this is not the id of a mail from mail.list")
	parts := strings.Split(strings.TrimPrefix(id, mailRefPrefix), ".")
	if !strings.HasPrefix(id, mailRefPrefix) || len(parts) != 3 {
		return mailRef{}, bad
	}
	var n [2]uint32
	for i := range n {
		v, err := strconv.ParseUint(parts[i], 10, 32)
		if err != nil || v == 0 || v > math.MaxUint32 {
			return mailRef{}, bad
		}
		n[i] = uint32(v)
	}
	folder, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil || len(folder) == 0 || !utf8.Valid(folder) || strings.ContainsFunc(string(folder), unicode.IsControl) {
		return mailRef{}, bad
	}
	return mailRef{folder: string(folder), validity: n[0], uid: n[1]}, nil
}
