package server

import (
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/runnelhq/runnel/internal/server/project"
)

// Binary files stay in the tree (kind binary) but are not sent to the editor: known
// extensions and content with NUL bytes are refused (415), text in UTF-16 with BOM is
// not; files over project.MaxFileSize are not read at all (422).
func TestBinaryFiles(t *testing.T) {
	dir, s := newProject(t)
	writeFile(t, filepath.Join(dir, "plugins", "demo", "bin", "demo.exe"), "MZ\x00\x00program")
	writeFile(t, filepath.Join(dir, "data", "dump.dat"), "abc\x00def")
	writeFile(t, filepath.Join(dir, "data", "utf16.yaml"), "\xff\xfea\x00:\x00 \x001\x00")
	writeFile(t, filepath.Join(dir, "data", "big.txt"), strings.Repeat("x", project.MaxFileSize+1))

	expect(t, do(t, s, "GET", "/api/v1/projects/current/tree", ""), http.StatusOK, `"kind": "binary"`)
	expect(t, do(t, s, "GET", "/api/v1/files/plugins/demo/bin/demo.exe", ""), http.StatusUnsupportedMediaType, "a binary file")
	expect(t, do(t, s, "GET", "/api/v1/files/data/dump.dat", ""), http.StatusUnsupportedMediaType, "cannot be shown in the editor")
	if rec := do(t, s, "GET", "/api/v1/files/data/utf16.yaml", ""); rec.Code != http.StatusOK {
		t.Errorf("UTF-16: %d %s", rec.Code, rec.Body)
	}
	expect(t, do(t, s, "GET", "/api/v1/files/data/big.txt", ""), http.StatusUnprocessableEntity, "too large for the editor")
}

// TestBinaryContent: a file with an unknown extension and binary content is refused like
// a program (415), and the refusal carries no content.
func TestBinaryContent(t *testing.T) {
	dir, s := newProject(t)
	writeFile(t, filepath.Join(dir, "data", "random.dat"), "\x89\x01\x02\xfe\xfd\x7f")
	writeFile(t, filepath.Join(dir, "data", "legacy.csv"), "name;Gr\xf6\xdfe\r\nM\xfcller;3\r\n")
	rec := do(t, s, "GET", "/api/v1/files/data/random.dat", "")
	expect(t, rec, http.StatusUnsupportedMediaType, "cannot be shown in the editor")
	if rec.Header().Get("ETag") != "" || strings.Contains(rec.Body.String(), "\x89") {
		t.Errorf("refusal with content: %v %q", rec.Header(), rec.Body)
	}
	if rec := do(t, s, "GET", "/api/v1/files/data/legacy.csv", ""); rec.Code != http.StatusOK {
		t.Errorf("Windows-1252: %d %s", rec.Code, rec.Body)
	}
}
