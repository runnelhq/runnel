package mail

import (
	"context"
	"crypto/x509"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/runnelhq/runnel/internal/paths"
)

// The tests in this file send mails to a real mail server instead of the server of the tests
// in Go: Mailpit, which keeps the mails and shows them through its API. The CI starts two
// Mailpit containers on Linux and sets RUNNEL_TEST_MAIL=required, so there a missing server
// fails the tests; elsewhere they are skipped. Locally:
//
//	RUNNEL_TEST_SMTP=host:port:user:password:api (STARTTLS required, sign-in with the password)
//	RUNNEL_TEST_SMTP_CA=file with the certificate of that server (PEM, self-signed)
//	RUNNEL_TEST_SMTP_RELAY=host:port:api (no TLS, no sign-in, like a relay in the company network)
//
// api is the address of the API of Mailpit, e.g. http://127.0.0.1:8025. Each test finds its
// mails by a new word in the subject.

// realServer returns the fields of the variable split at ":" into n parts, or skips the test.
func realServer(t *testing.T, env string, n int, format string) []string {
	t.Helper()
	v := os.Getenv(env)
	if v == "" {
		if os.Getenv("RUNNEL_TEST_MAIL") == "required" {
			t.Fatalf("%s is not set", env)
		}
		t.Skipf("%s is not set", env)
	}
	parts := strings.SplitN(v, ":", n)
	if len(parts) != n {
		t.Fatalf("%s must be %s", env, format)
	}
	return parts
}

// trustCertificate lets mail.send trust the certificate of the server in the file, as an
// administrator would add an internal CA to the certificates of Windows.
func trustCertificate(t *testing.T) {
	t.Helper()
	file := os.Getenv("RUNNEL_TEST_SMTP_CA")
	if file == "" {
		t.Fatal("RUNNEL_TEST_SMTP_CA is not set")
	}
	pem, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(pem) {
		t.Fatalf("%s holds no certificate", file)
	}
	old := rootCAs
	rootCAs = pool
	t.Cleanup(func() { rootCAs = old })
}

// mailpitMessage is a mail as the API of Mailpit shows it.
type mailpitMessage struct {
	ID          string
	Subject     string
	Text        string
	From        mailpitAddress
	To, Cc, Bcc []mailpitAddress
	Attachments []struct {
		PartID      string
		FileName    string
		ContentType string
	}
}

type mailpitAddress struct {
	Name    string
	Address string
}

// apiGet reads an answer of the API of Mailpit.
func apiGet(t *testing.T, api, path string) []byte {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimSuffix(api, "/")+path, nil)
	if err != nil {
		t.Fatal(err)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	body, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	if res.StatusCode != http.StatusOK {
		t.Fatalf("GET %s: %s %s", path, res.Status, body)
	}
	return body
}

