package mail

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapclient"

	"github.com/runnelhq/runnel/internal/action"
	"github.com/runnelhq/runnel/internal/connection"
	"github.com/runnelhq/runnel/internal/connections"
)

var day = time.Date(2026, 12, 1, 8, 0, 0, 0, time.UTC)

const plainMail = `From: Ada Lovelace <Ada@Example.com>
To: invoices@example.com, "Team" <team@example.com>
Cc: ops@example.com
Subject: =?iso-8859-1?Q?Rechnung_f=FCr_M=E4rz?=
Message-ID: <1@example.com>
Content-Type: text/plain

Hello
`

// invoiceMail has a logo in its text, an invoice with a name split and encoded by RFC 2231,
// and a mail that was passed on.
const invoiceMail = `From: billing@partner.example
To: invoices@example.com
Subject: Invoice 4711
Message-ID: <2@partner.example>
MIME-Version: 1.0
Content-Type: multipart/mixed; boundary=a

--a
Content-Type: multipart/related; boundary=b

--b
Content-Type: text/html

<img src="cid:logo">
--b
Content-Type: image/png; name=logo.png
Content-ID: <logo>
Content-Disposition: inline; filename=logo.png
Content-Transfer-Encoding: base64

aGVsbG8=
--b--
--a
Content-Type: application/pdf
Content-Disposition: attachment; filename*0*=utf-8''Rechnung%20M%C3%A4rz;
 filename*1=" 4711.PDF"
Content-Transfer-Encoding: base64

aGVsbG8gd29ybGQ=
--a
Content-Type: message/rfc822

From: a@example.com
Subject: Passed on

text
--a--
`

