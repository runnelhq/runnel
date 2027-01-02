package mail

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/runnelhq/runnel/internal/connection"
	"github.com/runnelhq/runnel/internal/connections"
	"github.com/runnelhq/runnel/internal/model"
	"github.com/runnelhq/runnel/internal/msgraph"
)

const (
	graphPage       = 100      // mails or folders per request
	graphBudget     = 32 << 20 // bytes of an answer with graphPage mails
	graphRefPrefix  = "graph1."
	maxGraphRef     = 2000
	graphSizeOfMail = "Integer 0x0E08" // MAPI: PidTagMessageSize; Graph has no field for it
)

// graphMailbox is the mailbox of an m365 connection, read through Microsoft Graph (S101c).
type graphMailbox struct {
	name    string // of the connection
	mailbox string
	g       *msgraph.Client
}

// openGraph signs in with an m365 connection; that the mailbox exists shows the first
// request.
func openGraph(ctx context.Context, conn connection.Resolved) (*graphMailbox, error) {
	var cfg connections.M365
	if err := connections.Builtin().Decode(conn, &cfg); err != nil {
		return nil, err
	}
	b := &graphMailbox{name: conn.Name, mailbox: strings.TrimSpace(cfg.Mailbox)}
	if b.mailbox == "" {
		return nil, fmt.Errorf("connection %s names no mailbox: set mailbox in it", conn.Name)
	}
	g, timeout, err := graphClient(conn.Name, cfg)
	if err != nil {
		return nil, err
	}
	b.g = g
	sctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	if err := g.SignIn(sctx); err != nil {
		if ctx.Err() == nil && errors.Is(sctx.Err(), context.DeadlineExceeded) {
			return nil, fmt.Errorf("connection %s: Microsoft Entra did not answer within %s", conn.Name, timeout)
		}
		return nil, b.fail(ctx, err)
	}
	return b, nil
}

// graphClient returns the client of an m365 connection and its timeout.
func graphClient(name string, cfg connections.M365) (*msgraph.Client, time.Duration, error) {
	timeout := graphTimeout
	if cfg.Timeout != "" {
		d, err := model.Duration(cfg.Timeout).Value()
		if err != nil {
			return nil, 0, fmt.Errorf("connection %s: timeout: %w", name, err)
		}
		timeout = d
	}
	g, err := msgraph.New(msgraph.Config{Tenant: cfg.Tenant, ClientID: cfg.ClientID, ClientSecret: cfg.ClientSecret, GraphURL: cfg.GraphURL, LoginURL: cfg.LoginURL})
	if err != nil {
		return nil, 0, fmt.Errorf("connection %s: %w", name, err)
	}
	return g, timeout, nil
}

// CheckM365 signs in to the mailbox of an m365 connection and reads the number of mails in
// the inbox (Test connection in the editor).
func CheckM365(ctx context.Context, c connection.Resolved) (string, error) {
	b, err := openGraph(ctx, c)
	if err != nil {
		return "", err
	}
	var inbox struct {
		Total int `json:"totalItemCount"`
	}
	if err := b.get(ctx, "mailFolders/inbox", url.Values{"$select": {"totalItemCount"}}, &inbox); err != nil {
		return "", b.fail(ctx, err)
	}
	return fmt.Sprintf("signed in to the mailbox %s, the inbox has %d %s", b.mailbox, inbox.Total, plural(inbox.Total, "mail")), nil
}

func (b *graphMailbox) server() string { return "Microsoft 365 (" + b.mailbox + ")" }
func (b *graphMailbox) close()         {}

// request returns a request for the mailbox. Every one asks for ids that stay the same when
// a mail is moved.
func (b *graphMailbox) request(method, path string, query url.Values) msgraph.Request {
	return msgraph.Request{Method: method, Path: "users/" + url.PathEscape(b.mailbox) + "/" + path, Query: query,
		Header: http.Header{"Prefer": {`IdType="ImmutableId"`}}, MaxAnswer: graphBudget}
}

