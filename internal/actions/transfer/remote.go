package transfer

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/pkg/sftp"

	"github.com/runnelhq/runnel/internal/model"
)

const (
	// defaultTimeout limits one file (upload, download) or one listing.
	defaultTimeout = 10 * time.Minute
	// maxEntries limits the output of transfer.list: it lies in the result of the run.
	maxEntries = 10000
)

// errSkipped marks a file that exists in the target and is skipped (ifExists: skip).
var errSkipped = errors.New("skipped")

// errTooLarge marks a download larger than maxSize.
var errTooLarge = errors.New("larger than maxSize")

// timeoutOf reads the field timeout of an action.
func timeoutOf(text string) (time.Duration, error) {
	return durationOf("timeout", text, defaultTimeout)
}

// durationOf reads a duration field of an action; empty is the fallback.
func durationOf(field, text string, fallback time.Duration) (time.Duration, error) {
	if strings.TrimSpace(text) == "" {
		return fallback, nil
	}
	d, err := model.Duration(text).Value()
	if err != nil || d <= 0 {
		return 0, fmt.Errorf("%s: %q is not a duration like 30s or 10m", field, text)
	}
	return d, nil
}

// checkChoice checks the value of a field with fixed values; placeholders are checked
// when the action runs.
func checkChoice(field, v string, allowed ...string) error {
	if v == "" || slices.Contains(allowed, v) || strings.Contains(v, "${") || strings.Contains(v, "{{") {
		return nil
	}
	return fmt.Errorf("invalid %s %q (expected %s)", field, v, strings.Join(allowed[:len(allowed)-1], ", ")+" or "+allowed[len(allowed)-1])
}

// checkIfExists checks the value of ifExists, as in file.copy.
func checkIfExists(v string) error {
	switch v {
	case "", "replace", "skip", "fail":
		return nil
	}
	if strings.Contains(v, "${") || strings.Contains(v, "{{") {
		return nil
	}
	return fmt.Errorf("invalid ifExists %q (expected replace, skip or fail)", v)
}

// hasWildcard reports whether the last element of a path on the server contains wildcards.
func hasWildcard(p string) bool {
	return strings.ContainsAny(path.Base(p), "*?[")
}

// localWildcard is hasWildcard for a local path.
func localWildcard(p string) bool {
	return strings.ContainsAny(filepath.Base(p), "*?[")
}

