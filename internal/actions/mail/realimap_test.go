package mail

import (
	"context"
	"strings"
	"testing"
)

// TestRealIMAP signs in to Dovecot, as the server of the other tests comes from the
// library itself. The CI starts it as a container on Linux (see realserver_test.go).
// Locally:
//
//	RUNNEL_TEST_IMAP=host:port with STARTTLS:port with TLS:user:password
func TestRealIMAP(t *testing.T) {
	conn := realIMAP(t)
	for _, mode := range []string{"tls", "starttls"} {
		if msg, err := checkIMAP(context.Background(), conn(mode)); err != nil || !strings.Contains(msg, "("+mode+"), the inbox has ") {
			t.Fatalf("%s: %q %v", mode, msg, err)
		}
		wrong := conn(mode)
		wrong["password"] = "wrong-pw"
		if _, err := checkIMAP(context.Background(), wrong); err == nil || !strings.Contains(err.Error(), "wrong user or password") {
			t.Errorf("%s with a wrong password: %v", mode, err)
		}
	}
}

// realIMAP returns the fields of a connection to the server, by tls. The certificate of the
// server is self-signed; its fingerprint comes from the message, as for a user.
func realIMAP(t *testing.T) func(mode string) map[string]any {
	t.Helper()
	v := realServer(t, "RUNNEL_TEST_IMAP", 5, "host:port:port:user:password")
	conn := func(mode, pin string) map[string]any {
		port := v[1]
		if mode == "tls" {
			port = v[2]
		}
		return map[string]any{"host": v[0], "port": port, "tls": mode, "user": v[3], "password": v[4], "fingerprint": pin, "timeout": "20s"}
	}
	_, err := checkIMAP(context.Background(), conn("tls", ""))
	if err == nil || !strings.Contains(err.Error(), "is not trusted") {
		t.Fatalf("a self-signed certificate: %v", err)
	}
	_, after, _ := strings.Cut(err.Error(), "SHA256 fingerprint is ")
	pin, _, _ := strings.Cut(after, ",")
	return func(mode string) map[string]any { return conn(mode, pin) }
}
