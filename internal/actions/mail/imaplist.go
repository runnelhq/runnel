package mail

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"mime"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapclient"
	"github.com/emersion/go-message/charset"
)

const (
	fetchBatch  = 100    // mails per request
	maxChecked  = 100000 // mails checked for one list
	maxNamed    = 10     // folders named in a message
	encodedLine = 78     // base64: 76 characters and the line break for 57 bytes
)

// Largest answers of the server in bytes, see limitConn.
const (
	searchBudget = 16 << 20
	fetchBudget  = 32 << 20 // for fetchBatch mails
)

func (b *imapMailbox) server() string { return b.srv.addr }

// found is a mail that matches a query.
type found struct {
	uid      imap.UID
	received time.Time
}

// list implements mailbox. The server narrows the mails by what all servers do alike (read,
// day of arrival). The rest is checked here: some servers search the subject and the sender
// only by whole words, and a mail they do not find would be missing without a message.
func (b *imapMailbox) list(ctx context.Context, q query) (listing, error) {
	folder, err := b.folderName(q.folder)
	if err != nil {
		return listing{}, b.srv.fail(ctx, err)
	}
	if err := b.allowUnicode(folder); err != nil {
		return listing{}, b.srv.fail(ctx, err)
	}
	data, err := b.examine(folder)
	if err != nil {
		if e, ok := errors.AsType[*imap.Error](err); ok && ctx.Err() == nil {
			err = b.noFolder(q.folder, folder, e)
		}
		return listing{}, b.srv.fail(ctx, err)
	}
	if data.NumMessages == 0 {
		return listing{}, nil
	}
	out, err := b.find(ctx, q, mailRef{folder: folder, validity: data.UIDValidity})
	if err != nil {
		return listing{}, b.srv.fail(ctx, err)
	}
	return out, nil
}

func (b *imapMailbox) find(ctx context.Context, q query, ref mailRef) (listing, error) {
	uids, err := b.search(q)
	if err != nil {
		return listing{}, err
	}
	// First only what the filters and the order need, for all mails; then the rest for those
	// in the output.
	var matches []found
	opts := &imap.FetchOptions{UID: true, InternalDate: true, Envelope: q.from != "" || q.subject != ""}
	if q.attachments != "" {
		opts.BodyStructure = &imap.FetchItemBodyStructure{Extended: true}
	}
	err = b.fetch(ctx, uids, opts, func(m *imapclient.FetchMessageBuffer) {
		info := readMail(m, ref)
		if !m.InternalDate.Before(q.since) && q.matchFrom(senders(m.Envelope)) && q.matchSubject(info.subject) && q.matchAttachments(info.attachments) {
			matches = append(matches, found{m.UID, m.InternalDate})
		}
	})
	if err != nil {
		return listing{}, err
	}
	slices.SortFunc(matches, func(x, y found) int {
		return cmp.Or(x.received.Compare(y.received), cmp.Compare(x.uid, y.uid))
	})
	out := listing{total: len(matches)}
	matches = matches[:min(len(matches), q.max)]
	uids = uids[:0]
	for _, m := range matches {
		uids = append(uids, m.uid)
	}
	mails := make(map[imap.UID]mailInfo, len(matches))
	opts = &imap.FetchOptions{UID: true, InternalDate: true, Envelope: true, Flags: true, RFC822Size: true,
		BodyStructure: &imap.FetchItemBodyStructure{Extended: true}}
	err = b.fetch(ctx, uids, opts, func(m *imapclient.FetchMessageBuffer) {
		info := readMail(m, ref)
		if info.cut {
			out.cut++
		}
		mails[m.UID] = info.mailInfo
	})
	if err != nil {
		return listing{}, err
	}
	for _, m := range matches {
		if info, ok := mails[m.uid]; ok { // otherwise deleted in between
			out.mails = append(out.mails, info)
		} else {
			out.total--
		}
	}
	return out, nil
}

