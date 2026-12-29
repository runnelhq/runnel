package http

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/runnelhq/runnel/internal/connection"
	"github.com/runnelhq/runnel/internal/connections"
	"github.com/runnelhq/runnel/internal/record"
	"github.com/runnelhq/runnel/internal/transform"
	"github.com/runnelhq/runnel/internal/transforms/transformtest"
)

// api answers each request with the next of the given pages; it records the requests.
type api struct {
	*httptest.Server
	mu   sync.Mutex
	urls []string
}

func (a *api) requests() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return strings.Join(a.urls, " ")
}

// count is the number of requests so far; the server may still answer a cancelled one.
func (a *api) count() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return len(a.urls)
}

func (a *api) reset() {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.urls = nil
}

func newAPI(t testing.TB, answer func(n int, w http.ResponseWriter, r *http.Request)) *api {
	t.Helper()
	a := &api{}
	a.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		a.mu.Lock()
		a.urls = append(a.urls, r.URL.String())
		n := len(a.urls)
		a.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		answer(n, w, r)
	}))
	t.Cleanup(a.Close)
	return a
}

// pages answers with these bodies, one after another; HOST is the address of the server.
func pages(t testing.TB, bodies ...string) *api {
	t.Helper()
	return newAPI(t, func(n int, w http.ResponseWriter, r *http.Request) {
		if n > len(bodies) {
			t.Errorf("request %d: %s", n, r.URL)
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_, _ = io.WriteString(w, strings.ReplaceAll(bodies[n-1], "HOST", "http://"+r.Host))
	})
}

// read runs http.input against the server and returns the records as text.
func read(t *testing.T, srv *api, with map[string]any) (string, []transformtest.Logged, error) {
	t.Helper()
	if with["url"] == nil {
		with["url"] = srv.URL + "/orders"
	}
	out, logs, err := transformtest.Run(context.Background(), transformtest.New(t, inputDefinition, with))
	return text(out), logs, err
}

func text(records []record.Record) string {
	var parts []string
	for _, r := range records {
		var fields []string
		for _, f := range r.Fields() {
			fields = append(fields, fmt.Sprintf("%s=%v", f.Name, f.Value))
		}
		parts = append(parts, strings.Join(fields, ","))
	}
	return strings.Join(parts, " ")
}

func TestInputConfig(t *testing.T) {
	for _, c := range []struct {
		with map[string]any
		want string
	}{
		{map[string]any{}, `missing required field "url"`},
		{map[string]any{"url": "ftp://h/x"}, "is not an address"},
		{map[string]any{"url": "https://h", "method": "PUT"}, `invalid method "PUT"`},
		{map[string]any{"url": "https://h", "body": "x"}, "body needs method: POST"},
		{map[string]any{"url": "https://h", "timeout": "soon"}, "timeout:"},
		{map[string]any{"url": "https://h", "maxSize": "huge"}, "maxSize:"},
		{map[string]any{"url": "https://h", "retryAfter": map[string]any{"maxRetries": -1}}, "maxRetries must not be negative"},
		{map[string]any{"url": "https://h/{{ params.x }}"}, "url: expressions {{ … }} are not available here"},
		{map[string]any{"url": "https://h", "query": map[string]any{"since": "{{ params.x }}"}}, "query: expressions"},
		{map[string]any{"url": "https://h", "method": "POST", "body": map[string]any{"a": []any{"{{ 1 }}"}}}, "body: expressions"},
		{map[string]any{"url": "https://h", "paginate": map[string]any{"style": "next"}}, "invalid style"},
		{map[string]any{"url": "https://h", "paginate": map[string]any{"style": "page", "sizeParam": "limit"}}, "sizeParam needs size"},
		{map[string]any{"url": "https://h", "paginate": map[string]any{"style": "cursor", "next": "next"}}, "style cursor needs records"},
		{map[string]any{"url": "https://h", "paginate": map[string]any{"style": "link", "maxItems": 5}}, "maxItems"},
		{map[string]any{"url": "https://h", "fields": []any{map[string]any{"name": "a"}, map[string]any{"name": "a"}}}, "listed twice"},
	} {
		if _, err := newInput(c.with); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%v: %v, want %q", c.with, err, c.want)
		}
	}
	transformtest.New(t, inputDefinition, map[string]any{"url": "${API}/x", "timeout": "${T}", "maxSize": "${S}",
		"paginate": map[string]any{"style": "page", "size": "${N}", "sizeParam": "limit"}})
}

