package transfer

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"golang.org/x/net/webdav"

	"github.com/runnelhq/runnel/internal/connections"
	"github.com/runnelhq/runnel/internal/paths"
)

// webdavServer starts a WebDAV server below /dav/ with the user runnel and the password pw,
// files in memory.
func webdavServer(t *testing.T) string {
	t.Helper()
	h := &webdav.Handler{Prefix: "/dav", FileSystem: webdav.NewMemFS(), LockSystem: webdav.NewMemLS()}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if u, p, ok := r.BasicAuth(); !ok || u != "runnel" || p != "pw" {
			w.Header().Set("WWW-Authenticate", `Basic realm="runnel"`)
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		h.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)
	return srv.URL + "/dav/"
}

func TestWebDAVBase(t *testing.T) {
	ok := connections.WebDAV{User: "u", Password: "p"}
	for _, c := range []struct{ url, want, err string }{
		{"https://cloud.example.com/remote.php/dav/files/runnel", "https://cloud.example.com/remote.php/dav/files/runnel/", ""},
		{"https://cloud.example.com", "https://cloud.example.com/", ""},
		{"https://h/a%20b/", "https://h/a%20b/", ""},
		{"http://127.0.0.1:8088/dav/", "http://127.0.0.1:8088/dav/", ""},
		{"http://cloud.example.com/dav/", "", "unencrypted"},
		{"ftp://cloud.example.com/", "", "must start with https://"},
		{"https://u:p@cloud.example.com/", "", "is not an address"},
		{"https://cloud.example.com/?a=1", "", "is not an address"},
		{"cloud.example.com", "", "is not an address"},
	} {
		cfg := ok
		cfg.URL = c.url
		u, err := webdavBase(cfg)
		switch {
		case c.err != "" && (err == nil || !strings.Contains(err.Error(), c.err)):
			t.Errorf("%s: %v", c.url, err)
		case c.err == "" && (err != nil || u.String() != c.want):
			t.Errorf("%s: %v %v", c.url, u, err)
		}
	}
	if _, err := webdavBase(connections.WebDAV{URL: "https://h/", User: "u"}); err == nil || !strings.Contains(err.Error(), "set user and password") {
		t.Errorf("without password: %v", err)
	}
}

// The actions work against a WebDAV server with umlauts and spaces in names.
func TestWebDAVActions(t *testing.T) {
	with := map[string]any{"type": connections.TypeWebDAV, "url": webdavServer(t), "user": "runnel", "password": "pw"}
	msg, err := Check(context.Background(), resolved(with))
	if err != nil || !strings.HasSuffix(msg, "/dav/ as runnel; folder / has 0 entries") {
		t.Fatalf("Test connection: %q %v", msg, err)
	}
	roundTrip(t, with, "in/Ordner ä", false)

	project := t.TempDir()
	ctx := paths.WithBase(context.Background(), project)
	writeFile(t, project, "a.csv", "a")
	for _, args := range []map[string]any{
		{"source": "a.csv", "target": "x/"},
		{"source": "a.csv", "target": "x/b.csv"},
	} {
		if _, _, err := execute(ctx, t, uploadDefinition, with, args); err != nil {
			t.Fatal(err)
		}
	}
	if _, _, err := execute(ctx, t, moveDefinition, with, map[string]any{"source": "x/a.csv", "target": "x/b.csv"}); err == nil ||
		!strings.Contains(err.Error(), "already exists") {
		t.Errorf("move onto an existing file: %v", err)
	}
	if _, _, err := execute(ctx, t, moveDefinition, with, map[string]any{"source": "x/a.csv", "target": "x/b.csv", "ifExists": "replace"}); err != nil {
		t.Errorf("move with replace: %v", err)
	}
	res, _, err := execute(ctx, t, listDefinition, with, map[string]any{"folder": "x"})
	if err != nil || !reflect.DeepEqual(paths0(res.Output), []string{"x/b.csv"}) {
		t.Errorf("list: %v %v", res.Output, err)
	}
	if _, _, err := execute(ctx, t, listDefinition, with, map[string]any{"folder": "x/b.csv"}); err == nil {
		t.Error("listed a file as a folder")
	}
}

