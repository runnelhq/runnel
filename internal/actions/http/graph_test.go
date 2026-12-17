package http

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/runnelhq/runnel/internal/connections"
)

// graphServer is a small Microsoft Graph with its sign-in (S94): the token request of the
// tenant contoso, the libraries of a site on two pages, and the users (401 for the token
// "old", 429 once for the path "busy").
type graphServer struct {
	srv    *httptest.Server
	tokens atomic.Int32
	mu     sync.Mutex
	auths  []string
	busy   atomic.Bool
	// evil records requests to the other host of a next page.
	evil atomic.Int32
}

func newGraph(t *testing.T) *graphServer {
	t.Helper()
	g := &graphServer{}
	other := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { g.evil.Add(1) }))
	t.Cleanup(other.Close)
	g.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/contoso.onmicrosoft.com/oauth2/v2.0/token" {
			if r.FormValue("client_secret") != "graph-secret" || r.FormValue("scope") != "http://"+r.Host+"/.default" {
				w.WriteHeader(http.StatusUnauthorized)
				_, _ = w.Write([]byte(`{"error":"invalid_client"}`))
				return
			}
			token := "old"
			if g.tokens.Add(1) > 1 {
				token = "new"
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"access_token": token, "expires_in": 3600})
			return
		}
		auth := r.Header.Get("Authorization")
		g.mu.Lock()
		g.auths = append(g.auths, auth)
		g.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		switch {
		case auth == "Bearer old":
			w.WriteHeader(http.StatusUnauthorized)
		case r.URL.Path == "/v1.0/busy" && !g.busy.Swap(true):
			w.Header().Set("Retry-After", "0")
			w.WriteHeader(http.StatusTooManyRequests)
		case r.URL.Path == "/v1.0/busy":
			_, _ = w.Write([]byte(`{"ok":true}`))
		case r.URL.Path == "/v1.0/sites/contoso.sharepoint.com:/sites/finance:/drives" && r.URL.Query().Get("$skiptoken") == "":
			_ = json.NewEncoder(w).Encode(map[string]any{"value": []any{map[string]any{"name": "Documents"}, map[string]any{"name": "Archive"}},
				"@odata.nextLink": "http://" + r.Host + "/v1.0/sites/contoso.sharepoint.com:/sites/finance:/drives?$skiptoken=2"})
		case r.URL.Path == "/v1.0/sites/contoso.sharepoint.com:/sites/finance:/drives":
			_ = json.NewEncoder(w).Encode(map[string]any{"value": []any{map[string]any{"name": "Reports"}}})
		case r.URL.Path == "/v1.0/users":
			_ = json.NewEncoder(w).Encode(map[string]any{"value": []any{"a"}, "@odata.nextLink": other.URL + "/v1.0/users?$skiptoken=2"})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(g.srv.Close)
	return g
}

// conn returns the fields of an m365 connection without a library, as for Graph requests.
func (g *graphServer) conn() map[string]any {
	return map[string]any{"type": connections.TypeM365, "tenant": "contoso.onmicrosoft.com", "clientId": "graph-app",
		"clientSecret": "graph-secret", "graphUrl": g.srv.URL + "/v1.0", "loginUrl": g.srv.URL}
}

func (g *graphServer) requests() []string {
	g.mu.Lock()
	defer g.mu.Unlock()
	return append([]string(nil), g.auths...)
}

// http.request with an m365 connection: a token of the application, addresses relative to
// graphUrl, all pages of @odata.nextLink on the host of Graph (S94).
func TestGraphRequest(t *testing.T) {
	g := newGraph(t)
	paginate := map[string]any{"style": "url", "items": "value", "next": "@odata.nextLink"}
	// The first token is refused (401): a new one is fetched once and kept.
	out, err := withConnection(t, g.conn(), map[string]any{"url": "sites/contoso.sharepoint.com:/sites/finance:/drives", "paginate": paginate})
	if err != nil || out["count"] != int64(3) || out["pages"] != int64(2) || g.tokens.Load() != 2 {
		t.Fatalf("%v %v, %d token requests", out, err, g.tokens.Load())
	}
	if got := g.requests(); strings.Join(got, ",") != "Bearer old,Bearer new,Bearer new" {
		t.Errorf("sign-ins %v", got)
	}
	// A leading slash is relative to graphUrl, too; 429 with Retry-After is asked again.
	out, err = withConnection(t, g.conn(), map[string]any{"url": "/busy"})
	if err != nil || out["status"] != int64(200) || g.tokens.Load() != 2 {
		t.Fatalf("%v %v", out, err)
	}
}

// The token of an m365 connection goes only to the host of Graph: full addresses are
// refused before any request, a next page on another host ends the action.
func TestGraphRequestRejections(t *testing.T) {
	g := newGraph(t)
	for _, url := range []string{g.srv.URL + "/v1.0/users", "https://evil.example.com/v1.0/users", "//evil.example.com/users", "https://graph.microsoft.com/beta/users"} {
		if _, err := withConnection(t, g.conn(), map[string]any{"url": url}); err == nil || !strings.Contains(err.Error(), "give a path relative to Microsoft Graph") {
			t.Errorf("%s: %v", url, err)
		}
	}
	if n := len(g.requests()); n != 0 || g.tokens.Load() != 0 {
		t.Fatalf("%d requests, %d tokens before any allowed address", n, g.tokens.Load())
	}
	_, err := withConnection(t, g.conn(), map[string]any{"url": "users", "paginate": map[string]any{"style": "url", "items": "value", "next": "@odata.nextLink"}})
	if err == nil || !strings.Contains(err.Error(), "the next page is on") || g.evil.Load() != 0 {
		t.Errorf("%v, %d requests to the other host", err, g.evil.Load())
	}
	bad := g.conn()
	bad["clientSecret"] = "wrong"
	if _, err := withConnection(t, bad, map[string]any{"url": "users"}); err == nil || !strings.Contains(err.Error(), "connection api: token request refused (status 401)") || strings.Contains(err.Error(), "wrong") {
		t.Errorf("wrong secret: %v", err)
	}
	insecure := g.conn()
	insecure["graphUrl"] = "http://graph.example.com/v1.0/"
	if _, err := withConnection(t, insecure, map[string]any{"url": "users"}); err == nil || !strings.Contains(err.Error(), `connection api: graphUrl: "http://graph.example.com/v1.0/" is not an address with https://`) {
		t.Errorf("graphUrl without https: %v", err)
	}
	other := g.conn()
	other["type"] = connections.TypeSMTP
	if _, err := withConnection(t, other, map[string]any{"url": "users"}); err == nil || !strings.Contains(err.Error(), "has type smtp, not http or m365") {
		t.Errorf("smtp: %v", err)
	}
}
