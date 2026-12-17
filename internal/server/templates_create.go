package server

import (
	"errors"
	"io/fs"
	"net/http"
	"path"
	"path/filepath"
	"slices"

	"github.com/goccy/go-yaml"

	"github.com/runnelhq/runnel/internal/model"
	"github.com/runnelhq/runnel/internal/server/project"
	"github.com/runnelhq/runnel/internal/server/reply"
	"github.com/runnelhq/runnel/internal/templates"
	"github.com/runnelhq/runnel/internal/yamledit"
)

// templateRequest is the body of POST /templates/{id}.
type templateRequest struct {
	// Name replaces {name} in paths and content.
	Name string `json:"name"`
	// DryRun answers with what would be created, without writing.
	DryRun bool `json:"dryRun,omitempty"`
}

// templateResult answers POST /templates/{id}: the files and variables it creates or
// would create, and why it cannot (conflicts).
type templateResult struct {
	Created bool `json:"created"`
	// Files are the paths of the new files, relative to the project.
	Files []string `json:"files"`
	// Variables are the variables added to project.yaml; existing ones stay.
	Variables []string `json:"variables"`
	// ProjectYAML is the new text of project.yaml, if the variables change it.
	ProjectYAML string `json:"projectYaml,omitempty"`
	// Main is the file the editor opens afterwards.
	Main string `json:"main,omitempty"`
	// Conflicts say why the template cannot be created with this name.
	Conflicts []conflict `json:"conflicts,omitempty"`
}

type conflict struct {
	Path    string `json:"path"`
	Message string `json:"message"`
}

// codeTemplateConflict: a file or name of the template exists in the project.
const codeTemplateConflict = "template_conflict"

// handleCreateTemplate answers POST /templates/{id} (E32a2, ADR 0030 section 5): it
// creates the files of a template with a name and adds missing variables to
// project.yaml – all or nothing, overwriting nothing. Nothing is run.
func (s *Server) handleCreateTemplate(w http.ResponseWriter, r *http.Request) {
	var req templateRequest
	if !reply.DecodeSmall(w, r, &req) {
		return
	}
	if !templates.ValidName(req.Name) {
		reply.JSON(w, http.StatusBadRequest, reply.Body{Error: "invalid name: use lower-case letters, digits and single dashes, starting with a letter, at most 40 characters", Code: "invalid_name"})
		return
	}
	id := r.PathValue("id")
	t, err := s.templates.Get(r.Context(), id)
	if err != nil {
		s.replyTemplateErr(w, id, err)
		return
	}
	s.proj.Lock()
	defer s.proj.Unlock()
	res, files, projectYAML, err := s.planTemplate(t, req.Name)
	switch {
	case err != nil:
		reply.Err(w, err)
	case len(res.Conflicts) > 0 && !req.DryRun:
		reply.JSON(w, http.StatusConflict, struct {
			reply.Body
			templateResult
		}{reply.Body{Error: "the template cannot be created with this name: " + res.Conflicts[0].Message, Code: codeTemplateConflict}, res})
	case req.DryRun:
		reply.JSON(w, http.StatusOK, res)
	default:
		if err := s.writeTemplate(files, projectYAML); err != nil {
			s.warn("creating template " + t.ID + ": " + err.Error())
			reply.Error(w, http.StatusInternalServerError, "the files could not be written; nothing was created, see the server log")
			return
		}
		s.info("created template " + t.ID + " as " + req.Name)
		res.Created = true
		reply.JSON(w, http.StatusCreated, res)
	}
}