func TestListMails(t *testing.T) {
	srv := startIMAP(t, "tls")
	// The number of a mail follows the order of arrival in the folder, not that on the server.
	srv.add(t, "INBOX", invoiceMail, day.Add(time.Hour))
	srv.add(t, "INBOX", plainMail, day, imap.FlagSeen)
	list, logged, err := runList(context.Background(), t, srv.with("tls"), nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := subjects(list); got != "Rechnung für März|Invoice 4711" {
		t.Fatalf("not oldest first: %s", got)
	}
	m := list[0]
	if m["from"] != "Ada@Example.com" || m["fromName"] != "Ada Lovelace" || m["messageId"] != "<1@example.com>" || m["read"] != true ||
		fmt.Sprint(m["to"], m["cc"]) != "[invoices@example.com team@example.com] [ops@example.com]" ||
		!m["received"].(time.Time).Equal(day) || m["size"].(int64) < 200 || len(m["attachments"].([]any)) != 0 {
		t.Errorf("%v", m)
	}
	files := fmt.Sprint(list[1]["attachments"])
	if files != "[map[name:Rechnung März 4711.PDF size:11 type:application/pdf] map[name:Passed on.eml size:47 type:message/rfc822]]" {
		t.Errorf("attachments %s", files)
	}
	if want := "INFO found 2 mails in INBOX on 127.0.0.1:" + srv.port; logged != want {
		t.Errorf("log %q", logged)
	}
	// Reading does not mark the mail as read.
	list, _, err = runList(context.Background(), t, srv.with("tls"), map[string]any{"include": "unread"})
	if err != nil || subjects(list) != "Invoice 4711" || list[0]["read"] != false {
		t.Errorf("%v %v", list, err)
	}
}

func TestListFilters(t *testing.T) {
	srv := startIMAP(t, "none")
	srv.add(t, "INBOX", plainMail, day, imap.FlagSeen)
	srv.add(t, "INBOX", invoiceMail, day.Add(time.Hour))
	srv.add(t, "INBOX", "From: \"ada@example.com\" <evil@example.org>\nSubject: Rechnungen\n\nx\n", day.Add(2*time.Hour))
	for _, c := range []struct {
		field, value, want string
	}{
		{"include", "all", "Rechnung für März|Invoice 4711|Rechnungen"},
		{"include", "read", "Rechnung für März"},
		{"include", "unread", "Invoice 4711|Rechnungen"},
		{"from", "ada@example.com", "Rechnung für März"}, // not the name of the forged one
		{"from", "@EXAMPLE.com", "Rechnung für März"},
		{"from", "@ample.com", ""},
		{"from", "da@example.com", ""},
		{"subject", "FÜR märz", "Rechnung für März"},
		{"subject", "chnung", "Rechnung für März|Rechnungen"}, // part of a word
		{"since", day.Add(time.Hour).Format(time.RFC3339), "Invoice 4711|Rechnungen"},
		{"since", day.Add(time.Hour + time.Second).Format(time.RFC3339), "Rechnungen"},
		{"since", "2026-12-05", ""},
		{"attachments", "rechnung*.pdf", "Invoice 4711"},
		{"attachments", "*", "Invoice 4711"},
		{"attachments", "*.png", ""}, // the logo inside the text
		{"attachments", "*.eml", "Invoice 4711"},
	} {
		list, _, err := runList(context.Background(), t, srv.with("none"), map[string]any{c.field: c.value})
		if err != nil || subjects(list) != c.want {
			t.Errorf("%s %s: %q %v", c.field, c.value, subjects(list), err)
		}
	}
}

func TestListMaxMessages(t *testing.T) {
	srv := startIMAP(t, "none")
	const n = 2*fetchBatch + 5 // more than one request
	for i := range n {
		srv.add(t, "INBOX", fmt.Sprintf("Subject: mail %d\n\nx\n", i), day.Add(-time.Duration(i)*time.Minute))
	}
	list, logged, err := runList(context.Background(), t, srv.with("none"), map[string]any{"maxMessages": 2})
	if err != nil || subjects(list) != "mail 204|mail 203" {
		t.Fatalf("%s %v", subjects(list), err)
	}
	if !strings.Contains(logged, "found 205 mails in INBOX on") || !strings.Contains(logged, "returned the oldest 2 (maxMessages)") {
		t.Errorf("log %q", logged)
	}
	list, _, err = runList(context.Background(), t, srv.with("none"), map[string]any{"maxMessages": n, "subject": "mail"})
	if err != nil || len(list) != n {
		t.Errorf("%d %v", len(list), err)
	}
}

func TestListFolders(t *testing.T) {
	srv := startIMAP(t, "none")
	if err := srv.user.Create("INBOX/Rechnungen/März", nil); err != nil {
		t.Fatal(err)
	}
	srv.add(t, "INBOX/Rechnungen/März", plainMail, day)
	list, _, err := runList(context.Background(), t, srv.with("none"), map[string]any{"folder": "INBOX/Rechnungen/März"})
	if err != nil || len(list) != 1 {
		t.Fatalf("%v %v", list, err)
	}
	ref, err := parseMailRef(list[0]["id"].(string))
	if err != nil || ref.folder != "INBOX/Rechnungen/März" || ref.uid != 1 || ref.validity == 0 {
		t.Errorf("%+v %v", ref, err)
	}
	if list, _, err = runList(context.Background(), t, srv.with("none"), nil); err != nil || list == nil || len(list) != 0 {
		t.Errorf("an empty folder: %v %v", list, err)
	}
	_, _, err = runList(context.Background(), t, srv.with("none"), map[string]any{"folder": "März"})
	if err == nil || err.Error() != `connection invoices: folder "März" does not exist; the mailbox has: INBOX/Rechnungen/März, INBOX` {
		t.Errorf("%v", err)
	}
}

// A server that separates folders with a dot and searches by its own time zone.
func TestListOtherSeparator(t *testing.T) {
	port, seen := scriptedIMAP(t, "* OK hi", map[string]string{
		"CAPABILITY": "* CAPABILITY IMAP4rev1\n{tag} OK done", "LOGIN": "{tag} OK done", "LOGOUT": "* BYE\n{tag} OK done",
		`LIST "" ""`:   "* LIST (\\Noselect) \".\" \"\"\n{tag} OK done",
		"EXAMINE":      "* 1 EXISTS\n* OK [UIDVALIDITY 7] ok\n{tag} OK [READ-ONLY] done",
		"UID SEARCH":   "* SEARCH 9\n{tag} OK done",
		"UID FETCH":    "* 1 FETCH (UID 9 INTERNALDATE \"01-Dec-2026 08:00:00 +0000\" FLAGS () RFC822.SIZE 5 ENVELOPE (NIL \"raw \xfc\" NIL NIL NIL NIL NIL NIL NIL NIL) BODYSTRUCTURE (\"text\" \"plain\" NIL NIL NIL \"7bit\" 5 1))\n{tag} OK done",
		"AUTHENTICATE": "{tag} NO",
	})
	conn := map[string]any{"host": "127.0.0.1", "port": port, "tls": "none", "user": "u", "password": "p"}
	list, _, err := runList(context.Background(), t, conn, map[string]any{"folder": "INBOX/Rechnungen", "since": "2026-12-01T00:30:00+01:00"})
	if err != nil || subjects(list) != "raw ü" || list[0]["from"] != "" {
		t.Fatalf("%v %v", list, err)
	}
	for _, want := range []string{"EXAMINE INBOX.Rechnungen", `SINCE "29-Nov-2026"`} {
		if !strings.Contains(strings.ReplaceAll(seen(), `"INBOX.Rechnungen"`, "INBOX.Rechnungen"), want) {
			t.Errorf("no %s in\n%s", want, seen())
		}
	}
	if strings.Contains(seen(), "SELECT") || strings.Contains(seen(), "STORE") {
		t.Errorf("the mailbox was opened for writing:\n%s", seen())
	}
}

// Whatever the server sends, an answer must not fill the memory or hang the run.
func TestIMAPHostileAnswers(t *testing.T) {
	base := map[string]string{
		"CAPABILITY": "* CAPABILITY IMAP4rev1\n{tag} OK done", "LOGIN": "{tag} OK done", "LOGOUT": "* BYE\n{tag} OK done",
		"EXAMINE": "* 1 EXISTS\n* OK [UIDVALIDITY 7] ok\n{tag} OK done", "UID SEARCH": "* SEARCH 1\n{tag} OK done",
	}
	for name, c := range map[string]struct{ cmd, answer, want string }{
		"too many mails": {"UID SEARCH", "* ESEARCH (TAG \"{tag}\") UID ALL 1:4294967295\n{tag} OK done", "4294967295 mails to check, more than 100000"},
		"too long":       {"UID FETCH", "* 1 FETCH (UID 1 ENVELOPE (NIL {9999999999}\n" + strings.Repeat("x", fetchBudget+1), "an answer of the server is larger than 32 MB"},
		"too deep":       {"UID FETCH", "* 1 FETCH (UID 1 BODYSTRUCTURE " + strings.Repeat("(", 5000), "cannot read the answer of the server"},
		"refused":        {"UID SEARCH", "{tag} NO [SERVERBUG] internal error", "the server refused the request (it says: internal error)"},
	} {
		t.Run(name, func(t *testing.T) {
			answers := map[string]string{c.cmd: c.answer}
			for k, v := range base {
				if k != c.cmd {
					answers[k] = v
				}
			}
			port, _ := scriptedIMAP(t, "* OK hi", answers)
			conn := map[string]any{"host": "127.0.0.1", "port": port, "tls": "none", "user": "u", "password": "p"}
			_, _, err := runList(context.Background(), t, conn, nil)
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Errorf("%.300v", err)
			}
		})
	}
}