func (b *graphMailbox) get(ctx context.Context, path string, query url.Values, out any) error {
	return b.g.JSON(ctx, b.request(http.MethodGet, path, query), out)
}

// graphPages calls each with the pages of a list until it returns false.
func graphPages[T any](ctx context.Context, b *graphMailbox, path string, query url.Values, each func(list []T, count *int) (bool, error)) error {
	r := b.request(http.MethodGet, path, query)
	for {
		var page struct {
			Value []T    `json:"value"`
			Count *int   `json:"@odata.count"`
			Next  string `json:"@odata.nextLink"`
		}
		if err := b.g.JSON(ctx, r, &page); err != nil {
			return err
		}
		if more, err := each(page.Value, page.Count); err != nil || !more || page.Next == "" {
			return err
		}
		r.Path, r.Query, r.URL = "", nil, page.Next
	}
}

// fail names the connection in an error; a cancelled or timed out run returns its own error.
func (b *graphMailbox) fail(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if isStatus(err, http.StatusForbidden) {
		return fmt.Errorf("connection %s: %w; the application needs Mail.Read for the mailbox %s, and Mail.ReadWrite to mark or move mails", b.name, err, b.mailbox)
	}
	return fmt.Errorf("connection %s: %w", b.name, err)
}

// graphMessage is a mail as Graph returns it.
type graphMessage struct {
	ID          string            `json:"id"`
	MessageID   string            `json:"internetMessageId"`
	Subject     string            `json:"subject"`
	From        graphAddress      `json:"from"`
	To          []graphAddress    `json:"toRecipients"`
	Cc          []graphAddress    `json:"ccRecipients"`
	Received    time.Time         `json:"receivedDateTime"`
	Read        bool              `json:"isRead"`
	Attachments []graphAttachment `json:"attachments"`
	More        string            `json:"attachments@odata.nextLink"`
	Body        struct {
		Type    string `json:"contentType"`
		Content string `json:"content"`
	} `json:"body"`
	Extra []struct {
		Value string `json:"value"`
	} `json:"singleValueExtendedProperties"`
}

type graphAddress struct {
	Email struct {
		Name    string `json:"name"`
		Address string `json:"address"`
	} `json:"emailAddress"`
}

type graphAttachment struct {
	Kind   string `json:"@odata.type"`
	ID     string `json:"id"`
	Name   string `json:"name"`
	Type   string `json:"contentType"`
	Size   int64  `json:"size"`
	Inline bool   `json:"isInline"`
}

const (
	graphAttachmentFields = "id,name,contentType,size,isInline"
	graphMailFields       = "id,internetMessageId,subject,from,toRecipients,ccRecipients,receivedDateTime,isRead"
	graphMailExpand       = "attachments($select=" + graphAttachmentFields + "),singleValueExtendedProperties($filter=id eq '" + graphSizeOfMail + "')"
)

// link reports a link to a file in the cloud: the mail does not contain it.
func (a graphAttachment) link() bool { return strings.HasSuffix(a.Kind, ".referenceAttachment") }

