// Package project gives the HTTP API of runnel serve access to the project folder: paths
// from the URL are checked, files are read and written through os.Root (no way out of
// the folder, not even through links), writes are atomic and serialized, and the
// project is loaded in the environment of the server (ADR 0031).
package project

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io/fs"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"

	"github.com/runnelhq/runnel/internal/model"
	"github.com/runnelhq/runnel/internal/server/reply"
)

// Problem is an error or warning in a file of the project, e.g. found by /validate.
type Problem struct {
	// File is relative to the project directory, with "/" as separator.
	File   string `json:"file"`
	Line   int    `json:"line,omitempty"`
	Column int    `json:"column,omitempty"`
	// Path is the YAML path of the element, e.g. "$.actions[2].with", if known.
	Path     string `json:"path,omitempty"`
	Severity string `json:"severity"`
	Message  string `json:"message"`
}

// MaxFileSize is the largest file the API accepts for writing.
const MaxFileSize = 10 << 20

// Folder is the project folder of a server.
type Folder struct {
	// Dir is the project folder as given to the server.
	Dir string
	// Root opens files only inside Dir.
	Root *os.Root
	// Environment replaces the default environment of the project; empty: none.
	Environment string
	// ScanFiles and ScanFileSize limit WalkYAML: larger files and files beyond the count
	// are left out, so that a large folder in the project cannot stall the editor.
	ScanFiles    int
	ScanFileSize int64
	// mu serializes changes to files, so that the ETag check and the write happen
	// atomically with respect to other requests of this server.
	mu sync.Mutex
}

// Open opens the project folder dir for a server in the environment env.
func Open(dir, env string) (*Folder, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	return &Folder{Dir: dir, Root: root, Environment: env, ScanFiles: 5000, ScanFileSize: 1 << 20}, nil
}

// Close closes the root of the folder.
func (f *Folder) Close() error { return f.Root.Close() }

// Lock starts a change of files; Unlock ends it.
func (f *Folder) Lock() { f.mu.Lock() }

// Unlock ends a change of files started with Lock.
func (f *Folder) Unlock() { f.mu.Unlock() }

// Load loads the project as the editor and the runs of this server see it: the
// environment of the server replaces the default environment (ADR 0031).
func (f *Folder) Load() (*model.Project, error) {
	p, err := model.LoadProject(f.Dir)
	if p != nil && f.Environment != "" {
		p.DefaultEnvironment = f.Environment
	}
	return p, err
}

// ReadFile reads a file of the project; name uses "/" as separator.
func (f *Folder) ReadFile(name string) ([]byte, error) {
	info, err := f.Root.Stat(filepath.FromSlash(name))
	if err != nil {
		return nil, err
	}
	if info.IsDir() {
		return nil, reply.Errorf(http.StatusBadRequest, "%s is a directory", name)
	}
	// The same limit as for writing: a large file is never read into memory as a whole.
	if info.Size() > MaxFileSize {
		return nil, reply.Errorf(http.StatusUnprocessableEntity, "the file is too large for the editor (%.1f MB, at most %d MB)", float64(info.Size())/(1<<20), MaxFileSize>>20)
	}
	return f.Root.ReadFile(filepath.FromSlash(name))
}

// WriteFile writes a file atomically: first to a hidden temporary file in the same
// directory, then renamed, so that a crash never leaves a half-written file.
func (f *Folder) WriteFile(name string, data []byte) error {
	native := filepath.FromSlash(name)
	dir := filepath.Dir(native)
	if err := f.Root.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp := filepath.Join(dir, ".runnel-"+randomSuffix()+".tmp")
	if err := f.Root.WriteFile(tmp, data, 0o644); err != nil {
		_ = f.Remove(tmp) // written in part, e.g. on a full disk
		return err
	}
	if err := f.Rename(tmp, native); err != nil {
		_ = f.Root.Remove(tmp)
		return err
	}
	return nil
}

// Rename moves a file or folder, replacing a file at newname (paths of the operating system).
func (f *Folder) Rename(oldname, newname string) error {
	return retry(func() error { return f.Root.Rename(oldname, newname) })
}

