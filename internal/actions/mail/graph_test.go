package mail

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/mail"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/runnelhq/runnel/internal/action"
	"github.com/runnelhq/runnel/internal/connection"
	"github.com/runnelhq/runnel/internal/connections"
	"github.com/runnelhq/runnel/internal/paths"
)

// graphMail is a small Microsoft Graph that takes mails (S93): the mailbox in the path
// decides the answer.
type graphMail struct {
	srv   *httptest.Server
	mu    sync.Mutex
	mails map[string]string // mailbox → mail as MIME
	calls atomic.Int32      // requests to sendMail
	busy  atomic.Bool
}

func newGraphMail(t *testing.T) *graphMail {
	t.Helper()
	g := &graphMail{mails: map[string]string{}}
	g.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/contoso.onmicrosoft.com/oauth2/v2.0/token" {
			_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "tok", "expires_in": 3600})
			return
		}
		mailbox, ok := strings.CutPrefix(r.URL.Path, "/v1.0/users/")
		mailbox, ok2 := strings.CutSuffix(mailbox, "/sendMail")
		if !ok || !ok2 || r.Method != http.MethodPost || r.Header.Get("Authorization") != "Bearer tok" || r.Header.Get("Content-Type") != "text/plain" {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		g.calls.Add(1)
		body, _ := io.ReadAll(r.Body)
		switch mailbox {
		case "busy@contoso.com":
			if !g.busy.Swap(true) {
				w.Header().Set("Retry-After", "0")
				w.WriteHeader(http.StatusTooManyRequests)
				return
			}
		case "gateway@contoso.com":
			w.WriteHeader(http.StatusGatewayTimeout)
			return
		case "denied@contoso.com":
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(`{"error":{"code":"ErrorAccessDenied","message":"Access is denied."}}`))
			return
		case "slow@contoso.com":
			select {
			case <-r.Context().Done():
			case <-time.After(5 * time.Second):
			}
			return
		}
		data, err := base64.StdEncoding.DecodeString(string(body))
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		g.mu.Lock()
		g.mails[mailbox] = string(data)
		g.mu.Unlock()
		w.WriteHeader(http.StatusAccepted)
	}))
	t.Cleanup(g.srv.Close)
	return g
}

func (g *graphMail) conn(fields map[string]any) map[string]any {
	c := map[string]any{"tenant": "contoso.onmicrosoft.com", "clientId": "app", "clientSecret": "graph-secret",
		"graphUrl": g.srv.URL + "/v1.0/", "loginUrl": g.srv.URL + "/", "timeout": "300ms"}
	maps.Copy(c, fields)
	return c
}

// sendGraphMail runs mail.send with the m365 connection "m365".
func sendGraphMail(ctx context.Context, t *testing.T, conn, with map[string]any) (map[string]any, []string, error) {
	t.Helper()
	with["connection"] = "m365"
	a, err := newSend(with)
	if err != nil {
		return nil, nil, err
	}
	var logs []string
	ec := &action.ExecContext{
		Log: func(_ slog.Level, msg string) { logs = append(logs, msg) },
		Connection: func(_ context.Context, name string) (connection.Resolved, error) {
			return connection.Resolved{Name: name, Type: connections.TypeM365, With: conn}, nil
		},
	}
	res, err := a.Execute(ctx, ec)
	out, _ := res.Output.(map[string]any)
	return out, logs, err
}

