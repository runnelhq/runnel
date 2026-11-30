package server

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/runnelhq/runnel/internal/model"
)

// MaxFileSize is the largest file the API accepts for writing.
const MaxFileSize = 10 << 20

// Entry is a file or directory of the project tree.
type Entry struct {
	Name string `json:"name"`
	// Path is relative to the project directory, with "/" as separator.
	Path string `json:"path"`
	// Type is "dir" or "file".
	Type string `json:"type"`
	// Kind tells what a file contains: workflow, pipeline, project, environment or other.
	Kind     string   `json:"kind,omitempty"`
	Size     int64    `json:"size,omitempty"`
	Children []*Entry `json:"children,omitempty"`
}

type projectInfo struct {
	Name string `json:"name"`
	Dir  string `json:"dir"`
	// Environments are the names of the environments, sorted (for the run dialog, E8a).
	Environments []string `json:"environments"`
	// DefaultEnvironment is used when a run names no environment; empty if none is set.
	DefaultEnvironment string `json:"defaultEnvironment,omitempty"`
	// History is how long ended runs are kept (S26c), for the list of runs (S26e1).
	History historyInfo `json:"history"`
	// OnError is the error workflow of the project (ADR 0027), for "Project default" in
	// the settings of workflows and pipelines (S72b); empty if none is set.
	OnError string `json:"onError,omitempty"`
	// DefaultJoin is settings.defaultJoin (ADR 0003), for the join chips and choices of the
	// editor (E26); empty if none is set (then all applies).
	DefaultJoin string `json:"defaultJoin,omitempty"`
}

type historyInfo struct {
	KeepDays int `json:"keepDays"`
	MaxRuns  int `json:"maxRuns"`
}

func (s *Server) handleProject(w http.ResponseWriter, _ *http.Request) {
	info := projectInfo{Dir: s.dir, Environments: []string{}}
	var history model.HistorySettings
	if p, _ := model.LoadProject(s.dir); p != nil {
		info.Name = p.Name
		info.Environments = p.EnvironmentNames()
		info.DefaultEnvironment = p.DefaultEnvironment
		history = p.Settings.History
		info.OnError = p.Settings.OnError
		info.DefaultJoin = string(p.Settings.DefaultJoin)
	}
	info.History.KeepDays, info.History.MaxRuns = history.Retention()
	writeJSON(w, http.StatusOK, info)
}

// handleTree lists the project directory recursively. Hidden entries (".git" …) and
// symbolic links are left out.
func (s *Server) handleTree(w http.ResponseWriter, _ *http.Request) {
	tree := &Entry{Name: filepath.Base(s.dir), Path: "", Type: "dir"}
	dirs := map[string]*Entry{".": tree}
	err := fs.WalkDir(s.root.FS(), ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if p == "." {
			return nil
		}
		if strings.HasPrefix(d.Name(), ".") || d.Type()&fs.ModeSymlink != 0 {
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		e := &Entry{Name: d.Name(), Path: p, Type: "file"}
		if d.IsDir() {
			e.Type = "dir"
			dirs[p] = e
		} else {
			e.Kind = fileKind(p)
			if info, err := d.Info(); err == nil {
				e.Size = info.Size()
			}
		}
		parent := dirs[path.Dir(p)]
		parent.Children = append(parent.Children, e)
		return nil
	})
	if err != nil {
		writeErr(w, err)
		return
	}
	sortTree(tree)
	writeJSON(w, http.StatusOK, tree)
}

// sortTree orders directories before files, each by name.
func sortTree(e *Entry) {
	slices.SortFunc(e.Children, func(a, b *Entry) int {
		if a.Type != b.Type {
			if a.Type == "dir" {
				return -1
			}
			return 1
		}
		return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})
	for _, c := range e.Children {
		sortTree(c)
	}
}

// fileKind classifies a project file by its path.
func fileKind(p string) string {
	switch {
	case strings.HasSuffix(p, ".workflow.yaml"):
		return "workflow"
	case strings.HasSuffix(p, ".pipeline.yaml"):
		return "pipeline"
	case p == model.ProjectFile:
		return "project"
	case path.Dir(p) == model.EnvironmentsDir && strings.HasSuffix(p, ".yaml"):
		return "environment"
	case model.IsTriggerFile(p):
		return "trigger"
	case path.Dir(p) == model.ConnectionsDir && strings.HasSuffix(p, ".yaml"):
		return "connection"
	case path.Base(p) == model.PluginFileName && path.Dir(path.Dir(p)) == model.PluginsDir:
		return "plugin" // plugins/<name>/plugin.yaml (S52b1)
	case strings.EqualFold(path.Ext(p), ".md"):
		return "document"
	case imageTypes[strings.ToLower(path.Ext(p))] != "":
		return "image"
	case binaryTypes[strings.ToLower(path.Ext(p))]:
		return "binary"
	}
	return "other"
}

