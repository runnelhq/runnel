package mail

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"maps"
	"net/http"
	"strings"
	"testing"
	"unicode/utf8"

	"golang.org/x/text/encoding/charmap"

	"github.com/runnelhq/runnel/internal/action"
	"github.com/runnelhq/runnel/internal/connection"
)

// readOne runs mail.read and returns the output and the log.
func readOne(t *testing.T, conn map[string]any, id string, with map[string]any) (map[string]any, string, error) {
	t.Helper()
	full := map[string]any{"connection": "box", "message": id}
	maps.Copy(full, with)
	a, err := readDefinition.New(full)
	if err != nil {
		t.Fatal(err)
	}
	var logged []string
	res, err := a.Execute(context.Background(), &action.ExecContext{
		Log: func(level slog.Level, msg string) { logged = append(logged, level.String()+" "+msg) },
		Connection: func(context.Context, string) (connection.Resolved, error) {
			return connection.Resolved{Name: "box", Type: boxType(conn), With: conn}, nil
		}})
	out, _ := res.Output.(map[string]any)
	return out, strings.Join(logged, "\n"), err
}

func latin(s string) string {
	out, err := charmap.Windows1252.NewEncoder().String(s)
	if err != nil {
		panic(err)
	}
	return out
}

const alternative = "--b\nContent-Type: text/plain; charset=utf-8\n\nPrice: 5 €\n--b\nContent-Type: text/html; charset=utf-8\n\n<p>Price: <b>5 €</b></p>\n--b--\n"

var readCases = map[string]struct{ mail, text, html string }{
	"text":              {"Content-Type: text/plain; charset=utf-8\nContent-Transfer-Encoding: 8bit\n\nGrüße\nAda\n", "Grüße\nAda", ""},
	"no header at all":  {"\nHello\n", "Hello", ""},
	"windows-1252":      {"Content-Type: text/plain; charset=windows-1252\n\n" + latin("Grüße, 5 €"), "Grüße, 5 €", ""},
	"called iso-8859-1": {"Content-Type: text/plain; charset=ISO-8859-1\n\n" + latin("Grüße, 5 €"), "Grüße, 5 €", ""},
	"no charset":        {"Content-Type: text/plain\n\n" + latin("Grüße"), "Grüße", ""},
	"unknown charset":   {"Content-Type: text/plain; charset=x-nothing\n\nGrüße", "Grüße", ""},
	"quoted-printable":  {"Content-Type: text/plain; charset=iso-8859-15\nContent-Transfer-Encoding: quoted-printable\n\n5 =A4 =\nmore", "5 € more", ""},
	"base64 utf-16":     {"Content-Type: text/plain; charset=utf-16le\nContent-Transfer-Encoding: base64\n\nRwByAPwA3wBlAA==", "Grüße", ""},
	"only html":         {"Content-Type: text/html; charset=utf-8\n\n<p>Hi&nbsp;Ada,</p><p>5 &lt; 6</p>", "Hi Ada,\n5 < 6", "<p>Hi&nbsp;Ada,</p><p>5 &lt; 6</p>"},
	"both":              {"Content-Type: multipart/alternative; boundary=b\n\n" + alternative, "Price: 5 €", "<p>Price: <b>5 €</b></p>"},
	"both and a file": {"Content-Type: multipart/mixed; boundary=a\n\n--a\nContent-Type: multipart/alternative; boundary=b\n\n" + alternative +
		"\n--a\nContent-Type: text/plain; name=notes.txt\n\nnot the text\n--a\nContent-Type: text/plain\n\nMailing list\n--a--\n", "Price: 5 €\nMailing list", "<p>Price: <b>5 €</b></p>"},
	"html and footer": {"Content-Type: multipart/mixed; boundary=a\n\n--a\nContent-Type: text/html\n\n<div>Order 7</div>\n--a\nContent-Type: text/plain\n\nMailing list\n--a--\n", "Order 7\nMailing list", "<div>Order 7</div>"},
	"only a file":     {"Content-Type: application/pdf; name=a.pdf\nContent-Transfer-Encoding: base64\n\naGVsbG8=\n", "", ""},
	"empty":           {"Content-Type: text/plain\n\n", "", ""},
}

