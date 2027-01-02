package update

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/runnelhq/runnel/internal/version"
)

// newSource returns a source with a server of the test; downloads may be redirected to
// hosts.
func newSource(address, running string, hosts ...string) *Source {
	s := GitHub(running)
	s.url, s.downloads, s.hosts = address, address+"/download/", hosts
	return s
}

func entry(tag string, pre bool) string {
	return fmt.Sprintf(`{"tag_name":%q,"prerelease":%v,"body":"notes"}`, tag, pre)
}

func TestLatest(t *testing.T) {
	for _, tc := range []struct {
		name, running string
		tags          []string
		stable, pre   string
	}{
		{"stable and pre-release", "v1.2.0", []string{"v1.3.0-rc.1", "v1.2.1", "v1.2.0"}, "v1.2.1", "v1.3.0-rc.1"},
		{"numbers of pre-releases", "v1.2.0", []string{"v1.3.0-alpha.9", "v1.3.0-alpha.10", "v1.2.0"}, "v1.2.0", "v1.3.0-alpha.10"},
		{"release after its candidates", "v1.3.0-rc.2", []string{"v1.3.0-rc.2", "v1.3.0", "v1.3.0-rc.1"}, "v1.3.0", "v1.3.0"},
		{"not the next major version", "v1.2.0", []string{"v2.0.0", "v2.1.0-alpha.1", "v1.2.0"}, "v1.2.0", "v1.2.0"},
		{"order of the list does not matter", "v1.0.0", []string{"v1.1.5", "v1.10.0", "v1.9.0"}, "v1.10.0", "v1.10.0"},
		{"no stable version", "v0.1.0-alpha.1", []string{"v0.1.0-alpha.2", "v1.0.0"}, "", "v0.1.0-alpha.2"},
		{"tags that are no version", "v1.0.0", []string{"nightly", "v1", "v1.9.0-3-gabcdef1", "v1.0.0"}, "v1.0.0", "v1.0.0"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var entries []string
			for _, tag := range tc.tags {
				entries = append(entries, entry(tag, false))
			}
			list, n, err := parseReleases([]byte("[" + strings.Join(entries, ",") + "]"))
			if err != nil || n != len(tc.tags) {
				t.Fatalf("parseReleases: %d, %v", n, err)
			}
			running, _ := version.ParseRelease(tc.running)
			for pre, want := range map[bool]string{false: tc.stable, true: tc.pre} {
				got := ""
				if r := Latest(list, running, pre); r != nil {
					got = r.Version
				}
				if got != want {
					t.Errorf("latest (pre-releases %v) = %q, want %q", pre, got, want)
				}
			}
		})
	}
}

// A release marked as pre-release on GitHub is none of the stable ones, whatever its tag.
func TestLatestMarked(t *testing.T) {
	list, _, err := parseReleases([]byte("[" + entry("v1.3.0", true) + "," + entry("v1.2.0", false) +
		`,{"tag_name":"v1.4.0","draft":true}]`))
	if err != nil {
		t.Fatal(err)
	}
	running, _ := version.Parse("v1.2.0")
	if r := Latest(list, running, false); r == nil || r.Version != "v1.2.0" {
		t.Errorf("stable: %+v", r)
	}
	if r := Latest(list, running, true); r == nil || r.Version != "v1.3.0" || !r.NewerThan(running) {
		t.Errorf("with pre-releases: %+v", r)
	}
}

func TestReleasesPages(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("User-Agent"); got != "runnel/v1.2.0" {
			t.Errorf("User-Agent %q", got)
		}
		var entries []string
		switch r.URL.Query().Get("page") {
		case "1":
			for i := range perPage {
				entries = append(entries, entry(fmt.Sprintf("v2.0.0-alpha.%d", i), true))
			}
		case "2":
			entries = append(entries, entry("v1.3.0", false))
		default:
			t.Errorf("unexpected request %s", r.URL)
		}
		_, _ = fmt.Fprintf(w, "[%s]", strings.Join(entries, ","))
	}))
	defer srv.Close()
	list, err := newSource(srv.URL, "v1.2.0").Releases(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != perPage+1 || list[perPage].Version != "v1.3.0" || list[perPage].Page() != pageURL+"v1.3.0" {
		t.Errorf("%d releases, last %+v", len(list), list[len(list)-1])
	}
}

func TestReleasesRejected(t *testing.T) {
	other := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		t.Error("followed the redirect to another host")
	}))
	defer other.Close()
	for _, tc := range []struct {
		name, want string
		handler    http.HandlerFunc
	}{
		{"redirect to another host", "redirect to another host", func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, other.URL, http.StatusFound)
		}},
		{"too large", "larger than 8 MiB", func(w http.ResponseWriter, _ *http.Request) {
			chunk := make([]byte, 1<<20)
			for range maxPageBytes>>20 + 1 {
				_, _ = w.Write(chunk)
			}
		}},
		{"timeout", "deadline exceeded", func(_ http.ResponseWriter, r *http.Request) { <-r.Context().Done() }},
		{"request limit", "try again later", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusForbidden) }},
		{"error", "500", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusInternalServerError) }},
		{"not a list", "not a list of releases", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(`<html>`)) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(tc.handler)
			defer srv.Close()
			s := newSource(srv.URL, "v1.2.0")
			if tc.name == "timeout" {
				s.timeout = 100 * time.Millisecond
			}
			if _, err := s.Releases(context.Background()); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("error %v, want %q", err, tc.want)
			}
		})
	}
}

func FuzzParseReleases(f *testing.F) {
	f.Add([]byte("[" + entry("v1.3.0", false) + "," + entry("v1.4.0-rc.1", true) + "]"))
	f.Add([]byte(`[{"tag_name":"v1.0.0\u001b[31m"},{"tag_name":null},{}]`))
	running, _ := version.Parse("v1.2.0")
	f.Fuzz(func(t *testing.T, body []byte) {
		list, n, err := parseReleases(body)
		if err != nil {
			return
		}
		if len(list) > n {
			t.Fatalf("%d releases from %d entries", len(list), n)
		}
		r := Latest(list, running, false)
		if r != nil && (r.Prerelease || r.number.Major() != 1) {
			t.Fatalf("latest: %+v", r)
		}
		for _, r := range list {
			if strings.ContainsFunc(r.Version, func(c rune) bool { return c < ' ' || c > '~' }) {
				t.Fatalf("version %q with other characters", r.Version)
			}
		}
	})
}
