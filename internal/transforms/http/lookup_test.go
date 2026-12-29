package http

import (
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/runnelhq/runnel/internal/record"
	"github.com/runnelhq/runnel/internal/transform"
	"github.com/runnelhq/runnel/internal/transforms/transformtest"
)

// lookupWith is a configuration of http.lookup without waits; more overrides it.
func lookupWith(srv *api, more map[string]any) map[string]any {
	with := map[string]any{"url": srv.URL + "/customers/{{ record.id }}", "maxRequestsPerSecond": 0,
		"retry":  map[string]any{"backoff": "1ms"},
		"return": []any{map[string]any{"from": "name"}}}
	maps.Copy(with, more)
	return with
}

func ids(values ...any) []record.Record {
	var out []record.Record
	for _, v := range values {
		out = append(out, record.New(record.Field{Name: "id", Value: v}))
	}
	return out
}

func lookUp(t *testing.T, srv *api, more map[string]any, in ...record.Record) (string, []transformtest.Logged, error) {
	t.Helper()
	out, logs, err := transformtest.Run(context.Background(), transformtest.New(t, lookupDefinition, lookupWith(srv, more)), in...)
	return text(out), logs, err
}

func answerWith(status int, body string) func(int, http.ResponseWriter, *http.Request) {
	return func(_ int, w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	}
}

func TestLookupConfig(t *testing.T) {
	ret := []any{map[string]any{"from": "name"}}
	for _, c := range []struct {
		with map[string]any
		want string
	}{
		{map[string]any{"return": ret}, `missing required field "url"`},
		{map[string]any{"url": "https://h/x"}, `missing required field "return"`},
		{map[string]any{"url": "https://h/x", "return": []any{}}, "at least one value"},
		{map[string]any{"url": "https://{{ record.host }}/x", "return": ret}, "and the host"},
		{map[string]any{"url": "https://h{{ record.host }}/x", "return": ret}, "and the host"},
		{map[string]any{"url": "{{ record.url }}", "return": ret}, "and the host"},
		{map[string]any{"url": "ftp://h/{{ record.x }}", "return": ret}, "is not an address"},
		{map[string]any{"url": "https://h/{{ record. }}", "return": ret}, "unexpected end"},
		{map[string]any{"url": "https://h/x", "return": ret, "method": "DELETE"}, `invalid method "DELETE"`},
		{map[string]any{"url": "https://h/x", "return": ret, "body": "x"}, "body needs method: POST"},
		{map[string]any{"url": "https://h/x", "return": ret, "headers": map[string]any{"X Y": "1"}}, "not a valid name"},
		{map[string]any{"url": "https://h/x", "return": ret, "notFound": "skip"}, "notFound"},
		{map[string]any{"url": "https://h/x", "return": ret, "multiple": "last"}, "multiple"},
		{map[string]any{"url": "https://h/x", "return": ret, "cache": -1}, "cache must be at least 0"},
		{map[string]any{"url": "https://h/x", "return": ret, "maxConcurrentRequests": 65}, "between 1 and 64"},
		{map[string]any{"url": "https://h/x", "return": ret, "maxRequestsPerSecond": -1}, "at least 0"},
		{map[string]any{"url": "https://h/x", "return": ret, "retry": map[string]any{"attempts": 0}}, "attempts must be at least 1"},
		{map[string]any{"url": "https://h/x", "return": ret, "retry": map[string]any{"backoff": "soon"}}, "backoff"},
		{map[string]any{"url": "https://h/x", "return": ret, "retry": map[string]any{"strategy": "random"}}, "strategy"},
		{map[string]any{"url": "https://h/x", "return": []any{map[string]any{"from": "a.x"}, map[string]any{"from": "b.x"}}}, "set twice"},
		{map[string]any{"url": "https://h/x", "return": []any{map[string]any{"from": "n", "type": "int", "default": "x"}}}, "default"},
	} {
		if _, err := newLookup(c.with); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%v: %v, want %q", c.with, err, c.want)
		}
	}
	transformtest.New(t, lookupDefinition, map[string]any{"url": "${API}/x/{{ record.id }}", "return": ret, "timeout": "${T}", "maxSize": "${S}",
		"cache": "${C}", "maxConcurrentRequests": "${N}", "maxRequestsPerSecond": "${R}", "retry": map[string]any{"attempts": "${A}", "backoff": "${B}"}})
}