// A server that offers IMAP4rev2 takes UTF-8 in names only after ENABLE.
func TestListUnicodeFolder(t *testing.T) {
	for _, c := range []struct {
		folder, caps, want string
		enable             bool
	}{
		{"März", "IMAP4rev1 IMAP4rev2", `EXAMINE "März"`, true},
		{"März", "IMAP4rev1", `EXAMINE "M&AOQ-rz"`, false},
		{"R&D", "IMAP4rev1 IMAP4rev2", `EXAMINE "R&-D"`, false},
	} {
		port, seen := scriptedIMAP(t, "* OK hi", map[string]string{
			"CAPABILITY": "* CAPABILITY " + c.caps + "\n{tag} OK done", "LOGIN": "{tag} OK done", "LOGOUT": "* BYE\n{tag} OK done",
			"ENABLE": "* ENABLED IMAP4rev2\n{tag} OK done", "EXAMINE": "* 0 EXISTS\n{tag} OK done",
		})
		conn := map[string]any{"host": "127.0.0.1", "port": port, "tls": "none", "user": "u", "password": "p"}
		if _, _, err := runList(context.Background(), t, conn, map[string]any{"folder": c.folder}); err != nil {
			t.Fatal(c.folder, err)
		}
		if !strings.Contains(seen(), c.want) || strings.Contains(seen(), "ENABLE IMAP4rev2") != c.enable {
			t.Errorf("%s with %s:\n%s", c.folder, c.caps, seen())
		}
		if c.enable {
			_, _, err := runList(context.Background(), t, conn, map[string]any{"folder": "Müller & Söhne"})
			if err == nil || !strings.Contains(err.Error(), "both & and letters like ä") {
				t.Errorf("%v", err)
			}
		}
	}
}

