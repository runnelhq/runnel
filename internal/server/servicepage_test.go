package server

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/runnelhq/runnel/internal/actions"
)

// pageUI is a build of the editor with the page of the service (web/service.html).
var pageUI = fstest.MapFS{
	"index.html":         {Data: []byte("<!doctype html><title>editor</title>")},
	"service.html":       {Data: []byte("<!doctype html><head><!-- runnel:service --></head><body><div id=root></div></body>")},
	"assets/service.js":  {Data: []byte("console.log(1)")},
	"assets/service.css": {Data: []byte("body{}")},
	"favicon.svg":        {Data: []byte("<svg/>")},
}

func pageServer(t *testing.T, ui fstest.MapFS, page *ServicePage) http.Handler {
	t.Helper()
	dir, _ := newRunProject(t)
	s, err := New(Options{Dir: dir, Registry: actions.Builtin(), UI: ui, HistoryDir: t.TempDir(), NoEditor: true, Service: page})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s.Handler()
}

func pageRequest(h http.Handler, method, path, accept string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, "http://127.0.0.1:7300"+path, nil)
	if accept != "" {
		r.Header.Set("Accept", accept)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

const browserAccept = "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8"

// A browser on "/" of the service without the editor gets the page with the data of
// the service (mockup E37); everything else stays JSON with editor_off.
func TestServicePage(t *testing.T) {
	page := &ServicePage{Name: "runnel", Edit: `runnel serve --no-triggers --port 7310 "D:\flows\my orders"`,
		Uninstall: "runnel service uninstall", Install: `runnel service install --editor "D:\flows\my orders"`}
	h := pageServer(t, pageUI, page)

	w := pageRequest(h, http.MethodGet, "/", browserAccept)
	body := w.Body.String()
	if w.Code != http.StatusOK || !strings.HasPrefix(w.Header().Get("Content-Type"), "text/html") ||
		w.Header().Get("Content-Security-Policy") != contentSecurityPolicy || strings.Contains(body, servicePageMarker) {
		t.Fatalf("page: %d %v %s", w.Code, w.Header(), body)
	}
	m := regexp.MustCompile(`<script type="application/json" id="runnel-service">(.*?)</script>`).FindStringSubmatch(body)
	if m == nil {
		t.Fatalf("no data in %s", body)
	}
	var data servicePageData
	if err := json.Unmarshal([]byte(m[1]), &data); err != nil {
		t.Fatal(err)
	}
	if data.ServicePage != *page || data.Dir == "" || data.Version == "" {
		t.Errorf("data %+v", data)
	}

	if w := pageRequest(h, http.MethodHead, "/", browserAccept); w.Code != http.StatusOK || w.Body.Len() != 0 {
		t.Errorf("HEAD: %d %q", w.Code, w.Body.String())
	}
	for _, path := range []string{"/assets/service.js", "/assets/service.css", "/favicon.svg"} {
		if w := pageRequest(h, http.MethodGet, path, ""); w.Code != http.StatusOK {
			t.Errorf("%s: %d", path, w.Code)
		}
	}
	// The API, the editor and "/" without a browser stay JSON.
	for _, c := range []struct{ method, path, accept string }{
		{http.MethodGet, "/", ""},
		{http.MethodGet, "/", "application/json"},
		{http.MethodPost, "/", browserAccept},
		{http.MethodGet, "/index.html", browserAccept},
		{http.MethodGet, "/service.html", browserAccept},
		{http.MethodGet, "/api/v1/projects/current", browserAccept},
		{http.MethodGet, "/api/v1/triggers", browserAccept},
	} {
		w := pageRequest(h, c.method, c.path, c.accept)
		if w.Code != http.StatusNotFound || !strings.Contains(w.Body.String(), CodeEditorOff) {
			t.Errorf("%s %s (%s): %d %s", c.method, c.path, c.accept, w.Code, w.Body.String())
		}
	}
	// Other hosts (DNS rebinding) and pages of other sites get nothing.
	r := httptest.NewRequest(http.MethodGet, "http://evil.example/", nil)
	r.Header.Set("Accept", browserAccept)
	w = httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != http.StatusForbidden {
		t.Errorf("other host: %d", w.Code)
	}
}

// The data cannot end the script element or add HTML: json.Marshal escapes <, > and &.
func TestServicePageEscapes(t *testing.T) {
	h := pageServer(t, pageUI, &ServicePage{Name: `</script><script>alert(1)</script>`, Edit: "a & b", Uninstall: "<b>", Install: "x"})
	w := pageRequest(h, http.MethodGet, "/", browserAccept)
	body, _ := io.ReadAll(w.Body)
	if w.Code != http.StatusOK || strings.Count(string(body), "</script>") != 1 || strings.Contains(string(body), "<b>") ||
		strings.Contains(string(body), "a & b") {
		t.Errorf("%d %s", w.Code, body)
	}
}

// Without the description of the service (runnel serve) or without the page in the
// build (no frontend build), a browser gets JSON as well.
func TestServicePageMissing(t *testing.T) {
	for name, h := range map[string]http.Handler{
		"no service": pageServer(t, pageUI, nil),
		"no page":    pageServer(t, fstest.MapFS{}, &ServicePage{Name: "runnel"}),
	} {
		w := pageRequest(h, http.MethodGet, "/", browserAccept)
		if w.Code != http.StatusNotFound || !strings.Contains(w.Body.String(), CodeEditorOff) {
			t.Errorf("%s: %d %s", name, w.Code, w.Body.String())
		}
	}
}
