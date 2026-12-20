package transfer

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/runnelhq/runnel/internal/action"
	"github.com/runnelhq/runnel/internal/connections"
	"github.com/runnelhq/runnel/internal/paths"
)

// s3Session signs in to the bucket of s and returns its file system.
func s3Session(t *testing.T, s *s3Server) *s3FS {
	t.Helper()
	sess, err := connect(context.Background(), resolved(s.conn()))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(sess.close)
	return sess.fs.(*s3FS)
}

// smallS3Parts makes uploads and copies in parts happen with a few bytes.
func smallS3Parts(t *testing.T, part, copyPart int64) {
	t.Helper()
	p, c := s3Part, s3CopyPart
	s3Part, s3CopyPart = part, copyPart
	t.Cleanup(func() { s3Part, s3CopyPart = p, c })
}

// The actions work against a bucket as TestRealS3 does against a real storage: folders as
// prefixes, moves as copies, uploads and copies in parts.
func TestS3Actions(t *testing.T) {
	s := newS3Server(t)
	s.page = 2 // listings in several pages
	with := s.conn()
	msg, err := Check(context.Background(), resolved(with))
	if err != nil || !strings.HasSuffix(msg, "(bucket data) as AKIATEST; the bucket can be listed") {
		t.Fatalf("Test connection: %q %v", msg, err)
	}
	roundTrip(t, with, "in/Ordner ä", false)

	project := t.TempDir()
	ctx := paths.WithBase(context.Background(), project)
	run := func(def action.Definition, args map[string]any) any {
		t.Helper()
		res, _, err := execute(ctx, t, def, with, args)
		if err != nil {
			t.Fatalf("%s: %v", def.Type, err)
		}
		return res.Output
	}
	// An empty folder is an empty object <folder>/; uploading creates no folder objects.
	run(mkdirDefinition, map[string]any{"path": "m/empty"})
	writeFile(t, project, "a.csv", "a")
	run(uploadDefinition, map[string]any{"source": "a.csv", "target": "m/in/deep/"})
	if got := s.keys("m/"); !reflect.DeepEqual(got, []string{"m/empty/", "m/in/deep/a.csv"}) {
		t.Errorf("keys: %q", got)
	}
	if out := run(listDefinition, map[string]any{"folder": "m", "include": "all"}); !reflect.DeepEqual(paths0(out), []string{"m/empty", "m/in"}) {
		t.Errorf("list: %v", out)
	}
	// Moving a file copies and deletes; case matters.
	if out := run(moveDefinition, map[string]any{"source": "m/in/deep/*.csv", "target": "m/done/"}); !reflect.DeepEqual(out, []any{"m/done/a.csv"}) {
		t.Errorf("move: %v", out)
	}
	if _, _, err := execute(ctx, t, existsDefinition, with, map[string]any{"path": "m/done/A.csv"}); err == nil {
		t.Error("exists with another case found the object")
	}
	// Moving a folder moves all objects below its prefix.
	run(moveDefinition, map[string]any{"source": "m/done", "target": "m/archive"})
	if got := s.keys("m/"); !reflect.DeepEqual(got, []string{"m/archive/a.csv", "m/empty/"}) {
		t.Errorf("after moving the folder: %q", got)
	}
	if _, _, err := execute(ctx, t, uploadDefinition, with, map[string]any{"source": "a.csv", "target": "m/archive/"}); err == nil ||
		!strings.Contains(err.Error(), "already exists") {
		t.Errorf("upload onto an existing object: %v", err)
	}
	// Moving onto an existing object only with ifExists: replace.
	s.put("m/b.csv", "b")
	if _, _, err := execute(ctx, t, moveDefinition, with, map[string]any{"source": "m/b.csv", "target": "m/archive/a.csv"}); err == nil {
		t.Error("move onto an existing object")
	}
	run(moveDefinition, map[string]any{"source": "m/b.csv", "target": "m/archive/a.csv", "ifExists": "replace"})
	if got := s.get("m/archive/a.csv"); got != "b" {
		t.Errorf("replaced: %q", got)
	}

	// Uploads and copies in parts.
	smallS3Parts(t, 1000, 1500)
	big := bytes.Repeat([]byte("0123456789abcdef"), 250) // 4000 bytes: 4 parts, 3 parts to copy
	if err := os.WriteFile(filepath.Join(project, "big.bin"), big, 0o644); err != nil {
		t.Fatal(err)
	}
	run(uploadDefinition, map[string]any{"source": "big.bin", "target": "m/big/"})
	if n := s.count("PUT m/big/big.bin?partNumber="); n != 4 {
		t.Errorf("uploaded in %d parts", n)
	}
	run(moveDefinition, map[string]any{"source": "m/big/big.bin", "target": "m/big/moved.bin"})
	if n := s.count("PUT m/big/moved.bin?partNumber="); n != 3 {
		t.Errorf("copied in %d parts", n)
	}
	run(downloadDefinition, map[string]any{"source": "m/big/moved.bin", "target": "back/"})
	if got, _ := os.ReadFile(filepath.Join(project, "back", "moved.bin")); !bytes.Equal(got, big) {
		t.Errorf("big file: %d bytes back of %d", len(got), len(big))
	}
	if u, a := s.pending(); u != 0 || len(a) != 0 {
		t.Errorf("uploads left %d, aborted %v", u, a)
	}
}