func TestRead(t *testing.T) {
	srv := startIMAP(t, "none")
	conn := srv.with("none")
	for name, c := range readCases {
		srv.add(t, "INBOX", "From: Ada <ada@example.com>\nSubject: "+name+"\n"+c.mail, day)
	}
	list, _, err := runList(context.Background(), t, conn, nil)
	if err != nil || len(list) != len(readCases) {
		t.Fatal(len(list), err)
	}
	for _, m := range list {
		name := m["subject"].(string)
		c := readCases[name]
		got, logged, err := readOne(t, conn, m["id"].(string), nil)
		if err != nil || got["text"] != c.text || strings.TrimSpace(got["html"].(string)) != c.html {
			t.Errorf("%s: %v\ntext %q\nwant %q\nhtml %q\n%s", name, err, got["text"], c.text, got["html"], logged)
			continue
		}
		delete(got, "text")
		delete(got, "html")
		if fmt.Sprint(got) != fmt.Sprint(m) {
			t.Errorf("%s: not as in mail.list\n%v\n%v", name, got, m)
		}
	}
	if list, _, err := runList(context.Background(), t, conn, map[string]any{"include": "unread"}); err != nil || len(list) != len(readCases) {
		t.Errorf("reading marked mails as read: %d left, %v", len(list), err)
	}
}

func TestReadRefused(t *testing.T) {
	srv := startIMAP(t, "none")
	conn := srv.with("none")
	srv.add(t, "INBOX", "Content-Type: multipart/mixed; boundary=a\n\n--a\n\n12345\n--a\n\n67890\n--a--\n", day)
	srv.add(t, "INBOX", "Content-Type: text/plain\nContent-Transfer-Encoding: base64\n\naGVsb\n", day)
	id := ids(t, conn, nil)
	if out, _, err := readOne(t, conn, id[0], map[string]any{"maxSize": "10B"}); err != nil || out["text"] != "12345\n67890" {
		t.Errorf("%v %v", out, err)
	}
	ref, _ := parseMailRef(id[0])
	ref.uid = 99
	for _, c := range []struct{ id, maxSize, want string }{
		{id[0], "9B", "the content of the mail is larger than maxSize (9B)"},
		{id[1], "1KB", "the content of the mail is damaged"},
		{ref.String(), "1KB", `the mail is no longer in folder "INBOX": it was moved or deleted`},
		{"graph1.abc", "1KB", "message: this is not the id of a mail from mail.list with this connection"},
	} {
		if _, _, err := readOne(t, conn, c.id, map[string]any{"maxSize": c.maxSize}); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("got %v, want %s", err, c.want)
		}
	}
	for want, with := range map[string]map[string]any{
		"is more than 50MB":    {"connection": "x", "message": "y", "maxSize": "51MB"},
		"is not a duration":    {"connection": "x", "message": "y", "timeout": "soon"},
		`missing required fie`: {"connection": "x"},
	} {
		if _, err := newRead(with); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%v: %v", with, err)
		}
	}
}