// Remove deletes a file or an empty folder (path of the operating system).
func (f *Folder) Remove(name string) error {
	return retry(func() error { return f.Root.Remove(name) })
}

func randomSuffix() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// ETag identifies the content of a file.
func ETag(data []byte) string {
	sum := sha256.Sum256(data)
	return `"` + hex.EncodeToString(sum[:16]) + `"`
}

// WalkYAML calls fn with every YAML file of the project (without hidden folders and
// links) within the limits of the scan; truncated reports files left out, also those of a
// folder that cannot be read. Files that cannot be read are skipped: lists show what they find, validate reports broken files.
func (f *Folder) WalkYAML(fn func(path string, data []byte)) (truncated bool, err error) {
	files := 0
	err = fs.WalkDir(f.Root.FS(), ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			if p == "." {
				return err
			}
			truncated = true
			return fs.SkipDir
		}
		if p != "." && (strings.HasPrefix(d.Name(), ".") || d.Type()&fs.ModeSymlink != 0) {
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		ext := strings.ToLower(path.Ext(p))
		if d.IsDir() || (ext != ".yaml" && ext != ".yml") {
			return nil
		}
		if files++; files > f.ScanFiles {
			truncated = true
			return fs.SkipAll
		}
		if fi, err := d.Info(); err != nil || fi.Size() > f.ScanFileSize {
			truncated = true
			return nil //nolint:nilerr // skipped, see above
		}
		data, err := fs.ReadFile(f.Root.FS(), p)
		if err != nil {
			return nil //nolint:nilerr // skipped, see above
		}
		fn(p, data)
		return nil
	})
	if errors.Is(err, fs.SkipAll) {
		err = nil
	}
	return truncated, err
}

// Path checks a path from the URL. It must be relative to the project directory,
// use "/" as separator and name no hidden entries ("." prefix) or names that Windows
// cannot store or treats specially (device names, ":", trailing dots or spaces …).
// os.Root additionally prevents escaping the project through symbolic links.
func Path(p string) (string, error) {
	if p == "" {
		return "", reply.Errorf(http.StatusBadRequest, "missing file path")
	}
	if strings.Contains(p, `\`) {
		return "", reply.Errorf(http.StatusBadRequest, `invalid path %q: use "/" as separator`, p)
	}
	for seg := range strings.SplitSeq(p, "/") {
		if err := checkSegment(seg); err != "" {
			return "", reply.Errorf(http.StatusBadRequest, "invalid path %q: %s", p, err)
		}
	}
	return p, nil
}

func checkSegment(seg string) string {
	switch {
	case seg == "" || seg == "." || seg == "..":
		return "empty, \".\" or \"..\" segments are not allowed"
	case strings.HasPrefix(seg, "."):
		return "hidden files and directories cannot be accessed"
	case strings.ContainsAny(seg, `<>:"|?*`) || strings.ContainsFunc(seg, func(r rune) bool { return r < 32 }):
		return `names must not contain < > : " | ? * or control characters`
	case strings.HasSuffix(seg, " ") || strings.HasSuffix(seg, "."):
		return "names must not end with a space or a dot"
	case isReservedName(seg):
		return "reserved Windows device name"
	}
	return ""
}

// isReservedName reports Windows device names such as CON, NUL or COM1 (also with extension).
func isReservedName(seg string) bool {
	base, _, _ := strings.Cut(strings.ToUpper(seg), ".")
	switch base {
	case "CON", "PRN", "AUX", "NUL":
		return true
	}
	if len(base) == 4 && (strings.HasPrefix(base, "COM") || strings.HasPrefix(base, "LPT")) {
		return base[3] >= '0' && base[3] <= '9'
	}
	return false
}

// Relative turns the name of a project file (absolute) into a path relative to the
// project, with "/" as separator; other names stay as they are.
func (f *Folder) Relative(file string) string {
	if !filepath.IsAbs(file) {
		return filepath.ToSlash(file)
	}
	rel, err := filepath.Rel(f.Dir, file)
	if err != nil || strings.HasPrefix(rel, "..") {
		return filepath.ToSlash(file)
	}
	return filepath.ToSlash(rel)
}