// search returns the mails of the open folder that may match.
func (b *imapMailbox) search(q query) ([]imap.UID, error) {
	criteria := &imap.SearchCriteria{}
	switch q.include {
	case "unread":
		criteria.NotFlag = []imap.Flag{imap.FlagSeen}
	case "read":
		criteria.Flag = []imap.Flag{imap.FlagSeen}
	}
	if !q.since.IsZero() {
		// The server compares days in its own time zone; the time is checked later.
		criteria.Since = q.since.UTC().AddDate(0, 0, -1)
	}
	b.conn.allow(searchBudget)
	data, err := b.c.UIDSearch(criteria, nil).Wait()
	if err != nil {
		return nil, b.tooMuch(err)
	}
	set, _ := data.All.(imap.UIDSet)
	// Counted before the list is made: a few characters can stand for billions of mails.
	count := int64(0)
	for _, r := range set {
		if r.Start == 0 || r.Stop < r.Start {
			return nil, errors.New("the server sent a list of mails that makes no sense")
		}
		count += int64(r.Stop) - int64(r.Start) + 1
	}
	if count > maxChecked {
		return nil, fmt.Errorf("%d mails to check, more than %d; set since, or move mails that are done to another folder", count, maxChecked)
	}
	uids, _ := set.Nums()
	return uids, nil
}

// fetch reads parts of the mails in batches.
func (b *imapMailbox) fetch(ctx context.Context, uids []imap.UID, opts *imap.FetchOptions, each func(*imapclient.FetchMessageBuffer)) error {
	for batch := range slices.Chunk(uids, fetchBatch) {
		if err := ctx.Err(); err != nil {
			return err
		}
		b.conn.allow(fetchBudget)
		mails, err := b.c.Fetch(imap.UIDSetNum(batch...), opts).Collect()
		if err != nil {
			return b.tooMuch(err)
		}
		for _, m := range mails {
			each(m)
		}
	}
	return nil
}

// allowUnicode prepares for a folder name with letters beyond ASCII. The library writes such
// a name in UTF-8 as soon as the server offers IMAP4rev2, but a server like Dovecot 2.4 takes
// UTF-8 only after ENABLE and the older notation (modified UTF-7) until then.
//
// It is enabled only when needed: from then on the server writes & as it is, while the
// library still expects and sends the older &-.
func (b *imapMailbox) allowUnicode(name string) error {
	if !strings.ContainsFunc(name, func(r rune) bool { return r > unicode.MaxASCII }) || !b.c.Caps().Has(imap.CapIMAP4rev2) {
		return nil
	}
	if strings.Contains(name, "&") {
		return fmt.Errorf("folder %q: Runnel cannot open a folder with both & and letters like ä on this server (IMAP4rev2); rename the folder", name)
	}
	b.conn.allow(folderBudget)
	_, err := b.c.Enable(imap.CapIMAP4rev2).Wait()
	return b.tooMuch(err)
}

// folderName turns the levels of a folder (with /) into the name on the server, which may
// separate them with another sign.
func (b *imapMailbox) folderName(folder string) (string, error) {
	if !strings.Contains(folder, "/") {
		return folder, nil
	}
	b.conn.allow(folderBudget)
	list, err := b.c.List("", "", nil).Collect()
	if err != nil {
		return "", b.tooMuch(err)
	}
	if len(list) == 0 || list[0].Delim == 0 {
		return folder, nil
	}
	return strings.ReplaceAll(folder, "/", string(list[0].Delim)), nil
}

