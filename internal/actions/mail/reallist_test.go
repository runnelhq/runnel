package mail

import (
	"context"
	"fmt"
	"net"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapclient"

	"github.com/runnelhq/runnel/internal/tlscert"
)

// TestRealMailList reads mails from Dovecot.
func TestRealMailList(t *testing.T) {
	conn := realIMAP(t)
	folder := fillFolder(t, conn("tls"))
	list := func(with map[string]any) []map[string]any {
		t.Helper()
		with["folder"] = folder
		out, _, err := runList(context.Background(), t, conn("starttls"), with)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	all := list(map[string]any{})
	if subjects(all) != "Rechnung für März|Invoice 4711" {
		t.Fatalf("%s", subjects(all))
	}
	// Dovecot 2.4 writes the domain in lower case.
	if m := all[0]; !strings.EqualFold(m["from"].(string), "ada@example.com") || m["read"] != true || !m["received"].(time.Time).Equal(day) || m["messageId"] != "<1@example.com>" {
		t.Errorf("%v", m)
	}
	files := fmt.Sprint(all[1]["attachments"])
	if !strings.HasPrefix(files, "[map[name:Rechnung März 4711.PDF size:11 type:application/pdf] map[name:Passed on.eml size:") {
		t.Errorf("attachments %s", files)
	}
	for _, c := range []struct{ field, value, want string }{
		{"include", "unread", "Invoice 4711"},
		{"include", "read", "Rechnung für März"},
		{"from", "@example.com", "Rechnung für März"},
		{"subject", "FÜR", "Rechnung für März"},
		{"since", day.Add(time.Hour).Format(time.RFC3339), "Invoice 4711"},
		{"attachments", "*.pdf", "Invoice 4711"},
		{"attachments", "*.png", ""},
	} {
		if got := subjects(list(map[string]any{c.field: c.value})); got != c.want {
			t.Errorf("%s %s: %s", c.field, c.value, got)
		}
	}
	// After all this reading the mail is still unread.
	if m := list(map[string]any{})[1]; m["read"] != false {
		t.Error("reading marked a mail as read")
	}
	_, _, err := runList(context.Background(), t, conn("tls"), map[string]any{"folder": folder + "x"})
	if err == nil || !strings.Contains(err.Error(), "does not exist; the mailbox has: ") {
		t.Errorf("a missing folder: %v", err)
	}
}

// fillFolder makes a new folder below one with an umlaut and puts two mails into it, the
// newer one first.
func fillFolder(t *testing.T, conn map[string]any) string {
	t.Helper()
	text := func(field string) string { return conn[field].(string) }
	addr := net.JoinHostPort(text("host"), text("port"))
	config, err := tlscert.ClientConfig(addr, "", text("fingerprint"), nil)
	if err != nil {
		t.Fatal(err)
	}
	c, err := imapclient.DialTLS(addr, &imapclient.Options{TLSConfig: config})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.Close() }()
	if err := c.Login(text("user"), text("password")).Wait(); err != nil {
		t.Fatal(err)
	}
	if c.Caps().Has(imap.CapIMAP4rev2) { // see allowUnicode
		if _, err := c.Enable(imap.CapIMAP4rev2).Wait(); err != nil {
			t.Fatal(err)
		}
	}
	root, err := c.List("", "", nil).Collect()
	if err != nil || len(root) == 0 {
		t.Fatal(root, err)
	}
	levels := []string{"Büro", fmt.Sprintf("Test%d", time.Now().UnixNano())}
	name := strings.Join(levels, string(root[0].Delim))
	if err := c.Create(name, nil).Wait(); err != nil {
		t.Fatal(err)
	}
	for _, m := range []struct {
		text     string
		received time.Time
		flags    []imap.Flag
	}{{invoiceMail, day.Add(time.Hour), nil}, {plainMail, day, []imap.Flag{imap.FlagSeen}}} {
		mail := strings.ReplaceAll(m.text, "\n", "\r\n")
		cmd := c.Append(name, int64(len(mail)), &imap.AppendOptions{Time: m.received, Flags: slices.Clone(m.flags)})
		if _, err := cmd.Write([]byte(mail)); err != nil {
			t.Fatal(err)
		}
		if err := cmd.Close(); err != nil {
			t.Fatal(err)
		}
		if _, err := cmd.Wait(); err != nil {
			t.Fatal(err)
		}
	}
	return strings.Join(levels, "/")
}