// binaryTypes are files the editor does not open: programs, libraries, archives,
// databases and office documents, e.g. the program of a plugin (S52).
var binaryTypes = map[string]bool{
	".exe": true, ".dll": true, ".so": true, ".dylib": true, ".bin": true, ".msi": true, ".com": true, ".sys": true,
	".zip": true, ".7z": true, ".gz": true, ".tgz": true, ".tar": true, ".rar": true, ".jar": true, ".class": true, ".pyc": true,
	".db": true, ".sqlite": true, ".sqlite3": true, ".mdb": true, ".accdb": true,
	".xlsx": true, ".xls": true, ".xlsm": true, ".docx": true, ".doc": true, ".pptx": true, ".pdf": true,
}

// sniffSize is how much of a file decides whether it is text (R8).
const sniffSize = 8 << 10

// isBinary reports content the editor cannot show as text, judged by its first 8 KiB
// (R8): a NUL byte, or bytes that are neither UTF-8 nor plausible Windows-1252 text, the
// legacy encoding the editor reads and saves (K13). Text encoded as UTF-16 with a byte
// order mark is text (Fix K13), as is an empty file.
func isBinary(data []byte) bool {
	if bytes.HasPrefix(data, []byte{0xff, 0xfe}) || bytes.HasPrefix(data, []byte{0xfe, 0xff}) {
		return false
	}
	head := data[:min(len(data), sniffSize)]
	if bytes.IndexByte(head, 0) >= 0 {
		return true
	}
	if len(head) < len(data) {
		head = cutPartialRune(head)
	}
	return !utf8.Valid(head) && !isWindows1252Text(head)
}

// cutPartialRune drops a UTF-8 sequence cut off at the end of a sniffed part, so that a
// valid file is not taken for binary because its first 8 KiB end inside a character.
func cutPartialRune(b []byte) []byte {
	for i := len(b) - 1; i >= 0 && i >= len(b)-utf8.UTFMax; i-- {
		if utf8.RuneStart(b[i]) {
			if !utf8.FullRune(b[i:]) {
				return b[:i]
			}
			break
		}
	}
	return b
}

// isWindows1252Text reports bytes that read as text in Windows-1252: no control
// characters other than tab, line breaks and form feed, and none of the bytes that
// Windows-1252 leaves undefined. Binary data almost always contains some of them.
func isWindows1252Text(b []byte) bool {
	for _, c := range b {
		switch {
		case c == '\t' || c == '\n' || c == '\r' || c == '\f':
		case c < 0x20 || c == 0x7f || c == 0x81 || c == 0x8d || c == 0x8f || c == 0x90 || c == 0x9d:
			return false
		}
	}
	return true
}

func (s *Server) handleGetFile(w http.ResponseWriter, r *http.Request) {
	name, err := filePath(r.PathValue("path"))
	if err != nil {
		writeErr(w, err)
		return
	}
	data, err := s.readFile(name)
	if err != nil {
		writeErr(w, err)
		return
	}
	if fileKind(name) == "binary" || (fileKind(name) != "image" && isBinary(data)) {
		writeError(w, http.StatusUnsupportedMediaType, "a binary file (e.g. a program, an archive or a database) cannot be shown in the editor")
		return
	}
	h := w.Header()
	h.Set("ETag", etag(data))
	h.Set("Content-Type", contentType(name))
	h.Set("Cache-Control", "no-store")
	// A file of the project is data, never a page of the editor: no guessing of its type,
	// and opened directly in the browser it runs no scripts (e.g. an SVG or HTML file).
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; sandbox")
	_, _ = w.Write(data) //nolint:gosec // project data with nosniff and a sandbox CSP (above), not a page of the editor
}

// handlePutFile creates or replaces a file. Replacing requires If-Match with the
// current ETag, so that changes made in the meantime (another browser, an editor,
// git) are not overwritten; creating fails if the file already exists.
func (s *Server) handlePutFile(w http.ResponseWriter, r *http.Request) {
	name, err := filePath(r.PathValue("path"))
	if err != nil {
		writeErr(w, err)
		return
	}
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, MaxFileSize))
	if err != nil {
		if _, ok := errors.AsType[*http.MaxBytesError](err); ok {
			writeError(w, http.StatusRequestEntityTooLarge, "file is larger than 10 MiB")
			return
		}
		writeErr(w, err)
		return
	}

	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	created, err := s.checkPrecondition(name, r.Header.Get("If-Match"))
	if err != nil {
		writeErr(w, err)
		return
	}
	if err := s.writeFile(name, data); err != nil {
		writeErr(w, err)
		return
	}
	w.Header().Set("ETag", etag(data))
	status := http.StatusOK
	if created {
		status = http.StatusCreated
	}
	writeJSON(w, status, map[string]string{"path": name, "etag": etag(data)})
}