// Values are read as by json.input: exact decimals, nested paths, converted types.
func TestInputValues(t *testing.T) {
	srv := pages(t, "\xEF\xBB\xBF"+`{"meta": {"n": 1}, "data": [{"id": 1, "amount": 1234567890123.123456789, "customer": {"id": "A"}, "day": "19.11.2026"}]}`)
	with := map[string]any{"records": "data", "query": map[string]any{"q": "a b&c"}, "fields": []any{
		map[string]any{"name": "id", "type": "int"}, map[string]any{"name": "amount", "type": "decimal"},
		map[string]any{"name": "customer", "from": "customer.id"}, map[string]any{"name": "day", "type": "date", "format": "dd.MM.yyyy"}}}
	got, logs, err := read(t, srv, with)
	if err != nil || got != "id=1,amount=1234567890123.123456789,customer=A,day=2026-11-19" {
		t.Fatalf("%s %v", got, err)
	}
	if srv.requests() != "/orders?q=a+b%26c" {
		t.Errorf("requests %s", srv.requests())
	}
	if last := logs[len(logs)-1].Msg; last != "read 1 record from GET "+srv.URL+"/orders" {
		t.Errorf("log %q", last)
	}
	tr := transformtest.New(t, inputDefinition, map[string]any{"url": "https://h", "fields": []any{map[string]any{"name": "id", "type": "int"}}})
	s, err := tr.(transform.Initializer).Init(nil)
	if err != nil || s.Open || len(s.Fields) != 1 {
		t.Errorf("schema %+v %v", s, err)
	}
}

func TestInputAnswers(t *testing.T) {
	for _, c := range []struct{ body, records, want string }{
		{`[{"a":1},{"a":2}]`, "", "a=1 a=2"},
		{`{"a":1}`, "", "a=1"},
		{"{\"a\":1}\n{\"a\":2}\n", "", "a=1 a=2"},
		{`[1,"x"]`, "", "value=1 value=x"},
		{``, "", ""},
		{``, "data", ""},
		{`{"data":null}`, "data", ""},
		{`{"d.x":{"list":[{"a":1}]}}`, "d.x.list", "a=1"},
	} {
		with := map[string]any{}
		if c.records != "" {
			with["records"] = c.records
		}
		if got, _, err := read(t, pages(t, c.body), with); err != nil || got != c.want {
			t.Errorf("%q: %q %v, want %q", c.body, got, err, c.want)
		}
	}
	for _, c := range []struct{ body, records, want string }{
		{`{"items":[]}`, "data", `/orders: records: the answer has no "data"`},
		{`[1]`, "data", `the answer has no "data"`},
		{`{"data":[{"a":1}`, "data", "the answer is not valid JSON (application/json): unexpected end of JSON input"},
		{`<html>secret`, "", "the answer is not valid JSON (application/json): invalid character '<'"},
		{`[{"a":1},{"a":`, "", "the answer ends in the middle of a value"},
		{`[{"a":1,"a":2}]`, "", `the key "a" appears twice`},
		{"[\"\xE4\"]", "", "not encoded in UTF-8"},
	} {
		with := map[string]any{}
		if c.records != "" {
			with["records"] = c.records
		}
		_, _, err := read(t, pages(t, c.body), with)
		if err == nil || !strings.Contains(err.Error(), c.want) || strings.Contains(err.Error(), "secret") {
			t.Errorf("%q: %v, want %q", c.body, err, c.want)
		}
	}
}