// The file system of a bucket: folders exist through their objects, names that the
// actions could not reach are left out, the top of the bucket cannot be changed.
func TestS3FS(t *testing.T) {
	s := newS3Server(t)
	for _, k := range []string{"in/a.csv", "in/sub/b.csv", "in//odd.csv", "empty/", "top.txt"} {
		s.put(k, "12345")
	}
	f := s3Session(t, s)

	info, err := f.Stat("in/a.csv")
	if err != nil || info.Name() != "a.csv" || info.Size() != 5 || info.IsDir() || info.Mode() != 0o644 || !info.ModTime().Equal(s3Time) || info.Sys() != nil {
		t.Errorf("object: %+v %v", info, err)
	}
	for _, dir := range []string{"in", "/in/sub/", "empty", "/"} {
		if info, err := f.Lstat(dir); err != nil || !info.IsDir() || info.Mode() != fs.ModeDir|0o755 {
			t.Errorf("folder %s: %+v %v", dir, info, err)
		}
	}
	if _, err := f.Stat("in/missing"); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("missing: %v", err)
	}

	entries, err := f.ReadDir("in")
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	if err != nil || !reflect.DeepEqual(names, []string{"sub", "a.csv"}) {
		t.Errorf("read dir: %q %v", names, err)
	}
	if entries, err := f.ReadDir("/"); err != nil || len(entries) != 3 {
		t.Errorf("top: %v %v", entries, err)
	}

	if err := f.MkdirAll("x/y"); err != nil {
		t.Errorf("mkdir all: %v", err)
	}
	if err := f.MakeDir("/"); err != nil {
		t.Errorf("make the top: %v", err)
	}
	if err := f.MakeDir("new"); err != nil || !s.has("new/") {
		t.Errorf("make dir: %v", err)
	}
	if err := f.Remove("/"); err == nil || !strings.Contains(err.Error(), "cannot delete the top") {
		t.Errorf("remove the top: %v", err)
	}
	if err := f.RemoveDir(""); err == nil || !strings.Contains(err.Error(), "cannot delete the top") {
		t.Errorf("remove dir the top: %v", err)
	}
	if err := f.RemoveDir("empty"); err != nil || s.has("empty/") {
		t.Errorf("remove dir: %v", err)
	}
	if err := f.Rename("/", "x", true); err == nil || !strings.Contains(err.Error(), "cannot move the top") {
		t.Errorf("rename the top: %v", err)
	}
	if err := f.Rename("nothing", "x", true); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("rename nothing: %v", err)
	}
	if err := f.Put("/", strings.NewReader("x"), 1, time.Time{}, true); err == nil || !strings.Contains(err.Error(), "no name for the object") {
		t.Errorf("put without name: %v", err)
	}
	if err := f.Put("huge", strings.NewReader("x"), s3Part*s3MaxParts+1, time.Time{}, true); err == nil || !strings.Contains(err.Error(), "the most Runnel uploads to S3") {
		t.Errorf("put too large: %v", err)
	}
	if err := f.Create("top.txt", strings.NewReader("x")); !errors.Is(err, fs.ErrExist) {
		t.Errorf("create existing: %v", err)
	}
	if err := f.Create("new.txt", strings.NewReader("new")); err != nil || s.get("new.txt") != "new" {
		t.Errorf("create: %v", err)
	}
	var buf bytes.Buffer
	if err := f.Retrieve("in/a.csv", &buf); err != nil || buf.String() != "12345" {
		t.Errorf("retrieve: %q %v", buf.String(), err)
	}
	if err := f.Retrieve("in/missing", &buf); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("retrieve missing: %v", err)
	}
	f.Chtimes("in/a.csv", time.Now()) // does nothing
	if wd, err := f.Getwd(); wd != "/" || err != nil {
		t.Errorf("getwd: %q %v", wd, err)
	}
	// Close cancels what is still running: later requests fail.
	f.Close()
	if _, err := f.Stat("in/a.csv"); !errors.Is(err, context.Canceled) {
		t.Errorf("after close: %v", err)
	}
}

