package httpapi

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/runnelhq/runnel/internal/connection"
	"github.com/runnelhq/runnel/internal/connections"
)

func TestRetryAfterParse(t *testing.T) {
	now := time.Date(2026, 11, 23, 12, 0, 0, 0, time.UTC)
	for value, want := range map[string]time.Duration{"0": 0, " 12 ": 12 * time.Second, "Mon, 23 Nov 2026 12:00:30 GMT": 30 * time.Second, "Mon, 23 Nov 2026 11:00:00 GMT": 0} {
		if got, ok := retryAfter(value, now); !ok || got != want {
			t.Errorf("%q: %s %v, want %s", value, got, ok, want)
		}
	}
	for _, value := range []string{"", "-1", "soon", "1.5"} {
		if _, ok := retryAfter(value, now); ok {
			t.Errorf("%q accepted", value)
		}
	}
}

func TestHeaders(t *testing.T) {
	h := Answer{Header: http.Header{"Set-Cookie": {"a=1", "b=2"}, "Content-Type": {"text/plain"}}}.Headers()
	if h["set-cookie"] != "a=1, b=2" || h["content-type"] != "text/plain" {
		t.Errorf("headers %v", h)
	}
}

// The body is encoded once and sent again in full with every repeat; Logf is optional.
func TestFetchRepeatsBody(t *testing.T) {
	var got []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		got = append(got, r.Header.Get("Content-Type")+" "+string(data))
		if len(got) == 1 {
			w.Header().Set("Retry-After", "0")
			w.WriteHeader(http.StatusTooManyRequests)
		}
	}))
	defer srv.Close()
	body, err := EncodeBody(map[string]any{"id": int64(7)})
	if err != nil {
		t.Fatal(err)
	}
	u, err := (*API)(nil).Address(srv.URL, map[string]string{"q": "a b"})
	if err != nil {
		t.Fatal(err)
	}
	c := Call{Method: http.MethodPost, Body: body, Timeout: time.Minute, MaxSize: DefaultMaxSize}
	ans, err := c.Fetch(context.Background(), u)
	if err != nil || ans.Status != http.StatusOK || u.RawQuery != "q=a+b" {
		t.Fatalf("%+v %v %s", ans, err, u)
	}
	want := `application/json {"id":7}`
	if len(got) != 2 || got[0] != want || got[1] != want {
		t.Errorf("bodies %q", got)
	}
}

// Save gets successful answers only; its error fails the request.
func TestFetchSave(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/missing" {
			w.WriteHeader(http.StatusNotFound)
		}
		_, _ = w.Write([]byte("data"))
	}))
	defer srv.Close()
	var saved string
	var fail error
	c := Call{Method: http.MethodGet, Timeout: time.Minute, MaxSize: DefaultMaxSize, Save: func(body io.Reader) error {
		data, err := io.ReadAll(body)
		saved = string(data)
		return errors.Join(err, fail)
	}}
	fetch := func(path string) (Answer, error) {
		u, err := ParseURL(srv.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		return c.Fetch(context.Background(), u)
	}
	if ans, err := fetch("/missing"); err != nil || ans.Saved || saved != "" || string(ans.Data) != "data" {
		t.Errorf("%+v %v, saved %q", ans, err, saved)
	}
	if ans, err := fetch("/file"); err != nil || !ans.Saved || saved != "data" || ans.Data != nil {
		t.Errorf("%+v %v, saved %q", ans, err, saved)
	}
	fail = errors.New("disk full")
	if _, err := fetch("/file"); !errors.Is(err, fail) || !strings.HasPrefix(err.Error(), "GET "+srv.URL+"/file: ") {
		t.Errorf("error %v", err)
	}
}

// Check sends GET to the base address with the sign-in (test of the editor, S39c1).
func TestCheck(t *testing.T) {
	var auth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if auth = r.Header.Get("Authorization"); auth == "Bearer old" {
			w.WriteHeader(http.StatusUnauthorized)
		}
	}))
	defer srv.Close()
	res := func(conn map[string]any) (string, error) {
		return Check(context.Background(), connection.Resolved{Name: "api", Type: connections.TypeHTTP, With: conn})
	}
	msg, err := res(map[string]any{"baseUrl": srv.URL + "/v1", "auth": "bearer", "token": "tok"})
	if err != nil || msg != "GET "+srv.URL+"/v1/ answered 200 OK" || auth != "Bearer tok" {
		t.Fatalf("%q %v", msg, err)
	}
	if _, err := res(map[string]any{"baseUrl": srv.URL, "auth": "bearer", "token": "old"}); err == nil || !strings.Contains(err.Error(), "the API refused the sign-in (401 Unauthorized)") {
		t.Errorf("error %v", err)
	}
	if _, err := res(map[string]any{"baseUrl": "http://api.example.com", "auth": "basic", "user": "u"}); err == nil || !strings.Contains(err.Error(), "unencrypted") {
		t.Errorf("error %v", err)
	}
}
