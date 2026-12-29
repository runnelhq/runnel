package mail

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/runnelhq/runnel/internal/connection"
	"github.com/runnelhq/runnel/internal/connections"
)

// boxType is the type of a connection in the tests that run for both.
func boxType(conn map[string]any) string {
	if _, ok := conn["graphUrl"]; ok {
		return connections.TypeM365
	}
	return connections.TypeIMAP
}

// graphBox is a small Microsoft Graph with the mailbox invoices@contoso.com. Like the real one
// it sorts only by a field that comes first in the filter, and gives mails ids that stay the
// same only when asked for them.
type graphBox struct {
	t       *testing.T
	srv     *httptest.Server
	mu      sync.Mutex
	folders []*boxFolder
	mails   []*boxMail
	log     []string // changes, e.g. "PATCH m1 {…}"
	reqs    int
	page    int                                               // mails per page at most
	answer  func(w http.ResponseWriter, r *http.Request) bool // true: it answered itself
}

type boxFolder struct{ id, parent, name string }

type boxMail struct {
	id, folder, subject, from string
	received                  time.Time
	read                      bool
	files                     []boxFile
	to                        int // recipients
	bodyType, body            string
}

type boxFile struct {
	kind, name, typ, content string
	inline                   bool
}

func newGraphBox(t *testing.T) *graphBox {
	t.Helper()
	g := &graphBox{t: t, page: 1000, folders: []*boxFolder{
		{"f-inbox", "", "Posteingang"}, {"f-done", "f-inbox", "Erledigt"}, {"f-2026", "f-done", "2026"}, {"f-arch", "", "Müller & Söhne"},
	}}
	g.srv = httptest.NewServer(http.HandlerFunc(g.serve))
	t.Cleanup(g.srv.Close)
	return g
}

func (g *graphBox) conn(change ...string) map[string]any {
	c := map[string]any{"tenant": "contoso.onmicrosoft.com", "clientId": "app", "clientSecret": "graph-secret", "mailbox": "invoices@contoso.com",
		"graphUrl": g.srv.URL + "/v1.0/", "loginUrl": g.srv.URL + "/"}
	for i := 0; i+1 < len(change); i += 2 {
		c[change[i]] = change[i+1]
	}
	return c
}

func (g *graphBox) add(m boxMail) {
	m.id = fmt.Sprintf("AAk-_%d=", len(g.mails)+1)
	m.folder = cmp.Or(m.folder, "f-inbox")
	m.from = cmp.Or(m.from, "ada@example.com")
	g.mails = append(g.mails, &m)
}

func (g *graphBox) subjects(folder string) string {
	g.mu.Lock()
	defer g.mu.Unlock()
	var out []string
	for _, m := range g.mails {
		if m.folder == folder {
			out = append(out, m.subject)
		}
	}
	return strings.Join(out, "|")
}

func graphFail(w http.ResponseWriter, status int, code string) {
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]any{"code": code, "message": "The reason."}})
}

func (g *graphBox) serve(w http.ResponseWriter, r *http.Request) {
	if strings.HasSuffix(r.URL.Path, "/oauth2/v2.0/token") {
		_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "tok", "expires_in": 3600})
		return
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	g.reqs++
	if g.answer != nil && g.answer(w, r) {
		return
	}
	path, ok := strings.CutPrefix(r.URL.Path, "/v1.0/users/invoices@contoso.com/")
	switch {
	case r.Header.Get("Authorization") != "Bearer tok" || r.Header.Get("Prefer") != `IdType="ImmutableId"`:
		graphFail(w, http.StatusBadRequest, "WrongHeader")
		return
	case !ok:
		graphFail(w, http.StatusNotFound, "ErrorInvalidUser")
		return
	}
	parts := strings.Split(path, "/")
	if parts[0] == "messages" {
		g.message(w, r, parts[1:])
		return
	}
	g.folder(w, r, parts[1:])
}