func TestLookupValues(t *testing.T) {
	srv := newAPI(t, answerWith(200, `{"data": [{"name": "Acme", "address": {"city": "Ulm"}, "limit": 1234567890123.45, "since": "19.11.2026", "note": null}]}`))
	got, logs, err := lookUp(t, srv, map[string]any{"records": "data",
		"query":   map[string]any{"lang": "de & en", "key": "{{ record.id }}"},
		"headers": map[string]any{"X-Id": "{{ record.id }}"},
		"return": []any{map[string]any{"from": "name", "as": "customer"}, map[string]any{"from": "address.city"},
			map[string]any{"from": "limit", "type": "decimal"}, map[string]any{"from": "since", "type": "date", "format": "dd.MM.yyyy"},
			map[string]any{"from": "note", "default": "-"}, map[string]any{"from": "missing", "default": 1}}}, ids(7)...)
	if err != nil || got != "id=7,customer=Acme,city=Ulm,limit=1234567890123.45,since=2026-11-19,note=-,missing=1" {
		t.Fatalf("%s %v", got, err)
	}
	if srv.requests() != "/customers/7?key=7&lang=de+%26+en" {
		t.Errorf("requests %s", srv.requests())
	}
	var all []string
	for _, l := range logs {
		all = append(all, l.Msg)
	}
	log := strings.Join(all, "\n")
	if want := "looked up 1 record with GET " + srv.URL + "/customers/{{ record.id }}: 1 found, 1 request\n"; !strings.Contains(log, want) {
		t.Errorf("log %s", log)
	}
	if !strings.Contains(log, `no match has a value at "missing"`) || strings.Contains(log, `at "note"`) {
		t.Errorf("log %s", log)
	}
}

func TestLookupPost(t *testing.T) {
	var got string
	srv := newAPI(t, func(_ int, w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		got = r.Method + " " + r.Header.Get("Content-Type") + " " + string(b)
		_, _ = io.WriteString(w, `[{"name": "A"}]`)
	})
	out, _, err := lookUp(t, srv, map[string]any{"method": "POST", "url": srv.URL + "/search",
		"body": map[string]any{"filter": []any{map[string]any{"id": "{{ record.id }}"}}, "size": 1}}, ids(`a"b`)...)
	if err != nil || out != `id=a"b,name=A` || got != `POST application/json {"filter":[{"id":"a\"b"}],"size":1}` {
		t.Errorf("%s | %s | %v", out, got, err)
	}
}

// What does not count as a match, and what notFound and multiple make of it.
func TestLookupMatches(t *testing.T) {
	for _, c := range []struct {
		name, body string
		status     int
		more       map[string]any
		id         any
		want       string
		err        string
	}{
		{"404", "gone", 404, nil, 1, "id=1,name=<nil>", ""},
		{"empty list", "[]", 200, nil, 1, "id=1,name=<nil>", ""},
		{"null", "null", 200, nil, 1, "id=1,name=<nil>", ""},
		{"no content", "", 204, nil, 1, "id=1,name=<nil>", ""},
		{"drop", "[]", 200, map[string]any{"notFound": "drop"}, 1, "", ""},
		{"error", "[]", 200, map[string]any{"notFound": "error"}, 1, "", "found nothing"},
		{"first", `[{"name": "a"}, {"name": "b"}]`, 200, nil, 1, "id=1,name=a", ""},
		{"several", `[{"name": "a"}, {"name": "b"}]`, 200, map[string]any{"multiple": "error"}, 1, "", "found 2 matches"},
		{"empty value", `{"name": "all"}`, 200, nil, "", "id=,name=<nil>", ""},
		{"no value", `{"name": "all"}`, 200, map[string]any{"notFound": "error"}, nil, "", "the value is empty"},
		{"no JSON", "<html>", 200, nil, 1, "", "GET"},
		{"no records", `{"items": []}`, 200, map[string]any{"records": "data"}, 1, "", `the answer has no "data"`},
		{"type", `{"name": "x"}`, 200, map[string]any{"return": []any{map[string]any{"from": "name", "type": "int"}}}, 1, "", `field "name"`},
		{"status 400", `{"error": "bad id"}`, 400, nil, 1, "", "status 400"},
	} {
		t.Run(c.name, func(t *testing.T) {
			srv := newAPI(t, answerWith(c.status, c.body))
			got, _, err := lookUp(t, srv, c.more, ids(c.id)...)
			if got != c.want || (err == nil) != (c.err == "") || err != nil && !strings.Contains(err.Error(), c.err) {
				t.Errorf("%q %v", got, err)
			}
			if asked := srv.requests() != ""; asked != (c.id == 1) {
				t.Errorf("requests %q", srv.requests())
			}
		})
	}
}

