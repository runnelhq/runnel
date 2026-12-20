package transfer

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"golang.org/x/net/webdav"

	"github.com/runnelhq/runnel/internal/connections"
)

// webdavSession signs in to a WebDAV server in memory and returns its file system and
// the server, to stop it.
func webdavSession(t *testing.T) (*webdavFS, *httptest.Server) {
	t.Helper()
	h := &webdav.Handler{Prefix: "/dav", FileSystem: webdav.NewMemFS(), LockSystem: webdav.NewMemLS()}
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	with := map[string]any{"type": connections.TypeWebDAV, "url": srv.URL + "/dav/", "user": "runnel", "password": "pw"}
	s, err := connect(context.Background(), resolved(with))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.close)
	return s.fs.(*webdavFS), srv
}

// Folders are created level by level and deleted only when empty; a file in the way and
// the folder of the connection are refused.
func TestWebDAVFolders(t *testing.T) {
	f, _ := webdavSession(t)
	if err := f.MkdirAll("/"); err != nil {
		t.Errorf("mkdir the top: %v", err)
	}
	if err := f.MkdirAll("a/b/c"); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := f.MkdirAll("a/b"); err != nil {
		t.Errorf("mkdir existing: %v", err)
	}
	info, err := f.Stat("a/b/c")
	if err != nil || !info.IsDir() || info.Mode() != fs.ModeDir|0o755 || info.Sys() != nil {
		t.Errorf("stat: %+v %v", info, err)
	}
	if err := f.Create("a/file.txt", strings.NewReader("x")); err != nil {
		t.Fatal(err)
	}
	if info, err := f.Stat("a/file.txt"); err != nil || info.Mode() != 0o644 {
		t.Errorf("file: %+v %v", info, err)
	}
	if err := f.MkdirAll("a/file.txt"); err == nil || !strings.Contains(err.Error(), "a file with this name exists") {
		t.Errorf("file in the way: %v", err)
	}
	if err := f.RemoveDir("a/b"); err == nil || !strings.Contains(err.Error(), "the folder is not empty") {
		t.Errorf("remove a folder with content: %v", err)
	}
	if err := f.RemoveDir("a/b/c"); err != nil {
		t.Errorf("remove an empty folder: %v", err)
	}
	if err := f.RemoveDir("a/missing"); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("remove a missing folder: %v", err)
	}
	if err := f.Remove("/"); err == nil || !strings.Contains(err.Error(), "the folder of the connection cannot be deleted") {
		t.Errorf("remove the top: %v", err)
	}
	if err := f.Remove("a/missing.txt"); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("remove a missing file: %v", err)
	}
	var buf bytes.Buffer
	if err := f.Retrieve("a/missing.txt", &buf); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("retrieve a missing file: %v", err)
	}
	if err := f.Rename("a/missing.txt", "a/x.txt", true); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("rename a missing file: %v", err)
	}
	f.Chtimes("a/file.txt", time.Now()) // WebDAV cannot set it: nothing happens
	if wd, err := f.Getwd(); wd != "/" || err != nil {
		t.Errorf("getwd: %q %v", wd, err)
	}
}

// A server that no longer answers is a lost connection, after which a new session may help;
// an answer with an error status is not.
func TestWebDAVLost(t *testing.T) {
	f, srv := webdavSession(t)
	if _, err := f.Stat("missing"); err == nil || f.Lost(err) {
		t.Errorf("missing file: %v (lost %v)", err, f.Lost(err))
	}
	srv.CloseClientConnections()
	srv.Close()
	_, err := f.Stat("a.txt")
	if err == nil || !f.Lost(err) {
		t.Errorf("server stopped: %v", err)
	}
	if err != nil && strings.Contains(err.Error(), "PROPFIND") {
		t.Errorf("message with the request: %v", err)
	}
	if f.Lost(errors.New("other")) {
		t.Error("other errors are not lost")
	}
}

// unwrapURL drops the method and address that net/http puts before an error.
func TestUnwrapURL(t *testing.T) {
	inner := errors.New("connection refused")
	if u := unwrapURL(&url.Error{Op: "Get", URL: "https://user:pw@h/dav/", Err: inner}); u != inner { //nolint:errorlint // the same error, not wrapped
		t.Errorf("not unwrapped: %v", u)
	}
	if u := unwrapURL(inner); u != inner { //nolint:errorlint // the same error, not wrapped
		t.Errorf("other errors stay: %v", u)
	}
}
