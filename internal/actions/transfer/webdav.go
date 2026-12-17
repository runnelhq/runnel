package transfer

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"path"
	"slices"
	"strings"
	"time"
)

// propfindBody asks only for what the actions need.
const propfindBody = `<?xml version="1.0" encoding="utf-8"?>` +
	`<d:propfind xmlns:d="DAV:"><d:prop><d:resourcetype/><d:getcontentlength/><d:getlastmodified/></d:prop></d:propfind>`

// webdavFS is a folder on a WebDAV server (connection webdav, S91). Paths are relative to
// the folder of url; each call is a request of its own with Basic sign-in, and Close
// cancels those still running.
type webdavFS struct {
	client         *http.Client
	base           *url.URL // the folder of url, with / at the end
	user, password string
	ctx            context.Context
	cancel         context.CancelFunc
}

// webdavPath returns the parts of a POSIX path of the actions; none is the folder of url.
func webdavPath(p string) []string {
	if c := strings.TrimLeft(path.Clean("/"+p), "/"); c != "" {
		return strings.Split(c, "/")
	}
	return nil
}

// target returns the address of a path; a folder gets / at the end.
func (f *webdavFS) target(parts []string, dir bool) *url.URL {
	u := *f.base
	esc := make([]string, len(parts))
	for i, s := range parts {
		esc[i] = url.PathEscape(s)
	}
	raw := u.EscapedPath() + strings.Join(esc, "/")
	if dir && len(parts) > 0 {
		raw += "/"
	}
	u.Path, _ = url.PathUnescape(raw)
	u.RawPath = raw
	return &u
}

// webdavInfo is a file or folder on the server.
type webdavInfo struct {
	name string
	e    davEntry
}

func (i webdavInfo) Name() string { return i.name }
func (i webdavInfo) Size() int64  { return i.e.size }
func (i webdavInfo) Mode() fs.FileMode {
	if i.e.dir {
		return fs.ModeDir | 0o755
	}
	return 0o644
}
func (i webdavInfo) ModTime() time.Time { return i.e.mod }
func (i webdavInfo) IsDir() bool        { return i.e.dir }
func (i webdavInfo) Sys() any           { return nil }

// propfind lists a path with Depth 0 (itself) or 1 (with what is in it).
func (f *webdavFS) propfind(parts []string, depth string) ([]davEntry, error) {
	h := http.Header{"Depth": {depth}, "Content-Type": {`application/xml; charset="utf-8"`}}
	resp, err := f.do("PROPFIND", f.target(parts, depth == "1"), h, strings.NewReader(propfindBody), int64(len(propfindBody)))
	if err != nil {
		return nil, err
	}
	defer done(resp)
	if resp.StatusCode != http.StatusMultiStatus {
		return nil, statusError(resp)
	}
	return parseMultistatus(resp.Body)
}

// own returns the entry of the path itself in an answer.
func (f *webdavFS) own(entries []davEntry, parts []string) (davEntry, bool) {
	want := f.full(parts)
	for _, e := range entries {
		if slices.Equal(e.segments, want) {
			return e, true
		}
	}
	return davEntry{}, false
}

// full returns the parts of a path from the top of the server.
func (f *webdavFS) full(parts []string) []string {
	base, _ := davSegments(f.base.EscapedPath())
	return append(base, parts...)
}

// Stat reads a file or folder; there are no links.
func (f *webdavFS) Stat(p string) (fs.FileInfo, error) {
	parts := webdavPath(p)
	entries, err := f.propfind(parts, "0")
	if err != nil {
		return nil, err
	}
	e, ok := f.own(entries, parts)
	if !ok && len(entries) == 1 {
		e, ok = entries[0], true // a server that names the path differently, e.g. another case
	}
	if !ok {
		return nil, &webdavError{msg: "the server did not describe " + p}
	}
	name := "/"
	if len(parts) > 0 {
		name = parts[len(parts)-1]
	}
	return webdavInfo{name: name, e: e}, nil
}

func (f *webdavFS) Lstat(p string) (fs.FileInfo, error) { return f.Stat(p) }

