package mail

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"maps"
	"mime/quotedprintable"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/runnelhq/runnel/internal/action"
	"github.com/runnelhq/runnel/internal/actions/actiontest"
	"github.com/runnelhq/runnel/internal/connection"
	"github.com/runnelhq/runnel/internal/connections"
)

// save runs mail.save-attachments into dir and returns the names of the saved files.
func save(ctx context.Context, t *testing.T, conn map[string]any, id, dir string, with map[string]any) (string, error) {
	t.Helper()
	full := map[string]any{"connection": "box", "message": id, "target": dir}
	maps.Copy(full, with)
	a, err := saveAttachmentsDefinition.New(full)
	if err != nil {
		t.Fatal(err)
	}
	ec := &action.ExecContext{Connection: func(context.Context, string) (connection.Resolved, error) {
		return connection.Resolved{Name: "box", Type: connections.TypeIMAP, With: conn}, nil
	}}
	res, err := a.Execute(ctx, ec)
	var names []string
	list, _ := res.Output.([]any)
	for _, p := range list {
		if filepath.Dir(p.(string)) != filepath.Clean(dir) {
			t.Errorf("%s is not in %s", p, dir)
		}
		names = append(names, filepath.Base(p.(string)))
	}
	return strings.Join(names, "|"), err
}

// ids returns the ids of the mails in the inbox, oldest first.
func ids(t *testing.T, conn map[string]any, with map[string]any) []string {
	t.Helper()
	list, _, err := runList(context.Background(), t, conn, with)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, m := range list {
		out = append(out, m["id"].(string))
	}
	return out
}

// folder returns the files of a folder with their content.
func folder(t *testing.T, dir string) string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	var out []string
	for _, e := range entries {
		data, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, e.Name()+"="+strings.TrimSpace(string(data)))
	}
	return strings.Join(out, "|")
}

