package mail

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapclient"

	"github.com/runnelhq/runnel/internal/connection"
)

// Watch is a folder a mail trigger watches (S102a, ADR 0037), with filters like mail.list.
type Watch struct {
	Folder, From, Subject, Attachments string
	Unread                             bool // only unread mails
}

func (w Watch) query() (query, error) {
	a := listAction{Folder: w.Folder, From: w.From, Subject: w.Subject, Attachments: w.Attachments}
	if w.Unread {
		a.Include = "unread"
	}
	q, _, err := a.query()
	return q, err
}

// Check checks the filters.
func (w Watch) Check() error {
	_, err := w.query()
	return err
}

// Mail is a mail for a trigger; Data is trigger.mail in expressions.
type Mail struct {
	ID       string
	Received time.Time
	Data     map[string]any
}

// Watched is an open mailbox with a folder a trigger watches.
type Watched struct {
	box mailbox
	q   query
}

// OpenWatch opens the mailbox of a connection for w. Close it after use.
func OpenWatch(ctx context.Context, resolve connection.Resolver, name string, w Watch) (*Watched, error) {
	q, err := w.query()
	if err != nil {
		return nil, err
	}
	box, err := openMailbox(ctx, resolve, name)
	if err != nil {
		return nil, err
	}
	return &Watched{box: box, q: q}, nil
}

// Close ends the connection.
func (w *Watched) Close() { w.box.close() }

// List returns the oldest mails that match, at most limit, without the known ones, and those
// of the known ones that match.
func (w *Watched) List(ctx context.Context, known []string, limit int) ([]Mail, map[string]bool, error) {
	q := w.q
	q.max, q.known = limit, make(map[string]bool, len(known))
	for _, id := range known {
		q.known[id] = true
	}
	found, err := w.box.list(ctx, q)
	if err != nil {
		return nil, nil, err
	}
	out := make([]Mail, len(found.mails))
	for i, m := range found.mails {
		data := m.output()
		delete(data, "read")
		delete(data, "size")
		out[i] = Mail{ID: m.id, Received: m.received, Data: data}
	}
	return out, found.known, nil
}

// There returns those of the mails that are still in the folder, also if they no longer match.
func (w *Watched) There(ctx context.Context, ids []string) (map[string]bool, error) {
	return w.box.there(ctx, w.q.folder, ids)
}

// CheckTargets checks that mails can be moved from the folder to the others.
func (w *Watched) CheckTargets(ctx context.Context, folders []string) error {
	return w.box.targets(ctx, w.q.folder, folders)
}

// Move moves a mail to another folder.
func (w *Watched) Move(ctx context.Context, id, folder string) error {
	done, err := w.box.move(ctx, []string{id}, folder)
	if err == nil && done.count == 0 {
		err = errSameFolder(folder) // the mail would start runs without end
	}
	return err
}

// MarkRead marks a mail as read.
func (w *Watched) MarkRead(ctx context.Context, id string) error {
	read := true
	_, err := w.box.mark(ctx, []string{id}, marks{read: &read})
	return err
}

func errSameFolder(folder string) error {
	return fmt.Errorf("folder %q is the watched folder itself; name another folder", folder)
}

// there implements mailbox.
func (b *imapMailbox) there(ctx context.Context, folder string, ids []string) (map[string]bool, error) {
	name, err := b.folderName(folder)
	if err != nil {
		return nil, b.srv.fail(ctx, err)
	}
	data, err := b.examine(name)
	if err != nil {
		return nil, b.srv.fail(ctx, err)
	}
	refs, err := mailRefs(ids)
	if err != nil {
		return nil, err
	}
	var uids []imap.UID
	for _, r := range refs {
		if r.folder == name && r.validity == data.UIDValidity {
			uids = append(uids, imap.UID(r.uid))
		}
	}
	out := map[string]bool{}
	err = b.fetch(ctx, uids, &imap.FetchOptions{UID: true}, func(m *imapclient.FetchMessageBuffer) {
		out[mailRef{name, data.UIDValidity, uint32(m.UID)}.String()] = true
	})
	if err != nil {
		return nil, b.srv.fail(ctx, err)
	}
	return out, nil
}

// targets implements mailbox.
func (b *imapMailbox) targets(ctx context.Context, folder string, to []string) error {
	if len(to) == 0 {
		return nil
	}
	if caps := b.c.Caps(); !caps.Has(imap.CapMove) && !caps.Has(imap.CapUIDPlus) {
		return b.srv.fail(ctx, errNoMove)
	}
	from, err := b.folderName(folder)
	if err != nil {
		return b.srv.fail(ctx, err)
	}
	for _, f := range to {
		name, err := b.folderName(f)
		if err == nil {
			if sameFolder(name, from) {
				return errSameFolder(f)
			}
			_, err = b.examine(name)
		}
		if e, ok := errors.AsType[*imap.Error](err); ok && ctx.Err() == nil {
			if err = b.noFolder(f, name, e); err == nil {
				err = fmt.Errorf("folder %q cannot be opened (the server says: %s)", f, serverText(e))
			}
		}
		if err != nil {
			return b.srv.fail(ctx, err)
		}
	}
	return nil
}

// sameFolder compares names as the server gives them; only INBOX ignores case.
func sameFolder(x, y string) bool {
	return x == y || strings.EqualFold(x, "INBOX") && strings.EqualFold(y, "INBOX")
}

// there implements mailbox.
func (b *graphMailbox) there(ctx context.Context, folder string, refs []string) (map[string]bool, error) {
	id, err := b.folder(ctx, folder)
	if err != nil {
		return nil, b.fail(ctx, err)
	}
	out := map[string]bool{}
	for _, ref := range refs {
		mail, err := parseGraphRef(ref)
		if err != nil {
			return nil, err
		}
		switch parent, err := b.parent(ctx, mail); {
		case err == nil:
			if parent == id {
				out[ref] = true
			}
		case !errors.Is(gone(err), errGone):
			return nil, b.fail(ctx, err)
		}
	}
	return out, nil
}

// targets implements mailbox. It compares ids: a folder can have several names (INBOX).
func (b *graphMailbox) targets(ctx context.Context, folder string, to []string) error {
	from, err := b.folder(ctx, folder)
	for _, f := range to {
		id := ""
		if err == nil {
			id, err = b.folder(ctx, f)
		}
		if err == nil && id == from {
			return errSameFolder(f)
		}
	}
	if err != nil {
		return b.fail(ctx, err)
	}
	return nil
}
