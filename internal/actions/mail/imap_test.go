package mail

import (
	"bufio"
	"context"
	"crypto/tls"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/emersion/go-imap/v2/imapclient"

	"github.com/runnelhq/runnel/internal/connection"
	"github.com/runnelhq/runnel/internal/connections"
)

// checkIMAP runs the test of an imap connection with these fields.
func checkIMAP(ctx context.Context, conn map[string]any) (string, error) {
	return CheckIMAP(ctx, connection.Resolved{Name: "invoices", Type: connections.TypeIMAP, With: conn})
}

func TestIMAPSignIn(t *testing.T) {
	srv := startIMAP(t, "starttls")
	srv.add(t, "INBOX", "Subject: Hello\n\nx\n", time.Now())
	msg, err := checkIMAP(context.Background(), srv.with("starttls"))
	if err != nil || msg != "signed in to 127.0.0.1:"+srv.port+" as invoices@example.com (starttls), the inbox has 1 mail" {
		t.Errorf("%q %v", msg, err)
	}
	_, err = checkIMAP(context.Background(), srv.with("starttls", "password", "wrong-pw"))
	if err == nil || !strings.Contains(err.Error(), "connection invoices: sign-in as invoices@example.com failed: wrong user or password") || strings.Contains(err.Error(), "wrong-pw") {
		t.Errorf("%v", err)
	}
	// A server with a certificate of its own: the message names the fingerprint to set.
	old := rootCAs
	rootCAs = nil
	defer func() { rootCAs = old }()
	_, err = checkIMAP(context.Background(), srv.with("starttls"))
	if err == nil || !strings.Contains(err.Error(), "is not trusted") {
		t.Fatalf("%v", err)
	}
	_, after, _ := strings.Cut(err.Error(), "SHA256 fingerprint is ")
	pin, _, _ := strings.Cut(after, ",")
	if _, err := checkIMAP(context.Background(), srv.with("starttls", "fingerprint", pin)); err != nil {
		t.Errorf("pinned: %v", err)
	}
	if _, err := checkIMAP(context.Background(), srv.with("starttls", "fingerprint", strings.Repeat("ab", 32))); err == nil || !strings.Contains(err.Error(), "does not match fingerprint") {
		t.Errorf("%v", err)
	}
}

func TestIMAPRefusals(t *testing.T) {
	caps := "* CAPABILITY IMAP4rev1 LOGINDISABLED\n{tag} OK done"
	for name, c := range map[string]struct {
		greeting, tls, want string
		answers             map[string]string
	}{
		"no STARTTLS":              {"* OK hi", "starttls", "the server does not offer STARTTLS", map[string]string{"STARTTLS": "{tag} BAD no"}},
		"signed in without asking": {"* PREAUTH hi", "none", "signs in every client", map[string]string{"CAPABILITY": caps}},
		"no password allowed":      {"* OK hi", "none", "does not offer a sign-in with user and password", map[string]string{"CAPABILITY": caps}},
		"no IMAP server":           {"220 mail.example.com ESMTP", "none", "cannot read the answer of the server", nil},
		"closes":                   {"* BYE too many connections", "none", "too many connections", nil},
	} {
		t.Run(name, func(t *testing.T) {
			port, seen := scriptedIMAP(t, c.greeting, c.answers)
			conn := map[string]any{"host": "127.0.0.1", "port": port, "tls": c.tls, "user": "u", "password": "secret-pw", "timeout": "2s"}
			_, err := checkIMAP(context.Background(), conn)
			if err == nil || !strings.HasPrefix(err.Error(), "connection invoices: ") || !strings.Contains(err.Error(), c.want) {
				t.Errorf("%v", err)
			}
			if strings.Contains(seen(), "secret-pw") || strings.Contains(seen(), "LOGIN") || strings.Contains(seen(), "AUTH") {
				t.Errorf("the password was sent:\n%s", seen())
			}
		})
	}
}

