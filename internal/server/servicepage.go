package server

import (
	"bytes"
	"encoding/json"
	"io/fs"
	"net/http"
	"strings"

	"github.com/runnelhq/runnel/internal/version"
)

// ServicePage describes the Windows service for the page a browser gets on "/" while
// the editor is off (Options.NoEditor, mockup E37). The commands are complete lines
// for a console, built by the caller from the flags of the service.
type ServicePage struct {
	Name string `json:"name"`
	// Edit starts the editor next to the service (runnel serve --no-triggers …).
	Edit string `json:"edit"`
	// Uninstall and Install turn the editor on: the service is installed again with --editor.
	Uninstall string `json:"uninstall"`
	Install   string `json:"install"`
}

// servicePageData is what service.html of the editor build reads (web/src/service.ts).
type servicePageData struct {
	ServicePage
	Dir     string `json:"dir"`
	Version string `json:"version"`
}

// servicePageFile is the page in the editor build; servicePageMarker in it is replaced
// by the data of the page.
const (
	servicePageFile   = "service.html"
	servicePageMarker = "<!-- runnel:service -->"
)

// wantsPage reports whether r is a browser opening the start of the server.
func wantsPage(r *http.Request) bool {
	return (r.Method == http.MethodGet || r.Method == http.MethodHead) && r.URL.Path == "/" &&
		strings.Contains(r.Header.Get("Accept"), "text/html")
}

// isPageFile reports whether r asks for a file the page needs: its script, styles,
// fonts and logos under assets/ and the icon. They are the static build of the editor
// and carry no data of the project.
func isPageFile(r *http.Request) bool {
	return strings.HasPrefix(r.URL.Path, "/assets/") || r.URL.Path == "/favicon.svg"
}

// servePage answers a browser on "/" with the page of the service. It reports false if
// the build has no page (checkouts without a frontend build); the caller then answers
// with JSON.
func (s *Server) servePage(w http.ResponseWriter, r *http.Request) bool {
	if s.service == nil {
		return false
	}
	page, err := fs.ReadFile(s.ui, servicePageFile)
	if err != nil || !bytes.Contains(page, []byte(servicePageMarker)) {
		return false
	}
	// json.Marshal escapes <, > and &, so the data cannot end the script element.
	data, err := json.Marshal(servicePageData{ServicePage: *s.service, Dir: s.proj.Dir, Version: version.Version})
	if err != nil {
		return false
	}
	script := append([]byte(`<script type="application/json" id="runnel-service">`), data...)
	script = append(script, "</script>"...)
	page = bytes.Replace(page, []byte(servicePageMarker), script, 1)

	h := w.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Content-Security-Policy", contentSecurityPolicy)
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("Cache-Control", "no-cache")
	w.WriteHeader(http.StatusOK)
	if r.Method == http.MethodGet {
		_, _ = w.Write(page)
	}
	return true
}