func (g *graphBox) folder(w http.ResponseWriter, r *http.Request, parts []string) {
	id := ""
	if len(parts) > 0 {
		id = parts[0]
		if id == "inbox" {
			id = "f-inbox"
		}
		if !slices.ContainsFunc(g.folders, func(f *boxFolder) bool { return f.id == id }) {
			graphFail(w, http.StatusNotFound, "ErrorItemNotFound")
			return
		}
	}
	var items []any
	switch {
	case len(parts) == 1:
		n := 0
		for _, m := range g.mails {
			if m.folder == id {
				n++
			}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"id": id, "totalItemCount": n})
		return
	case len(parts) == 2 && parts[1] == "messages":
		var ok bool
		if items, ok = g.list(r.URL.Query(), id); !ok {
			graphFail(w, http.StatusBadRequest, "InefficientFilter")
			return
		}
	default:
		for _, f := range g.folders {
			if f.parent == id {
				items = append(items, map[string]any{"id": f.id, "displayName": f.name})
			}
		}
	}
	g.pages(w, r, items)
}

func (g *graphBox) pages(w http.ResponseWriter, r *http.Request, items []any) {
	q := r.URL.Query()
	skip, _ := strconv.Atoi(q.Get("$skip"))
	top, err := strconv.Atoi(q.Get("$top"))
	if err != nil {
		top = 10
	}
	top = min(top, g.page)
	out := map[string]any{"value": items[min(skip, len(items)):min(skip+top, len(items))]}
	if len(items) == 0 {
		out["value"] = []any{}
	}
	if q.Get("$count") == "true" && skip == 0 {
		out["@odata.count"] = len(items)
	}
	if skip+top < len(items) {
		q.Set("$skip", strconv.Itoa(skip+top))
		out["@odata.nextLink"] = g.srv.URL + r.URL.EscapedPath() + "?" + q.Encode()
	}
	_ = json.NewEncoder(w).Encode(out)
}

var boxFilter = regexp.MustCompile(`^receivedDateTime ge (\S+)(?: and isRead eq (true|false))?$`)

// list returns the mails of a folder as Graph would.
func (g *graphBox) list(q url.Values, folder string) ([]any, bool) {
	f := boxFilter.FindStringSubmatch(q.Get("$filter"))
	if f == nil || q.Get("$orderby") != "receivedDateTime" || !strings.Contains(q.Get("$expand"), "attachments($select=id,name,contentType,size,isInline)") {
		return nil, false
	}
	since, err := time.Parse(time.RFC3339, f[1])
	if err != nil {
		return nil, false
	}
	var found []*boxMail
	for _, m := range g.mails {
		if m.folder == folder && !m.received.Before(since) && (f[2] == "" || f[2] == strconv.FormatBool(m.read)) {
			found = append(found, m)
		}
	}
	slices.SortStableFunc(found, func(x, y *boxMail) int { return x.received.Compare(y.received) })
	var out []any
	for _, m := range found {
		out = append(out, m.json())
	}
	return out, true
}

func (m *boxMail) json() map[string]any {
	to := []any{}
	for i := range max(m.to, 1) {
		to = append(to, map[string]any{"emailAddress": map[string]any{"address": fmt.Sprintf("to%d@contoso.com", i)}})
	}
	return map[string]any{"id": m.id, "internetMessageId": "<" + m.id + "@x>", "subject": m.subject, "receivedDateTime": m.received.UTC().Format(time.RFC3339),
		"from": map[string]any{"emailAddress": map[string]any{"name": "Ada", "address": m.from}}, "toRecipients": to, "ccRecipients": []any{}, "isRead": m.read,
		"attachments": m.attachments(), "singleValueExtendedProperties": []any{map[string]any{"id": "Integer 0xe08", "value": "4711"}}}
}