func TestListConfig(t *testing.T) {
	for field, c := range map[string]struct {
		value any
		want  string
	}{
		"include":     {"new", "invalid include"},
		"from":        {"Ada <ada@example.com>", "is not a mail address"},
		"since":       {"01.12.2026", "is not a date like 2026-12-01"},
		"attachments": {"[", "invalid wildcard pattern"},
		"maxMessages": {1001, "from 1 to 1000"},
		"timeout":     {"soon", "is not a duration"},
	} {
		if _, err := newList(map[string]any{"connection": "c", field: c.value}); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v", field, err)
		}
	}
	if _, err := newList(map[string]any{"connection": "c", "from": "{{ params.sender }}", "since": "${SINCE}", "attachments": "{{ x[", "include": "${WHICH}"}); err != nil {
		t.Errorf("placeholders are checked too early: %v", err)
	}
	for _, s := range []string{"2026-12-01", "2026-12-01T08:00:00", "2026-12-01 08:00", "2026-12-01T08:00:00.5+01:00"} {
		if _, err := parseSince(s); err != nil {
			t.Error(err)
		}
	}
}

func TestAttachmentNames(t *testing.T) {
	part := func(typ, id, disposition string, params map[string]string) *imap.BodyStructureSinglePart {
		main, sub, _ := strings.Cut(typ, "/")
		p := &imap.BodyStructureSinglePart{Type: main, Subtype: sub, ID: id}
		if disposition != "" {
			p.Extended = &imap.BodyStructureSinglePartExt{Disposition: &imap.BodyStructureDisposition{Value: disposition, Params: params}}
		} else {
			p.Params = params
		}
		return p
	}
	for _, c := range []struct {
		what   string
		part   *imap.BodyStructureSinglePart
		parent string
		want   string // empty: no attachment
	}{
		{"text of the mail", part("text/plain", "", "", nil), "alternative", ""},
		{"text file", part("text/plain", "", "attachment", map[string]string{"filename": "a.txt"}), "mixed", "a.txt"},
		{"name only in the type", part("APPLICATION/PDF", "", "", map[string]string{"name": "a.pdf"}), "mixed", "a.pdf"},
		{"PDF shown in the text (Apple Mail)", part("application/pdf", "", "inline", map[string]string{"filename": "a.pdf"}), "mixed", "a.pdf"},
		{"photo from a phone", part("image/jpeg", "", "inline", map[string]string{"filename": "IMG_1.jpg"}), "mixed", "IMG_1.jpg"},
		{"logo", part("image/png", "<1>", "inline", map[string]string{"filename": "logo.png"}), "related", ""},
		{"logo as an attachment (Outlook)", part("image/png", "<1>", "attachment", map[string]string{"filename": "logo.png"}), "related", ""},
		{"picture with a Content-ID (Gmail)", part("image/png", "<f_1>", "attachment", map[string]string{"filename": "scan.png"}), "mixed", "scan.png"},
		{"PDF without a name", part("application/pdf", "", "", nil), "mixed", "attachment.pdf"},
		{"UTF-8 name", part("application/zip", "", "attachment", map[string]string{"filename*": "UTF-8''M%C3%A4rz.zip", "filename": "M_rz.zip"}), "mixed", "März.zip"},
		{"split name", part("application/zip", "", "attachment", map[string]string{"filename*0*": "iso-8859-1''M%E4", "filename*1": "rz 50%.zip"}), "mixed", "März 50%.zip"},
		{"broken escape", part("application/zip", "", "attachment", map[string]string{"filename*": "UTF-8''M%zz.zip"}), "mixed", "M%zz.zip"},
		{"unknown character set", part("application/zip", "", "attachment", map[string]string{"filename*": "x-none''a%20b.zip"}), "mixed", "a b.zip"},
	} {
		name, ok := attachmentName(c.part, c.parent)
		if !ok {
			name = ""
		}
		if name != c.want || ok != (c.want != "") {
			t.Errorf("%s: %q %v", c.what, name, ok)
		}
	}
}