// A value of a record stays one part of the address.
func TestLookupAddress(t *testing.T) {
	srv := newAPI(t, answerWith(200, `{"name": "x"}`))
	for id, want := range map[string]string{
		"../admin?x=1": "/customers/..%2Fadmin%3Fx%3D1",
		"a b+c&d#e":    "/customers/a%20b%2Bc%26d%23e",
		"//evil.test/": "/customers/%2F%2Fevil.test%2F",
		"%2e%2e":       "/customers/%252e%252e",
		"...":          "/customers/...",
	} {
		srv.urls = nil
		if _, _, err := lookUp(t, srv, nil, ids(id)...); err != nil || srv.requests() != want {
			t.Errorf("%q: %q %v, want %q", id, srv.requests(), err, want)
		}
	}
	srv.urls = nil
	for _, c := range []struct{ url, id string }{
		{"/customers/{{ record.id }}", ".."}, {"/customers/{{ record.id }}", "."}, {"/customers/.{{ record.id }}/x", "."},
	} {
		if _, _, err := lookUp(t, srv, map[string]any{"url": srv.URL + c.url}, ids(c.id)...); err == nil || !strings.Contains(err.Error(), "would lead to another address") {
			t.Errorf("%v: %v", c, err)
		}
	}
	if _, _, err := lookUp(t, srv, map[string]any{"headers": map[string]any{"X-A": "{{ record.id }}"}}, ids("a\r\nX-B: 1")...); err == nil || !strings.Contains(err.Error(), "headers.X-A") {
		t.Errorf("header: %v", err)
	}
	if srv.requests() != "" {
		t.Errorf("requests %q", srv.requests())
	}
}

// The order of the records stays, whatever the order of the answers; no more requests at
// the same time than allowed.
func TestLookupOrder(t *testing.T) {
	var now, most atomic.Int64
	srv := newAPI(t, func(n int, w http.ResponseWriter, r *http.Request) {
		if v := now.Add(1); v > most.Load() {
			most.Store(v)
		}
		time.Sleep(time.Duration(n%5) * 2 * time.Millisecond)
		now.Add(-1)
		_, _ = fmt.Fprintf(w, `{"name": "n%s"}`, r.URL.Path[len("/customers/"):])
	})
	var in []record.Record
	var want []string
	for i := range 200 {
		in = append(in, ids(i)...)
		want = append(want, fmt.Sprintf("id=%d,name=n%d", i, i))
	}
	got, _, err := lookUp(t, srv, map[string]any{"maxConcurrentRequests": 8}, in...)
	if err != nil || got != strings.Join(want, " ") {
		t.Errorf("%v %s", err, got)
	}
	if most.Load() < 2 || most.Load() > 8 {
		t.Errorf("%d requests at the same time", most.Load())
	}
}

// The same request goes out once, also at the same time; "not found" is kept, errors are not.
func TestLookupCache(t *testing.T) {
	answer := func(_ int, w http.ResponseWriter, r *http.Request) {
		time.Sleep(5 * time.Millisecond)
		if r.URL.Path != "/customers/1" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_, _ = io.WriteString(w, `{"name": "a"}`)
	}
	srv := newAPI(t, answer)
	got, _, err := lookUp(t, srv, nil, ids(1, 1, 2, 1, 2)...)
	if err != nil || got != "id=1,name=a id=1,name=a id=2,name=<nil> id=1,name=a id=2,name=<nil>" {
		t.Errorf("%s %v", got, err)
	}
	if n := len(srv.urls); n != 2 {
		t.Errorf("%d requests", n)
	}
	srv = newAPI(t, answer)
	if _, _, err := lookUp(t, srv, map[string]any{"cache": 0}, ids(1, 1, 2)...); err != nil || len(srv.urls) != 3 {
		t.Errorf("cache 0: %d requests, %v", len(srv.urls), err)
	}
}