func (m *boxMail) attachments() []any {
	out := []any{}
	for i, f := range m.files {
		a := map[string]any{"@odata.type": "#microsoft.graph." + cmp.Or(f.kind, "file") + "Attachment", "id": fmt.Sprintf("att=%d", i), "name": f.name, "contentType": f.typ, "size": len(f.content), "isInline": f.inline}
		if f.typ == "" {
			a["contentType"] = nil
		}
		out = append(out, a)
	}
	return out
}

func (g *graphBox) message(w http.ResponseWriter, r *http.Request, parts []string) {
	i := slices.IndexFunc(g.mails, func(m *boxMail) bool { return m.id == parts[0] })
	if i < 0 {
		graphFail(w, http.StatusNotFound, "ErrorItemNotFound")
		return
	}
	m := g.mails[i]
	body, _ := io.ReadAll(r.Body)
	switch {
	case r.Method == http.MethodPatch:
		g.log = append(g.log, "PATCH "+m.subject+" "+string(body))
		change := struct{ IsRead *bool }{&m.read}
		_ = json.Unmarshal(body, &change)
		_, _ = w.Write([]byte("{}"))
	case r.Method == http.MethodPost && parts[1] == "move":
		var to struct{ DestinationID string }
		_ = json.Unmarshal(body, &to)
		g.log = append(g.log, "MOVE "+m.subject)
		m.folder = to.DestinationID
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(map[string]any{"id": m.id})
	case len(parts) == 1:
		out := m.json()
		out["parentFolderId"] = m.folder
		if strings.Contains(r.URL.Query().Get("$select"), "body") {
			out["body"] = map[string]any{"contentType": m.bodyType, "content": m.body}
		}
		_ = json.NewEncoder(w).Encode(out)
	case len(parts) == 2:
		g.pages(w, r, m.attachments())
	default:
		n, _ := strconv.Atoi(strings.TrimPrefix(parts[2], "att="))
		_, _ = io.WriteString(w, m.files[n].content)
	}
}

func TestGraphList(t *testing.T) {
	g := newGraphBox(t)
	g.page = 2
	g.add(boxMail{subject: "Third", received: day.Add(3 * time.Hour), read: true})
	g.add(boxMail{subject: "First", received: day, from: "Bob@Example.org", files: []boxFile{
		{name: "logo.png", typ: "image/png", inline: true}, {name: "R/1.PDF", typ: "application/pdf", content: "12345", inline: true}, {kind: "item", name: "Re: a/b"}, {kind: "reference", name: "cloud.xlsx"}}})
	g.add(boxMail{subject: "Second", received: day.Add(time.Hour), files: []boxFile{{name: "photo.jpg", typ: "image/jpeg"}}})
	g.add(boxMail{subject: "Elsewhere", folder: "f-2026", received: day})
	g.add(boxMail{subject: "Umlaut", folder: "f-arch", received: day})
	list, logged, err := runList(context.Background(), t, g.conn(), nil)
	if err != nil || subjects(list) != "First|Second|Third" {
		t.Fatalf("%s %v", subjects(list), err)
	}
	m := list[0]
	got := fmt.Sprintf("%v %v %v %v %v %v %v %v", m["id"], m["messageId"], m["from"], m["fromName"], m["to"], m["read"], m["size"], m["attachments"])
	if want := "graph1.AAk-_2= <AAk-_2=@x> Bob@Example.org Ada [to0@contoso.com] false 4711 " +
		"[map[name:R/1.PDF size:5 type:application/pdf] map[name:Re: a_b.eml size:0 type:message/rfc822]]"; got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
	if !m["received"].(time.Time).Equal(day) {
		t.Errorf("received %v", m["received"])
	}
	if !strings.Contains(logged, "1 mail with links to files in the cloud") || !strings.Contains(logged, "found 3 mails in INBOX on Microsoft 365 (invoices@contoso.com)") {
		t.Errorf("log: %s", logged)
	}
	for _, c := range []struct {
		with map[string]any
		want string
	}{
		{map[string]any{"include": "unread"}, "First|Second"},
		{map[string]any{"include": "read"}, "Third"},
		{map[string]any{"from": "@example.org"}, "First"},
		{map[string]any{"subject": "SEC"}, "Second"},
		{map[string]any{"attachments": "*.pdf"}, "First"},
		{map[string]any{"attachments": "*.png"}, ""},
		{map[string]any{"attachments": "*.xlsx"}, ""},
		{map[string]any{"since": day.Add(time.Hour).Format(time.RFC3339)}, "Second|Third"},
		{map[string]any{"since": day.Add(time.Hour + time.Millisecond).Format(time.RFC3339Nano)}, "Third"},
		{map[string]any{"folder": "inbox/erledigt/2026"}, "Elsewhere"},
		{map[string]any{"folder": "Posteingang/Erledigt/2026"}, "Elsewhere"},
		{map[string]any{"folder": "Müller & Söhne"}, "Umlaut"},
		{map[string]any{"folder": "INBOX/Erledigt"}, ""},
	} {
		if list, _, err := runList(context.Background(), t, g.conn(), c.with); err != nil || subjects(list) != c.want {
			t.Errorf("%v: %q %v, want %q", c.with, subjects(list), err, c.want)
		}
	}
}

