package server

import (
	"errors"
	"net/http"
	"path/filepath"
	"strconv"

	"github.com/runnelhq/runnel/internal/server/reply"
	"github.com/runnelhq/runnel/internal/templates"
)

// templatesDir returns the cache of the template catalog in the data folder of the user,
// beside the run histories (ADR 0030, section 4); empty without a history folder.
func templatesDir(historyDir string) string {
	if historyDir == "" {
		return ""
	}
	// Histories of projects are in folders "<name>-<hash>", so this name is free.
	return filepath.Join(historyDir, "templates")
}

// handleTemplates answers GET /templates: the templates of the catalog this Runnel
// offers. Without a catalog the answer says why (problem), never with details.
func (s *Server) handleTemplates(w http.ResponseWriter, r *http.Request) {
	reply.JSON(w, http.StatusOK, s.templates.List(r.Context()))
}

// handleTemplate answers GET /templates/{id}: the files, recipe and variables of a
// template.
func (s *Server) handleTemplate(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	t, err := s.templates.Get(r.Context(), id)
	switch {
	case errors.Is(err, templates.ErrNotFound):
		reply.JSON(w, http.StatusNotFound, reply.Body{Error: "the template catalog has no template " + quoteID(id), Code: "template_not_found"})
	case err != nil:
		s.warn("template catalog: " + err.Error())
		reply.JSON(w, http.StatusBadGateway, reply.Body{Error: "the template could not be loaded from the catalog; see the server log", Code: "template_unavailable"})
	default:
		reply.JSON(w, http.StatusOK, t)
	}
}

// quoteID quotes an id for a message, shortened so a request cannot fill the answer.
func quoteID(id string) string {
	if len(id) > 60 {
		return strconv.Quote(id[:60]) + "…"
	}
	return strconv.Quote(id)
}