// localName reports whether a name from the server is safe as the name of a local file:
// one element, not "." or "..", no separator, drive or reserved name (Windows).
func localName(name string) bool {
	return name != "" && name != "." && !strings.ContainsAny(name, `/\`) && filepath.IsLocal(name) &&
		(runtime.GOOS != "windows" || !deviceName(name))
}

// deviceName reports Windows device names such as CON, NUL or COM1, also with an extension:
// filepath.IsLocal accepts "con.txt", but Windows still opens the device for it.
func deviceName(name string) bool {
	base, _, _ := strings.Cut(strings.ToUpper(strings.TrimRight(name, ". ")), ".")
	base = strings.TrimRight(base, " ")
	switch base {
	case "CON", "PRN", "AUX", "NUL", "CONIN$", "CONOUT$":
		return true
	}
	return len(base) == 4 && (strings.HasPrefix(base, "COM") || strings.HasPrefix(base, "LPT")) &&
		base[3] >= '0' && base[3] <= '9'
}

// plain returns the reason of an error of the server without the prefix of the library.
func plain(err error) error {
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return errors.New("no such file or folder")
	case errors.Is(err, fs.ErrPermission):
		return errors.New("permission denied")
	}
	if se, ok := errors.AsType[*sftp.StatusError](err); ok {
		return errors.New(strings.TrimPrefix(se.Error(), "sftp: "))
	}
	if pe, ok := errors.AsType[*fs.PathError](err); ok {
		return pe.Err
	}
	return err
}

// stat returns the entry of a path on the server; a missing path is nil without error.
func (s *session) stat(p string) (fs.FileInfo, error) {
	info, err := s.fs.Stat(p)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("cannot read %q on the server: %w", p, plain(err))
	}
	return info, nil
}

// readDir returns the entries of a folder on the server sorted by name.
func (s *session) readDir(dir string) ([]fs.FileInfo, error) {
	entries, err := s.fs.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("cannot read folder %q on the server: %w", dir, plain(err))
	}
	// The library passes the base of each name; "x/.." would still come through as "..".
	for _, e := range entries {
		if n := e.Name(); n == "" || n == "." || n == ".." || strings.Contains(n, "/") {
			return nil, fmt.Errorf("the server sent the unsafe name %q in folder %q", n, dir)
		}
	}
	slices.SortFunc(entries, func(a, b fs.FileInfo) int { return strings.Compare(a.Name(), b.Name()) })
	return entries, nil
}

// entry is a file, folder or link on the server with what the server reports about it.
type entry struct {
	path string
	info fs.FileInfo
}

// match returns the entries on the server a path stands for, like file.Match: the path
// itself, or the entries of its folder whose names match the wildcards of its last
// element (case-sensitive, as on most servers; ignoring case where the server does, caps).
// Nothing found is no error.
func (s *session) match(p string) ([]string, error) {
	found, err := s.find(p, true, 0)
	out := make([]string, len(found))
	for i, e := range found {
		out[i] = e.path
	}
	return out, err
}

// find is match with the entries: with follow, links count as what they point to (a
// broken link is missing); without, as links (delete and move act on the link itself).
// More than limit entries is an error (0: no limit).
func (s *session) find(p string, follow bool, limit int) ([]entry, error) {
	if strings.TrimSpace(p) == "" {
		return nil, errors.New("no path given")
	}
	if !hasWildcard(p) {
		info, err := s.lookup(p, follow)
		if info == nil || err != nil {
			return nil, err
		}
		return []entry{{p, info}}, nil
	}
	dir, pattern := path.Split(p)
	if dir == "" {
		dir = "."
	}
	if _, err := path.Match(pattern, ""); err != nil {
		return nil, fmt.Errorf("invalid wildcard pattern %q", pattern)
	}
	if info, err := s.stat(dir); info == nil || err != nil {
		return nil, err
	}
	entries, err := s.readDir(dir)
	if err != nil {
		return nil, err
	}
	var out []entry
	for _, e := range entries {
		if !s.matchName(pattern, e.Name()) {
			continue
		}
		info := e
		if follow && e.Mode()&fs.ModeSymlink != 0 {
			if info, err = s.stat(path.Join(dir, e.Name())); err != nil {
				return nil, err
			}
			if info == nil {
				continue
			}
		}
		if limit > 0 && len(out) == limit {
			return nil, fmt.Errorf("more than %d entries on the server match %q; narrow the pattern", limit, p)
		}
		out = append(out, entry{path.Join(dir, e.Name()), info})
	}
	return out, nil
}

// lookup is stat, or lstat without follow: a missing path is nil without error.
func (s *session) lookup(p string, follow bool) (fs.FileInfo, error) {
	if follow {
		return s.stat(p)
	}
	info, err := s.fs.Lstat(p)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("cannot read %q on the server: %w", p, plain(err))
	}
	return info, nil
}

// remoteName reports whether a name from the server is safe to join to a path on the
// server: one element, not "." or "..", without / or \ (a separator on Windows servers).
func remoteName(name string) bool {
	return name != "" && name != "." && name != ".." && !strings.ContainsAny(name, `/\`)
}

// walk calls fn for the entries of a folder on the server in the order of their paths,
// with the subfolders if recursive (like filepath.WalkDir). Links are not followed.
func (s *session) walk(ctx context.Context, dir string, recursive bool, fn func(p string, info fs.FileInfo) error) error {
	entries, err := s.readDir(dir)
	if err != nil {
		return err
	}
	for _, e := range entries {
		if err := ctx.Err(); err != nil {
			return err
		}
		p := path.Join(dir, e.Name())
		if err := fn(p, e); err != nil {
			return err
		}
		if e.IsDir() && recursive {
			if err := s.walk(ctx, p, true, fn); err != nil {
				return err
			}
		}
	}
	return nil
}

// tempName returns a hidden temporary name next to a file, e.g. .a.csv.3f9a01bc.tmp.
func tempName(name string) string {
	b := make([]byte, 4)
	_, _ = rand.Read(b)
	return "." + name + "." + hex.EncodeToString(b) + ".tmp"
}

// uploadFile uploads one local file with put within timeout. When that fails, it removes
// the temporary file on the server (removeTemp); if that fails as well, the message names it.
func (s *session) uploadFile(ctx context.Context, timeout time.Duration, local string, info fs.FileInfo, remote, ifExists string) error {
	var tmp string
	err := s.within(ctx, timeout, "the upload of "+local, func() (err error) {
		tmp, err = s.put(local, info, remote, ifExists)
		return err
	})
	if err != nil && tmp != "" && s.removeTemp(ctx, tmp) != nil {
		return fmt.Errorf("%w; the temporary file %q may remain on the server", err, tmp)
	}
	return err
}

// put uploads one local file via a temporary file on the server, which it renames when
// complete (a directFS writes the file in one step instead). The file keeps its modification time. On an error, tmp is the temporary file
// that may exist on the server; uploadFile removes it.
func (s *session) put(local string, info fs.FileInfo, remote, ifExists string) (tmp string, err error) {
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("cannot upload %q: not a regular file", local)
	}
	existing, err := s.stat(remote)
	if err != nil {
		return "", err
	}
	if existing != nil {
		switch {
		case existing.IsDir():
			return "", fmt.Errorf("cannot upload %q to %q: a folder with this name exists on the server", local, remote)
		case ifExists == "skip":
			return "", errSkipped
		case ifExists != "replace":
			return "", fmt.Errorf("cannot upload %q: %q already exists on the server (set ifExists: replace or skip)", local, remote)
		}
	}
	dir := path.Dir(remote)
	if err := s.fs.MkdirAll(dir); err != nil {
		return "", fmt.Errorf("cannot create folder %q on the server: %w", dir, plain(err))
	}
	in, err := os.Open(local)
	if err != nil {
		return "", fmt.Errorf("cannot open %q: %w", local, plain(err))
	}
	defer func() { _ = in.Close() }()
	if d, ok := s.fs.(directFS); ok {
		if err := d.Put(remote, in, info.Size(), info.ModTime(), existing != nil); err != nil {
			return "", fmt.Errorf("cannot upload %q to %q: %w", local, remote, plain(err))
		}
		return "", nil
	}
	tmp = path.Join(dir, tempName(path.Base(remote)))
	if err = s.fs.Create(tmp, in); err != nil {
		return tmp, fmt.Errorf("cannot upload %q to %q: %w", local, remote, plain(err))
	}
	s.fs.Chtimes(tmp, info.ModTime())
	// The server renames the complete file; where it cannot replace in one step, the
	// existing file is removed first (ADR 0022, S57a).
	if err = s.fs.Rename(tmp, remote, existing != nil); err != nil {
		return tmp, fmt.Errorf("cannot write %q on the server: %w", remote, plain(err))
	}
	return "", nil
}

const (
	// cleanupTimeout limits removing the temporary file of a failed upload, including a new
	// connection; it applies also when the run was cancelled or its time is up.
	cleanupTimeout = 15 * time.Second
	// cleanupPause is the wait before the second try on the new connection: the server may
	// still hold the file of the broken transfer open (Windows does not remove open files).
	cleanupPause = time.Second
)

// removeTemp removes the temporary file of a failed upload, exactly this file and nothing
// else. It tries the connection of the session unless it is closed (timeout, cancelled run);
// otherwise, or if the connection broke, it signs in once more with the same connection and
// tries there, at most twice. All of it takes at most cleanupTimeout, whatever the context
// of the run says.
func (s *session) removeTemp(ctx context.Context, tmp string) error {
	cctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), cleanupTimeout)
	defer cancel()
	if !s.closed() && s.within(cctx, cleanupTimeout/3, "removing "+tmp, func() error { return removeFile(s.fs, tmp) }) == nil {
		return nil
	}
	fresh, err := dialWith(cctx, s.backend, s.conn)
	if err != nil {
		return err
	}
	defer fresh.close()
	return fresh.within(cctx, cleanupTimeout, "removing "+tmp, func() error {
		err := removeFile(fresh.fs, tmp)
		if err == nil {
			return nil
		}
		select {
		case <-cctx.Done():
			return err
		case <-time.After(cleanupPause):
		}
		return removeFile(fresh.fs, tmp)
	})
}

// removeFile removes a file on the server; a file that is not there is no error.
func removeFile(f remoteFS, p string) error {
	err := f.Remove(p)
	if err == nil {
		return nil
	}
	if _, serr := f.Stat(p); errors.Is(serr, fs.ErrNotExist) {
		return nil
	}
	return err
}

// get downloads one file via a temporary local file, which it renames when complete; at
// most limit bytes (0: no limit). The file keeps its modification time.
func (s *session) get(remote string, info fs.FileInfo, local, ifExists string, limit int64) (err error) {
	if !info.Mode().IsRegular() {
		return fmt.Errorf("cannot download %q: not a regular file", remote)
	}
	if limit > 0 && info.Size() > limit {
		return fmt.Errorf("cannot download %q: %w", remote, errTooLarge)
	}
	if t, err := os.Stat(local); err == nil {
		switch {
		case t.IsDir():
			return fmt.Errorf("cannot download %q to %q: a folder with this name exists", remote, local)
		case ifExists == "skip":
			return errSkipped
		case ifExists != "replace":
			return fmt.Errorf("cannot download %q: %q already exists (set ifExists: replace or skip)", remote, local)
		}
	}
	dir := filepath.Dir(local)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("cannot create folder %q: %w", dir, plain(err))
	}
	tmp, err := os.CreateTemp(dir, "."+filepath.Base(local)+".*.tmp")
	if err != nil {
		return fmt.Errorf("cannot write to %q: %w", dir, plain(err))
	}
	defer func() {
		if err != nil {
			_ = tmp.Close()
			_ = os.Remove(tmp.Name())
		}
	}()
	if err = s.fs.Retrieve(remote, &limitWriter{w: tmp, left: limit}); err != nil {
		if errors.Is(err, errTooLarge) {
			return fmt.Errorf("cannot download %q: %w", remote, errTooLarge)
		}
		return fmt.Errorf("cannot download %q to %q: %w", remote, local, plain(err))
	}
	if err = tmp.Close(); err != nil {
		return fmt.Errorf("cannot write %q: %w", local, plain(err))
	}
	_ = os.Chtimes(tmp.Name(), info.ModTime(), info.ModTime())
	if err = os.Rename(tmp.Name(), local); err != nil {
		return fmt.Errorf("cannot write %q: %w", local, plain(err))
	}
	return nil
}

// limitWriter fails with errTooLarge after left bytes; left 0 is no limit.
type limitWriter struct {
	w    io.Writer
	left int64
	used int64
}

func (l *limitWriter) Write(p []byte) (int, error) {
	if l.left > 0 && l.used+int64(len(p)) > l.left {
		return 0, errTooLarge
	}
	l.used += int64(len(p))
	return l.w.Write(p)
}

// list converts paths into a list for result.output.
func list(paths []string) []any {
	out := make([]any, len(paths))
	for i, p := range paths {
		out[i] = p
	}
	return out
}

func plural(n int, word string) string {
	if n == 1 {
		return word
	}
	return word + "s"
}