func TestSendGraph(t *testing.T) {
	g := newGraphMail(t)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "report.csv"), []byte("id;name\r\n1;Ada\r\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	ctx := paths.WithBase(context.Background(), dir)
	out, logs, err := sendGraphMail(ctx, t, g.conn(map[string]any{"from": "Reports <reports@contoso.com>"}), map[string]any{
		"to": "ops@example.com", "cc": "team@example.com", "bcc": "audit@example.com",
		"subject": "Bericht", "body": "Hallo", "html": "<p>Hallo</p>", "attachments": []any{"report.csv"},
	})
	if err != nil {
		t.Fatal(err)
	}
	data := g.mails["reports@contoso.com"]
	if out["recipients"] != int64(3) || out["size"] != int64(len(data)) || logs[len(logs)-1] != "sent mail to 3 recipients" {
		t.Errorf("%v %v", out, logs)
	}
	msg, err := mail.ReadMessage(strings.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	// Graph takes the recipients from the headers, Bcc included.
	if msg.Header.Get("From") != `"Reports" <reports@contoso.com>` || msg.Header.Get("Bcc") != "<audit@example.com>" ||
		msg.Header.Get("Message-ID") != out["messageId"] {
		t.Errorf("headers %v", msg.Header)
	}
	if parts := readParts(t, msg); len(parts) != 2 || parts[1].filename != "report.csv" {
		t.Errorf("parts %+v", parts)
	}

	// The sender of the action wins; a refused mailbox names the reason of Graph.
	_, _, err = sendGraphMail(ctx, t, g.conn(map[string]any{"from": "reports@contoso.com"}), map[string]any{"from": "denied@contoso.com", "to": "ops@example.com", "subject": "x"})
	if err == nil || !strings.Contains(err.Error(), "status 403 (ErrorAccessDenied): Access is denied.") || strings.Contains(err.Error(), "may have been sent") {
		t.Errorf("denied: %v", err)
	}
}

func TestSendGraphRetries(t *testing.T) {
	g := newGraphMail(t)
	ctx := context.Background()
	with := func(from string) map[string]any {
		return map[string]any{"from": from, "to": "ops@example.com", "subject": "x"}
	}

	// 429: the mail was not taken, so it is sent again.
	if _, _, err := sendGraphMail(ctx, t, g.conn(nil), with("busy@contoso.com")); err != nil || g.calls.Load() != 2 || g.mails["busy@contoso.com"] == "" {
		t.Errorf("busy: %v, %d calls", err, g.calls.Load())
	}
	// 504 and a timeout: the mail may have been sent, so it is not sent again.
	g.calls.Store(0)
	_, _, err := sendGraphMail(ctx, t, g.conn(nil), with("gateway@contoso.com"))
	if err == nil || !strings.Contains(err.Error(), "status 504") || !strings.Contains(err.Error(), "the mail may have been sent") || g.calls.Load() != 1 {
		t.Errorf("gateway: %v, %d calls", err, g.calls.Load())
	}
	g.calls.Store(0)
	_, _, err = sendGraphMail(ctx, t, g.conn(nil), with("slow@contoso.com"))
	if err == nil || err.Error() != "connection m365: Microsoft Graph did not answer within 300ms; the mail may have been sent" || g.calls.Load() != 1 {
		t.Errorf("slow: %v, %d calls", err, g.calls.Load())
	}
	cctx, cancel := context.WithCancel(ctx)
	cancel()
	if _, _, err := sendGraphMail(cctx, t, g.conn(nil), with("ok@contoso.com")); !errors.Is(err, context.Canceled) {
		t.Errorf("cancelled: %v", err)
	}
}

func TestSendGraphRejections(t *testing.T) {
	g := newGraphMail(t)
	dir := t.TempDir()
	big := make([]byte, 2_300_000) // with Base64 in the mail more than 3 MB
	if err := os.WriteFile(filepath.Join(dir, "big.bin"), big, 0o600); err != nil {
		t.Fatal(err)
	}
	ctx := paths.WithBase(context.Background(), dir)
	for name, tc := range map[string]struct {
		conn, with map[string]any
		want       string
	}{
		"too large": {map[string]any{"from": "a@contoso.com"}, map[string]any{"to": "ops@example.com", "subject": "x", "attachments": []any{"big.bin"}},
			"attachments: with an m365 connection a mail can have at most 3 MB; use an smtp connection for larger mails"},
		"no sender": {nil, map[string]any{"to": "ops@example.com", "subject": "x"}, "the mail has no sender: set from in the action or in the connection"},
		"no tenant": {map[string]any{"tenant": ""}, map[string]any{"from": "a@contoso.com", "to": "ops@example.com", "subject": "x"}, "connection m365: tenant is empty"},
	} {
		t.Run(name, func(t *testing.T) {
			if _, _, err := sendGraphMail(ctx, t, g.conn(tc.conn), tc.with); err == nil || err.Error() != tc.want {
				t.Errorf("got %v, want %s", err, tc.want)
			}
		})
	}
	if g.calls.Load() != 0 {
		t.Errorf("%d mails sent", g.calls.Load())
	}
}