// noFolder explains why a folder cannot be opened, with the folders there are.
func (b *imapMailbox) noFolder(folder, name string, refused *imap.Error) error {
	b.conn.allow(folderBudget)
	list, err := b.c.List("", "*", nil).Collect()
	if err != nil {
		return refused
	}
	last := func(s string) string { return strings.ToLower(s[strings.LastIndex(s, "/")+1:]) }
	var similar, names []string
	for _, f := range list {
		if f.Mailbox == name {
			return fmt.Errorf("folder %q cannot be opened (the server says: %s)", folder, serverText(refused))
		}
		if slices.Contains(f.Attrs, imap.MailboxAttrNoSelect) || slices.Contains(f.Attrs, imap.MailboxAttrNonExistent) {
			continue
		}
		shown := f.Mailbox
		if f.Delim != 0 {
			shown = strings.ReplaceAll(shown, string(f.Delim), "/")
		}
		if shown = headerText(shown); last(shown) == last(folder) {
			similar = append(similar, shown)
		} else {
			names = append(names, shown)
		}
	}
	slices.Sort(similar)
	slices.Sort(names)
	names = append(similar, names...)
	more := ""
	if len(names) > maxNamed {
		more = fmt.Sprintf(" and %d more", len(names)-maxNamed)
		names = names[:maxNamed]
	}
	return fmt.Errorf("folder %q does not exist; the mailbox has: %s%s", folder, strings.Join(names, ", "), more)
}

// imapMail is a mail with a note whether something was left out.
type imapMail struct {
	mailInfo
	cut bool
}

// readMail turns the answer of the server into a mail; parts that were not asked for stay
// empty. All texts come from the sender.
func readMail(m *imapclient.FetchMessageBuffer, ref mailRef) imapMail {
	ref.uid = uint32(m.UID)
	out := imapMail{mailInfo: mailInfo{id: ref.String(), received: m.InternalDate.Local(), size: m.RFC822Size, read: slices.Contains(m.Flags, imap.FlagSeen)}}
	if e := m.Envelope; e != nil {
		out.subject = headerText(e.Subject)
		if e.MessageID != "" {
			out.messageID = "<" + headerText(e.MessageID) + ">"
		}
		for _, a := range e.From {
			if addr := a.Addr(); addr != "" {
				out.from, out.fromName = headerText(addr), headerText(a.Name)
				break
			}
		}
		var cutTo, cutCc bool
		out.to, cutTo = addressTexts(e.To)
		out.cc, cutCc = addressTexts(e.Cc)
		out.cut = cutTo || cutCc
	}
	if m.BodyStructure != nil {
		w := &partWalker{}
		w.walk(m.BodyStructure, "", nil)
		out.attachments = w.list
		out.cut = out.cut || w.cut
	}
	return out
}

func senders(e *imap.Envelope) []string {
	if e == nil {
		return nil
	}
	list, _ := addressTexts(e.From)
	return list
}

func addressTexts(list []imap.Address) (out []string, cut bool) {
	for _, a := range list {
		addr := headerText(a.Addr())
		if addr == "" {
			continue // start or end of a group
		}
		if len(out) == maxAddresses {
			return out, true
		}
		out = append(out, addr)
	}
	return out, false
}

// partWalker collects the attachments of a mail from its structure.
type partWalker struct {
	inline bool // also pictures inside the text

	list  []attachment
	parts []mailPart // of list
	count int
	cut   bool
}

// mailPart finds the content of an attachment in its mail.
type mailPart struct {
	path     []int
	encoding string
}

func (w *partWalker) walk(bs imap.BodyStructure, parent string, at []int) {
	w.count++
	if w.count > maxParts || len(at) > maxPartDepth {
		w.cut = true
		return
	}
	switch p := bs.(type) {
	case *imap.BodyStructureMultiPart:
		for i, child := range p.Children {
			if w.count > maxParts {
				return
			}
			w.walk(child, strings.ToLower(p.Subtype), append(slices.Clone(at), i+1))
		}
	case *imap.BodyStructureSinglePart:
		name, ok := attachmentName(p, parent)
		if ok || w.inline && name != "" {
			if len(at) == 0 {
				at = []int{1} // the mail is only this part
			}
			w.parts = append(w.parts, mailPart{path: at, encoding: p.Encoding})
			w.list = append(w.list, attachment{name: name, typ: headerText(p.MediaType()), size: decodedSize(p)})
		}
	}
}