func TestInputPages(t *testing.T) {
	for _, c := range []struct {
		name     string
		with     map[string]any
		pages    []string
		want     string
		requests string
	}{
		{"cursor", map[string]any{"records": "data", "paginate": map[string]any{"style": "cursor", "next": "meta.next", "param": "after"}},
			[]string{`{"data":[{"a":1},{"a":2}],"meta":{"next":"x y"}}`, `{"data":[{"a":3}],"meta":{"next":null}}`}, "a=1 a=2 a=3", "/orders /orders?after=x+y"},
		{"number as cursor", map[string]any{"records": "data", "paginate": map[string]any{"style": "cursor", "next": "next"}},
			[]string{`{"data":[{"a":1}],"next":12345678901234567}`, `{"data":[{"a":2}]}`}, "a=1 a=2", "/orders /orders?cursor=12345678901234567"},
		{"empty page", map[string]any{"records": "data", "paginate": map[string]any{"style": "cursor", "next": "next"}},
			[]string{`{"data":[{"a":1}],"next":"b"}`, `{"data":[],"next":"c"}`, `{"data":[],"next":"d"}`, `{"data":[{"a":2}],"next":""}`}, "a=1 a=2", "/orders /orders?cursor=b /orders?cursor=c /orders?cursor=d"},
		{"url", map[string]any{"records": "value", "paginate": map[string]any{"style": "url", "next": "@odata.nextLink"}},
			[]string{`{"value":[{"a":1}],"@odata.nextLink":"HOST/orders?$skip=1"}`, `{"value":[{"a":2}]}`}, "a=1 a=2", "/orders /orders?$skip=1"},
		{"page", map[string]any{"paginate": map[string]any{"style": "page", "size": 2, "sizeParam": "limit"}},
			[]string{`[{"a":1},{"a":2}]`, `[{"a":3}]`}, "a=1 a=2 a=3", "/orders?limit=2&page=1 /orders?limit=2&page=2"},
		{"offset without size", map[string]any{"paginate": map[string]any{"style": "offset"}},
			[]string{`[{"a":1},{"a":2}]`, `[{"a":3}]`, `[]`}, "a=1 a=2 a=3", "/orders?offset=0 /orders?offset=2 /orders?offset=3"},
	} {
		srv := pages(t, c.pages...)
		got, logs, err := read(t, srv, c.with)
		if err != nil || got != c.want || srv.requests() != c.requests {
			t.Errorf("%s: %q %v, requests %s", c.name, got, err, srv.requests())
			continue
		}
		if last := logs[len(logs)-1].Msg; !strings.HasSuffix(last, fmt.Sprintf("/orders (%d pages)", len(c.pages))) {
			t.Errorf("%s: log %q", c.name, last)
		}
	}
}

func TestInputLinkHeader(t *testing.T) {
	srv := newAPI(t, func(n int, w http.ResponseWriter, _ *http.Request) {
		if n < 3 {
			w.Header().Set("Link", fmt.Sprintf(`</orders?page=%d>; rel="next"`, n+1))
		}
		_, _ = fmt.Fprintf(w, `[{"a":%d}]`, n)
	})
	got, _, err := read(t, srv, map[string]any{"paginate": map[string]any{"style": "link"}})
	if err != nil || got != "a=1 a=2 a=3" || srv.requests() != "/orders /orders?page=2 /orders?page=3" {
		t.Errorf("%q %v, requests %s", got, err, srv.requests())
	}
}

// What stops the reading on a later page; the records before have been passed on.
func TestInputPageErrors(t *testing.T) {
	cursor := map[string]any{"style": "cursor", "next": "next"}
	for _, c := range []struct {
		name     string
		paginate map[string]any
		pages    []string
		want     string
		records  string
	}{
		{"repeated page", cursor, []string{`{"data":[{"a":1}],"next":"b"}`, `{"data":[{"a":1}],"next":"c"}`}, "pages 1 and 2 hold the same records", "a=1"},
		{"list missing", cursor, []string{`{"data":[{"a":1}],"next":"b"}`, `{"error":"x"}`}, `page 2: GET HOST/orders: records: the answer has no "data"`, "a=1"},
		{"no list", cursor, []string{`{"data":{"a":1},"next":"b"}`}, `records: "data" is not a list`, ""},
		{"other host", map[string]any{"style": "url", "next": "next"}, []string{`{"data":[{"a":1}],"next":"https://example.com/2"}`}, "it is not requested", "a=1"},
		{"too many pages", map[string]any{"style": "cursor", "next": "next", "maxPages": 2}, []string{`{"data":[{"a":1}],"next":"b"}`, `{"data":[{"a":2}],"next":"c"}`}, "more than 2 pages; raise maxPages", "a=1 a=2"},
	} {
		srv := pages(t, c.pages...)
		got, _, err := read(t, srv, map[string]any{"records": "data", "paginate": c.paginate})
		if err == nil || !strings.Contains(err.Error(), strings.ReplaceAll(c.want, "HOST", srv.URL)) || got != c.records {
			t.Errorf("%s: %q %v", c.name, got, err)
		}
	}
	// A failed request names its page, but not the query.
	srv := newAPI(t, func(n int, w http.ResponseWriter, _ *http.Request) {
		if n == 2 {
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = io.WriteString(w, "out of order")
			return
		}
		_, _ = io.WriteString(w, `{"data":[{"a":1}],"next":"topsecret"}`)
	})
	got, _, err := read(t, srv, map[string]any{"records": "data", "paginate": cursor})
	want := "page 2: GET " + srv.URL + "/orders answered with status 500 Internal Server Error: out of order"
	if err == nil || err.Error() != want || got != "a=1" {
		t.Errorf("%q %v, want %s", got, err, want)
	}
}