// The oldest come first and all are counted: by Graph, or with a filter of Runnel by reading
// all pages.
func TestGraphListMaxMessages(t *testing.T) {
	g := newGraphBox(t)
	g.page = 10
	for i := range 35 {
		g.add(boxMail{subject: fmt.Sprintf("M%02d", i), received: day.Add(time.Duration(i) * time.Minute), to: 1001 * (1 - min(i, 1))})
	}
	for _, c := range []struct {
		with map[string]any
		reqs int
		log  string
	}{
		{map[string]any{"maxMessages": 2}, 2, "found 35 mails in INBOX"},
		{map[string]any{"maxMessages": 2, "subject": "m"}, 5, "found 35 mails in INBOX"},
		{map[string]any{"maxMessages": 2, "include": "unread"}, 2, "found 35 mails in INBOX"},
	} {
		g.reqs = 0
		list, logged, err := runList(context.Background(), t, g.conn(), c.with)
		if err != nil || subjects(list) != "M00|M01" || !strings.Contains(logged, c.log) || g.reqs != c.reqs {
			t.Errorf("%v: %s, %d requests, %v\n%s", c.with, subjects(list), g.reqs, err, logged)
		}
		if n := len(list[0]["to"].([]any)); n != maxAddresses || !strings.Contains(logged, "WARN 1 mail with more than 1000 addresses") {
			t.Errorf("%d recipients\n%s", n, logged)
		}
	}
}

func TestGraphListRefused(t *testing.T) {
	g := newGraphBox(t)
	for _, c := range []struct {
		conn   map[string]any
		with   map[string]any
		answer func(w http.ResponseWriter, r *http.Request) bool
		want   string
	}{
		{g.conn(), map[string]any{"folder": "Erledigt"}, nil, `connection invoices: folder "Erledigt" does not exist; the mailbox has: INBOX/Erledigt, Müller & Söhne, Posteingang`},
		{g.conn(), map[string]any{"folder": "INBOX/Done"}, nil, `folder "INBOX/Done" does not exist; the mailbox has: INBOX/Erledigt`},
		{g.conn(), map[string]any{"folder": "INBOX/Erledigt/2026/x"}, nil, `folder "INBOX/Erledigt/2026/x" does not exist`},
		{g.conn("mailbox", ""), nil, nil, "connection invoices names no mailbox: set mailbox in it"},
		{g.conn("mailbox", "nobody@contoso.com"), nil, nil, "connection invoices: Microsoft Graph answered with status 404 (ErrorInvalidUser): The reason."},
		{g.conn(), nil, func(w http.ResponseWriter, _ *http.Request) bool {
			graphFail(w, http.StatusForbidden, "ErrorAccessDenied")
			return true
		}, "status 403 (ErrorAccessDenied): The reason.; the application needs Mail.Read for the mailbox invoices@contoso.com, and Mail.ReadWrite to mark or move mails"},
		{g.conn(), nil, func(w http.ResponseWriter, r *http.Request) bool {
			if !strings.HasSuffix(r.URL.Path, "/messages") {
				return false
			}
			_, _ = w.Write([]byte(`{"value":[],"@odata.nextLink":"https://evil.example.com/x"}`))
			return true
		}, "microsoft Graph handed out an address on another host"},
	} {
		g.answer = c.answer
		if _, _, err := runList(context.Background(), t, c.conn, c.with); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("got  %v\nwant %s", err, c.want)
		}
	}
}

