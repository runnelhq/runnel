package mail

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapclient"
)

// changeBatch is the number of mails in one command that changes them: servers take only
// lines of some thousand characters.
const changeBatch = 500

// mailGroup is mails of one folder.
type mailGroup struct {
	folder   string
	validity uint32
	uids     []imap.UID
}

// groups sorts the mails by folder and leaves out repeated ones.
func groups(refs []mailRef) []mailGroup {
	var out []mailGroup
	seen := map[mailRef]bool{}
	for _, r := range refs {
		if seen[r] {
			continue
		}
		seen[r] = true
		i := slices.IndexFunc(out, func(g mailGroup) bool { return g.folder == r.folder && g.validity == r.validity })
		if i < 0 {
			i = len(out)
			out = append(out, mailGroup{folder: r.folder, validity: r.validity})
		}
		out[i].uids = append(out[i].uids, imap.UID(r.uid))
	}
	return out
}

// change opens the folders of the mails one after the other and calls each for a number of
// mails in the open one. Before the first change, all mails must be there.
func (b *imapMailbox) change(ctx context.Context, all []mailGroup, flags []imap.Flag, each func(g mailGroup, uids []imap.UID) error) error {
	if len(all) > 1 {
		for _, g := range all {
			if err := b.openGroup(ctx, g, flags); err != nil {
				return err
			}
		}
	}
	for _, g := range all {
		if err := b.openGroup(ctx, g, flags); err != nil {
			return err
		}
		for uids := range slices.Chunk(g.uids, changeBatch) {
			if err := ctx.Err(); err != nil {
				return err
			}
			b.conn.allow(folderBudget)
			if err := each(g, uids); err != nil {
				return b.tooMuch(err)
			}
		}
	}
	return nil
}

// openGroup opens the folder of the mails to change them; the folder must keep the flags
// and all mails must be there.
func (b *imapMailbox) openGroup(ctx context.Context, g mailGroup, flags []imap.Flag) error {
	data, err := b.openFolder(g.folder, g.validity, false)
	if err != nil {
		return err
	}
	for _, f := range flags {
		// Without a list, a server refuses the change itself.
		if len(data.PermanentFlags) > 0 && !slices.Contains(data.PermanentFlags, f) && !slices.Contains(data.PermanentFlags, imap.FlagWildcard) {
			return fmt.Errorf("the mails in folder %q cannot be changed: the user may only read the folder, or the server does not keep the mark %s", g.folder, f)
		}
	}
	there := map[imap.UID]bool{}
	err = b.fetch(ctx, g.uids, &imap.FetchOptions{UID: true}, func(m *imapclient.FetchMessageBuffer) { there[m.UID] = true })
	if err != nil {
		return err
	}
	missing := 0
	for _, uid := range g.uids {
		if !there[uid] {
			missing++
		}
	}
	if missing > 0 {
		return fmt.Errorf("%d of %d %s no longer in folder %q (moved or deleted); nothing was changed there", missing, len(g.uids), plural(len(g.uids), "mail"), g.folder)
	}
	return nil
}

// mark implements mailbox.
func (b *imapMailbox) mark(ctx context.Context, ids []string, m marks) (int, error) {
	refs, err := mailRefs(ids)
	if err != nil {
		return 0, err
	}
	var set, remove, used []imap.Flag
	for _, f := range []struct {
		flag imap.Flag
		want *bool
	}{{imap.FlagSeen, m.read}, {imap.FlagFlagged, m.flagged}} {
		switch {
		case f.want == nil:
			continue
		case *f.want:
			set = append(set, f.flag)
		default:
			remove = append(remove, f.flag)
		}
		used = append(used, f.flag)
	}
	all, n := groups(refs), 0
	err = b.change(ctx, all, used, func(g mailGroup, uids []imap.UID) error {
		err := b.store(uids, imap.StoreFlagsAdd, set)
		if err == nil {
			err = b.store(uids, imap.StoreFlagsDel, remove)
		}
		if err != nil {
			return refused("mark", g.folder, err)
		}
		n += len(uids)
		return nil
	})
	if err != nil {
		return n, b.srv.fail(ctx, err)
	}
	return n, nil
}

func (b *imapMailbox) store(uids []imap.UID, op imap.StoreFlagsOp, flags []imap.Flag) error {
	if len(flags) == 0 {
		return nil
	}
	return b.c.Store(imap.UIDSetNum(uids...), &imap.StoreFlags{Op: op, Silent: true, Flags: flags}, nil).Close()
}

// refused names what the server did not do; other errors stay as they are.
func refused(what, folder string, err error) error {
	if e, ok := errors.AsType[*imap.Error](err); ok {
		return fmt.Errorf("cannot %s the mails in folder %q (the server says: %s)", what, folder, serverText(e))
	}
	return err
}

