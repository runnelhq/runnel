package msgraph

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestSitePath(t *testing.T) {
	cases := map[string]string{
		"contoso.sharepoint.com/sites/finance":                                                        "sites/contoso.sharepoint.com:/sites/finance:",
		"https://Contoso.SharePoint.com/sites/finance/":                                               "sites/contoso.sharepoint.com:/sites/finance:",
		"https://contoso.sharepoint.com/sites/Finanzen%20Nord/Shared%20Documents/Forms/AllItems.aspx": "sites/contoso.sharepoint.com:/sites/Finanzen%20Nord:",
		"contoso.sharepoint.com/teams/sales":                                                          "sites/contoso.sharepoint.com:/teams/sales:",
		"contoso.sharepoint.com":                                                                      "sites/contoso.sharepoint.com",
	}
	for in, want := range cases {
		if got, err := SitePath(in); err != nil || got != want {
			t.Errorf("%q: %q %v, want %q", in, got, err, want)
		}
	}
	for _, in := range []string{"", "contoso.sharepoint.com/Shared Documents", "https://user@contoso.sharepoint.com/sites/a", "contoso.sharepoint.com:8443/sites/a"} {
		if got, err := SitePath(in); err == nil {
			t.Errorf("%q: %q accepted", in, got)
		}
	}
}

func TestRetryAfter(t *testing.T) {
	cases := []struct {
		header string
		try    int
		want   time.Duration
	}{
		{"", 0, time.Second},
		{"", 2, 4 * time.Second},
		{"7", 0, 7 * time.Second},
		{"3600", 0, time.Minute},
		{"soon", 1, 2 * time.Second},
	}
	for _, c := range cases {
		if got := retryAfter(c.header, c.try); got != c.want {
			t.Errorf("%q %d: %v, want %v", c.header, c.try, got, c.want)
		}
	}
}

func TestErrorIs(t *testing.T) {
	if !errors.Is(&Error{Status: 404}, fs.ErrNotExist) || !errors.Is(&Error{Status: 403}, fs.ErrPermission) || errors.Is(&Error{Status: 409}, fs.ErrNotExist) {
		t.Error("wrong mapping")
	}
	e := &Error{Status: 409, Code: "nameAlreadyExists", Message: "first line\nsecond"}
	if e.Error() != "Microsoft Graph answered with status 409 (nameAlreadyExists): first line\nsecond" {
		t.Errorf("%q", e.Error())
	}
}

// newTest returns a client of a test server that hands out tokens and answers with fn.
func newTest(t *testing.T, fn http.HandlerFunc) (*Client, *httptest.Server) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/oauth2/v2.0/token") {
			w.Header().Set("Content-Type", "application/json")
			_, _ = fmt.Fprint(w, `{"access_token":"tok","expires_in":3600}`)
			return
		}
		fn(w, r)
	}))
	t.Cleanup(srv.Close)
	c, err := New(Config{Tenant: "t-" + t.Name(), ClientID: "app", ClientSecret: "s", GraphURL: srv.URL + "/v1.0", LoginURL: srv.URL})
	if err != nil {
		t.Fatal(err)
	}
	c.wait = func(context.Context, time.Duration) error { return nil }
	return c, srv
}

// The token goes only to the host of Graph; addresses Graph hands out are called without
// it, and only with https or to this computer.
func TestTokenOnlyToGraph(t *testing.T) {
	var auth atomic.Value
	c, srv := newTest(t, func(w http.ResponseWriter, r *http.Request) {
		auth.Store(r.Header.Get("Authorization"))
		_, _ = w.Write([]byte(`{}`))
	})
	ctx := context.Background()
	if err := c.JSON(ctx, Request{Method: http.MethodGet, Path: "me"}, nil); err != nil || auth.Load() != "Bearer tok" {
		t.Errorf("%v %v", err, auth.Load())
	}
	if err := c.JSON(ctx, Request{Method: http.MethodGet, URL: srv.URL + "/v1.0/next?page=2"}, nil); err != nil || auth.Load() != "Bearer tok" {
		t.Errorf("next page: %v %v", err, auth.Load())
	}
	if err := c.JSON(ctx, Request{Method: http.MethodPut, URL: srv.URL + "/upload/1", NoAuth: true}, nil); err != nil || auth.Load() != "" {
		t.Errorf("upload session: %v %q", err, auth.Load())
	}
	other := strings.Replace(srv.URL, "127.0.0.1", "localhost", 1) + "/v1.0/next"
	for _, r := range []Request{
		{Method: http.MethodGet, URL: other},
		{Method: http.MethodGet, URL: "http://example.com/download", NoAuth: true},
		{Method: http.MethodGet, Path: "/etc"},
		{Method: http.MethodGet, Path: "https://example.com/x"},
	} {
		if err := c.JSON(ctx, r, nil); err == nil {
			t.Errorf("%+v accepted", r)
		}
	}
}

// Graph asking to slow down is waited for at most three times; other errors are not
// repeated and keep the reason Graph names.
func TestRetries(t *testing.T) {
	var calls atomic.Int32
	c, _ := newTest(t, func(w http.ResponseWriter, r *http.Request) {
		n := calls.Add(1)
		switch r.URL.Path {
		case "/v1.0/busy":
			w.Header().Set("Retry-After", "1")
			w.WriteHeader(http.StatusServiceUnavailable)
		case "/v1.0/later":
			if n < 3 {
				w.WriteHeader(http.StatusTooManyRequests)
				return
			}
			_, _ = w.Write([]byte(`{"id":"x"}`))
		default:
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":{"code":"invalidRequest","message":"Bad name.\nmore"}}`))
		}
	})
	ctx := context.Background()
	var out struct{ ID string }
	if err := c.JSON(ctx, Request{Method: http.MethodGet, Path: "later"}, &out); err != nil || out.ID != "x" || calls.Load() != 3 {
		t.Errorf("%v %v %d", err, out, calls.Load())
	}
	calls.Store(0)
	err := c.JSON(ctx, Request{Method: http.MethodGet, Path: "busy"}, nil)
	if ge, ok := errors.AsType[*Error](err); !ok || ge.Status != 503 || calls.Load() != 4 {
		t.Errorf("%v %d", err, calls.Load())
	}
	calls.Store(0)
	err = c.JSON(ctx, Request{Method: http.MethodGet, Path: "bad"}, nil)
	if err == nil || err.Error() != "Microsoft Graph answered with status 400 (invalidRequest): Bad name." || calls.Load() != 1 {
		t.Errorf("%v %d", err, calls.Load())
	}
}

func TestNewChecks(t *testing.T) {
	for _, c := range []Config{
		{ClientID: "a", ClientSecret: "s"},
		{Tenant: "t", ClientSecret: "s"},
		{Tenant: "t", ClientID: "a"},
		{Tenant: "t", ClientID: "a", ClientSecret: "s", LoginURL: "ftp://login"},
		{Tenant: "t", ClientID: "a", ClientSecret: "s", GraphURL: "https://graph?x=1"},
	} {
		if _, err := New(c); err == nil {
			t.Errorf("%+v accepted", c)
		}
	}
}