// ReadDir lists a folder; names that are no single part of a path are left out.
func (f *webdavFS) ReadDir(dir string) ([]fs.FileInfo, error) {
	parts := webdavPath(dir)
	entries, err := f.propfind(parts, "1")
	if err != nil {
		return nil, err
	}
	if self, ok := f.own(entries, parts); ok && !self.dir {
		return nil, &webdavError{msg: "not a folder"}
	}
	want := f.full(parts)
	var out []fs.FileInfo
	for _, e := range entries {
		if len(e.segments) != len(want)+1 || !slices.Equal(e.segments[:len(want)], want) {
			continue
		}
		name := e.segments[len(want)]
		if name == "." || name == ".." || strings.ContainsAny(name, `/\`) {
			continue
		}
		out = append(out, webdavInfo{name: name, e: e})
	}
	return out, nil
}

// MkdirAll creates a folder and the folders above it that are missing.
func (f *webdavFS) MkdirAll(dir string) error {
	parts := webdavPath(dir)
	if len(parts) == 0 {
		return nil
	}
	info, err := f.Stat(dir)
	switch {
	case err == nil && info.IsDir():
		return nil
	case err == nil:
		return &webdavError{msg: "a file with this name exists"}
	case !errors.Is(err, fs.ErrNotExist):
		return err
	}
	if err := f.MkdirAll(path.Dir("/" + strings.Join(parts, "/"))); err != nil {
		return err
	}
	resp, err := f.do("MKCOL", f.target(parts, true), nil, nil, -1)
	if err != nil {
		return err
	}
	defer done(resp)
	// 405: created in the meantime.
	if resp.StatusCode != http.StatusCreated && resp.StatusCode != http.StatusMethodNotAllowed {
		return statusError(resp)
	}
	return nil
}

// Create writes a new file; an existing one is an error where the server checks
// If-None-Match. A local file is sent with its size, others in chunks.
func (f *webdavFS) Create(p string, r io.Reader) error {
	size := int64(-1)
	if st, ok := r.(interface{ Stat() (fs.FileInfo, error) }); ok {
		if info, err := st.Stat(); err == nil && info.Mode().IsRegular() {
			size = info.Size()
		}
	}
	resp, err := f.do(http.MethodPut, f.target(webdavPath(p), false), http.Header{"If-None-Match": {"*"}}, r, size)
	if err != nil {
		return err
	}
	defer done(resp)
	if !success(resp.StatusCode) {
		return statusError(resp)
	}
	return nil
}

// Retrieve reads a file into w.
func (f *webdavFS) Retrieve(p string, w io.Writer) error {
	resp, err := f.do(http.MethodGet, f.target(webdavPath(p), false), nil, nil, -1)
	if err != nil {
		return err
	}
	defer done(resp)
	if resp.StatusCode != http.StatusOK {
		return statusError(resp)
	}
	_, err = io.Copy(w, resp.Body)
	return err
}

// Rename moves on the server (MOVE). With replace the server replaces an existing target
// (Overwrite: T); without, an existing target is fs.ErrExist.
func (f *webdavFS) Rename(from, to string, replace bool) error {
	src := webdavPath(from)
	info, err := f.Stat(from)
	if err != nil {
		return err
	}
	overwrite := "F"
	if replace {
		overwrite = "T"
	}
	h := http.Header{"Destination": {f.target(webdavPath(to), info.IsDir()).String()}, "Overwrite": {overwrite}}
	resp, err := f.do("MOVE", f.target(src, info.IsDir()), h, nil, -1)
	if err != nil {
		return err
	}
	defer done(resp)
	if !success(resp.StatusCode) {
		return statusError(resp)
	}
	return nil
}

// Remove deletes a file.
func (f *webdavFS) Remove(p string) error { return f.remove(webdavPath(p), false) }

// RemoveDir deletes an empty folder. DELETE would remove a folder with everything in it, so
// it lists the folder first.
func (f *webdavFS) RemoveDir(p string) error {
	entries, err := f.ReadDir(p)
	if err != nil {
		return err
	}
	if len(entries) > 0 {
		return &webdavError{msg: "the folder is not empty"}
	}
	return f.remove(webdavPath(p), true)
}

func (f *webdavFS) remove(parts []string, dir bool) error {
	if len(parts) == 0 {
		return &webdavError{msg: "the folder of the connection cannot be deleted", status: http.StatusForbidden}
	}
	resp, err := f.do(http.MethodDelete, f.target(parts, dir), nil, nil, -1)
	if err != nil {
		return err
	}
	defer done(resp)
	if !success(resp.StatusCode) {
		return statusError(resp)
	}
	return nil
}

// success reports 200, 201 and 204; 207 to a DELETE or MOVE names entries that failed.
func success(status int) bool {
	return status == http.StatusOK || status == http.StatusCreated || status == http.StatusNoContent
}

// Chtimes does nothing: WebDAV cannot set the modification time.
func (f *webdavFS) Chtimes(string, time.Time) {}
func (f *webdavFS) Getwd() (string, error)    { return "/", nil }

// Lost reports a request without an answer.
func (f *webdavFS) Lost(err error) bool {
	e, ok := errors.AsType[*webdavError](err)
	return ok && e.lost
}

// Close cancels the requests still running.
func (f *webdavFS) Close() { f.cancel() }