// mailRefs reads the ids of mails.
func mailRefs(ids []string) ([]mailRef, error) {
	out := make([]mailRef, len(ids))
	for i, id := range ids {
		var err error
		if out[i], err = parseMailRef(id); err != nil {
			return nil, fmt.Errorf("messages: %w", err)
		}
	}
	return out, nil
}

var errNoMove = errors.New("the server cannot move mails safely: it offers neither MOVE nor UIDPLUS; mark the mails instead (mail.mark)")

// move implements mailbox.
func (b *imapMailbox) move(ctx context.Context, list []string, target string) (moved, error) {
	refs, err := mailRefs(list)
	if err != nil {
		return moved{}, err
	}
	folder, err := b.folderName(target)
	if err != nil {
		return moved{}, b.srv.fail(ctx, err)
	}
	ids := map[mailRef]string{}
	var away []mailRef
	for _, r := range refs {
		if sameFolder(r.folder, folder) {
			ids[r] = r.String() // it is there already
		} else {
			away = append(away, r)
		}
	}
	all := groups(away)
	caps := b.c.Caps()
	if len(all) > 0 && !caps.Has(imap.CapMove) && !caps.Has(imap.CapUIDPlus) {
		// It could only remove all mails marked for deletion, also those of others.
		return moved{}, b.srv.fail(ctx, errNoMove)
	}
	out := moved{}
	err = b.change(ctx, all, nil, func(g mailGroup, uids []imap.UID) error {
		data, err := b.moveBatch(uids, folder)
		if err != nil {
			if e, ok := errors.AsType[*imap.Error](err); ok {
				if missing := b.noFolder(target, folder, e); missing != nil {
					return missing
				}
			}
			return refused("move", g.folder, err)
		}
		out.count += len(uids)
		for from, to := range newUIDs(data, uids) {
			ids[mailRef{g.folder, g.validity, uint32(from)}] = mailRef{folder, data.UIDValidity, uint32(to)}.String()
		}
		return nil
	})
	seen := map[mailRef]bool{}
	for _, r := range refs {
		if id, ok := ids[r]; ok && !seen[r] {
			seen[r] = true
			out.ids = append(out.ids, id)
		}
	}
	if err != nil {
		return out, b.srv.fail(ctx, err)
	}
	return out, nil
}

// moveBatch moves mails of the open folder. Without MOVE it copies them and removes the
// originals, each step only after the one before succeeded: the library would send all at
// once and remove the mails even if they could not be copied.
func (b *imapMailbox) moveBatch(uids []imap.UID, folder string) (*imap.CopyData, error) {
	set := imap.UIDSetNum(uids...)
	if b.c.Caps().Has(imap.CapMove) {
		data, err := b.c.Move(set, folder).Wait()
		if err != nil {
			return nil, err
		}
		from, _ := data.SourceUIDs.(imap.UIDSet)
		to, _ := data.DestUIDs.(imap.UIDSet)
		return &imap.CopyData{UIDValidity: data.UIDValidity, SourceUIDs: from, DestUIDs: to}, nil
	}
	data, err := b.c.Copy(set, folder).Wait()
	if err != nil {
		return nil, err
	}
	if err = b.store(uids, imap.StoreFlagsAdd, []imap.Flag{imap.FlagDeleted}); err == nil {
		err = b.c.UIDExpunge(set).Close()
	}
	if e, ok := errors.AsType[*imap.Error](err); ok {
		return nil, fmt.Errorf("the mails were copied to folder %q, but the server did not remove them from their old one (it says: %s)", folder, serverText(e))
	}
	return data, err
}

// newUIDs pairs the old numbers of moved mails with the new ones. A server that does not
// name them, or names them in a way that makes no sense, gives none.
func newUIDs(data *imap.CopyData, uids []imap.UID) map[imap.UID]imap.UID {
	if data.UIDValidity == 0 || countUIDs(data.SourceUIDs) != int64(len(uids)) || countUIDs(data.DestUIDs) != int64(len(uids)) {
		return nil
	}
	from, _ := data.SourceUIDs.Nums()
	to, _ := data.DestUIDs.Nums()
	out := make(map[imap.UID]imap.UID, len(uids))
	for i := range from {
		if slices.Contains(uids, from[i]) {
			out[from[i]] = to[i]
		}
	}
	return out
}

// countUIDs counts the numbers of a set before a list is made of them: a few characters can
// stand for billions. A set that makes no sense counts as -1.
func countUIDs(set imap.UIDSet) int64 {
	n := int64(0)
	for _, r := range set {
		if r.Start == 0 || r.Stop < r.Start {
			return -1
		}
		n += int64(r.Stop) - int64(r.Start) + 1
	}
	return n
}