// A failed upload or copy in parts is aborted, so that no parts stay at the storage; errors
// of the storage reach the caller with their message.
func TestS3PartsFail(t *testing.T) {
	smallS3Parts(t, 4, 4)
	cases := []struct {
		name   string
		fail   func(r *http.Request, key string) (int, string)
		do     func(f *s3FS) error
		code   string
		absent string // key that must not exist afterwards
	}{
		{"upload part", func(r *http.Request, _ string) (int, string) {
			if r.Method == http.MethodPut && r.URL.Query().Get("partNumber") == "2" {
				return http.StatusInternalServerError, "InternalError"
			}
			return 0, ""
		}, func(f *s3FS) error { return f.Put("up.bin", strings.NewReader("0123456789"), 10, time.Time{}, true) }, "InternalError", "up.bin"},
		{"complete upload", func(r *http.Request, _ string) (int, string) {
			if r.Method == http.MethodPost && r.URL.Query().Has("uploadId") {
				return http.StatusBadRequest, "InvalidPart"
			}
			return 0, ""
		}, func(f *s3FS) error { return f.Put("up.bin", strings.NewReader("0123456789"), -1, time.Time{}, true) }, "InvalidPart", "up.bin"},
		{"copy part", func(r *http.Request, _ string) (int, string) {
			if r.Method == http.MethodPut && r.URL.Query().Get("partNumber") == "3" {
				return http.StatusForbidden, "AccessDenied"
			}
			return 0, ""
		}, func(f *s3FS) error { return f.Rename("src.bin", "dst.bin", true) }, "AccessDenied", "dst.bin"},
		{"complete copy", func(r *http.Request, _ string) (int, string) {
			if r.Method == http.MethodPost && r.URL.Query().Has("uploadId") {
				return http.StatusBadRequest, "InvalidPart"
			}
			return 0, ""
		}, func(f *s3FS) error { return f.Rename("src.bin", "dst.bin", true) }, "InvalidPart", "dst.bin"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := newS3Server(t)
			s.put("src.bin", "0123456789")
			f := s3Session(t, s)
			s.setFail(c.fail)
			err := c.do(f)
			if err == nil || !strings.Contains(err.Error(), "message of "+c.code) {
				t.Errorf("error: %v", err)
			}
			if _, a := s.pending(); len(a) != 1 || a[0] != c.absent {
				t.Errorf("aborted %q", a)
			}
			if s.has(c.absent) {
				t.Errorf("%s exists", c.absent)
			}
			if !s.has("src.bin") {
				t.Error("source deleted")
			}
		})
	}
}

