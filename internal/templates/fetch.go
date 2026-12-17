package templates

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// RequestTimeout is the time a request to the catalog may take.
const RequestTimeout = 10 * time.Second

// errNotModified: the catalog answered 304 to If-None-Match.
var errNotModified = errors.New("not modified")

// parseBase reads the address of the catalog: https, or http to the own computer
// (for tests); without user, query and fragment. It ends with "/".
func parseBase(s string) (*url.URL, error) {
	u, err := url.Parse(s)
	if err != nil || u.Host == "" || u.Opaque != "" {
		return nil, fmt.Errorf("invalid address of the template catalog %q (expected https://…)", s)
	}
	switch {
	case u.Scheme == "https":
	case u.Scheme == "http" && isLoopback(u.Hostname()):
	case u.Scheme == "http":
		return nil, fmt.Errorf("the template catalog %s needs https:// (http:// only to this computer)", u.Redacted())
	default:
		return nil, fmt.Errorf("invalid address of the template catalog %q (expected https://…)", s)
	}
	if u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return nil, fmt.Errorf("the address of the template catalog must not have a user, query or fragment: %s", u.Redacted())
	}
	if !strings.HasSuffix(u.Path, "/") {
		u.Path += "/"
		u.RawPath = ""
	}
	return u, nil
}

func isLoopback(host string) bool {
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// fileURL returns the address of a file of a template: <base>/<id>/<path>, each part
// escaped ({ and } as %7B and %7D).
func fileURL(base *url.URL, id, path string) *url.URL {
	parts := strings.Split(path, "/")
	esc := make([]string, 0, len(parts)+1)
	esc = append(esc, url.PathEscape(id))
	for _, p := range parts {
		esc = append(esc, url.PathEscape(p))
	}
	return base.JoinPath(esc...)
}

// newClient returns the HTTP client of the catalog: the proxy of the environment and
// the certificates of the system (http.DefaultTransport), redirects only to the same
// host and scheme.
func newClient() *http.Client {
	return &http.Client{
		Transport:     http.DefaultTransport,
		CheckRedirect: sameHost,
	}
}

func sameHost(req *http.Request, via []*http.Request) error {
	if len(via) >= 5 {
		return errors.New("too many redirects")
	}
	first := via[0].URL
	if req.URL.Host != first.Host || req.URL.Scheme != first.Scheme {
		return fmt.Errorf("redirect to another host (%s://%s)", req.URL.Scheme, req.URL.Host)
	}
	return nil
}

// get fetches an address with at most limit bytes within the timeout. With etag it
// asks for a changed file only (errNotModified otherwise) and returns the new ETag.
func (c *Catalog) get(ctx context.Context, u *url.URL, limit int64, etag string) (body []byte, newTag string, err error) {
	ctx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, "", err
	}
	req.Header.Set("User-Agent", "runnel/"+c.version)
	if etag != "" {
		req.Header.Set("If-None-Match", etag)
	}
	resp, err := c.client.Do(req)
	if err != nil {
		return nil, "", err
	}
	defer func() { _ = resp.Body.Close() }()
	switch {
	case resp.StatusCode == http.StatusNotModified && etag != "":
		return nil, etag, errNotModified
	case resp.StatusCode != http.StatusOK:
		return nil, "", fmt.Errorf("%s answered %s", u.Redacted(), resp.Status)
	case resp.ContentLength > limit:
		return nil, "", fmt.Errorf("%s is larger than %d KiB", u.Redacted(), limit>>10)
	}
	body, err = io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, "", fmt.Errorf("reading %s: %w", u.Redacted(), err)
	}
	if int64(len(body)) > limit {
		return nil, "", fmt.Errorf("%s is larger than %d KiB", u.Redacted(), limit>>10)
	}
	return body, resp.Header.Get("ETag"), nil
}