// attachmentName returns the file name of a part, and whether the part is an attachment:
// not the text of the mail and not a picture inside the text (e.g. a logo in a signature).
// Only the picture has a name then.
func attachmentName(p *imap.BodyStructureSinglePart, parent string) (string, bool) {
	disposition, name := "", ""
	if d := p.Disposition(); d != nil {
		disposition = strings.ToLower(d.Value)
		name = param(d.Params, "filename")
	}
	if name == "" {
		name = param(p.Params, "name")
	}
	name = headerText(name)
	typ := p.MediaType()
	// Pictures of the text have a Content-ID that the HTML names. Mail programs also give one
	// to real attachments; those say so and are not related to a text.
	if strings.HasPrefix(typ, "image/") && p.ID != "" && (disposition != "attachment" || parent == "related") {
		return cmp.Or(name, "image"+pictureEnding(p.Subtype)), false
	}
	if name != "" {
		return name, true
	}
	switch {
	case typ == "message/rfc822" || typ == "message/global":
		if p.MessageRFC822 != nil && p.MessageRFC822.Envelope != nil {
			// A slash is no path here.
			name = strings.NewReplacer("/", "_", `\`, "_").Replace(headerText(p.MessageRFC822.Envelope.Subject))
		}
		return cmp.Or(name, "message") + ".eml", true
	case typ == "application/pdf":
		return "attachment.pdf", true
	case disposition == "attachment" || strings.HasPrefix(typ, "application/") || strings.HasPrefix(typ, "image/"):
		return "attachment", true
	}
	return "", false
}

// pictureEnding is the ending of a file for a kind of picture.
func pictureEnding(subtype string) string {
	switch s := strings.ToLower(subtype); s {
	case "png", "gif", "bmp", "webp", "tiff":
		return "." + s
	case "jpeg", "jpg", "pjpeg":
		return ".jpg"
	case "svg+xml":
		return ".svg"
	}
	return ""
}

// decodedSize is the size of a part without its encoding; the server only knows the encoded
// size.
func decodedSize(p *imap.BodyStructureSinglePart) int64 {
	if strings.EqualFold(p.Encoding, "base64") {
		return int64(p.Size) * 57 / encodedLine
	}
	return int64(p.Size)
}

// param reads a parameter of a part, also one that is split or names its character set
// (RFC 2231): servers pass name*, name*0 and name*0* on as they are.
func param(params map[string]string, name string) string {
	if v, ok := params[name+"*"]; ok {
		return extended(v)
	}
	var b strings.Builder
	encoded := false
	for i := 0; ; i++ {
		key := name + "*" + strconv.Itoa(i)
		if v, ok := params[key+"*"]; ok {
			encoded = encoded || i == 0
			b.WriteString(v)
		} else if v, ok := params[key]; ok {
			if encoded {
				v = url.PathEscape(v)
			}
			b.WriteString(v)
		} else if i > 0 {
			break
		} else {
			return params[name]
		}
	}
	if encoded {
		return extended(b.String())
	}
	return b.String()
}

// extended decodes charset'language'text with percent signs.
func extended(s string) string {
	parts := strings.SplitN(s, "'", 3)
	if len(parts) != 3 {
		return s
	}
	text, err := url.PathUnescape(parts[2])
	if err != nil {
		return parts[2]
	}
	// WordDecoder knows the character sets; Q encoding takes any byte as =XX.
	var q strings.Builder
	for i := range len(text) {
		fmt.Fprintf(&q, "=%02X", text[i])
	}
	d := &mime.WordDecoder{CharsetReader: charset.Reader}
	if out, err := d.Decode("=?" + cmp.Or(parts[0], "utf-8") + "?Q?" + q.String() + "?="); err == nil {
		return out
	}
	return text
}
