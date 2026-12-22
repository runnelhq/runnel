// Package templates reads the catalog of templates (ADR 0030): index.json and the files
// of a template over HTTPS from a fixed tag of runnelhq/templates, checked against
// their SHA-256 and limits, cached in the data folder of the user and checked at most
// once a day. It never runs anything; creating the files is up to the caller.
package templates

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

// DefaultURL is the catalog of Runnel 1.x: the raw files of the tag v1.
const DefaultURL = "https://raw.githubusercontent.com/runnelhq/templates/v1/"

// EnvURL names the environment variable with the address of the catalog; "off" turns
// it off. --templates-url of runnel serve takes precedence.
const EnvURL = "RUNNEL_TEMPLATES_URL"

// Off as the address turns the catalog off: the server makes no requests.
const Off = "off"

// CheckEvery is how often a cached index.json is checked for changes.
const CheckEvery = 24 * time.Hour

// retryAfter is how long after a failed check the cached state is used without asking again.
const retryAfter = 5 * time.Minute

// ErrNotFound means the catalog has no template with that id, or does not offer it.
var ErrNotFound = errors.New("template not found")

// Options configure a catalog.
type Options struct {
	// URL is the address of the catalog: empty for DefaultURL, Off for none.
	URL string
	// Dir is the folder of the cache; empty: in memory only.
	Dir string
	// Version is the running version of Runnel (minVersion, User-Agent).
	Version string
	// Warn gets the details of problems for the server log; nil: none.
	Warn func(string)
	// Client replaces the HTTP client (tests); nil: the proxy of the environment and the
	// certificates of the system.
	Client *http.Client
	// Now replaces the clock (tests).
	Now func() time.Time
}

// Catalog reads the templates of a catalog. It is safe for concurrent use.
type Catalog struct {
	base    *url.URL // nil: off
	cache   cache
	version string
	warn    func(string)
	client  *http.Client
	now     func() time.Time
	timeout time.Duration // of each request

	mu      sync.Mutex
	index   *Index
	loaded  bool      // the cache has been read
	meta    meta      // ETag and time of the last successful check
	failed  time.Time // last failed check; zero: none since
	problem string    // why there is no catalog, for the editor
}

// New returns the catalog of opts; an error for an invalid address.
func New(opts Options) (*Catalog, error) {
	c := &Catalog{cache: cache{dir: opts.Dir}, version: opts.Version, warn: opts.Warn, client: opts.Client, now: opts.Now,
		timeout: RequestTimeout}
	if c.warn == nil {
		c.warn = func(string) {}
	}
	if c.client == nil {
		c.client = newClient()
	} else if c.client.CheckRedirect == nil {
		cl := *c.client
		cl.CheckRedirect = sameHost
		c.client = &cl
	}
	if c.now == nil {
		c.now = time.Now
	}
	if c.version == "" {
		c.version = "dev"
	}
	switch addr := strings.TrimSpace(opts.URL); {
	case strings.EqualFold(addr, Off):
		return c, nil
	case addr == "":
		opts.URL = DefaultURL
	}
	base, err := parseBase(strings.TrimSpace(opts.URL))
	if err != nil {
		return nil, err
	}
	c.base = base
	return c, nil
}

// CheckURL checks an address of the catalog as New does: empty, Off or https://….
func CheckURL(addr string) error {
	addr = strings.TrimSpace(addr)
	if addr == "" || strings.EqualFold(addr, Off) {
		return nil
	}
	_, err := parseBase(addr)
	return err
}

// Summary describes a template in the list.
type Summary struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	// Kind is workflow, pipeline or solution (several files).
	Kind       string `json:"kind"`
	MinVersion string `json:"minVersion"`
}

func (e *Entry) summary() Summary {
	return Summary{ID: e.ID, Name: e.Name, Description: e.Description, Kind: e.Kind, MinVersion: e.MinVersion}
}

// List is the answer of GET /templates.
type List struct {
	// Off: the catalog is turned off (RUNNEL_TEMPLATES_URL=off).
	Off bool `json:"off,omitempty"`
	// Offline: the catalog could not be checked; the templates are the cached ones.
	Offline bool `json:"offline,omitempty"`
	// Checked is the time of the last successful check.
	Checked *time.Time `json:"checked,omitempty"`
	// Problem says why there are no templates, without internal details.
	Problem   string    `json:"problem,omitempty"`
	Templates []Summary `json:"templates"`
}

