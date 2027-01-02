// Package update finds newer versions of Runnel for "runnel update" (ADR 0038). Only that
// command uses it: the server, the service and the triggers never look for an update.
package update

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/runnelhq/runnel/internal/version"
)

const (
	// releasesURL lists the releases of Runnel. It is fixed: there is no setting for a mirror.
	releasesURL = "https://api.github.com/repos/runnelhq/runnel/releases"
	// pageURL is the page of a release; its tag follows.
	pageURL = "https://github.com/runnelhq/runnel/releases/tag/"

	requestTimeout = 30 * time.Second
	maxPageBytes   = 8 << 20 // one page of the list holds the notes of its releases
	perPage        = 100
	maxPages       = 10
)

// Release is a published version of Runnel.
type Release struct {
	Version    string // the tag, e.g. v1.3.0
	Prerelease bool
	number     version.Number
}

// NewRelease returns the release with the given tag; false if the tag is no version.
func NewRelease(tag string, prerelease bool) (Release, bool) {
	v, ok := version.ParseRelease(tag)
	return Release{Version: tag, Prerelease: prerelease || v.Prerelease(), number: v}, ok
}

// Page returns the address of the page of the release.
func (r Release) Page() string { return pageURL + r.Version }

// Source reads the published versions.
type Source struct {
	url       string
	userAgent string
	client    *http.Client
	timeout   time.Duration
}

// GitHub returns the releases of Runnel on GitHub as source. running is the version of
// this program; requests name nothing else of this computer.
func GitHub(running string) *Source { return newSource(releasesURL, running) }

func newSource(address, running string) *Source {
	return &Source{
		url:       address,
		userAgent: "runnel/" + running,
		// http.DefaultTransport: the proxy of the environment and the certificates of the system.
		client:  &http.Client{Transport: http.DefaultTransport, CheckRedirect: sameHost},
		timeout: requestTimeout,
	}
}

func sameHost(req *http.Request, via []*http.Request) error {
	if len(via) >= 5 {
		return errors.New("too many redirects")
	}
	if first := via[0].URL; req.URL.Host != first.Host || req.URL.Scheme != first.Scheme {
		return fmt.Errorf("redirect to another host (%s://%s)", req.URL.Scheme, req.URL.Host)
	}
	return nil
}

// Releases returns the published versions. Releases whose tag is no version are left out.
func (s *Source) Releases(ctx context.Context) ([]Release, error) {
	var list []Release
	for page := 1; page <= maxPages; page++ {
		body, err := s.page(ctx, page)
		if err != nil {
			return nil, err
		}
		found, n, err := parseReleases(body)
		if err != nil {
			return nil, err
		}
		list = append(list, found...)
		if n < perPage {
			break
		}
	}
	return list, nil
}

// page fetches one page of the list.
func (s *Source) page(ctx context.Context, page int) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()
	query := url.Values{"per_page": {strconv.Itoa(perPage)}, "page": {strconv.Itoa(page)}}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.url+"?"+query.Encode(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", s.userAgent)
	req.Header.Set("Accept", "application/vnd.github+json")
	resp, err := s.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	switch resp.StatusCode {
	case http.StatusOK:
	case http.StatusForbidden, http.StatusTooManyRequests:
		return nil, fmt.Errorf("%s answered %s: GitHub limits the requests per hour and network address, try again later", s.url, resp.Status)
	default:
		return nil, fmt.Errorf("%s answered %s", s.url, resp.Status)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxPageBytes+1))
	if err != nil {
		return nil, fmt.Errorf("reading %s: %w", s.url, err)
	}
	if len(body) > maxPageBytes {
		return nil, fmt.Errorf("the answer of %s is larger than %d MiB", s.url, maxPageBytes>>20)
	}
	return body, nil
}

// parseReleases reads a page of the list; n is the number of its entries.
func parseReleases(body []byte) (list []Release, n int, err error) {
	var entries []struct {
		Tag        string `json:"tag_name"`
		Draft      bool   `json:"draft"`
		Prerelease bool   `json:"prerelease"`
	}
	if err := json.Unmarshal(body, &entries); err != nil {
		return nil, 0, errors.New("the answer is not a list of releases")
	}
	for _, e := range entries {
		if r, ok := NewRelease(e.Tag, e.Prerelease); ok && !e.Draft {
			list = append(list, r)
		}
	}
	return list, len(entries), nil
}

// Latest returns the newest version with the major version of running, pre-releases only
// on request; nil without one.
func Latest(list []Release, running version.Number, prerelease bool) *Release {
	var latest *Release
	for i := range list {
		r := &list[i]
		if r.number.Major() != running.Major() || r.Prerelease && !prerelease {
			continue
		}
		if latest == nil || latest.number.Less(r.number) {
			latest = r
		}
	}
	return latest
}

// NewerThan reports whether r is newer than running.
func (r Release) NewerThan(running version.Number) bool { return running.Less(r.number) }