// received finds the one mail whose subject holds the word and reads it.
func received(t *testing.T, api, word string) mailpitMessage {
	t.Helper()
	var list struct {
		Messages []struct{ ID string }
	}
	for range 50 {
		if err := json.Unmarshal(apiGet(t, api, "/api/v1/search?query="+url.QueryEscape("subject:"+word)), &list); err != nil {
			t.Fatal(err)
		}
		if len(list.Messages) > 0 {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if len(list.Messages) != 1 {
		t.Fatalf("%d mails with %q in the subject, want 1", len(list.Messages), word)
	}
	var m mailpitMessage
	if err := json.Unmarshal(apiGet(t, api, "/api/v1/message/"+list.Messages[0].ID), &m); err != nil {
		t.Fatal(err)
	}
	return m
}

// TestRealSMTP covers W60 (1), (3) and (4) against Mailpit with STARTTLS and a password:
// umlauts in the subject, the text, the names and the name of the attachment, the content
// of the attachment byte for byte, blind copies only in the envelope, a wrong password and
// a certificate the system does not trust.
func TestRealSMTP(t *testing.T) {
	parts := realServer(t, "RUNNEL_TEST_SMTP", 5, "host:port:user:password:api")
	trustCertificate(t)
	api := parts[4]
	conn := map[string]any{"host": parts[0], "port": parts[1], "user": parts[2], "password": parts[3], "from": "Runnel Prüfung <runnel@example.com>", "timeout": "15s"}

	dir := t.TempDir()
	csv := "Kunde;Ort;Umsatz\r\nJürgen Weiß;Köln;1.234,50\r\nZoë Ångström;Malmö;99,00\r\n"
	if err := os.WriteFile(filepath.Join(dir, "Übersicht März.csv"), []byte(csv), 0o600); err != nil {
		t.Fatal(err)
	}
	ctx := paths.WithBase(context.Background(), dir)
	word := fmt.Sprintf("w60-%d", time.Now().UnixNano())
	out, _, err := send(ctx, t, conn, map[string]any{
		"to": "Jürgen Müller <ops@example.com>", "cc": "team@example.com", "bcc": "audit@example.com",
		"subject": "Bericht für März " + word, "body": "Grüße aus Köln,\nanbei die Übersicht.\n", "attachments": []any{"Übersicht März.csv"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if fmt.Sprint(out["recipients"]) != "3" {
		t.Errorf("output: %v", out)
	}

	m := received(t, api, word)
	if m.Subject != "Bericht für März "+word {
		t.Errorf("subject = %q", m.Subject)
	}
	if !strings.Contains(m.Text, "Grüße aus Köln,") || !strings.Contains(m.Text, "anbei die Übersicht.") {
		t.Errorf("text = %q", m.Text)
	}
	if m.From.Name != "Runnel Prüfung" || m.From.Address != "runnel@example.com" {
		t.Errorf("from = %+v", m.From)
	}
	if len(m.To) != 1 || m.To[0].Name != "Jürgen Müller" || m.To[0].Address != "ops@example.com" {
		t.Errorf("to = %+v", m.To)
	}
	if len(m.Cc) != 1 || m.Cc[0].Address != "team@example.com" {
		t.Errorf("cc = %+v", m.Cc)
	}
	// Mailpit lists the blind copy from the envelope (and adds it to the header it keeps; that
	// the mail itself has no Bcc header, TestSendStartTLSWithAttachment checks).
	if len(m.Bcc) != 1 || m.Bcc[0].Address != "audit@example.com" {
		t.Errorf("bcc = %+v", m.Bcc)
	}
	if len(m.Attachments) != 1 || m.Attachments[0].FileName != "Übersicht März.csv" {
		t.Fatalf("attachments = %+v", m.Attachments)
	}
	if got := string(apiGet(t, api, "/api/v1/message/"+m.ID+"/part/"+m.Attachments[0].PartID)); got != csv {
		t.Errorf("attachment = %q, want %q", got, csv)
	}

	// A wrong password: the answer of the server, without the password.
	wrong := maps.Clone(conn)
	wrong["password"] = "wrong-" + parts[3]
	_, _, err = send(ctx, t, wrong, map[string]any{"to": "ops@example.com", "subject": "never " + word, "body": "x"})
	if err == nil || !strings.Contains(err.Error(), "sign-in failed: 535") {
		t.Errorf("wrong password: %v", err)
	} else if strings.Contains(err.Error(), parts[3]) {
		t.Error("the password is in the message")
	}

	// A certificate the system does not trust.
	rootCAs = nil
	_, _, err = send(ctx, t, conn, map[string]any{"to": "ops@example.com", "subject": "untrusted " + word, "body": "x"})
	if err == nil || !strings.Contains(err.Error(), "certificate") {
		t.Errorf("untrusted certificate: %v", err)
	}
}

// TestRealSMTPRelay covers W60 (2) against Mailpit without TLS and sign-in.
func TestRealSMTPRelay(t *testing.T) {
	parts := realServer(t, "RUNNEL_TEST_SMTP_RELAY", 3, "host:port:api")
	conn := map[string]any{"host": parts[0], "port": parts[1], "tls": "none", "auth": "none", "from": "runnel@example.com", "timeout": "15s"}
	word := fmt.Sprintf("relay-%d", time.Now().UnixNano())
	if _, _, err := send(context.Background(), t, conn, map[string]any{"to": "ops@example.com", "subject": "Relay " + word, "body": "Hallo über das Relay\n"}); err != nil {
		t.Fatal(err)
	}
	m := received(t, parts[2], word)
	if !strings.Contains(m.Text, "Hallo über das Relay") {
		t.Errorf("text = %q", m.Text)
	}
}
