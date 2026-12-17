package server

import (
	"errors"
	"net/http"
	"path/filepath"
	"strconv"

	"github.com/runnelhq/runnel/internal/model"
	"github.com/runnelhq/runnel/internal/server/reply"
	"github.com/runnelhq/runnel/internal/server/secrets"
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
	if err != nil {
		s.replyTemplateErr(w, id, err)
		return
	}
	reply.JSON(w, http.StatusOK, s.templateDetail(t))
}

// replyTemplateErr answers an error of Catalog.Get: 404 or 502, with the details in the log.
func (s *Server) replyTemplateErr(w http.ResponseWriter, id string, err error) {
	if errors.Is(err, templates.ErrNotFound) {
		reply.JSON(w, http.StatusNotFound, reply.Body{Error: "the template catalog has no template " + quoteID(id), Code: "template_not_found"})
		return
	}
	s.warn("template catalog: " + err.Error())
	reply.JSON(w, http.StatusBadGateway, reply.Body{Error: "the template could not be loaded from the catalog; see the server log", Code: "template_unavailable"})
}

// templateDetail is the answer of GET /templates/{id}: the template with the state of
// its variables in project.yaml and of its secrets per environment (E32a2).
type templateDetail struct {
	*templates.Template
	Variables []templateVariable `json:"variables"`
	Secrets   []secrets.Secret   `json:"secrets"`
}

type templateVariable struct {
	templates.Variable
	// Exists: project.yaml has the variable; creating the template leaves it as it is.
	Exists bool `json:"exists"`
}

func (s *Server) templateDetail(t *templates.Template) templateDetail {
	d := templateDetail{Template: t, Variables: []templateVariable{}}
	existing := map[string]string{}
	if p, _ := s.proj.Load(); p != nil {
		existing = p.Variables
	}
	for _, v := range t.Variables {
		_, ok := existing[v.Name]
		d.Variables = append(d.Variables, templateVariable{Variable: v, Exists: ok})
	}
	var refs []model.SecretUse
	for _, f := range t.Files {
		if uses, err := model.ScanSecrets(f.Path, []byte(f.Content)); err == nil {
			refs = append(refs, uses...)
		}
	}
	d.Secrets = s.secretAPI.States(refs)
	return d
}

// quoteID quotes an id for a message, shortened so a request cannot fill the answer.
func quoteID(id string) string {
	if len(id) > 60 {
		return strconv.Quote(id[:60]) + "…"
	}
	return strconv.Quote(id)
}
