package update

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/runnelhq/runnel/internal/update/updatetest"
)

var (
	onWindows = platform{"windows", "amd64"}
	onLinux   = platform{"linux", "amd64"}
)

func release(t testing.TB, tag string) Release {
	t.Helper()
	r, ok := NewRelease(tag, false)
	if !ok {
		t.Fatalf("invalid version %s", tag)
	}
	return r
}

func sumLine(name string, data []byte) string {
	return fmt.Sprintf("%x  %s\n", sha256.Sum256(data), name)
}

// publish serves the files of v1.3.0 from a second server, as GitHub does.
func publish(t *testing.T, files map[string][]byte) *Source {
	t.Helper()
	storage := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, ok := files[strings.TrimPrefix(r.URL.Path, "/")]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_, _ = w.Write(data)
	}))
	t.Cleanup(storage.Close)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name, ok := strings.CutPrefix(r.URL.Path, "/download/v1.3.0/")
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		http.Redirect(w, r, storage.URL+"/"+name, http.StatusFound)
	}))
	t.Cleanup(srv.Close)
	return newSource(srv.URL, "v1.2.0", strings.TrimPrefix(storage.URL, "http://"))
}

func TestDownload(t *testing.T) {
	for _, p := range []platform{onWindows, onLinux} {
		name := p.archiveName("v1.3.0")
		data := updatetest.Archive(t, name, []byte("program"))
		s := publish(t, map[string][]byte{name: data, sumsFile: []byte(sumLine("other.zip", nil) + sumLine(name, data))})
		a, err := s.downloadFor(t.Context(), release(t, "v1.3.0"), p)
		if err != nil {
			t.Fatal(err)
		}
		if string(a.program) != "program" || a.Name != name || a.Version != "v1.3.0" || !strings.HasSuffix(a.From, "/download/v1.3.0/"+name) {
			t.Errorf("archive %+v", a)
		}
		if _, err := s.downloadFor(t.Context(), release(t, "v1.9.0"), p); err == nil || !strings.Contains(err.Error(), "version v1.9.0 is not published") {
			t.Errorf("missing version: %v", err)
		}
	}
	if _, err := GitHub("v1.2.0").downloadFor(t.Context(), release(t, "v1.3.0"), platform{"linux", "arm64"}); err == nil || !strings.Contains(err.Error(), "linux/arm64") {
		t.Errorf("other processor: %v", err)
	}
}

func TestDownloadRejected(t *testing.T) {
	name := onWindows.archiveName("v1.3.0")
	data := updatetest.Archive(t, name, []byte("program"))
	otherFolder := updatetest.Archive(t, "runnel_1.1.0_windows_amd64.zip", []byte("program"))
	for _, tc := range []struct {
		name, want string
		archive    []byte
		sums       string
	}{
		{"changed archive", "does not match", append([]byte("x"), data...), sumLine(name, data)},
		{"no line", "no line for", data, sumLine(name+".txt", data)},
		{"two lines", "no valid line", data, sumLine(name, data) + sumLine(name, nil)},
		{"invalid sum", "no valid line", data, "abc  " + name + "\n"},
		{"not an archive", "cannot be read", []byte("<html>"), sumLine(name, []byte("<html>"))},
		{"archive of another version", "lacks runnel_1.3.0_windows_amd64/runnel.exe", otherFolder, sumLine(name, otherFolder)},
		{"SHA256SUMS too large", "larger than 64 KiB", data, strings.Repeat("x", maxSumsBytes+1)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := publish(t, map[string][]byte{name: tc.archive, sumsFile: []byte(tc.sums)})
			_, err := s.downloadFor(t.Context(), release(t, "v1.3.0"), onWindows)
			if _, ok := errors.AsType[RejectedError](err); !ok || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("error %v, want a rejection with %q", err, tc.want)
			}
		})
	}
}

// What keeps the archive from arriving is no rejection: nothing was there to check.
func TestDownloadFails(t *testing.T) {
	name := onWindows.archiveName("v1.3.0")
	s := publish(t, map[string][]byte{name: nil, sumsFile: nil})
	s.hosts = []string{"github.com"}
	_, err := s.downloadFor(t.Context(), release(t, "v1.3.0"), onWindows)
	if _, ok := errors.AsType[RejectedError](err); ok || err == nil || !strings.Contains(err.Error(), "redirect to another host") {
		t.Errorf("redirect: %v", err)
	}

	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, sumsFile) {
			_, _ = w.Write([]byte(sumLine(name, nil)))
			return
		}
		<-r.Context().Done()
	}))
	defer slow.Close()
	s = newSource(slow.URL, "v1.2.0")
	s.download = 100 * time.Millisecond
	if _, err := s.downloadFor(context.Background(), release(t, "v1.3.0"), onWindows); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("timeout: %v", err)
	}
}

// An archive announced or sent above the limit ends early.
func TestTooLarge(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/announced" {
			w.Header().Set("Content-Length", "2048")
		}
		_, _ = w.Write(make([]byte, 2048))
	}))
	defer srv.Close()
	s := newSource(srv.URL, "v1.2.0")
	for _, path := range []string{"/announced", "/sent"} {
		_, err := s.get(t.Context(), srv.URL+path, sameHost, 1024, time.Minute)
		if _, ok := errors.AsType[tooLargeError](err); !ok {
			t.Errorf("%s: %v", path, err)
		}
	}
}

func TestOpen(t *testing.T) {
	dir := t.TempDir()
	name := onWindows.archiveName("v1.3.0-rc.1")
	data := updatetest.Archive(t, name, []byte("program"))
	file := filepath.Join(dir, name)
	if err := os.WriteFile(file, data, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := openFor(file, onWindows); err == nil || !strings.Contains(err.Error(), "must be next to") {
		t.Errorf("without SHA256SUMS: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, sumsFile), []byte(strings.ToUpper(fmt.Sprintf("%x", sha256.Sum256(data)))+" *"+name+"\r\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	a, err := openFor(file, onWindows)
	if err != nil || a.Version != "v1.3.0-rc.1" || !a.Prerelease || string(a.program) != "program" {
		t.Errorf("open: %+v, %v", a, err)
	}
	for _, other := range []string{onLinux.archiveName("v1.3.0"), "runnel_latest_windows_amd64.zip", "flows.zip"} {
		if _, err := openFor(filepath.Join(dir, other), onWindows); err == nil || !strings.Contains(err.Error(), "not an archive of Runnel for this computer") {
			t.Errorf("%s: %v", other, err)
		}
	}
}

func FuzzNewArchive(f *testing.F) {
	for _, p := range []platform{onWindows, onLinux} {
		name := p.archiveName("v1.3.0")
		data := updatetest.Archive(f, name, []byte("program"))
		f.Add([]byte(sumLine(name, data)), data, p.os == "windows")
	}
	f.Fuzz(func(t *testing.T, sums, data []byte, windows bool) {
		p := onLinux
		if windows {
			p = onWindows
		}
		name := p.archiveName("v1.3.0")
		if _, err := checksum(sums, name); err != nil {
			if _, ok := errors.AsType[RejectedError](err); !ok {
				t.Fatalf("SHA256SUMS: %v", err)
			}
		}
		// With the right sum, so that the reader of the archive gets the data.
		if _, err := newArchive(release(t, "v1.3.0"), name, "", []byte(sumLine(name, data)), data); err != nil {
			if _, ok := errors.AsType[RejectedError](err); !ok {
				t.Fatalf("archive: %v", err)
			}
		}
	})
}