// mailWith builds a mail with attachments: pairs of name and content.
func mailWith(files ...string) string {
	var b strings.Builder
	b.WriteString("Subject: files\nMIME-Version: 1.0\nContent-Type: multipart/mixed; boundary=x\n\n--x\nContent-Type: text/plain\n\nHello\n")
	for i := 0; i < len(files); i += 2 {
		fmt.Fprintf(&b, "--x\nContent-Type: application/octet-stream\nContent-Disposition: attachment; filename=\"%s\"\nContent-Transfer-Encoding: base64\n\n%s\n",
			strings.ReplaceAll(files[i], `\`, `\\`), base64.StdEncoding.EncodeToString([]byte(files[i+1])))
	}
	return b.String() + "--x--\n"
}

func TestSaveAttachments(t *testing.T) {
	srv := startIMAP(t, "tls")
	srv.add(t, "INBOX", invoiceMail, day)
	conn := srv.with("tls")
	id := ids(t, conn, nil)[0]
	ctx := context.Background()

	dir := filepath.Join(t.TempDir(), "new", "inbox")
	got, err := save(ctx, t, conn, id, dir, nil)
	if err != nil || got != "Rechnung März 4711.PDF|Passed on.eml" {
		t.Fatalf("%s %v", got, err)
	}
	if files := folder(t, dir); !strings.HasPrefix(files, "Passed on.eml=From: a@example.com\r\nSubject: Passed on\r\n\r\ntext|Rechnung März 4711.PDF=hello world") {
		t.Errorf("%q", files)
	}
	// The pictures inside the text only when asked for.
	dir = t.TempDir()
	if got, err := save(ctx, t, conn, id, dir, map[string]any{"pattern": "*.PNG", "inline": true}); err != nil || got != "logo.png" || folder(t, dir) != "logo.png=hello" {
		t.Errorf("%s %v %s", got, err, folder(t, dir))
	}
	// Nothing matches: no error, no folder.
	dir = filepath.Join(t.TempDir(), "none")
	if got, err := save(ctx, t, conn, id, dir, map[string]any{"pattern": "*.png"}); err != nil || got != "" {
		t.Errorf("%s %v", got, err)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Errorf("folder made for nothing: %v", err)
	}
	// The mail is still unread.
	if len(ids(t, conn, map[string]any{"include": "unread"})) != 1 {
		t.Error("saving marked the mail as read")
	}
}

func TestSaveIfExists(t *testing.T) {
	srv := startIMAP(t, "tls")
	srv.add(t, "INBOX", mailWith("invoice.pdf", "one", "Invoice.PDF", "two", "note.txt", "three"), day)
	srv.add(t, "INBOX", mailWith("invoice.pdf", "four"), day.Add(time.Hour))
	conn := srv.with("tls")
	id := ids(t, conn, nil)
	ctx := context.Background()
	dir := t.TempDir()
	if got, err := save(ctx, t, conn, id[0], dir, nil); err != nil || got != "invoice.pdf|Invoice (2).PDF|note.txt" {
		t.Fatalf("%s %v", got, err)
	}
	if got := folder(t, dir); got != "Invoice (2).PDF=two|invoice.pdf=one|note.txt=three" {
		t.Error(got)
	}
	// fail is checked before anything is saved.
	if err := os.Remove(filepath.Join(dir, "invoice.pdf")); err != nil {
		t.Fatal(err)
	}
	if got, err := save(ctx, t, conn, id[0], dir, nil); err == nil || !strings.Contains(err.Error(), "already exists (set ifExists: rename, replace or skip)") || got != "" {
		t.Errorf("%s %v", got, err)
	}
	if got, err := save(ctx, t, conn, id[0], dir, map[string]any{"ifExists": "skip"}); err != nil || got != "invoice.pdf" {
		t.Errorf("%s %v", got, err)
	}
	if got, err := save(ctx, t, conn, id[1], dir, map[string]any{"ifExists": "rename"}); err != nil || got != "invoice (2).pdf" && got != "invoice (3).pdf" { // Windows ignores the case
		t.Errorf("%s %v", got, err)
	}
	if got, err := save(ctx, t, conn, id[1], dir, map[string]any{"ifExists": "replace"}); err != nil || got != "invoice.pdf" || !strings.Contains(folder(t, dir), "invoice.pdf=four") {
		t.Errorf("%s %v %s", got, err, folder(t, dir))
	}
	// The same name twice in one mail with rename: one number, not two.
	dir = t.TempDir()
	srv.add(t, "INBOX", mailWith("a.csv", "1", "a.csv", "2"), day.Add(2*time.Hour))
	twice := ids(t, conn, nil)[2]
	for _, want := range []string{"a.csv|a (2).csv", "a (3).csv|a (4).csv"} {
		if got, err := save(ctx, t, conn, twice, dir, map[string]any{"ifExists": "rename"}); err != nil || got != want {
			t.Errorf("%s %v", got, err)
		}
	}
	// A folder is never replaced.
	if err := os.Mkdir(filepath.Join(dir, "invoice.pdf"), 0o750); err != nil {
		t.Fatal(err)
	}
	if _, err := save(ctx, t, conn, id[1], dir, map[string]any{"ifExists": "replace"}); err == nil || !strings.Contains(err.Error(), "exists as a folder") {
		t.Error(err)
	}
}

// Mails processed in parallel have attachments of the same name: none is lost.
func TestSaveParallel(t *testing.T) {
	srv := startIMAP(t, "none")
	const n = 8
	for i := range n {
		srv.add(t, "INBOX", mailWith("invoice.pdf", fmt.Sprint("content ", i)), day.Add(time.Duration(i)*time.Hour))
	}
	conn := srv.with("none")
	dir := t.TempDir()
	errs := make(chan error)
	for _, id := range ids(t, conn, nil) {
		go func() {
			_, err := save(context.Background(), t, conn, id, dir, map[string]any{"ifExists": "rename"})
			errs <- err
		}()
	}
	for range n {
		if err := <-errs; err != nil {
			t.Error(err)
		}
	}
	got := folder(t, dir)
	for i := range n {
		if !strings.Contains(got, fmt.Sprint("content ", i)) {
			t.Errorf("content %d is missing: %s", i, got)
		}
	}
}

func TestSaveLimits(t *testing.T) {
	srv := startIMAP(t, "tls")
	srv.add(t, "INBOX", mailWith("small.bin", "12345", "big.bin", strings.Repeat("x", 100_000)), day)
	conn := srv.with("tls")
	id := ids(t, conn, nil)[0]
	dir := t.TempDir()
	got, err := save(context.Background(), t, conn, id, dir, map[string]any{"maxSize": "50KB"})
	if err == nil || err.Error() != `cannot save "big.bin": it is larger than maxSize (50KB)` || got != "small.bin" || folder(t, dir) != "small.bin=12345" {
		t.Errorf("%s %v", got, err)
	}
	if _, err := save(context.Background(), t, conn, id, dir, map[string]any{"maxSize": "100000", "ifExists": "replace"}); err != nil {
		t.Errorf("exactly maxSize: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := save(ctx, t, conn, id, dir, nil); !errors.Is(err, context.Canceled) {
		t.Errorf("cancelled: %v", err)
	}
}

func TestSaveGone(t *testing.T) {
	srv := startIMAP(t, "tls")
	srv.add(t, "INBOX", invoiceMail, day)
	conn := srv.with("tls")
	ref, err := parseMailRef(ids(t, conn, nil)[0])
	if err != nil {
		t.Fatal(err)
	}
	gone, anew, missing := ref, ref, ref
	gone.uid += 5
	anew.validity++
	missing.folder = "Old"
	for id, want := range map[string]string{
		gone.String():    `the mail is no longer in folder "INBOX": it was moved or deleted`,
		anew.String():    `the server has numbered the mails of folder "INBOX" anew; list them again with mail.list`,
		missing.String(): `the folder "Old" of the mail cannot be opened`,
		"4711":           "message: ",
	} {
		if _, err := save(context.Background(), t, conn, id, t.TempDir(), nil); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", id, err)
		}
	}
}

// Dangerous names stay in the folder, under a name that every system takes.
func TestSaveDangerousNames(t *testing.T) {
	srv := startIMAP(t, "tls")
	names := []string{"../../evil.exe", `..\..\evil.dll`, "/etc/passwd", `C:\Windows\x.ini`, "..", "NUL.txt", "a:b?.txt", "end. . "}
	var files []string
	for _, n := range names {
		files = append(files, n, "x")
	}
	srv.add(t, "INBOX", mailWith(files...), day)
	conn := srv.with("tls")
	root := t.TempDir()
	got, err := save(context.Background(), t, conn, ids(t, conn, nil)[0], filepath.Join(root, "in"), nil)
	if err != nil || got != "evil.exe|evil.dll|passwd|x.ini|attachment|_NUL.txt|a_b_.txt|end" {
		t.Errorf("%s %v", got, err)
	}
	if entries, _ := os.ReadDir(root); len(entries) != 1 {
		t.Errorf("written outside of the target: %v", entries)
	}
}

func TestSaveConfig(t *testing.T) {
	base := map[string]any{"connection": "box", "message": "m", "target": "in"}
	for field, c := range map[string][2]string{
		"pattern":  {"[a", "invalid wildcard pattern"},
		"ifExists": {"keep", "expected replace, skip, fail or rename"},
		"maxSize":  {"big", "is not a size"},
		"timeout":  {"soon", "is not a duration"},
	} {
		with := maps.Clone(base)
		with[field] = c[0]
		actiontest.ConfigError(t, saveAttachmentsDefinition, with, c[1])
		with[field] = "{{ params.X }}"
		if _, err := saveAttachmentsDefinition.New(with); err != nil {
			t.Errorf("%s with an expression: %v", field, err)
		}
	}
}

func TestFileName(t *testing.T) {
	for in, want := range map[string]string{
		"invoice.pdf":                     "invoice.pdf",
		"Rechnung März.pdf":               "Rechnung März.pdf",
		"":                                "attachment",
		" . ":                             "attachment",
		".htaccess":                       ".htaccess",
		"con":                             "_con",
		"Com1.tar.gz":                     "_Com1.tar.gz",
		"com¹":                            "_com¹",
		"aux .txt":                        "_aux .txt",
		"computer.txt":                    "computer.txt",
		"COM10.txt":                       "COM10.txt",
		"a\x00b\r\nc.txt":                 "ab c.txt",
		"invoice\u202Efdp.exe":            "invoicefdp.exe",
		`"quoted"<x>|*.txt`:               "_quoted__x___.txt",
		"dir/":                            "attachment",
		strings.Repeat("ä", 300) + ".pdf": strings.Repeat("ä", 98) + ".pdf",
		"a." + strings.Repeat("b", 300):   "a." + strings.Repeat("b", 198),
	} {
		if got := fileName(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
	for in, want := range map[string]string{"a.pdf": "a (2).pdf", "a": "a (2)", ".x": ".x (2)", "a.tar.gz": "a.tar (2).gz"} {
		if got := numberedName(in, 2); got != want {
			t.Errorf("%q: %q", in, got)
		}
	}
}

func TestDecodePart(t *testing.T) {
	long := strings.Repeat("a", 10000)
	for _, c := range []struct{ encoding, in, want, fail string }{
		{"BASE64", "aGVs\r\nbG8=\r\n", "hello", ""},
		{"base64", "aGVsbG8", "hello", ""},        // no padding
		{"base64", "aGVs!bG8= tail", "hello", ""}, // signs that do not belong there
		{"base64", "aGVsb", "hel", "ends too early"},
		{"base64", "", "", ""},
		{"quoted-printable", "M=C3=A4rz=\r\n!", "März!", ""},
		{"quoted-printable", long, long, ""},
		{"quoted-printable", "a\x01b", "a", "not valid"},
		{"8bit", "a=b", "a=b", ""},
		{"", "x", "x", ""},
		{"x-uuencode", "x", "", `unknown encoding "x-uuencode"`},
	} {
		var out bytes.Buffer
		err := decodePart(strings.NewReader(c.in), c.encoding, &out)
		if out.String() != c.want || (err == nil) != (c.fail == "") || err != nil && !strings.Contains(err.Error(), c.fail) {
			t.Errorf("%s %.20q: %.40q %v", c.encoding, c.in, out.String(), err)
		}
	}
}

// A server that breaks off, or sends less than it said, leaves no file.
func TestSaveBroken(t *testing.T) {
	structure := `BODYSTRUCTURE ("application" "pdf" ("name" "a.pdf") NIL NIL "base64" 8 NIL NIL NIL NIL)`
	for name, c := range map[string][2]string{
		"nothing": {"", "did not send the attachment"},
		"nil":     {"* 1 FETCH (UID 1 BODY[1] NIL)\n", "did not send the attachment"},
		"damaged": {"* 1 FETCH (UID 1 BODY[1] {5}\naGVsb)\n", "attachment \"a.pdf\" is damaged"},
		"closed":  {"* 1 FETCH (UID 1 BODY[1] {500}\naGVs{close}", "connection box: "},
		"many":    {"* 1 FETCH (UID 1 BODY[1] {5}\naGVsb)\n" + strings.Repeat("* 1 FETCH (UID 1)\n", 1000), "is damaged"},
		"cut off": {"* 1 FETCH (UID 1 BODY[1] {500}\naGVs", "did not finish within 1s"},
	} {
		port, _ := scriptedIMAP(t, "* OK [CAPABILITY IMAP4rev1] ready", map[string]string{
			"CAPABILITY":                     "* CAPABILITY IMAP4rev1\n{tag} OK done",
			"LOGIN":                          "{tag} OK [CAPABILITY IMAP4rev1] done",
			"EXAMINE":                        "* 1 EXISTS\n* OK [UIDVALIDITY 1] x\n{tag} OK done",
			"UID FETCH 1 (UID BODYSTRUCTURE": "* 1 FETCH (UID 1 " + structure + ")\n{tag} OK done",
			"UID FETCH 1 (UID BODY.PEEK":     c[0] + "{tag} OK done",
		})
		dir := t.TempDir()
		conn := map[string]any{"host": "127.0.0.1", "port": port, "tls": "none", "timeout": "5s", "user": "u", "password": "p"}
		id := mailRef{folder: "INBOX", validity: 1, uid: 1}.String()
		start := time.Now()
		if _, err := save(context.Background(), t, conn, id, dir, map[string]any{"timeout": "1s"}); err == nil || !strings.Contains(err.Error(), c[1]) {
			t.Errorf("%s: %v", name, err)
		}
		if time.Since(start) > 4*time.Second || folder(t, dir) != "" {
			t.Errorf("%s: %s, left %s", name, time.Since(start), folder(t, dir))
		}
	}
}

func FuzzAttachmentName(f *testing.F) {
	for _, s := range []string{"a.pdf", `..\..\a`, "CON .x", strings.Repeat("ä", 200) + ".x", "a\u202Eb", ". .", "\xff.exe "} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		for _, name := range []string{fileName(s), numberedName(fileName(s), maxNumber)} {
			stem, _, _ := strings.Cut(name, ".")
			if name == "" || len(name) > maxFileName+10 || !utf8.ValidString(name) || strings.ContainsAny(name, "<>:\"/\\|?*\r\n\x00") ||
				strings.HasSuffix(name, ".") || strings.HasSuffix(name, " ") || reservedName(strings.TrimRight(stem, " ")) || !filepath.IsLocal(name) {
				t.Errorf("%q: %q", s, name)
			}
		}
	})
}

func FuzzDecodePart(f *testing.F) {
	f.Add([]byte("aGVsbG8="))
	f.Add([]byte("a=\r\n=41"))
	f.Fuzz(func(t *testing.T, data []byte) {
		for _, encoding := range []string{"base64", "quoted-printable"} {
			_ = decodePart(bytes.NewReader(data), encoding, &bytes.Buffer{})
		}
		var qp, out bytes.Buffer
		w := quotedprintable.NewWriter(&qp)
		w.Binary = true
		_, _ = w.Write(data)
		_ = w.Close()
		if err := decodePart(&qp, "quoted-printable", &out); err != nil || !bytes.Equal(out.Bytes(), data) {
			t.Errorf("quoted-printable: %q %v", out.Bytes(), err)
		}
		out.Reset()
		if err := decodePart(strings.NewReader(base64.StdEncoding.EncodeToString(data)), "base64", &out); err != nil || !bytes.Equal(out.Bytes(), data) {
			t.Errorf("base64: %q %v", out.Bytes(), err)
		}
	})
}

// TestRealSaveAttachments loads attachments from Dovecot.
func TestRealSaveAttachments(t *testing.T) {
	conn := realIMAP(t)
	at := fillFolder(t, conn("tls"))
	id := ids(t, conn("tls"), map[string]any{"folder": at, "attachments": "*"})
	dir := t.TempDir()
	got, err := save(context.Background(), t, conn("starttls"), id[0], dir, map[string]any{"inline": true})
	if err != nil {
		t.Fatal(err)
	}
	names := strings.Split(got, "|")
	slices.Sort(names)
	if fmt.Sprint(names) != "[Passed on.eml Rechnung März 4711.PDF logo.png]" || !strings.HasSuffix(folder(t, dir), "4711.PDF=hello world|logo.png=hello") {
		t.Errorf("%s %s", got, folder(t, dir))
	}
	if len(ids(t, conn("tls"), map[string]any{"folder": at, "include": "unread"})) != 1 {
		t.Error("saving marked the mail as read")
	}
}
