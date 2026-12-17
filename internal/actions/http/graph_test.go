package http

import (
	"context"
	"encoding/json"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/runnelhq/runnel/internal/connection"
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
		case r.URL.Path == "/v1.0/sites/contoso.sharepoint.com:/sites/finance:":
			_ = json.NewEncoder(w).Encode(map[string]any{"id": "contoso.sharepoint.com,1,2"})
		case r.URL.Path == "/v1.0/sites/contoso.sharepoint.com,1,2/drives":
			_ = json.NewEncoder(w).Encode(map[string]any{"value": []any{map[string]any{"id": "b!doc", "name": "Documents"}, map[string]any{"id": "b!arc", "name": "Archive"}}})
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

// connection.site and connection.drive of an m365 connection (S95): addresses relative to
// Graph; only a library by name needs requests.
func TestGraphConnectionValues(t *testing.T) {
	g := newGraph(t)
	values := func(fields map[string]any, used ...string) (map[string]any, error) {
		with := g.conn()
		delete(with, "type")
		maps.Copy(with, fields)
		uses := func(n string) bool { return slices.Contains(used, n) }
		return connectionValues(context.Background(), connection.Resolved{Name: "sp", Type: connections.TypeM365, With: with}, uses)
	}
	site := map[string]any{"site": "https://contoso.sharepoint.com/sites/finance/Shared%20Documents/Forms/AllItems.aspx"}
	for _, c := range []struct {
		fields map[string]any
		used   []string
		want   map[string]any
	}{
		{site, []string{"site"}, map[string]any{"site": "sites/contoso.sharepoint.com:/sites/finance:"}},
		{site, []string{"drive"}, map[string]any{"site": "sites/contoso.sharepoint.com:/sites/finance:", "drive": "sites/contoso.sharepoint.com:/sites/finance:/drive"}},
		{map[string]any{"site": "contoso.sharepoint.com/sites/finance", "library": "archive"}, []string{"drive"}, map[string]any{"site": "sites/contoso.sharepoint.com:/sites/finance:", "drive": "drives/b%21arc"}},
		{map[string]any{"user": "a b@contoso.com"}, []string{"drive"}, map[string]any{"drive": "users/a%20b@contoso.com/drive"}},
		{map[string]any{"user": "a@contoso.com"}, nil, map[string]any{}},
	} {
		got, err := values(c.fields, c.used...)
		if err != nil || !maps.Equal(got, c.want) {
			t.Errorf("%v %v: %v %v, want %v", c.fields, c.used, got, err, c.want)
		}
	}
	// Only the library by name signs in: the first token is refused once (401), then renewed.
	if n := g.tokens.Load(); n != 2 {
		t.Errorf("%d token requests, want 2", n)
	}
	for _, c := range []struct {
		fields map[string]any
		used   string
		want   string
	}{
		{map[string]any{"user": "a@contoso.com"}, "site", "connection.site: connection sp has no site"},
		{nil, "drive", "connection.drive: connection sp has neither site nor user"},
		{map[string]any{"site": "contoso.sharepoint.com/sites/finance", "library": "Reports"}, "drive", `connection.drive: connection sp: site "contoso.sharepoint.com/sites/finance" has no document library "Reports"; there are: Archive, Documents`},
		{map[string]any{"site": "contoso.sharepoint.com/sites/finance", "user": "a@contoso.com"}, "drive", "connection.drive: connection sp has both site and user"},
	} {
		if _, err := values(c.fields, c.used); err == nil || err.Error() != c.want {
			t.Errorf("%v: %v, want %q", c.fields, err, c.want)
		}
	}
	if _, err := connectionValues(context.Background(), connection.Resolved{Name: "api", Type: connections.TypeHTTP}, func(string) bool { return true }); err == nil || !strings.Contains(err.Error(), "need a connection of type m365; api has type http") {
		t.Errorf("http: %v", err)
	}
}