// file returns the attachment for the output, and whether it is a picture inside the text.
func (a graphAttachment) file() (attachment, bool) {
	out := attachment{name: headerText(a.Name), typ: headerText(a.Type), size: a.Size}
	picture := a.Inline && strings.HasPrefix(strings.ToLower(a.Type), "image/")
	switch {
	case strings.HasSuffix(a.Kind, ".itemAttachment"):
		// An attached mail: the name is its subject, a slash in it is no path.
		out.name = cmp.Or(strings.NewReplacer("/", "_", `\`, "_").Replace(out.name), "message")
		if !strings.HasSuffix(strings.ToLower(out.name), ".eml") {
			out.name += ".eml"
		}
		out.typ = cmp.Or(out.typ, "message/rfc822")
	case out.name != "":
	case picture:
		out.name = "image" + pictureEnding(strings.ToLower(a.Type)[len("image/"):])
	case strings.EqualFold(a.Type, "application/pdf"):
		out.name = "attachment.pdf"
	default:
		out.name = "attachment"
	}
	return out, picture
}

// list implements mailbox. Graph sorts, and narrows the mails by day and read; the rest is
// checked here, as with imap.
func (b *graphMailbox) list(ctx context.Context, q query) (listing, error) {
	folder, err := b.folder(ctx, q.folder)
	if err != nil {
		return listing{}, b.fail(ctx, err)
	}
	query := url.Values{
		"$select": {graphMailFields}, "$expand": {graphMailExpand},
		"$filter": {graphFilter(q)}, "$orderby": {"receivedDateTime"}, "$top": {strconv.Itoa(graphPage)}, "$count": {"true"},
	}
	l := &graphLister{b: b, q: q, out: listing{known: map[string]bool{}}, seen: map[string]bool{},
		narrowed: q.from != "" || q.subject != "" || q.attachments != "" || !q.since.IsZero() && q.since.Nanosecond() != 0}
	err = graphPages(ctx, b, "mailFolders/"+url.PathEscape(folder)+"/messages", query, func(list []graphMessage, count *int) (bool, error) {
		for _, m := range list {
			if err := l.add(ctx, m); err != nil {
				return false, err
			}
		}
		if len(l.out.mails) == q.max && !l.narrowed && count != nil {
			l.out.total = max(l.out.total, *count) // Graph counted them, no need to read the rest
			return false, nil
		}
		return true, nil
	})
	if err != nil {
		return listing{}, b.fail(ctx, err)
	}
	return l.out, nil
}

// graphFilter returns the filter for Graph by day and read.
func graphFilter(q query) string {
	// Graph sorts only by a field that also comes first in the filter.
	since := time.Date(1900, 1, 1, 0, 0, 0, 0, time.UTC)
	if q.since.After(since) {
		since = q.since.UTC().Truncate(time.Second)
	}
	filter := "receivedDateTime ge " + since.Format(time.RFC3339)
	switch q.include {
	case "unread":
		filter += " and isRead eq false"
	case "read":
		filter += " and isRead eq true"
	}
	return filter
}

// graphLister collects the mails of the pages that match the query.
type graphLister struct {
	b    *graphMailbox
	q    query
	out  listing
	seen map[string]bool // ids of the mails looked at
	// narrowed: the query has filters that Graph does not check, so each mail is read.
	narrowed bool
}

// add looks at a mail and adds it to the listing if it matches and there is room.
func (l *graphLister) add(ctx context.Context, m graphMessage) error {
	if l.seen[m.ID] || m.ID == "" { // mails that arrive or go in between shift the pages
		return nil
	}
	if l.seen[m.ID] = true; len(l.seen) > maxChecked {
		return tooManyMails(len(l.seen))
	}
	known := l.q.known[graphRefPrefix+m.ID]
	if !known && !l.narrowed && len(l.out.mails) == l.q.max {
		l.out.total++
		return nil
	}
	info, cut, links, err := l.b.info(ctx, m)
	if err != nil {
		return err
	}
	if !l.q.match(info) {
		return nil
	}
	if known {
		l.out.known[info.id] = true
		return nil
	}
	if l.out.total++; len(l.out.mails) == l.q.max {
		return nil
	}
	l.out.mails = append(l.out.mails, info)
	if cut {
		l.out.cut++
	}
	if links {
		l.out.links++
	}
	return nil
}

// match reports whether a mail matches the filters; include is up to the server.
func (q query) match(m mailInfo) bool {
	return !m.received.Before(q.since) && q.matchFrom([]string{m.from}) && q.matchSubject(m.subject) && q.matchAttachments(m.attachments)
}

// info turns a mail of Graph into one for the output; all texts come from the sender. cut:
// something was left out, links: it has links to files in the cloud.
func (b *graphMailbox) info(ctx context.Context, m graphMessage) (info mailInfo, cut, links bool, err error) {
	info = mailInfo{id: graphRefPrefix + m.ID, messageID: headerText(m.MessageID), subject: headerText(m.Subject), received: m.Received.Local(), read: m.Read,
		from: headerText(m.From.Email.Address), fromName: headerText(m.From.Email.Name)}
	if len(m.Extra) > 0 {
		info.size, _ = strconv.ParseInt(m.Extra[0].Value, 10, 64)
	}
	var cutTo, cutCc bool
	info.to, cutTo = graphAddresses(m.To)
	info.cc, cutCc = graphAddresses(m.Cc)
	list := m.Attachments
	if m.More != "" { // rare: the page has only the first attachments
		if list, cut, err = b.attachments(ctx, m.ID); err != nil {
			return info, false, false, err
		}
	}
	for _, a := range list {
		if a.link() {
			links = true
		} else if f, picture := a.file(); !picture {
			info.attachments = append(info.attachments, f)
		}
	}
	return info, cut || cutTo || cutCc, links, nil
}

// read implements mailbox. Exchange keeps the content of a mail as HTML or as text, not both.
func (b *graphMailbox) read(ctx context.Context, ref string, maxSize int64) (content, error) {
	id, err := parseGraphRef(ref)
	if err != nil {
		return content{}, fmt.Errorf("message: %w", err)
	}
	r := b.request(http.MethodGet, "messages/"+url.PathEscape(id), url.Values{"$select": {graphMailFields + ",body"}, "$expand": {graphMailExpand}})
	r.MaxAnswer = graphBudget + 6*maxSize // JSON writes a character like < as \u003c
	var m graphMessage
	if err := b.g.JSON(ctx, r, &m); err != nil {
		return content{}, b.fail(ctx, gone(err))
	}
	if int64(len(m.Body.Content)) > maxSize {
		return content{}, errContentSize(maxSize)
	}
	var out content
	if out.mailInfo, out.cut, out.links, err = b.info(ctx, m); err != nil {
		return content{}, b.fail(ctx, err)
	}
	text := decodeText([]byte(m.Body.Content), "")
	if strings.EqualFold(m.Body.Type, "html") {
		out.html, text = text, htmlText(text)
	}
	out.text = strings.Trim(text, "\n")
	return out, nil
}

func graphAddresses(list []graphAddress) (out []string, cut bool) {
	for _, a := range list {
		if addr := headerText(a.Email.Address); addr != "" {
			if len(out) == maxAddresses {
				return out, true
			}
			out = append(out, addr)
		}
	}
	return out, false
}

// attachments reads the attachments of a mail without their content; cut: there are more
// than maxParts.
func (b *graphMailbox) attachments(ctx context.Context, id string) (out []graphAttachment, cut bool, err error) {
	err = graphPages(ctx, b, "messages/"+url.PathEscape(id)+"/attachments", url.Values{"$select": {graphAttachmentFields}}, func(list []graphAttachment, _ *int) (bool, error) {
		out = append(out, list...)
		if cut = len(out) > maxParts; cut {
			out = out[:maxParts]
		}
		return !cut, nil
	})
	return out, cut, err
}

// files implements mailbox.
func (b *graphMailbox) files(ctx context.Context, ref string, inline bool) ([]mailFile, error) {
	id, err := parseGraphRef(ref)
	if err != nil {
		return nil, fmt.Errorf("message: %w", err)
	}
	list, cut, err := b.attachments(ctx, id)
	if err == nil && cut {
		err = fmt.Errorf("the mail has more than %d attachments", maxParts)
	}
	if err != nil {
		return nil, b.fail(ctx, gone(err))
	}
	var out []mailFile
	for _, a := range list {
		f, picture := a.file()
		if picture && !inline {
			continue
		}
		file := mailFile{attachment: f, link: a.link()}
		path := "messages/" + url.PathEscape(id) + "/attachments/" + url.PathEscape(a.ID) + "/$value"
		file.load = func(ctx context.Context, to io.Writer, _ int64) error {
			if err := b.load(ctx, path, to); err != nil {
				return b.fail(ctx, gone(err))
			}
			return nil
		}
		out = append(out, file)
	}
	return out, nil
}

// load streams the content of an attachment.
func (b *graphMailbox) load(ctx context.Context, path string, to io.Writer) error {
	resp, err := b.g.Do(ctx, b.request(http.MethodGet, path, nil))
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("the attachment is missing in the answer of Microsoft Graph (status %d)", resp.StatusCode)
	}
	if _, err = io.Copy(to, resp.Body); errors.Is(err, io.ErrUnexpectedEOF) {
		return &msgraph.NetError{Err: err}
	}
	return err
}

// mark implements mailbox.
func (b *graphMailbox) mark(ctx context.Context, refs []string, m marks) (int, error) {
	ids, _, err := b.find(ctx, refs)
	if err != nil {
		return 0, err
	}
	change := map[string]any{}
	if m.read != nil {
		change["isRead"] = *m.read
	}
	if m.flagged != nil {
		status := "notFlagged"
		if *m.flagged {
			status = "flagged"
		}
		change["flag"] = map[string]any{"flagStatus": status}
	}
	body, err := json.Marshal(change)
	if err != nil {
		return 0, err
	}
	for i, id := range ids {
		r := b.request(http.MethodPatch, "messages/"+url.PathEscape(id), url.Values{"$select": {"id"}})
		r.Body = body
		if err := b.g.JSON(ctx, r, nil); err != nil {
			return i, b.fail(ctx, gone(err))
		}
	}
	return len(ids), nil
}

// move implements mailbox.
func (b *graphMailbox) move(ctx context.Context, refs []string, target string) (moved, error) {
	folder, err := b.folder(ctx, target)
	if err != nil {
		return moved{}, b.fail(ctx, err)
	}
	ids, parents, err := b.find(ctx, refs)
	if err != nil {
		return moved{}, err
	}
	body, err := json.Marshal(map[string]string{"destinationId": folder})
	if err != nil {
		return moved{}, err
	}
	var out moved
	for i, id := range ids {
		if parents[i] != folder { // otherwise it is there already
			newID, err := b.moveOne(ctx, id, folder, body)
			if err != nil {
				return out, b.fail(ctx, gone(err))
			}
			id = newID
			out.count++
		}
		out.ids = append(out.ids, graphRefPrefix+id)
	}
	return out, nil
}

// moveOne moves a mail and returns its id: the same, except into an archive mailbox. When the
// gateway of Graph gave up (504), the mail may have been moved, so its folder is checked.
func (b *graphMailbox) moveOne(ctx context.Context, id, folder string, body []byte) (string, error) {
	r := b.request(http.MethodPost, "messages/"+url.PathEscape(id)+"/move", nil)
	r.Body, r.Once = body, true
	var mail graphMessage
	err := b.g.JSON(ctx, r, &mail)
	if isStatus(err, http.StatusGatewayTimeout) {
		if parent, perr := b.parent(ctx, id); perr == nil && parent == folder {
			return id, nil
		}
	}
	return cmp.Or(mail.ID, id), err
}

// find reads the ids of mails, each once, and returns the folders they are in. One that is
// missing is an error.
func (b *graphMailbox) find(ctx context.Context, refs []string) (ids, parents []string, err error) {
	seen := map[string]bool{}
	for _, ref := range refs {
		id, err := parseGraphRef(ref)
		if err != nil {
			return nil, nil, fmt.Errorf("messages: %w", err)
		}
		if !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
	}
	for i, id := range ids {
		parent, err := b.parent(ctx, id)
		if err != nil {
			if err = gone(err); errors.Is(err, errGone) && len(ids) > 1 {
				err = fmt.Errorf("mail %d of %d: %w; nothing was changed", i+1, len(ids), err)
			}
			return nil, nil, b.fail(ctx, err)
		}
		parents = append(parents, parent)
	}
	return ids, parents, nil
}

func (b *graphMailbox) parent(ctx context.Context, id string) (string, error) {
	var mail struct {
		Folder string `json:"parentFolderId"`
	}
	err := b.get(ctx, "messages/"+url.PathEscape(id), url.Values{"$select": {"parentFolderId"}}, &mail)
	return mail.Folder, err
}

// errGone is a mail that was deleted.
var errGone = errors.New("the mail is no longer in the mailbox: it was deleted")

// gone explains the error of Graph for a mail that is missing.
func gone(err error) error {
	if e, ok := errors.AsType[*msgraph.Error](err); ok && (e.Code == "ErrorItemNotFound" || e.Code == "ErrorInvalidIdMalformed") {
		return errGone
	}
	return err
}

// graphFolder is a folder of a mailbox.
type graphFolder struct {
	ID   string `json:"id"`
	Name string `json:"displayName"`
}

// folder returns the id of a folder. INBOX is the inbox in every language; the other folders
// have the names Outlook shows.
func (b *graphMailbox) folder(ctx context.Context, name string) (string, error) {
	levels := strings.Split(name, "/")
	id, path := "", ""
	for i, level := range levels {
		if i == 0 && strings.EqualFold(level, "INBOX") {
			var inbox graphFolder
			if err := b.get(ctx, "mailFolders/inbox", url.Values{"$select": {"id"}}, &inbox); err != nil {
				return "", err
			}
			id, path = inbox.ID, "INBOX/"
			continue
		}
		list, err := b.folders(ctx, id)
		if err != nil {
			return "", err
		}
		next := ""
		for _, f := range list {
			if strings.EqualFold(f.Name, level) {
				next = f.ID
				break
			}
		}
		if next == "" {
			return "", b.noFolder(ctx, name, path, list)
		}
		id, path = next, path+level+"/"
	}
	return id, nil
}

// folders returns the folders in a folder; without id those at the top.
func (b *graphMailbox) folders(ctx context.Context, id string) (out []graphFolder, err error) {
	path := "mailFolders"
	if id != "" {
		path += "/" + url.PathEscape(id) + "/childFolders"
	}
	err = graphPages(ctx, b, path, url.Values{"$select": {"id,displayName"}, "$top": {strconv.Itoa(graphPage)}}, func(list []graphFolder, _ *int) (bool, error) {
		out = append(out, list...)
		if len(out) > maxChecked {
			return false, fmt.Errorf("the mailbox has more than %d folders", maxChecked)
		}
		return true, nil
	})
	return out, err
}

// noFolder names the folders next to where the folder is missing, and at the top also those in
// the inbox, where Outlook users often look for them.
func (b *graphMailbox) noFolder(ctx context.Context, name, path string, list []graphFolder) error {
	var names []string
	add := func(path string, list []graphFolder) {
		for _, f := range list {
			names = append(names, path+headerText(f.Name))
		}
	}
	add(path, list)
	if path == "" {
		if inbox, err := b.folders(ctx, "inbox"); err == nil {
			add("INBOX/", inbox)
		}
	}
	return missingFolder(name, names)
}

// parseGraphRef reads the id of a mail.
func parseGraphRef(ref string) (string, error) {
	id, ok := strings.CutPrefix(ref, graphRefPrefix)
	bad := func(r rune) bool {
		return (r < 'a' || r > 'z') && (r < 'A' || r > 'Z') && (r < '0' || r > '9') && !strings.ContainsRune("-_=+/", r)
	}
	if !ok || id == "" || len(id) > maxGraphRef || strings.ContainsFunc(id, bad) {
		return "", errMailRef
	}
	return id, nil
}