// A server may send texts of any length; without a limit they would fill the memory.
func TestIMAPAnswerTooLarge(t *testing.T) {
	port, _ := scriptedIMAP(t, "* OK hi", map[string]string{"CAPABILITY": "* CAPABILITY IMAP4rev1" + strings.Repeat(" X", signInBudget) + "\n{tag} OK done"})
	conn := map[string]any{"host": "127.0.0.1", "port": port, "tls": "none", "user": "u", "password": "p"}
	if _, err := checkIMAP(context.Background(), conn); err == nil || err.Error() != "connection invoices: an answer of the server is larger than 1 MB" {
		t.Errorf("%.300v", err)
	}
}

// Someone in between who says that the client is signed in must not get it to go on.
func TestIMAPPreauthBeforeSTARTTLS(t *testing.T) {
	config := certificate(t)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Close() }()
	after := make(chan string, 1)
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer func() { _ = conn.Close() }()
		_, _ = io.WriteString(conn, "* PREAUTH hi\r\n")
		// The library may ask for the capabilities before it starts TLS.
		r := bufio.NewReader(conn)
		for cmd := ""; cmd != "STARTTLS"; {
			line, err := r.ReadString('\n')
			if err != nil {
				after <- "no STARTTLS"
				return
			}
			var tag string
			tag, cmd, _ = strings.Cut(strings.TrimSpace(line), " ")
			_, _ = io.WriteString(conn, tag+" OK go\r\n")
		}
		rest, _ := io.ReadAll(tls.Server(conn, config))
		after <- string(rest)
	}()
	_, port, _ := net.SplitHostPort(ln.Addr().String())
	conn := map[string]any{"host": "127.0.0.1", "port": port, "tls": "starttls", "user": "u", "password": "secret-pw"}
	if _, err := checkIMAP(context.Background(), conn); err == nil || !strings.Contains(err.Error(), "PREAUTH") {
		t.Errorf("%v", err)
	}
	// The library may still ask for the capabilities, but there is no sign-in.
	if sent := <-after; strings.Contains(sent, "LOGIN") || strings.Contains(sent, "AUTHENTICATE") || strings.Contains(sent, "EXAMINE") {
		t.Errorf("sent after TLS: %q", sent)
	}
}

func TestIMAPOAuth(t *testing.T) {
	calls := 0
	tokens := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls++
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprint(w, `{"access_token":"token-1","token_type":"Bearer","expires_in":3600}`)
	}))
	defer tokens.Close()
	answers := map[string]string{
		"CAPABILITY": "* CAPABILITY IMAP4rev1 SASL-IR AUTH=XOAUTH2\n{tag} OK done", "AUTHENTICATE": "{tag} OK done", "LOGOUT": "* BYE\n{tag} OK done",
		"EXAMINE": "* 0 EXISTS\n{tag} OK done",
	}
	port, seen := scriptedIMAP(t, "* OK hi", answers)
	conn := map[string]any{"host": "127.0.0.1", "port": port, "tls": "none", "auth": "oauth2", "user": "box@example.com",
		"clientId": "id", "clientSecret": "s3cret", "tokenUrl": tokens.URL}
	if _, err := checkIMAP(context.Background(), conn); err != nil {
		t.Fatal(err)
	}
	want := "AUTHENTICATE XOAUTH2 " + base64.StdEncoding.EncodeToString([]byte("user=box@example.com\x01auth=Bearer token-1\x01\x01"))
	if !strings.Contains(seen(), want) {
		t.Errorf("%s", seen())
	}
	// A refused token is dropped, and neither the token nor the secret is in the message.
	answers["AUTHENTICATE"] = "{tag} NO AUTHENTICATE failed."
	port, _ = scriptedIMAP(t, "* OK hi", answers)
	conn["port"] = port
	_, err := checkIMAP(context.Background(), conn)
	if err == nil || !strings.Contains(err.Error(), "the server refused the token (it says: AUTHENTICATE failed.)") || strings.Contains(err.Error(), "token-1") {
		t.Errorf("%v", err)
	}
	_, _ = checkIMAP(context.Background(), conn)
	if calls != 2 {
		t.Errorf("%d token requests", calls)
	}
}

