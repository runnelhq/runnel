package server

import (
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"path"
	"strings"

	"github.com/runnelhq/runnel/internal/server/reply"
	"github.com/runnelhq/runnel/internal/version"
)

// contentSecurityPolicy allows only the editor's own files and API: no scripts, styles
// or fonts from elsewhere, no framing by other pages. Images may also be blob: URLs, which
// only the editor's own scripts create: an image of the project loaded through the file
// API (R8).
const contentSecurityPolicy = "default-src 'self'; img-src 'self' data: blob:; style-src 'self' 'unsafe-inline'; " +
	"connect-src 'self'; object-src 'none'; base-uri 'none'; frame-ancestors 'none'"

// handleUI serves the embedded editor. Files under assets/ carry a content hash in
// their name and may be cached for good; everything else is revalidated. Paths
// without a file extension (client-side views) get index.html.
func (s *Server) handleUI(w http.ResponseWriter, r *http.Request) { serveUI(s.ui, w, r) }

// serveUI serves the editor files in ui; also used by Host while there is no project (R10).
func serveUI(ui fs.FS, w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		reply.Error(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	h := w.Header()
	h.Set("Content-Security-Policy", contentSecurityPolicy)
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Referrer-Policy", "no-referrer")

	name := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
	if name == "" {
		name = "index.html"
	}
	if _, err := fs.Stat(ui, name); errors.Is(err, fs.ErrNotExist) && path.Ext(name) == "" {
		name = "index.html"
	}
	if name == "index.html" {
		if _, err := fs.Stat(ui, name); err != nil {
			h.Set("Content-Type", "text/plain; charset=utf-8")
			_, _ = fmt.Fprintf(w, "Runnel server %s. This build does not include the editor "+
				"(build it with \"make web\", see docs/dev/EDITOR.md); the API is available under %s.\n",
				version.Version, APIPrefix)
			return
		}
	}
	if strings.HasPrefix(name, "assets/") {
		h.Set("Cache-Control", "public, max-age=31536000, immutable")
	} else {
		h.Set("Cache-Control", "no-cache")
	}
	http.ServeFileFS(w, r, ui, name) //nolint:gosec // ui is the embedded build of the editor, not the file system
}

func handleVersion(w http.ResponseWriter, _ *http.Request) {
	reply.JSON(w, http.StatusOK, version.Get())
}