func TestInputLimits(t *testing.T) {
	if _, _, err := read(t, pages(t, `[{"a":"`+strings.Repeat("x", 2000)+`"}]`), map[string]any{"maxSize": "1KB"}); err == nil || !strings.Contains(err.Error(), "larger than 1KB") {
		t.Errorf("size: %v", err)
	}
	release := make(chan struct{})
	srv := newAPI(t, func(int, http.ResponseWriter, *http.Request) { <-release })
	defer close(release)
	if _, _, err := read(t, srv, map[string]any{"timeout": "50ms"}); err == nil || !strings.Contains(err.Error(), "no answer within 50ms") {
		t.Errorf("timeout: %v", err)
	}
	srv = newAPI(t, func(n int, w http.ResponseWriter, _ *http.Request) {
		if n == 1 {
			w.Header().Set("Retry-After", "0")
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		_, _ = io.WriteString(w, `[{"a":1}]`)
	})
	if got, _, err := read(t, srv, map[string]any{}); err != nil || got != "a=1" {
		t.Errorf("Retry-After: %q %v", got, err)
	}
}

// A value of the wrong type goes to the error link; the other records go on.
func TestInputErrorLink(t *testing.T) {
	with := map[string]any{"records": "data", "paginate": map[string]any{"style": "cursor", "next": "next"}, "fields": []any{map[string]any{"name": "a", "type": "int"}}}
	bodies := []string{`{"data":[{"a":1}],"next":"b"}`, `{"data":[{"a":"x"},{"a":3}]}`}
	srv := pages(t, bodies...)
	with["url"] = srv.URL
	out, failed, logs, err := transformtest.RunWithErrorLink(context.Background(), transformtest.New(t, inputDefinition, with))
	if err != nil || text(out) != "a=1 a=3" || len(failed) != 1 {
		t.Fatalf("%s %v %v", text(out), failed, err)
	}
	if last := logs[len(logs)-1].Msg; !strings.Contains(last, "read 3 records from") || !strings.HasSuffix(last, "1 with errors") {
		t.Errorf("log %q", last)
	}
	_, _, err = read(t, pages(t, bodies...), map[string]any{"records": "data", "paginate": with["paginate"], "fields": with["fields"]})
	if err == nil || !strings.Contains(err.Error(), `page 2, record 2, field "a"`) {
		t.Errorf("without an error link: %v", err)
	}
}

// The sign-in and the base address come from the connection, the body goes with POST.
func TestInputConnection(t *testing.T) {
	var got string
	srv := newAPI(t, func(_ int, w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		got = r.Method + " " + r.Header.Get("Authorization") + " " + string(data)
		_, _ = io.WriteString(w, `[{"a":1}]`)
	})
	resolve := func(context.Context, string) (connection.Resolved, error) {
		return connection.Resolved{Name: "shop", Type: connections.TypeHTTP, With: map[string]any{"baseUrl": srv.URL + "/v1", "auth": "bearer", "token": "tok"}}, nil
	}
	with := map[string]any{"connection": "shop", "url": "search", "method": "post", "body": map[string]any{"open": true}}
	in := make(chan transform.Batch)
	close(in)
	var out []record.Record
	o := transform.NewOutput("t", func(r record.Record) error { out = append(out, r); return nil }, func(slog.Level, string) {}).WithConnections(resolve)
	if err := transformtest.New(t, inputDefinition, with).Process(context.Background(), in, o); err != nil {
		t.Fatal(err)
	}
	if text(out) != "a=1" || got != `POST Bearer tok {"open":true}` || srv.requests() != "/v1/search" {
		t.Errorf("%s, %s, %s", text(out), got, srv.requests())
	}
	// The editor passes the connections of the project to "Detect fields" (S46).
	d, err := detectFields(connection.WithResolver(context.Background(), resolve), with, 10)
	if err != nil || d.Rows != 1 || !d.Complete {
		t.Errorf("detect: %+v %v", d, err)
	}
	if _, _, err := transformtest.Run(context.Background(), transformtest.New(t, inputDefinition, with)); !errors.Is(err, connection.ErrNotAvailable) {
		t.Errorf("without a project: %v", err)
	}
}

func TestInputDetectFields(t *testing.T) {
	srv := pages(t, `{"data":[{"id":1,"amount":2.5,"day":"19.11.2026"},{"id":2,"amount":3,"day":"20.11.2026"}],"next":"b"}`)
	with := map[string]any{"url": srv.URL + "/orders", "query": map[string]any{"key": "topsecret"}, "records": "data", "paginate": map[string]any{"style": "cursor", "next": "next"}}
	d, err := detectFields(context.Background(), with, 1000)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, f := range d.Fields {
		got = append(got, f.Name+":"+f.Type+":"+f.Format)
	}
	if strings.Join(got, " ") != "id:int: amount:decimal: day:date:dd.MM.yyyy" || d.Rows != 2 || d.Complete {
		t.Errorf("%v, %d rows, complete %v", got, d.Rows, d.Complete)
	}
	if fmt.Sprint(d.Source) != "[{Request GET "+srv.URL+"/orders} {Records data}]" || srv.requests() != "/orders?key=topsecret" {
		t.Errorf("source %v, requests %s", d.Source, srv.requests())
	}
	d, err = detectFields(context.Background(), map[string]any{"url": pages(t, `[{"a":1},{"a":2}]`).URL}, 1)
	if err != nil || d.Rows != 1 || d.Complete {
		t.Errorf("limit: %+v %v", d, err)
	}
	bad := newAPI(t, func(_ int, w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusForbidden) })
	if _, err := detectFields(context.Background(), map[string]any{"url": bad.URL}, 1); err == nil || !strings.Contains(err.Error(), "403 Forbidden") {
		t.Errorf("refused: %v", err)
	}
}