func TestGraphSaveAttachments(t *testing.T) {
	g := newGraphBox(t)
	g.page = 1
	g.add(boxMail{subject: "A", received: day, files: []boxFile{
		{name: "logo.png", typ: "image/png", content: "png", inline: true}, {name: "../a.pdf", typ: "application/pdf", content: "one"},
		{name: "a.pdf", typ: "application/pdf", content: "two"}, {kind: "item", name: "Re: x/y", content: "MIME"}, {kind: "reference", name: "cloud.pdf"}}})
	id := ids(t, g.conn(), nil)[0]
	for _, c := range []struct {
		with map[string]any
		want string
	}{
		{nil, "Re_ x_y.eml=MIME|a (2).pdf=two|a.pdf=one"},
		{map[string]any{"pattern": "*.pdf"}, "a (2).pdf=two|a.pdf=one"},
		{map[string]any{"pattern": "*.png", "inline": true}, "logo.png=png"},
	} {
		dir := t.TempDir()
		if _, err := save(context.Background(), t, g.conn(), id, dir, c.with); err != nil || folder(t, dir) != c.want {
			t.Errorf("%v: %s %v", c.with, folder(t, dir), err)
		}
	}
	dir := t.TempDir()
	if _, err := save(context.Background(), t, g.conn(), id, dir, map[string]any{"maxSize": "2B"}); err == nil || !strings.Contains(err.Error(), "larger than maxSize (2B)") {
		t.Errorf("%v", err)
	}
	// The connection ends in the middle.
	g.answer = func(w http.ResponseWriter, r *http.Request) bool {
		if strings.HasSuffix(r.URL.Path, "/$value") {
			w.Header().Set("Content-Length", "100")
			_, _ = w.Write([]byte("half"))
			return true
		}
		return false
	}
	if _, err := save(context.Background(), t, g.conn(), id, dir, nil); err == nil || !strings.Contains(err.Error(), "connection box: cannot reach Microsoft Graph: unexpected EOF") {
		t.Errorf("%v", err)
	}
	g.answer, g.mails = nil, nil
	if _, err := save(context.Background(), t, g.conn(), id, dir, nil); err == nil || !strings.Contains(err.Error(), "the mail is no longer in the mailbox") {
		t.Errorf("%v", err)
	}
	if got := folder(t, dir); got != "" {
		t.Errorf("left: %s", got)
	}
}

func TestGraphChange(t *testing.T) {
	g := newGraphBox(t)
	for i, s := range []string{"A", "B", "C"} {
		g.add(boxMail{subject: s, received: day.Add(time.Duration(i) * time.Hour)})
	}
	conn := g.conn()
	id := ids(t, conn, nil)
	n, _, err := change(t, markDefinition, conn, []any{id[0], id[1], id[0]}, map[string]any{"read": true, "flagged": false})
	if err != nil || n != int64(2) || strings.Join(g.log, "|") != `PATCH A {"flag":{"flagStatus":"notFlagged"},"isRead":true}|PATCH B {"flag":{"flagStatus":"notFlagged"},"isRead":true}` {
		t.Errorf("%v %v %v", n, err, g.log)
	}
	// The ids stay; a mail that is there already is not moved again.
	for range 2 {
		out, logged, err := change(t, moveDefinition, conn, []any{id[2], id[0]}, map[string]any{"target": "INBOX/Erledigt"})
		if err != nil || fmt.Sprint(out) != fmt.Sprint([]string{id[2], id[0]}) || strings.Contains(logged, "WARN") {
			t.Errorf("%v %v\n%s", out, err, logged)
		}
	}
	if got := strings.Join(g.log[2:], "|"); got != "MOVE C|MOVE A" {
		t.Errorf("%s", got)
	}
	if a, b := g.subjects("f-inbox"), g.subjects("f-done"); a != "B" || b != "A|C" {
		t.Errorf("inbox %s, done %s", a, b)
	}
}