// failing runs http.lookup with an error link and returns the errors by record.
func failing(t *testing.T, srv *api, more map[string]any, in ...record.Record) (ok string, errs []string, err error) {
	t.Helper()
	out, failed, _, err := transformtest.RunWithErrorLink(context.Background(), transformtest.New(t, lookupDefinition, lookupWith(srv, more)), in...)
	for _, r := range failed {
		msg, _ := r.Get(transform.ErrorField)
		errs = append(errs, fmt.Sprint(msg))
	}
	return text(out), errs, err
}

func TestLookupRetry(t *testing.T) {
	for _, c := range []struct {
		name     string
		fail     int // failures before the answer
		status   int
		more     map[string]any
		requests int
		ok       bool
	}{
		{"503 twice", 2, 503, nil, 3, true},
		{"503 thrice", 3, 503, nil, 3, false},
		{"429", 1, 429, nil, 2, true},
		{"500 is not repeated", 1, 500, nil, 1, false},
		{"attempts 1", 1, 503, map[string]any{"retry": map[string]any{"attempts": 1}}, 1, false},
		{"POST", 1, 503, map[string]any{"method": "POST", "retry": nil}, 1, false},
		{"POST with retry", 1, 503, map[string]any{"method": "POST"}, 2, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			srv := newAPI(t, func(n int, w http.ResponseWriter, _ *http.Request) {
				if n <= c.fail {
					w.WriteHeader(c.status)
					return
				}
				_, _ = io.WriteString(w, `{"name": "a"}`)
			})
			got, errs, err := failing(t, srv, c.more, ids(1)...)
			if err != nil || (got == "id=1,name=a") != c.ok || (len(errs) == 0) != c.ok || len(srv.urls) != c.requests {
				t.Errorf("%q %q %v, %d requests", got, errs, err, len(srv.urls))
			}
		})
	}
}