// List returns the templates this Runnel offers.
func (c *Catalog) List(ctx context.Context) List {
	if c.base == nil {
		return List{Off: true, Templates: []Summary{}}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	offline := c.refresh(ctx)
	l := List{Offline: offline && c.index != nil, Templates: []Summary{}}
	if !c.meta.Checked.IsZero() {
		checked := c.meta.Checked
		l.Checked = &checked
	}
	if c.index == nil {
		l.Problem = c.problem
		return l
	}
	for i := range c.index.Templates {
		if e := &c.index.Templates[i]; c.offered(e) {
			l.Templates = append(l.Templates, e.summary())
		}
	}
	return l
}

// Get returns a template with its files; ErrNotFound if the catalog does not offer it.
// Other errors are for the server log.
func (c *Catalog) Get(ctx context.Context, id string) (*Template, error) {
	if c.base == nil {
		return nil, ErrNotFound
	}
	c.mu.Lock()
	c.refresh(ctx)
	var entry *Entry
	if c.index != nil {
		for i := range c.index.Templates {
			if e := &c.index.Templates[i]; e.ID == id && c.offered(e) {
				cp := *e
				entry = &cp
			}
		}
	}
	c.mu.Unlock()
	if entry == nil {
		return nil, ErrNotFound
	}
	files := make(map[string][]byte, len(entry.Files))
	for _, f := range entry.Files {
		data, err := c.file(ctx, entry.ID, f)
		if err != nil {
			return nil, fmt.Errorf("template %s: %w", entry.ID, err)
		}
		files[f.Path] = data
	}
	t, err := build(entry, files)
	if err != nil {
		return nil, fmt.Errorf("template %s: %w", entry.ID, err)
	}
	return t, nil
}

// offered reports whether the catalog offers an entry here; problems go to the log once
// per check (refresh).
func (c *Catalog) offered(e *Entry) bool {
	return e.check() == nil && supports(c.version, e.MinVersion)
}

// file returns a file of a template from the cache or the catalog, checked against size
// and SHA-256.
func (c *Catalog) file(ctx context.Context, id string, f File) ([]byte, error) {
	if data := c.cache.loadFile(f.SHA256); data != nil && int64(len(data)) == f.Size {
		return data, nil
	}
	data, _, err := c.get(ctx, fileURL(c.base, id, f.Path), min(f.Size, MaxFile), "")
	if err != nil {
		return nil, err
	}
	if int64(len(data)) != f.Size || hashOf(data) != f.SHA256 {
		return nil, fmt.Errorf("file %s does not match its size and SHA-256 in index.json", f.Path)
	}
	if err := c.cache.saveFile(f.SHA256, data); err != nil {
		c.warn(fmt.Sprintf("template catalog: cannot cache %s: %v", f.Path, err))
	}
	return data, nil
}

// refresh loads the index from the cache and checks the catalog at most once in
// CheckEvery; it reports whether the last check failed. Call it with c.mu held.
func (c *Catalog) refresh(ctx context.Context) (failed bool) {
	if !c.loaded {
		c.loaded = true
		c.loadCache()
	}
	now := c.now()
	if c.index != nil && now.Sub(c.meta.Checked) < CheckEvery && now.Sub(c.meta.Checked) >= 0 {
		return false
	}
	if !c.failed.IsZero() && now.Sub(c.failed) < retryAfter && now.Sub(c.failed) >= 0 {
		return true
	}
	if err := c.check(ctx); err != nil {
		if ctx.Err() != nil {
			return true // the request was cancelled, e.g. the dialog closed: says nothing about the catalog
		}
		c.failed = now
		if errors.Is(err, errFormat) {
			c.index = nil
			c.problem = "The template catalog has a newer format; update Runnel to use it."
		} else if c.index == nil {
			c.problem = "The template catalog cannot be reached and nothing is cached; see the server log."
		}
		c.warn(fmt.Sprintf("template catalog %s: %v", c.base.Redacted(), err))
		return true
	}
	c.failed, c.problem = time.Time{}, ""
	return false
}

// check asks the catalog for index.json (If-None-Match with the cached ETag).
func (c *Catalog) check(ctx context.Context) error {
	etag := ""
	if c.index != nil {
		etag = c.meta.ETag
	}
	data, tag, err := c.get(ctx, c.base.JoinPath("index.json"), MaxIndex, etag)
	if errors.Is(err, errNotModified) {
		data = nil
	} else if err != nil {
		return err
	}
	if data != nil {
		idx, err := parseIndex(data)
		if err != nil {
			return err
		}
		c.index = idx
		c.report()
	}
	c.meta = meta{URL: c.base.String(), ETag: tag, Checked: c.now()}
	if err := c.cache.saveIndex(data, c.meta); err != nil {
		c.warn(fmt.Sprintf("template catalog: cannot write the cache: %v", err))
	}
	return nil
}

// loadCache reads the cached index of this address, if any.
func (c *Catalog) loadCache() {
	data, m, err := c.cache.loadIndex(c.base.String())
	if err != nil {
		c.warn(fmt.Sprintf("template catalog: cannot read the cache: %v", err))
		return
	}
	if data == nil {
		return
	}
	idx, err := parseIndex(data)
	if err != nil {
		return // fetched again
	}
	c.index, c.meta = idx, m
}

// report writes the templates with errors to the log, after a new index.json.
func (c *Catalog) report() {
	for i := range c.index.Templates {
		e := &c.index.Templates[i]
		if err := e.check(); err != nil && !errors.Is(err, errNotOffered) {
			c.warn(fmt.Sprintf("template catalog: template %q is not offered: %v", e.ID, err))
		}
	}
}