// Nothing changes if a mail or the folder is missing.
func TestGraphChangeRefused(t *testing.T) {
	g := newGraphBox(t)
	g.add(boxMail{subject: "A", received: day})
	id := ids(t, g.conn(), nil)[0]
	for _, c := range []struct {
		messages any
		target   string
		want     string
	}{
		{[]any{id, "graph1.gone"}, "INBOX/Erledigt", "connection box: mail 2 of 2: the mail is no longer in the mailbox: it was deleted; nothing was changed"},
		{"graph1.gone", "INBOX/Erledigt", "connection box: the mail is no longer in the mailbox: it was deleted"},
		{id, "Done", `folder "Done" does not exist`},
		{mailRef{"INBOX", 1, 1}.String(), "INBOX/Erledigt", "messages: this is not the id of a mail from mail.list with this connection"},
		{"graph1.../../x", "INBOX/Erledigt", "messages: this is not the id of a mail"},
	} {
		if _, _, err := change(t, moveDefinition, g.conn(), c.messages, map[string]any{"target": c.target}); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("got  %v\nwant %s", err, c.want)
		}
	}
	if len(g.log) > 0 {
		t.Errorf("changed: %v", g.log)
	}
}

// After a 504 the mail may have been moved: Runnel looks instead of moving it twice.
func TestGraphMoveGateway(t *testing.T) {
	for _, arrived := range []bool{true, false} {
		g := newGraphBox(t)
		g.add(boxMail{subject: "A", received: day})
		id := ids(t, g.conn(), nil)[0]
		moves := 0
		g.answer = func(w http.ResponseWriter, r *http.Request) bool {
			if !strings.HasSuffix(r.URL.Path, "/move") {
				return false
			}
			if moves++; arrived {
				g.mails[0].folder = "f-done"
			}
			w.WriteHeader(http.StatusGatewayTimeout)
			return true
		}
		out, _, err := change(t, moveDefinition, g.conn(), id, map[string]any{"target": "INBOX/Erledigt"})
		if (err == nil) != arrived || moves != 1 || arrived && fmt.Sprint(out) != "["+id+"]" {
			t.Errorf("arrived %v: %v %v, %d moves", arrived, out, err, moves)
		}
	}
}

func TestCheckM365(t *testing.T) {
	g := newGraphBox(t)
	g.add(boxMail{subject: "A", received: day})
	msg, err := CheckM365(context.Background(), connection.Resolved{Name: "box", Type: connections.TypeM365, With: g.conn()})
	if err != nil || msg != "signed in to the mailbox invoices@contoso.com, the inbox has 1 mail" {
		t.Errorf("%q %v", msg, err)
	}
	if _, err = CheckM365(context.Background(), connection.Resolved{Name: "box", Type: connections.TypeM365, With: g.conn("mailbox", "x@contoso.com")}); err == nil {
		t.Error("a mailbox that does not exist was accepted")
	}
}

func FuzzGraphID(f *testing.F) {
	f.Add("graph1.AAk-_2=")
	f.Add("graph1...")
	f.Fuzz(func(t *testing.T, ref string) {
		if id, err := parseGraphRef(ref); err == nil && (strings.ContainsAny(id, ".?#%\\ \r\n") || graphRefPrefix+id != ref) {
			t.Errorf("%q → %q", ref, id)
		}
	})
}