// The errors of the sign-in name the address and the user, never the password; a refused
// sign-in ends transfer.wait at once.
func TestWebDAVDialError(t *testing.T) {
	url := webdavServer(t)
	with := map[string]any{"type": connections.TypeWebDAV, "url": url, "user": "runnel", "password": "secret-pw"}
	_, err := Check(context.Background(), resolved(with))
	if !refused(err) || !strings.Contains(err.Error(), "as runnel failed: wrong user or password") || strings.Contains(err.Error(), "secret-pw") {
		t.Errorf("wrong password: %v", err)
	}
	with["password"] = "pw"
	with["url"] = url + "missing/"
	if _, err := Check(context.Background(), resolved(with)); err == nil || !strings.Contains(err.Error(), "but there is no such folder") {
		t.Errorf("missing folder: %v", err)
	}

	answer := func(status int, header map[string]string) string {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			for k, v := range header {
				w.Header().Set(k, v)
			}
			w.WriteHeader(status)
		}))
		t.Cleanup(srv.Close)
		with["url"] = srv.URL + "/dav/"
		_, err := Check(context.Background(), resolved(with))
		if err == nil {
			return ""
		}
		return err.Error()
	}
	for _, c := range []struct {
		status int
		header map[string]string
		want   string
	}{
		{http.StatusMovedPermanently, map[string]string{"Location": "https://other.example.com/dav/?token=x"}, "redirects to https://other.example.com/dav/; set url to that address"},
		{http.StatusForbidden, nil, "the user may not read the folder"},
		{http.StatusMethodNotAllowed, nil, "is not a WebDAV folder"},
		{http.StatusOK, nil, "cannot read 127.0.0.1"},
	} {
		if got := answer(c.status, c.header); !strings.Contains(got, c.want) || strings.Contains(got, "token") {
			t.Errorf("%d: %s", c.status, got)
		}
	}
}

// A server that does not answer fails after timeout of the connection.
func TestWebDAVTimeout(t *testing.T) {
	block := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { <-block }))
	t.Cleanup(func() { close(block); srv.Close() })
	_, err := dialWebDAV(context.Background(), connections.WebDAV{URL: srv.URL + "/", User: "u", Password: "p", Timeout: "200ms"})
	if err == nil || !strings.Contains(err.Error(), "did not answer within 200ms") {
		t.Errorf("%v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := dialWebDAV(ctx, connections.WebDAV{URL: srv.URL + "/", User: "u", Password: "p"}); !errors.Is(err, context.Canceled) {
		t.Errorf("cancelled: %v", err)
	}
}

const multistatus = `<?xml version="1.0" encoding="utf-8"?>
<d:multistatus xmlns:d="DAV:" xmlns:x="urn:other">
 <d:response><d:href>/dav/in/</d:href>
  <d:propstat><d:prop><d:resourcetype><d:collection/></d:resourcetype><d:getlastmodified>Tue, 01 Dec 2026 10:00:00 GMT</d:getlastmodified></d:prop><d:status>HTTP/1.1 200 OK</d:status></d:propstat>
  <d:propstat><d:prop><d:getcontentlength/></d:prop><d:status>HTTP/1.1 404 Not Found</d:status></d:propstat>
 </d:response>
 <x:other><d:response><d:href>/ignored</d:href></d:response></x:other>
 <d:response><d:href>http://h/dav/in/a%20b%2Fc.csv</d:href>
  <d:propstat><d:prop><d:resourcetype/><d:getcontentlength>12</d:getcontentlength><d:getlastmodified>Tue, 01 Dec 2026 11:00:00 GMT</d:getlastmodified></d:prop><d:status>HTTP/1.1 200 OK</d:status></d:propstat>
 </d:response>
</d:multistatus>`