// Errors of the storage in other requests are passed on; a missing object is
// fs.ErrNotExist, a refused one fs.ErrPermission.
func TestS3RequestErrors(t *testing.T) {
	s := newS3Server(t)
	s.put("in/a.csv", "a")
	f := s3Session(t, s)
	s.setFail(func(*http.Request, string) (int, string) { return http.StatusForbidden, "AccessDenied" })
	var buf bytes.Buffer
	for name, err := range map[string]error{
		"read dir": func() error { _, err := f.ReadDir("in"); return err }(),
		"make dir": f.MakeDir("x"),
		"remove":   f.Remove("in/a.csv"),
		"retrieve": f.Retrieve("in/a.csv", &buf),
		"put":      f.Put("x", strings.NewReader("x"), 1, time.Time{}, true),
		"create":   f.Create("x", strings.NewReader("x")),
	} {
		if !errors.Is(err, fs.ErrPermission) {
			t.Errorf("%s: %v", name, err)
		}
	}
	// HEAD has no body: the status alone tells what went wrong.
	if _, err := f.Stat("in/a.csv"); !errors.Is(err, fs.ErrPermission) {
		t.Errorf("stat: %v", err)
	}
	if err := f.Rename("in/a.csv", "b.csv", true); !errors.Is(err, fs.ErrPermission) {
		t.Errorf("rename: %v", err)
	}
	// The folder of a stat is listed only when there is no object.
	s.setFail(func(r *http.Request, _ string) (int, string) {
		if r.Method == http.MethodGet {
			return http.StatusServiceUnavailable, "SlowDown"
		}
		return 0, ""
	})
	if _, err := f.Stat("in"); err == nil || !f.Lost(err) {
		t.Errorf("stat of a folder: %v", err)
	}
	if err := f.Rename("in", "out", true); err == nil || !f.Lost(err) {
		t.Errorf("move a folder: %v", err)
	}
	// A failed copy leaves the source; a failed delete after the copy leaves both.
	s.setFail(func(r *http.Request, _ string) (int, string) {
		if r.Header.Get("X-Amz-Copy-Source") != "" {
			return http.StatusForbidden, "AccessDenied"
		}
		return 0, ""
	})
	if err := f.Rename("in", "out", true); !errors.Is(err, fs.ErrPermission) || !s.has("in/a.csv") {
		t.Errorf("copy of a folder: %v", err)
	}
	s.setFail(func(r *http.Request, _ string) (int, string) {
		if r.Method == http.MethodDelete {
			return http.StatusForbidden, "AccessDenied"
		}
		return 0, ""
	})
	if err := f.Rename("in", "out", true); !errors.Is(err, fs.ErrPermission) || !s.has("in/a.csv") || !s.has("out/a.csv") {
		t.Errorf("delete after copying a folder: %v %q", err, s.keys(""))
	}
	// Whether the target exists cannot be found out: no copy.
	s.setFail(func(r *http.Request, key string) (int, string) {
		if r.Method == http.MethodHead && key == "new.csv" {
			return http.StatusForbidden, ""
		}
		return 0, ""
	})
	if err := f.Rename("in/a.csv", "new.csv", false); !errors.Is(err, fs.ErrPermission) || s.has("new.csv") {
		t.Errorf("rename without replace: %v", err)
	}
	if err := f.Rename("in/a.csv", "out/a.csv", false); !errors.Is(err, fs.ErrExist) {
		t.Errorf("rename onto an existing object: %v", err)
	}
}

// A download cut off by the storage is an error after which a new session may help.
func TestS3RetrieveCut(t *testing.T) {
	s := newS3Server(t)
	f := s3Session(t, s)
	s.put("a.csv", "first half")
	s.mu.Lock()
	s.cut = true
	s.mu.Unlock()
	var buf bytes.Buffer
	if err := f.Retrieve("a.csv", &buf); err == nil || !f.Lost(err) {
		t.Errorf("cut: %v", err)
	}
}

// dialS3Conn reads the fields of the connection first.
func TestS3ConnFields(t *testing.T) {
	_, err := connect(context.Background(), resolved(map[string]any{"type": connections.TypeS3, "bucket": "b", "accessKey": "k", "secretKey": "s", "timeout": "soon"}))
	if err == nil {
		t.Error("invalid timeout accepted")
	}
	_, err = connect(context.Background(), resolved(map[string]any{"type": connections.TypeS3, "bucket": "b", "accessKey": "k", "secretKey": "s", "unknown": 1}))
	if err == nil {
		t.Error("unknown field accepted")
	}
}