func TestPartLimits(t *testing.T) {
	var deep imap.BodyStructure = &imap.BodyStructureSinglePart{Type: "application", Subtype: "pdf"}
	for range maxPartDepth + 1 {
		deep = &imap.BodyStructureMultiPart{Children: []imap.BodyStructure{deep}, Subtype: "mixed"}
	}
	wide := &imap.BodyStructureMultiPart{Subtype: "mixed"}
	for range 2 * maxParts {
		wide.Children = append(wide.Children, &imap.BodyStructureSinglePart{Type: "application", Subtype: "pdf"})
	}
	for name, c := range map[string]struct {
		bs   imap.BodyStructure
		want int
	}{"deep": {deep, 0}, "wide": {wide, maxParts - 1}} {
		w := &partWalker{}
		w.walk(c.bs, "", nil)
		if !w.cut || len(w.list) != c.want {
			t.Errorf("%s: cut %v, %d attachments", name, w.cut, len(w.list))
		}
	}
	if list, cut := addressTexts(slices.Repeat([]imap.Address{{Mailbox: "a", Host: "b"}}, maxAddresses+1)); !cut || len(list) != maxAddresses {
		t.Errorf("%d addresses, cut %v", len(list), cut)
	}
}

func TestMailRef(t *testing.T) {
	ref := mailRef{folder: "INBOX/März", validity: 4294967295, uid: 1}
	if got, err := parseMailRef(ref.String()); err != nil || got != ref {
		t.Errorf("%+v %v", got, err)
	}
	for _, bad := range []string{"", "1", "imap1.", "imap1.0.1.SU5CT1g", "imap1.1.0.SU5CT1g", "imap1.1.4294967296.SU5CT1g", "imap1.1.1.", "imap1.1.1.!", "1.1.SU5CT1g", "imap1.1.1.SU5CT1g.2", "imap1.1.1.DQo"} {
		if _, err := parseMailRef(bad); err == nil {
			t.Errorf("%q: no error", bad)
		}
	}
}

func FuzzMailID(f *testing.F) {
	f.Add(mailRef{folder: "INBOX", validity: 1, uid: 2}.String())
	f.Add("imap1.1.1.!")
	f.Fuzz(func(t *testing.T, id string) {
		ref, err := parseMailRef(id)
		if err != nil {
			return
		}
		if ref.uid == 0 || ref.folder == "" || strings.ContainsAny(ref.folder, "\r\n") {
			t.Errorf("%q: %+v", id, ref)
		}
		if again, err := parseMailRef(ref.String()); err != nil || again != ref {
			t.Errorf("%q: %+v, again %+v %v", id, ref, again, err)
		}
	})
}