func TestParseMultistatus(t *testing.T) {
	got, err := parseMultistatus(strings.NewReader(multistatus))
	if err != nil {
		t.Fatal(err)
	}
	want := []davEntry{
		{segments: []string{"dav", "in"}, dir: true, mod: time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)},
		{segments: []string{"dav", "in", "a b/c.csv"}, size: 12, mod: time.Date(2026, 12, 1, 11, 0, 0, 0, time.UTC)},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v", got)
	}
	for _, c := range []struct{ body, want string }{
		{"", "empty answer"},
		{"<html><body>login</body></html>", "with <html> instead of a WebDAV multistatus"},
		{`<d:multistatus xmlns:d="DAV:"><d:response>`, "broken answer"},
		{`<d:multistatus xmlns:d="DAV:">`, "broken answer"},
		{`<d:multistatus xmlns:d="DAV:"><d:response><d:href>%zz</d:href></d:response></d:multistatus>`, "invalid href"},
		{`<?xml version="1.0" encoding="iso-8859-1"?><d:multistatus xmlns:d="DAV:"/>`, "broken answer"},
	} {
		if _, err := parseMultistatus(strings.NewReader(c.body)); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%q: %v", c.body, err)
		}
	}
}

func TestParseMultistatusLimits(t *testing.T) {
	maxXML, maxEntries := webdavMaxXML, webdavMaxEntries
	t.Cleanup(func() { webdavMaxXML, webdavMaxEntries = maxXML, maxEntries })
	var b bytes.Buffer
	b.WriteString(`<d:multistatus xmlns:d="DAV:">`)
	for i := range 4 {
		fmt.Fprintf(&b, `<d:response><d:href>/f%d</d:href></d:response>`, i)
	}
	b.WriteString(`</d:multistatus>`)
	webdavMaxEntries = 2
	if _, err := parseMultistatus(bytes.NewReader(b.Bytes())); err == nil || !strings.Contains(err.Error(), "more than 2 entries") {
		t.Errorf("entries: %v", err)
	}
	webdavMaxEntries, webdavMaxXML = maxEntries, int64(b.Len()-1)
	if _, err := parseMultistatus(bytes.NewReader(b.Bytes())); !errors.Is(err, errXMLTooLarge) {
		t.Errorf("size: %v", err)
	}
	webdavMaxXML = int64(b.Len())
	if got, err := parseMultistatus(bytes.NewReader(b.Bytes())); err != nil || len(got) != 4 {
		t.Errorf("at the limit: %d %v", len(got), err)
	}
}

func TestWebDAVError(t *testing.T) {
	for status, target := range map[int]error{404: fs.ErrNotExist, 410: fs.ErrNotExist, 403: fs.ErrPermission, 412: fs.ErrExist} {
		if err := (&webdavError{status: status}); !errors.Is(err, target) {
			t.Errorf("%d is not %v", status, target)
		}
	}
	if errors.Is(&webdavError{status: 500}, fs.ErrNotExist) {
		t.Error("500 is fs.ErrNotExist")
	}
}

func FuzzParseMultistatus(f *testing.F) {
	f.Add(multistatus)
	f.Add(`<d:multistatus xmlns:d="DAV:"><d:response><d:href>/a</d:href></d:response></d:multistatus>`)
	f.Add(`<multistatus xmlns="DAV:"><response><href>/a/</href><propstat><prop><resourcetype><collection/></resourcetype></prop><status>HTTP/1.1 200 OK</status></propstat></response></multistatus>`)
	f.Fuzz(func(t *testing.T, body string) {
		entries, err := parseMultistatus(strings.NewReader(body))
		if err != nil {
			return
		}
		if len(entries) > webdavMaxEntries+1 {
			t.Fatalf("%d entries", len(entries))
		}
		for _, e := range entries {
			if e.size < 0 || (e.dir && e.size != 0) {
				t.Fatalf("entry %+v", e)
			}
			for _, s := range e.segments {
				if s == "" {
					t.Fatalf("empty part in %q", e.segments)
				}
			}
		}
	})
}