func TestGraphRead(t *testing.T) {
	g := newGraphBox(t)
	g.add(boxMail{subject: "A", received: day, files: []boxFile{{name: "a.pdf", typ: "application/pdf"}, {kind: "reference", name: "cloud.pdf"}}})
	conn := g.conn()
	id := ids(t, conn, nil)[0]
	for _, c := range []struct{ typ, body, text, html string }{
		{"html", "<html><head><style>p{}</style></head><body><p>Grüße</p>\r\n</body></html>", "Grüße", "<html><head><style>p{}</style></head><body><p>Grüße</p>\n</body></html>"},
		{"text", "Hello\r\nAda\r\n", "Hello\nAda", ""},
	} {
		g.mails[0].bodyType, g.mails[0].body = c.typ, c.body
		out, logged, err := readOne(t, conn, id, nil)
		if err != nil || out["text"] != c.text || out["html"] != c.html || out["subject"] != "A" || out["read"] != false || fmt.Sprint(out["attachments"]) != "[map[name:a.pdf size:0 type:application/pdf]]" {
			t.Errorf("%s: %v %v", c.typ, out, err)
		}
		if !strings.Contains(logged, "links to files in the cloud") {
			t.Errorf("log %s", logged)
		}
		if _, _, err := readOne(t, conn, id, map[string]any{"maxSize": "5B"}); err == nil || !strings.Contains(err.Error(), "larger than maxSize (5B)") {
			t.Errorf("%v", err)
		}
	}
	if len(g.log) > 0 {
		t.Errorf("reading changed the mail: %v", g.log)
	}
	if _, _, err := readOne(t, conn, "graph1.gone", nil); err == nil || !strings.Contains(err.Error(), "the mail is no longer in the mailbox") {
		t.Errorf("%v", err)
	}
	g.answer = func(w http.ResponseWriter, _ *http.Request) bool {
		_ = json.NewEncoder(w).Encode(map[string]any{})
		return true
	}
	if out, _, err := readOne(t, conn, id, nil); err != nil || out["text"] != "" {
		t.Errorf("an empty answer: %v %v", out, err)
	}
}

func TestHTMLText(t *testing.T) {
	for in, want := range map[string]string{
		"": "",
		"<table><tr><th>Item</th><th>Count</th></tr>\n<tr><td>Bolt</td>\n <td> 12 </td></tr></table>": "Item\tCount\nBolt\t12",
		"<div>a<br>b</div><div><br></div><div>c</div>":                                                "a\nb\n\nc",
		"a<br><br><br><br><br>b": "a\n\nb",
		"<title>T</title><script>alert('<p>x</p>')</script><style>p{}</style><!-- c -->a  \n b": "a b",
		"<pre>a\n  b</pre>c":                "a\nb\nc",
		"<b>5</b><i>6</i> 7 &amp; 8<p>x":    "56 7 & 8\nx",
		"<script>never ends <p>x</p>":       "",
		"a < b <":                           "a < b <",
		"<ul><li>one</li><li>two</li></ul>": "one\ntwo",
	} {
		if got := htmlText(in); got != want {
			t.Errorf("%q → %q, want %q", in, got, want)
		}
	}
}

func FuzzMailText(f *testing.F) {
	for _, c := range readCases {
		f.Add([]byte(c.mail), "utf-8")
	}
	f.Add([]byte("<table><td>\xff<br><pre>\r\n"), "utf-7")
	f.Add([]byte("\x1b$B!"), "iso-2022-jp")
	f.Fuzz(func(t *testing.T, raw []byte, charset string) {
		text := decodeText(raw, charset)
		if !utf8.ValidString(text) || strings.ContainsAny(text, "\r\x00") {
			t.Fatalf("%q %s: %q", raw, charset, text)
		}
		if out := htmlText(text); !utf8.ValidString(out) || len(out) > 3*len(text)+2 {
			t.Fatalf("%q: %q", text, out)
		}
	})
}

// TestRealRead reads the content of mails from Dovecot.
func TestRealRead(t *testing.T) {
	conn := realIMAP(t)
	at := fillFolder(t, conn("tls"))
	id := ids(t, conn("tls"), map[string]any{"folder": at})
	for i, want := range []string{"Hello|", `|<img src="cid:logo">`} {
		out, _, err := readOne(t, conn("starttls"), id[i], nil)
		if err != nil || fmt.Sprintf("%s|%s", out["text"], strings.TrimSpace(out["html"].(string))) != want {
			t.Errorf("%v %v, want %s", out, err, want)
		}
	}
	if len(ids(t, conn("tls"), map[string]any{"folder": at, "include": "unread"})) != 1 {
		t.Error("reading marked the mail as read")
	}
}