// FuzzInput checks that no answer of an API makes http.input panic or read forever.
func FuzzInput(f *testing.F) {
	for _, seed := range []string{`[{"a":1}]`, `{"data":{"items":[{"a":{"b":[1,2.5,null]}}]},"next":"x"}`, `{"data":null}`, `{"data":{"items":3}}`, "{}\n{}", `{"data":`, "\xEF\xBB\xBF[]", `{"data.items":[1]}`} {
		f.Add([]byte(seed), "data.items")
		f.Add([]byte(seed), "")
	}
	f.Fuzz(func(_ *testing.T, data []byte, records string) {
		if _, list, err := recordsIn(data, records, false); err == nil {
			_ = readList(list, func(record.Record) error { return nil })
		}
	})
}

// BenchmarkInput reads 100 pages with 100 records each.
func BenchmarkInput(b *testing.B) {
	page := strings.TrimSuffix(strings.Repeat(`{"id":%[1]d,"name":"Anna Example","amount":19.99,"customer":{"id":"K-1","city":"Berlin"}},`, 100), ",")
	srv := newAPI(b, func(_ int, w http.ResponseWriter, r *http.Request) {
		n, _ := strconv.Atoi(r.URL.Query().Get("cursor"))
		next := ""
		if n < 99 {
			next = strconv.Itoa(n + 1)
		}
		_, _ = fmt.Fprintf(w, `{"data":[`+page+`],"next":"%[2]s"}`, n, next)
	})
	with := map[string]any{"url": srv.URL, "records": "data", "paginate": map[string]any{"style": "cursor", "next": "next"},
		"fields": []any{map[string]any{"name": "id", "type": "int"}, map[string]any{"name": "city", "from": "customer.city"}, map[string]any{"name": "amount", "type": "decimal"}}}
	b.ReportAllocs()
	for range b.N {
		tr, err := newInput(with)
		if err != nil {
			b.Fatal(err)
		}
		if out, _, err := transformtest.Run(context.Background(), tr); err != nil || len(out) != 10000 {
			b.Fatal(len(out), err)
		}
	}
}