// projectFileNeeded refuses to delete, rename or move project.yaml: without it,
// "runnel serve" does not start again (or finds another project above the folder).
const projectFileNeeded = model.ProjectFile + " cannot be deleted, renamed or moved: the project needs it"

func (s *Server) handleDeleteFile(w http.ResponseWriter, r *http.Request) {
	name, err := filePath(r.PathValue("path"))
	if err != nil {
		writeErr(w, err)
		return
	}
	if name == model.ProjectFile {
		writeError(w, http.StatusConflict, projectFileNeeded)
		return
	}
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	if r.Header.Get("If-Match") == "" {
		writeError(w, http.StatusPreconditionRequired, "If-Match header with the file's ETag is required")
		return
	}
	created, err := s.checkPrecondition(name, r.Header.Get("If-Match"))
	if err == nil && created {
		err = os.ErrNotExist
	}
	if err == nil {
		err = s.root.Remove(filepath.FromSlash(name))
	}
	if err != nil {
		writeErr(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// checkPrecondition compares If-Match with the current file. It reports whether
// the file does not exist yet (and will be created).
func (s *Server) checkPrecondition(name, ifMatch string) (create bool, err error) {
	current, err := s.readFile(name)
	switch {
	case errors.Is(err, os.ErrNotExist):
		if ifMatch != "" && ifMatch != "*" {
			return false, errorf(http.StatusPreconditionFailed, "file was deleted in the meantime")
		}
		return true, nil
	case err != nil:
		return false, err
	case ifMatch == "":
		return false, errorf(http.StatusPreconditionRequired, "file exists; If-Match header with its ETag is required to replace it")
	case ifMatch != "*" && ifMatch != etag(current):
		return false, errorf(http.StatusPreconditionFailed, "file was changed in the meantime; reload it before saving")
	}
	return false, nil
}

func (s *Server) readFile(name string) ([]byte, error) {
	info, err := s.root.Stat(filepath.FromSlash(name))
	if err != nil {
		return nil, err
	}
	if info.IsDir() {
		return nil, errorf(http.StatusBadRequest, "%s is a directory", name)
	}
	// The same limit as for writing: a large file is never read into memory as a whole.
	if info.Size() > MaxFileSize {
		return nil, errorf(http.StatusUnprocessableEntity, "the file is too large for the editor (%.1f MB, at most %d MB)", float64(info.Size())/(1<<20), MaxFileSize>>20)
	}
	return s.root.ReadFile(filepath.FromSlash(name))
}

// writeFile writes a file atomically: first to a hidden temporary file in the same
// directory, then renamed, so that a crash never leaves a half-written file.
func (s *Server) writeFile(name string, data []byte) error {
	native := filepath.FromSlash(name)
	dir := filepath.Dir(native)
	if err := s.root.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp := filepath.Join(dir, ".runnel-"+randomSuffix()+".tmp")
	if err := s.root.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	if err := s.root.Rename(tmp, native); err != nil {
		_ = s.root.Remove(tmp)
		return err
	}
	return nil
}

func randomSuffix() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// etag identifies the content of a file.
func etag(data []byte) string {
	sum := sha256.Sum256(data)
	return `"` + hex.EncodeToString(sum[:16]) + `"`
}

// imageTypes are the images the editor shows (E17, R8). SVG can contain scripts: the
// editor shows it only as <img>, which runs none, and opened directly the sandbox CSP of
// handleGetFile blocks them.
var imageTypes = map[string]string{
	".png": "image/png", ".jpg": "image/jpeg", ".jpeg": "image/jpeg", ".gif": "image/gif", ".webp": "image/webp",
	".svg": "image/svg+xml",
}

func contentType(name string) string {
	if t := imageTypes[strings.ToLower(path.Ext(name))]; t != "" {
		return t
	}
	switch path.Ext(name) {
	case ".yaml", ".yml":
		return "application/yaml; charset=utf-8"
	case ".json":
		return "application/json; charset=utf-8"
	case ".txt", ".md", ".csv":
		return "text/plain; charset=utf-8"
	}
	return "application/octet-stream"
}

// filePath checks a path from the URL. It must be relative to the project directory,
// use "/" as separator and name no hidden entries ("." prefix) or names that Windows
// cannot store or treats specially (device names, ":", trailing dots or spaces …).
// os.Root additionally prevents escaping the project through symbolic links.
func filePath(p string) (string, error) {
	if p == "" {
		return "", errorf(http.StatusBadRequest, "missing file path")
	}
	if strings.Contains(p, `\`) {
		return "", errorf(http.StatusBadRequest, `invalid path %q: use "/" as separator`, p)
	}
	for seg := range strings.SplitSeq(p, "/") {
		if err := checkSegment(seg); err != "" {
			return "", errorf(http.StatusBadRequest, "invalid path %q: %s", p, err)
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
