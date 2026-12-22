package templates

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// fakeCatalog serves a catalog built from templates (id → path in the folder → content).
type fakeCatalog struct {
	t        *testing.T
	mu       sync.Mutex
	files    map[string][]byte // URL path → content
	index    Index
	requests atomic.Int32
	agent    atomic.Value
	// handle replaces the answer for a URL path, if set.
	handle func(w http.ResponseWriter, r *http.Request) bool
}

func newFake(t *testing.T) *fakeCatalog {
	return &fakeCatalog{t: t, files: map[string][]byte{}, index: Index{Format: 1}}
}

// add adds a template; files maps paths in its folder to their content.
func (f *fakeCatalog) add(e Entry, files map[string]string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, p := range sortedKeys(files) {
		data := []byte(files[p])
		e.Files = append(e.Files, File{Path: p, Size: int64(len(data)), SHA256: hashOf(data)})
		f.files["/"+e.ID+"/"+p] = data
	}
	f.index.Templates = append(f.index.Templates, e)
}

func sortedKeys(m map[string]string) []string {
	var rest []string
	for k := range m {
		if k != templateFile && k != recipeFile {
			rest = append(rest, k)
		}
	}
	slices.Sort(rest)
	return append([]string{templateFile, recipeFile}, rest...)
}

func (f *fakeCatalog) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.requests.Add(1)
	f.agent.Store(r.Header.Get("User-Agent"))
	if f.handle != nil && f.handle(w, r) {
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if r.URL.Path == "/v1/index.json" {
		data, _ := json.Marshal(f.index)
		etag := `"` + hashOf(data)[:16] + `"`
		w.Header().Set("ETag", etag)
		if r.Header.Get("If-None-Match") == etag {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		_, _ = w.Write(data)
		return
	}
	data, ok := f.files[strings.TrimPrefix(r.URL.Path, "/v1")]
	if !ok {
		http.NotFound(w, r)
		return
	}
	_, _ = w.Write(data)
}

func (f *fakeCatalog) start() string {
	srv := httptest.NewServer(f)
	f.t.Cleanup(srv.Close)
	return srv.URL + "/v1"
}

const solutionYAML = `id: orders
name: Orders
description: Imports orders.
kind: solution
minVersion: v0.1.0-alpha.23
files:
  - path: "{name}/{name}.connection.yaml"
  - path: "{name}/{name}.workflow.yaml"
  - path: "{name}/{name}.pipeline.yaml"
variables:
  - name: ORDERS_URL
    description: Address of the shop
    default: https://shop.example/
  - name: PAGES
    default: 3
future: ignored
`

func orders() (Entry, map[string]string) {
	return Entry{ID: "orders", Name: "Orders", Description: "Imports orders.", Kind: "solution", MinVersion: "v0.1.0-alpha.23"},
		map[string]string{
			templateFile:                          solutionYAML,
			recipeFile:                            "# Orders\n",
			"files/{name}/{name}.connection.yaml": "kind: Connection\n",
			"files/{name}/{name}.pipeline.yaml":   "kind: Pipeline\n",
			"files/{name}/{name}.workflow.yaml":   "kind: Workflow\npipeline: \"{name}\"\n",
		}
}

func newCatalog(t *testing.T, url, dir string) *Catalog {
	t.Helper()
	c, err := New(Options{URL: url, Dir: dir, Version: "v1.1.0", Warn: func(m string) { t.Log(m) }})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func ids(l List) string {
	var s []string
	for _, t := range l.Templates {
		s = append(s, t.ID)
	}
	return strings.Join(s, ",")
}

func TestListAndGet(t *testing.T) {
	f := newFake(t)
	f.add(orders())
	env := map[string]string{templateFile: "id: env\n", recipeFile: "#\n", "files/{name}/dev.environment.yaml": "x\n"}
	f.add(Entry{ID: "env", Name: "Env", Kind: "solution", MinVersion: "v1.0.0"}, env)
	f.add(Entry{ID: "future", Name: "Future", Kind: "solution", MinVersion: "v1.2.0"}, map[string]string{templateFile: "id: future\n", recipeFile: "#\n"})
	f.add(Entry{ID: "Bad_ID", Name: "Bad", Kind: "solution", MinVersion: "v1.0.0"}, map[string]string{templateFile: "x\n", recipeFile: "#\n"})
	f.add(Entry{ID: "escape", Name: "Escape", Kind: "solution", MinVersion: "v1.0.0"}, map[string]string{templateFile: "x\n", recipeFile: "#\n", "files/../x.yaml": "x\n"})
	c := newCatalog(t, f.start(), t.TempDir())

	l := c.List(context.Background())
	if ids(l) != "orders" || l.Offline || l.Problem != "" || l.Checked == nil {
		t.Fatalf("list = %+v", l)
	}
	if got := f.agent.Load(); got != "runnel/v1.1.0" {
		t.Errorf("User-Agent = %v", got)
	}
	tpl, err := c.Get(context.Background(), "orders")
	if err != nil {
		t.Fatal(err)
	}
	if tpl.Recipe != "# Orders\n" || tpl.Main != "{name}/{name}.workflow.yaml" || len(tpl.Files) != 3 ||
		tpl.Files[0].Path != "{name}/{name}.connection.yaml" || !strings.Contains(tpl.Files[1].Content, `pipeline: "{name}"`) {
		t.Errorf("template = %+v", tpl)
	}
	want := []Variable{{Name: "ORDERS_URL", Description: "Address of the shop", Default: "https://shop.example/"}, {Name: "PAGES", Default: "3"}}
	if got, _ := json.Marshal(tpl.Variables); string(got) != mustJSON(want) {
		t.Errorf("variables = %s", got)
	}
	for _, id := range []string{"env", "future", "Bad_ID", "escape", "missing"} {
		if _, err := c.Get(context.Background(), id); !errors.Is(err, ErrNotFound) {
			t.Errorf("Get(%s) = %v, want ErrNotFound", id, err)
		}
	}
}

func mustJSON(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

func TestGetChecksAgainstIndex(t *testing.T) {
	for _, tc := range []struct {
		name  string
		serve func(w http.ResponseWriter)
		want  string
	}{
		{"checksum", func(w http.ResponseWriter) { _, _ = w.Write([]byte("kind: Pipelinx\n")) }, "SHA-256"},
		{"too large", func(w http.ResponseWriter) { _, _ = w.Write([]byte(strings.Repeat("x", 100))) }, "larger"},
		{"declared too large", func(w http.ResponseWriter) {
			w.Header().Set("Content-Length", "2000000")
			w.WriteHeader(http.StatusOK)
		}, "larger"},
		{"missing", func(w http.ResponseWriter) { w.WriteHeader(http.StatusNotFound) }, "404"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFake(t)
			f.add(orders())
			f.handle = func(w http.ResponseWriter, r *http.Request) bool {
				if strings.HasSuffix(r.URL.Path, ".pipeline.yaml") {
					tc.serve(w)
					return true
				}
				return false
			}
			c := newCatalog(t, f.start(), t.TempDir())
			_, err := c.Get(context.Background(), "orders")
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want %q", err, tc.want)
			}
		})
	}
}

func TestFileURLEscapesBraces(t *testing.T) {
	f := newFake(t)
	f.add(orders())
	var paths []string
	var mu sync.Mutex
	f.handle = func(_ http.ResponseWriter, r *http.Request) bool {
		mu.Lock()
		paths = append(paths, r.URL.EscapedPath())
		mu.Unlock()
		return false
	}
	c := newCatalog(t, f.start(), "")
	if _, err := c.Get(context.Background(), "orders"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.Join(paths, " "), "/v1/orders/files/%7Bname%7D/%7Bname%7D.workflow.yaml") {
		t.Errorf("paths = %v", paths)
	}
}

func TestTemplateYAMLMustMatchIndex(t *testing.T) {
	for name, change := range map[string]func(map[string]string){
		"other id": func(m map[string]string) {
			m[templateFile] = strings.Replace(solutionYAML, "id: orders", "id: other", 1)
		},
		"unlisted file": func(m map[string]string) { m["files/{name}/extra.md"] = "x\n" },
		"missing file":  func(m map[string]string) { delete(m, "files/{name}/{name}.pipeline.yaml") },
		"bad variable": func(m map[string]string) {
			m[templateFile] = strings.Replace(solutionYAML, "ORDERS_URL", "orders-url", 1)
		},
		"no name": func(m map[string]string) {
			m[templateFile] = strings.Replace(solutionYAML, `"{name}/{name}.pipeline.yaml"`, "fixed.pipeline.yaml", 1)
		},
		"invalid yaml": func(m map[string]string) { m[templateFile] = "id: [" },
		"object default": func(m map[string]string) {
			m[templateFile] = strings.Replace(solutionYAML, "default: 3", "default: {a: 1}", 1)
		},
	} {
		t.Run(name, func(t *testing.T) {
			e, files := orders()
			change(files)
			f := newFake(t)
			f.add(e, files)
			if _, err := newCatalog(t, f.start(), "").Get(context.Background(), "orders"); err == nil || errors.Is(err, ErrNotFound) {
				t.Fatalf("err = %v", err)
			}
		})
	}
}

func TestCacheAndETag(t *testing.T) {
	f := newFake(t)
	f.add(orders())
	url := f.start()
	dir := t.TempDir()
	now := time.Date(2026, 12, 1, 8, 0, 0, 0, time.UTC)
	c := newCatalog(t, url, dir)
	c.now = func() time.Time { return now }

	if ids(c.List(context.Background())) != "orders" {
		t.Fatal("first list")
	}
	if _, err := c.Get(context.Background(), "orders"); err != nil {
		t.Fatal(err)
	}
	n := f.requests.Load()
	now = now.Add(time.Hour)
	if _, err := c.Get(context.Background(), "orders"); err != nil || f.requests.Load() != n {
		t.Fatalf("within a day: err %v, requests %d → %d", err, n, f.requests.Load())
	}

	// A new process uses the cache on disk without asking.
	c2 := newCatalog(t, url, dir)
	c2.now = c.now
	if ids(c2.List(context.Background())) != "orders" || f.requests.Load() != n {
		t.Fatalf("cache on disk: requests %d → %d", n, f.requests.Load())
	}

	// After a day it asks with If-None-Match and gets 304.
	now = now.Add(CheckEvery)
	var conditional atomic.Bool
	f.handle = func(_ http.ResponseWriter, r *http.Request) bool {
		if r.Header.Get("If-None-Match") != "" {
			conditional.Store(true)
		}
		return false
	}
	if l := c2.List(context.Background()); ids(l) != "orders" || l.Offline || !conditional.Load() || !l.Checked.Equal(now) {
		t.Fatalf("after a day: %+v, conditional %v", l, conditional.Load())
	}

	// Without the catalog the cached state is shown as offline, files come from the cache.
	now = now.Add(CheckEvery)
	f.handle = func(w http.ResponseWriter, _ *http.Request) bool {
		w.WriteHeader(http.StatusServiceUnavailable)
		return true
	}
	if l := c2.List(context.Background()); ids(l) != "orders" || !l.Offline || l.Problem != "" {
		t.Fatalf("offline: %+v", l)
	}
	if _, err := c2.Get(context.Background(), "orders"); err != nil {
		t.Fatalf("files from the cache: %v", err)
	}
	// It does not ask again at once.
	n = f.requests.Load()
	c2.List(context.Background())
	if f.requests.Load() != n {
		t.Error("asked again right after a failure")
	}
}

func TestCacheOfOtherAddressIsNotUsed(t *testing.T) {
	f := newFake(t)
	f.add(orders())
	dir := t.TempDir()
	newCatalog(t, f.start(), dir).List(context.Background())
	other := newFake(t)
	l := newCatalog(t, other.start(), dir).List(context.Background())
	if ids(l) != "" || l.Offline {
		t.Fatalf("list = %+v", l)
	}
}

func TestDamagedCacheFileIsFetchedAgain(t *testing.T) {
	f := newFake(t)
	f.add(orders())
	dir := t.TempDir()
	c := newCatalog(t, f.start(), dir)
	if _, err := c.Get(context.Background(), "orders"); err != nil {
		t.Fatal(err)
	}
	entries, _ := os.ReadDir(filepath.Join(dir, "files"))
	if len(entries) != 5 {
		t.Fatalf("cached files: %d", len(entries))
	}
	for _, e := range entries {
		_ = os.WriteFile(filepath.Join(dir, "files", e.Name()), []byte("damaged"), 0o600)
	}
	n := f.requests.Load()
	if _, err := c.Get(context.Background(), "orders"); err != nil {
		t.Fatal(err)
	}
	if f.requests.Load() != n+5 {
		t.Errorf("requests %d → %d, want 5 more", n, f.requests.Load())
	}
}

func TestNoCatalog(t *testing.T) {
	t.Run("unreachable", func(t *testing.T) {
		srv := httptest.NewServer(http.NotFoundHandler())
		srv.Close()
		l := newCatalog(t, srv.URL, t.TempDir()).List(context.Background())
		if l.Problem == "" || strings.Contains(l.Problem, "127.0.0.1") || len(l.Templates) != 0 || l.Templates == nil {
			t.Fatalf("list = %+v", l)
		}
	})
	t.Run("newer format", func(t *testing.T) {
		f := newFake(t)
		f.add(orders())
		f.index.Format = 2
		l := newCatalog(t, f.start(), "").List(context.Background())
		if !strings.Contains(l.Problem, "newer format") || len(l.Templates) != 0 {
			t.Fatalf("list = %+v", l)
		}
	})
	t.Run("index too large", func(t *testing.T) {
		f := newFake(t)
		f.handle = func(w http.ResponseWriter, _ *http.Request) bool {
			_, _ = w.Write([]byte(`{"format":1,"templates":[],"x":"` + strings.Repeat("x", MaxIndex) + `"}`))
			return true
		}
		if l := newCatalog(t, f.start(), "").List(context.Background()); l.Problem == "" {
			t.Fatalf("list = %+v", l)
		}
	})
	t.Run("off", func(t *testing.T) {
		c := newCatalog(t, "OFF", "")
		if l := c.List(context.Background()); !l.Off || l.Templates == nil {
			t.Fatalf("list = %+v", l)
		}
		if _, err := c.Get(context.Background(), "orders"); !errors.Is(err, ErrNotFound) {
			t.Fatal(err)
		}
	})
}

func TestTimeout(t *testing.T) {
	f := newFake(t)
	release := make(chan struct{})
	t.Cleanup(func() { close(release) })
	f.handle = func(_ http.ResponseWriter, r *http.Request) bool {
		select {
		case <-release:
		case <-r.Context().Done():
		}
		return true
	}
	c := newCatalog(t, f.start(), "")
	c.timeout = 100 * time.Millisecond
	start := time.Now()
	if l := c.List(context.Background()); l.Problem == "" {
		t.Fatalf("list = %+v", l)
	}
	if d := time.Since(start); d > 5*time.Second {
		t.Errorf("took %s", d)
	}
}

// Closing the dialog while the catalog is asked does not make it count as unreachable.
func TestCancelledRequestIsNoFailure(t *testing.T) {
	f := newFake(t)
	c := newCatalog(t, f.start(), "")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_ = c.List(ctx)
	if l := c.List(context.Background()); l.Problem != "" || l.Offline || l.Checked.IsZero() {
		t.Errorf("list after a cancelled request: %+v", l)
	}
}

func TestRedirects(t *testing.T) {
	other := newFake(t)
	other.add(orders())
	otherURL := other.start()
	f := newFake(t)
	f.add(orders())
	f.handle = func(w http.ResponseWriter, r *http.Request) bool {
		if r.URL.Path == "/v1/index.json" {
			http.Redirect(w, r, otherURL+"/index.json", http.StatusFound)
			return true
		}
		return false
	}
	var warned []string
	c, _ := New(Options{URL: f.start(), Version: "v1.1.0", Warn: func(m string) { warned = append(warned, m) }})
	if l := c.List(context.Background()); l.Problem == "" || other.requests.Load() != 0 {
		t.Fatalf("redirect to another host: %+v, requests there %d", l, other.requests.Load())
	}
	if !strings.Contains(strings.Join(warned, "\n"), "redirect to another host") {
		t.Errorf("log = %v", warned)
	}

	same := newFake(t)
	same.add(orders())
	same.handle = func(w http.ResponseWriter, r *http.Request) bool {
		if r.URL.Path == "/old/index.json" {
			http.Redirect(w, r, "/v1/index.json", http.StatusMovedPermanently)
			return true
		}
		return false
	}
	base := strings.TrimSuffix(same.start(), "/v1") + "/old"
	if ids(newCatalog(t, base, "").List(context.Background())) != "orders" {
		t.Error("redirect on the same host")
	}
}

func TestCheckURL(t *testing.T) {
	for addr, ok := range map[string]bool{
		"":                                 true,
		"off":                              true,
		"https://mirror.example/templates": true,
		"http://127.0.0.1:8080/":           true,
		"http://localhost/":                true,
		"http://[::1]/":                    true,
		"http://mirror.example/":           false,
		"ftp://mirror.example/":            false,
		"https://user:pw@mirror.example/":  false,
		"https://mirror.example/?a=1":      false,
		"mirror.example":                   false,
		"https://":                         false,
	} {
		if err := CheckURL(addr); (err == nil) != ok {
			t.Errorf("CheckURL(%q) = %v", addr, err)
		}
	}
	if err := CheckURL("https://user:secret@mirror.example/"); err == nil || strings.Contains(err.Error(), "secret") {
		t.Errorf("error shows the password: %v", err)
	}
	if _, err := New(Options{URL: "http://mirror.example/"}); err == nil {
		t.Error("New accepted http:// to another host")
	}
}

func TestSupports(t *testing.T) {
	for _, tc := range []struct {
		running, min string
		want         bool
	}{
		{"v1.1.0", "v0.1.0-alpha.23", true},
		{"v1.1.0", "v1.1.0", true},
		{"v1.1.0", "v1.1.1", false},
		{"v1.1.0-rc.1", "v1.1.0", false},
		{"v1.1.0-rc.2", "v1.1.0-rc.1", true},
		{"v0.1.0-alpha.22", "v0.1.0-alpha.23", false},
		{"v0.1.0-alpha.23-4-g0fce864", "v0.1.0-alpha.23", true},
		{"v1.0.0-alpha.10", "v1.0.0-alpha.9", true},
		{"v1.0.0-alpha", "v1.0.0-alpha.1", false},
		{"v1.0.0-1", "v1.0.0-alpha", false},
		{"dev", "v9.0.0", true},
		{"v1.1.0", "latest", false},
	} {
		if got := supports(tc.running, tc.min); got != tc.want {
			t.Errorf("supports(%s, %s) = %v", tc.running, tc.min, got)
		}
	}
}

func TestCheckPath(t *testing.T) {
	for p, ok := range map[string]bool{
		"template.yaml":                       true,
		"files/{name}/{name}.workflow.yaml":   true,
		"files/scripts/{name}.js":             true,
		"files/{name}/{name}.js":              false,
		"files/../x.yaml":                     false,
		"/files/x.yaml":                       false,
		"files/./x.yaml":                      false,
		"files/.hidden.yaml":                  false,
		"files/C:/x.yaml":                     false,
		`files\x.yaml`:                        false,
		"files/{other}.yaml":                  false,
		"files/x.exe":                         false,
		"files//x.yaml":                       false,
		"files/" + strings.Repeat("a", 300):   false,
		"files/{name}/data/{name}-input.yaml": true,
	} {
		if err := checkPath(p); (err == nil) != ok {
			t.Errorf("checkPath(%q) = %v", p, err)
		}
	}
}

func TestEntryLimits(t *testing.T) {
	base := func() Entry {
		e, files := orders()
		for _, p := range sortedKeys(files) {
			e.Files = append(e.Files, File{Path: p, Size: int64(len(files[p])), SHA256: hashOf([]byte(files[p]))})
		}
		return e
	}
	e := base()
	if err := e.check(); err != nil {
		t.Fatal(err)
	}
	for name, change := range map[string]func(*Entry){
		"large file": func(e *Entry) { e.Files[2].Size = MaxFile + 1 },
		"large sum": func(e *Entry) {
			e.Files[2].Size, e.Files[3].Size, e.Files[4].Size, e.Files[1].Size, e.Files[0].Size = MaxFile, MaxFile, MaxFile, MaxFile, 1
		},
		"many files":  func(e *Entry) { e.Files = append(e.Files, make([]File, MaxFiles)...) },
		"bad sha":     func(e *Entry) { e.Files[2].SHA256 = "ABC" },
		"twice":       func(e *Entry) { e.Files[3].Path = e.Files[2].Path },
		"case":        func(e *Entry) { e.Files[2].Path, e.Files[3].Path = "files/{name}/A.yaml", "files/{name}/a.yaml" },
		"no recipe":   func(e *Entry) { e.Files = append(e.Files[:1], e.Files[2:]...) },
		"other place": func(e *Entry) { e.Files[2].Path = "other/x.yaml" },
		"kind":        func(e *Entry) { e.Kind = "project" },
		"long id":     func(e *Entry) { e.ID = strings.Repeat("a", 41) },
		"no name":     func(e *Entry) { e.Name = " " },
		"version":     func(e *Entry) { e.MinVersion = "1.x" },
	} {
		e := base()
		change(&e)
		if err := e.check(); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}

func TestTooManyTemplates(t *testing.T) {
	idx := Index{Format: 1, Templates: make([]Entry, MaxTemplates+1)}
	data, _ := json.Marshal(idx)
	if _, err := parseIndex(data); err == nil {
		t.Fatal("no error")
	}
}

// TestRealIndex reads index.json of the catalog (tag v1, copied to testdata): every
// template is valid, and the ones with environments are the only ones left out.
func TestRealIndex(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("testdata", "index.json"))
	if err != nil {
		t.Fatal(err)
	}
	idx, err := parseIndex(data)
	if err != nil {
		t.Fatal(err)
	}
	if len(idx.Templates) < 10 {
		t.Fatalf("%d templates", len(idx.Templates))
	}
	for _, e := range idx.Templates {
		if err := e.check(); err != nil {
			t.Errorf("%s: %v", e.ID, err)
		}
		if !supports("v1.0.0", e.MinVersion) {
			t.Errorf("%s: minVersion %s above 1.0", e.ID, e.MinVersion)
		}
	}
}

func TestRender(t *testing.T) {
	tmpl := &Template{Files: []Content{
		{Path: "{name}/{name}.workflow.yaml", Content: "# {name}\nmessage: \"{{name}} {{ name }} {name}}{{name}\"\n"},
	}}
	got := tmpl.Render("orders")
	want := Content{Path: "orders/orders.workflow.yaml", Content: "# orders\nmessage: \"{{name}} {{ name }} {name}}{{name}\"\n"}
	if got[0] != want {
		t.Errorf("Render = %+v, want %+v", got[0], want)
	}
	if tmpl.Files[0].Path != "{name}/{name}.workflow.yaml" {
		t.Error("Render changed the template")
	}
}

func TestValidName(t *testing.T) {
	for name, want := range map[string]bool{
		"orders": true, "daily-orders-2": true, strings.Repeat("a", 40): true,
		"": false, "Orders": false, "2orders": false, "a--b": false, "a-": false, "a_b": false,
		"a/b": false, "..": false, "a b": false, strings.Repeat("a", 41): false,
	} {
		if got := ValidName(name); got != want {
			t.Errorf("ValidName(%q) = %v", name, got)
		}
	}
}

func TestCheckTriggers(t *testing.T) {
	for content, ok := range map[string]bool{
		"kind: Trigger\nenabled: false\n": true,
		"kind: Trigger\nenabled: true\n":  false,
		"kind: Trigger\n":                 false,
		"kind: Trigger\nenabled: [\n":     false,
	} {
		err := checkTriggers([]Content{{Path: "x/x.workflow.yaml", Content: "enabled: true\n"}, {Path: "x/x.trigger.yaml", Content: content}})
		if (err == nil) != ok {
			t.Errorf("checkTriggers(%q) = %v", content, err)
		}
	}
}
