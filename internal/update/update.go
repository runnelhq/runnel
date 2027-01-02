// Package update finds, checks and installs other versions of Runnel for "runnel update"
// (ADR 0038). Only that command uses it: the server, the service and the triggers never
// look for an update.
package update

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"time"

	"github.com/runnelhq/runnel/internal/version"
)

const (
	// releasesURL lists the releases of Runnel. It is fixed: there is no setting for a mirror.
	releasesURL = "https://api.github.com/repos/runnelhq/runnel/releases"
	// pageURL is the page of a release; its tag follows.
	pageURL = "https://github.com/runnelhq/runnel/releases/tag/"
	// downloadURL is the folder of the files of a release; its tag and the file follow.
	downloadURL = "https://github.com/runnelhq/runnel/releases/download/"

	requestTimeout = 30 * time.Second
	maxPageBytes   = 8 << 20 // one page of the list holds the notes of its releases
	perPage        = 100
	maxPages       = 10

	downloadTimeout = 10 * time.Minute
)

// downloadHosts are the hosts GitHub serves the files of a release from; a download is
// redirected to one of them.
var downloadHosts = []string{"github.com", "objects.githubusercontent.com", "release-assets.githubusercontent.com"}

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

// Source reads the published versions and their files.
type Source struct {
	url       string
	downloads string
	hosts     []string // where a download may be redirected to
	userAgent string
	timeout   time.Duration // of a request to the API or for SHA256SUMS
	download  time.Duration // of an archive
}

// GitHub returns the releases of Runnel on GitHub as source. running is the version of
// this program; requests name nothing else of this computer.
func GitHub(running string) *Source {
	return &Source{url: releasesURL, downloads: downloadURL, hosts: downloadHosts, userAgent: "runnel/" + running,
		timeout: requestTimeout, download: downloadTimeout}
}

const maxRedirects = 5

// sameHost allows redirects to the same host only.
func sameHost(req *http.Request, via []*http.Request) error {
	if len(via) >= maxRedirects {
		return errors.New("too many redirects")
	}
	if first := via[0].URL; req.URL.Host != first.Host || req.URL.Scheme != first.Scheme {
		return fmt.Errorf("redirect to another host (%s://%s)", req.URL.Scheme, req.URL.Host)
	}
	return nil
}

// downloadRedirect allows redirects to the hosts of the downloads, with the scheme of the
// first address (https).
func (s *Source) downloadRedirect(req *http.Request, via []*http.Request) error {
	if len(via) >= maxRedirects {
		return errors.New("too many redirects")
	}
	if req.URL.Scheme != via[0].URL.Scheme || !slices.Contains(s.hosts, req.URL.Host) {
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
	query := url.Values{"per_page": {strconv.Itoa(perPage)}, "page": {strconv.Itoa(page)}}
	body, err := s.get(ctx, s.url+"?"+query.Encode(), sameHost, maxPageBytes, s.timeout)
	if st, ok := errors.AsType[statusError](err); ok && (st.code == http.StatusForbidden || st.code == http.StatusTooManyRequests) {
		return nil, fmt.Errorf("%w: GitHub limits the requests per hour and network address, try again later", err)
	}
	return body, err
}

// statusError is an answer other than 200.
type statusError struct {
	address, status string
	code            int
}

func (e statusError) Error() string { return fmt.Sprintf("%s answered %s", e.address, e.status) }

// tooLargeError is an answer above its limit.
type tooLargeError struct {
	address string
	limit   int64
}

func (e tooLargeError) Error() string {
	return fmt.Sprintf("the answer of %s is larger than %s", e.address, sizeText(e.limit))
}

func sizeText(n int64) string {
	if n >= 1<<20 {
		return fmt.Sprintf("%d MiB", n>>20)
	}
	return fmt.Sprintf("%d KiB", n>>10)
}

// get fetches an address with at most limit bytes within the timeout.
func (s *Source) get(ctx context.Context, address string, redirect func(*http.Request, []*http.Request) error, limit int64, timeout time.Duration) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", s.userAgent)
	// http.DefaultTransport: the proxy of the environment and the certificates of the system.
	client := &http.Client{Transport: http.DefaultTransport, CheckRedirect: redirect}
	resp, err := client.Do(req)
	if err != nil {
		// Without the address of the last request: after a redirect it is long and signed.
		if u, ok := errors.AsType[*url.Error](err); ok {
			err = u.Err
		}
		return nil, fmt.Errorf("%s: %w", address, err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, statusError{address, resp.Status, resp.StatusCode}
	}
	if resp.ContentLength > limit {
		return nil, tooLargeError{address, limit}
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, fmt.Errorf("reading %s: %w", address, err)
	}
	if int64(len(body)) > limit {
		return nil, tooLargeError{address, limit}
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

// OlderThan reports whether r is older than running.
func (r Release) OlderThan(running version.Number) bool { return r.number.Less(running) }