func TestIMAPTimeouts(t *testing.T) {
	port, _ := scriptedIMAP(t, "* OK hi", map[string]string{"CAPABILITY": "* CAPABILITY IMAP4rev1\n{tag} OK done", "LOGIN": "{tag} OK done", "EXAMINE": "* 1 EXISTS"})
	silent, _ := scriptedIMAP(t, "* OK hi", map[string]string{"CAPABILITY": "* OK wait"}) // never what it offers
	conn := func(port, timeout string) map[string]any {
		return map[string]any{"host": "127.0.0.1", "port": port, "tls": "none", "user": "u", "password": "p", "timeout": timeout}
	}
	_, err := checkIMAP(context.Background(), conn(silent, "100ms"))
	if err == nil || err.Error() != "connection invoices: no answer from 127.0.0.1:"+silent+" within 100ms" {
		t.Errorf("%v", err)
	}
	for _, p := range []string{port, silent} {
		ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
		if _, err = checkIMAP(ctx, conn(p, "10s")); !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("a cancelled run: %v", err)
		}
		cancel()
	}
	// A closed port.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	_, closed, _ := net.SplitHostPort(ln.Addr().String())
	_ = ln.Close()
	if _, err = checkIMAP(context.Background(), conn(closed, "10s")); err == nil || !strings.HasPrefix(err.Error(), "connection invoices: ") {
		t.Errorf("%v", err)
	}
}

func TestIMAPConfig(t *testing.T) {
	ok := connections.IMAP{Host: "imap.example.com", User: "u", Password: "p"}
	for mode, addr := range map[string]string{"": "imap.example.com:993", "tls": "imap.example.com:993", "starttls": "imap.example.com:143"} {
		c := ok
		c.TLS = mode
		if s, err := newIMAPServer("x", c); err != nil || s.addr != addr {
			t.Errorf("%s: %v %v", mode, s, err)
		}
	}
	for want, change := range map[string]func(*connections.IMAP){
		"password would be sent unencrypted": func(c *connections.IMAP) { c.TLS = "none" },
		"needs user and password":            func(c *connections.IMAP) { c.Password = "" },
		"invalid tls":                        func(c *connections.IMAP) { c.TLS = "ssl" },
		"invalid auth":                       func(c *connections.IMAP) { c.Auth = "none" },
		"port \"0\"":                         func(c *connections.IMAP) { c.Port = "0" },
		"timeout":                            func(c *connections.IMAP) { c.Timeout = "x" },
		"fingerprint":                        func(c *connections.IMAP) { c.Fingerprint = "zz" },
		"auth oauth2 needs clientId":         func(c *connections.IMAP) { c.Auth = "oauth2" },
		"the token would be sent unencrypted": func(c *connections.IMAP) {
			c.Auth, c.TLS, c.ClientID, c.ClientSecret, c.Tenant = "oauth2", "none", "i", "s", "t"
		},
	} {
		c := ok
		change(&c)
		if _, err := newIMAPServer("x", c); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", want, err)
		}
	}
}

func TestHeaderText(t *testing.T) {
	for in, want := range map[string]string{
		"a\r\n b\x00\x1b[31m":     "a  b[31m",
		"M\xe4rz":                 "März",
		"invoice\u202Efdp.exe":    "invoicefdp.exe",
		strings.Repeat("ä", 5000): strings.Repeat("ä", maxHeaderText),
	} {
		if got := headerText(in); got != want {
			t.Errorf("%.40q: %.40q", in, got)
		}
	}
}

// A server that refuses with a reason and closes the connection at once: the reason counts,
// not the end of the connection.
func TestIMAPGreetingReason(t *testing.T) {
	port, _ := scriptedIMAP(t, "* BYE too many connections", nil)
	conn, err := net.Dial("tcp", "127.0.0.1:"+port)
	if err != nil {
		t.Fatal(err)
	}
	c := imapclient.New(conn, nil)
	defer func() { _ = c.Close() }()
	<-c.Closed()
	other := 0
	for range 100 {
		if err := c.WaitGreeting(); !strings.Contains(err.Error(), "too many") {
			other++
		}
		if err := waitGreeting(c.WaitGreeting); err == nil || !strings.Contains(err.Error(), "too many connections") {
			t.Fatalf("%v", err)
		}
	}
	t.Logf("the library named another reason %d times of 100", other)
}