// Retry-After holds back all requests, not only the one that was refused.
func TestLookupRetryAfter(t *testing.T) {
	var mu sync.Mutex
	var refused time.Time
	early := 0
	srv := newAPI(t, func(n int, w http.ResponseWriter, _ *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if n == 1 {
			refused = time.Now()
			w.Header().Set("Retry-After", "1")
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		if time.Since(refused) < 900*time.Millisecond {
			early++
		}
		_, _ = io.WriteString(w, `{"name": "a"}`)
	})
	got, _, err := lookUp(t, srv, map[string]any{"maxConcurrentRequests": 1}, ids(1, 2, 3)...)
	if err != nil || got != "id=1,name=a id=2,name=a id=3,name=a" || early != 0 {
		t.Errorf("%s %v, %d early", got, err, early)
	}
}

func TestLookupStops(t *testing.T) {
	var in []record.Record
	for i := range 100 {
		in = append(in, ids(i)...)
	}
	t.Run("401", func(t *testing.T) {
		srv := newAPI(t, answerWith(401, "no"))
		_, errs, err := failing(t, srv, nil, in...)
		if err == nil || !strings.Contains(err.Error(), "record 1: ") || !strings.Contains(err.Error(), "status 401") || len(errs) != 0 || len(srv.urls) > lookupConcurrent {
			t.Errorf("%q %v, %d requests", errs, err, len(srv.urls))
		}
	})
	// The records before the one that is refused still get their own result.
	t.Run("403 later", func(t *testing.T) {
		srv := newAPI(t, func(n int, w http.ResponseWriter, r *http.Request) {
			switch id := r.URL.Path[len("/customers/"):]; {
			case id == "3":
				w.WriteHeader(http.StatusForbidden)
			case n <= 3:
				time.Sleep(20 * time.Millisecond)
				w.WriteHeader(http.StatusServiceUnavailable)
			default:
				_, _ = io.WriteString(w, `{"name": "a"}`)
			}
		})
		got, errs, err := failing(t, srv, nil, in...)
		if err == nil || !strings.Contains(err.Error(), "record 4: ") || len(errs) != 0 || got != "id=0,name=a id=1,name=a id=2,name=a" {
			t.Errorf("%s %q %v", got, errs, err)
		}
	})
	t.Run("20 in a row", func(t *testing.T) {
		srv := newAPI(t, answerWith(500, "down"))
		_, errs, err := failing(t, srv, nil, in...)
		if err == nil || !strings.Contains(err.Error(), "record 20: ") || !strings.Contains(err.Error(), "20 requests in a row") || len(errs) != 19 {
			t.Errorf("%d errors, %v", len(errs), err)
		}
	})
	t.Run("not in a row", func(t *testing.T) {
		srv := newAPI(t, func(_ int, w http.ResponseWriter, r *http.Request) {
			if n, _ := strconv.Atoi(r.URL.Path[len("/customers/"):]); n%10 != 0 {
				w.WriteHeader(http.StatusInternalServerError)
				return
			}
			_, _ = io.WriteString(w, `{"name": "a"}`)
		})
		if _, errs, err := failing(t, srv, nil, in...); err != nil || len(errs) != 90 {
			t.Errorf("%d errors, %v", len(errs), err)
		}
	})
	// One failed request shared by many records is no outage.
	t.Run("same request", func(t *testing.T) {
		srv := newAPI(t, func(_ int, w http.ResponseWriter, _ *http.Request) {
			time.Sleep(20 * time.Millisecond)
			w.WriteHeader(http.StatusInternalServerError)
		})
		same := make([]any, 40)
		for i := range same {
			same[i] = 1
		}
		if _, errs, err := failing(t, srv, nil, ids(same...)...); err != nil || len(errs) != 40 {
			t.Errorf("%d errors, %v", len(errs), err)
		}
	})
	t.Run("no server", func(t *testing.T) {
		srv := newAPI(t, answerWith(200, ""))
		with := map[string]any{"url": srv.URL + "/x/{{ record.id }}"}
		srv.Close()
		if _, errs, err := failing(t, srv, with, in...); err == nil || len(errs) != 19 {
			t.Errorf("%d errors, %v", len(errs), err)
		}
	})
}

func TestLookupTimeoutAndCancel(t *testing.T) {
	gate := make(chan struct{})
	srv := newAPI(t, func(_ int, _ http.ResponseWriter, r *http.Request) {
		select {
		case <-gate:
		case <-r.Context().Done():
		}
	})
	defer close(gate)
	if _, errs, err := failing(t, srv, map[string]any{"timeout": "20ms", "retry": map[string]any{"attempts": 1}}, ids(1)...); err != nil || len(errs) != 1 || !strings.Contains(errs[0], "no answer within 20ms") {
		t.Errorf("%q %v", errs, err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	start := time.Now()
	_, _, err := transformtest.Run(ctx, transformtest.New(t, lookupDefinition, lookupWith(srv, nil)), ids(1, 2, 3)...)
	if !errors.Is(err, context.DeadlineExceeded) || time.Since(start) > 5*time.Second {
		t.Errorf("%v after %s", err, time.Since(start))
	}
}

func TestLookupRate(t *testing.T) {
	srv := newAPI(t, answerWith(200, `{"name": "a"}`))
	start := time.Now()
	if _, _, err := lookUp(t, srv, map[string]any{"maxRequestsPerSecond": 50}, ids(1, 2, 3, 4, 5, 6, 1, 1)...); err != nil {
		t.Fatal(err)
	}
	if d := time.Since(start); d < 95*time.Millisecond { // five waits of 20 ms, none for the cache
		t.Errorf("6 requests in %s", d)
	}
}

func BenchmarkLookup(b *testing.B) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"name": "Acme", "address": {"city": "Ulm"}}`)
	}))
	defer srv.Close()
	for _, c := range []struct {
		name string
		keys int
	}{{"requests", 1000}, {"cached", 100}} {
		b.Run(c.name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				in := make([]record.Record, 1000)
				for i := range in {
					in[i] = record.New(record.Field{Name: "id", Value: int64(i % c.keys)})
				}
				tr, err := newLookup(map[string]any{"url": srv.URL + "/{{ record.id }}", "maxRequestsPerSecond": 0,
					"return": []any{map[string]any{"from": "name"}, map[string]any{"from": "address.city"}}})
				if err != nil {
					b.Fatal(err)
				}
				if _, _, err := transformtest.Run(context.Background(), tr, in...); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