// planTemplate returns what creating t with name does: the files and the new text of
// project.yaml (nil: unchanged), with the conflicts. Call it with the project locked.
func (s *Server) planTemplate(t *templates.Template, name string) (templateResult, []templates.Content, []byte, error) {
	files := t.Render(name)
	res := templateResult{Files: []string{}, Variables: []string{}}
	if t.Main != "" {
		res.Main = files[slices.IndexFunc(t.Files, func(c templates.Content) bool { return c.Path == t.Main })].Path
	}
	blocks, _ := model.ScanProject(s.proj.Dir)
	for _, f := range files {
		if _, err := project.Path(f.Path); err != nil {
			s.warn("template " + t.ID + ": " + err.Error())
			return res, nil, nil, reply.Coded(http.StatusBadGateway, "template_unavailable", "the template has a path this project cannot use; see the server log")
		}
		res.Files = append(res.Files, f.Path)
		if msg := s.conflict(blocks, f.Path); msg != "" {
			res.Conflicts = append(res.Conflicts, conflict{Path: f.Path, Message: msg})
		}
	}
	projectYAML, added, err := s.addVariables(t.Variables)
	if err != nil {
		return res, nil, nil, err
	}
	res.Variables = added
	if projectYAML != nil {
		res.ProjectYAML = string(projectYAML)
	}
	return res, files, projectYAML, nil
}

// conflict says why a file of a template cannot be created: it exists, or the project
// has a building block of its kind with its name (names are unique per kind, ADR 0032).
func (s *Server) conflict(blocks *model.Blocks, p string) string {
	if _, err := s.proj.Root.Stat(filepath.FromSlash(p)); !errors.Is(err, fs.ErrNotExist) {
		return p + " exists"
	}
	kind := model.KindOf(p)
	if kind == "" {
		return ""
	}
	if b, ok := blocks.Find(kind, model.NameOf(p)); ok {
		return model.DuplicateName(kind, model.NameOf(p), []string{b.Path})
	}
	return ""
}

// addVariables returns project.yaml with the variables it lacks, line by line (comments
// stay), and their names; nil if none is missing.
func (s *Server) addVariables(vars []templates.Variable) ([]byte, []string, error) {
	if len(vars) == 0 {
		return nil, []string{}, nil
	}
	data, err := s.proj.ReadFile(model.ProjectFile)
	if err != nil {
		return nil, nil, err
	}
	var p struct {
		Variables map[string]any `yaml:"variables"`
	}
	if err := yaml.Unmarshal(data, &p); err != nil {
		return nil, nil, reply.Coded(http.StatusUnprocessableEntity, "project_invalid", "project.yaml cannot be read; fix it first")
	}
	added := []string{}
	out := data
	for _, v := range vars {
		if _, ok := p.Variables[v.Name]; ok {
			continue
		}
		if out, _, err = yamledit.EditFile(model.KindProject, model.ProjectFile, out, yamledit.FileField{Field: "variables." + v.Name, Value: v.Default}); err != nil {
			return nil, nil, reply.Coded(http.StatusUnprocessableEntity, "project_invalid", "the variables cannot be added to project.yaml: "+err.Error())
		}
		added = append(added, v.Name)
	}
	if len(added) == 0 {
		return nil, added, nil
	}
	return out, added, nil
}

// writeTemplate writes the files and then project.yaml; on an error it removes what it
// wrote (files and the folders it made), so that nothing is created.
func (s *Server) writeTemplate(files []templates.Content, projectYAML []byte) (err error) {
	var written, made []string
	defer func() {
		if err == nil {
			return
		}
		for _, p := range slices.Backward(written) {
			_ = s.proj.Root.Remove(filepath.FromSlash(p))
		}
		for _, d := range slices.Backward(made) {
			_ = s.proj.Root.Remove(filepath.FromSlash(d))
		}
	}()
	for _, f := range files {
		made = append(made, s.missingDirs(f.Path, made)...)
		if err = s.proj.WriteFile(f.Path, []byte(f.Content)); err != nil {
			return err
		}
		written = append(written, f.Path)
	}
	if projectYAML != nil {
		err = s.proj.WriteFile(model.ProjectFile, projectYAML)
	}
	return err
}

// missingDirs returns the folders of p that do not exist yet and are not in known,
// outermost first.
func (s *Server) missingDirs(p string, known []string) []string {
	var dirs []string
	for d := path.Dir(p); d != "." && d != "/"; d = path.Dir(d) {
		if slices.Contains(known, d) {
			break
		}
		if _, err := s.proj.Root.Stat(filepath.FromSlash(d)); err == nil {
			break
		}
		dirs = append(dirs, d)
	}
	slices.Reverse(dirs)
	return dirs
}