// FuzzIMAPAnswer reads what a server says about a mail, all of it set by the sender.
func FuzzIMAPAnswer(f *testing.F) {
	f.Add([]byte("* 1 FETCH (UID 1 ENVELOPE (NIL \"=?utf-8?Q?=C3=A4?=\" ((\"A\" NIL \"a\" \"b.c\")) NIL NIL NIL NIL NIL NIL \"<1@b.c>\") RFC822.SIZE 5 FLAGS (\\Seen))\r\n"))
	f.Add([]byte("* 1 FETCH (UID 1 BODYSTRUCTURE ((\"text\" \"plain\" NIL NIL NIL \"7bit\" 5 1)(\"application\" \"pdf\" (\"name\" \"a.pdf\") NIL NIL \"base64\" 78 NIL (\"attachment\" (\"filename*0*\" \"utf-8''%C3%A4\" \"filename*1\" \".pdf\")) NIL NIL) \"mixed\"))\r\n"))
	f.Add([]byte("* 1 FETCH (UID 1 BODYSTRUCTURE (\"message\" \"rfc822\" NIL NIL NIL \"7bit\" 5 (NIL \"x\" NIL NIL NIL NIL NIL NIL NIL NIL) (\"text\" \"plain\" NIL NIL NIL \"7bit\" 5 1) 3))\r\n"))
	f.Fuzz(func(t *testing.T, data []byte) {
		for _, m := range answersOf(data) {
			texts := append([]string{m.subject, m.from, m.fromName, m.messageID}, append(m.to, m.cc...)...)
			for _, a := range m.attachments {
				if a.name == "" || a.size < 0 {
					t.Errorf("attachment %+v", a)
				}
				texts = append(texts, a.name, a.typ)
			}
			for _, s := range texts {
				if !utf8.ValidString(s) || strings.ContainsAny(s, "\r\n\x00") || utf8.RuneCountInString(s) > maxHeaderText+4 {
					t.Errorf("%q", s)
				}
			}
			if _, err := parseMailRef(m.id); err != nil {
				t.Errorf("id %s: %v", m.id, err)
			}
		}
	})
}

func TestListTimeout(t *testing.T) {
	port, _ := scriptedIMAP(t, "* OK hi", map[string]string{"CAPABILITY": "* CAPABILITY IMAP4rev1\n{tag} OK done", "LOGIN": "{tag} OK done", "EXAMINE": "* 1 EXISTS"})
	conn := map[string]any{"host": "127.0.0.1", "port": port, "tls": "none", "user": "u", "password": "p"}
	_, _, err := runList(context.Background(), t, conn, map[string]any{"timeout": "200ms"})
	if err == nil || err.Error() != "listing INBOX did not finish within 200ms (timeout)" {
		t.Errorf("%v", err)
	}
}

// runList runs mail.list with an imap connection of these fields.
func runList(ctx context.Context, t *testing.T, conn, with map[string]any) ([]map[string]any, string, error) {
	t.Helper()
	full := map[string]any{"connection": "invoices"}
	maps.Copy(full, with)
	a, err := newList(full)
	if err != nil {
		return nil, "", err
	}
	var logged []string
	ec := &action.ExecContext{
		Log: func(level slog.Level, msg string) { logged = append(logged, level.String()+" "+msg) },
		Connection: func(context.Context, string) (connection.Resolved, error) {
			return connection.Resolved{Name: "invoices", Type: connections.TypeIMAP, With: conn}, nil
		},
	}
	res, err := a.Execute(ctx, ec)
	list, _ := res.Output.([]any)
	out := make([]map[string]any, len(list))
	for i, m := range list {
		out[i] = m.(map[string]any)
	}
	return out, strings.Join(logged, "\n"), err
}

func subjects(list []map[string]any) string {
	var out []string
	for _, m := range list {
		out = append(out, m["subject"].(string))
	}
	return strings.Join(out, "|")
}

// answersOf runs the client on fixed bytes of a server and returns the mails it reads.
func answersOf(data []byte) []imapMail {
	client, server := net.Pipe()
	go func() {
		defer func() { _ = server.Close() }()
		_, _ = io.WriteString(server, "* OK [CAPABILITY IMAP4rev1] hi\r\n")
		r := bufio.NewReader(server)
		if _, err := r.ReadString('\n'); err != nil {
			return
		}
		go func() { _, _ = io.Copy(io.Discard, r) }()
		_, _ = server.Write(data)
	}()
	conn := &limitConn{Conn: client}
	conn.allow(signInBudget)
	c := imapclient.New(conn, nil)
	defer func() { _ = c.Close() }()
	mails, _ := c.Fetch(imap.UIDSetNum(1), &imap.FetchOptions{UID: true}).Collect()
	out := make([]imapMail, 0, len(mails))
	for _, m := range mails {
		out = append(out, readMail(m, mailRef{folder: "INBOX", validity: 1}))
	}
	return out
}
