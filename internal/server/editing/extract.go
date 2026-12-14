package editing

import (
	"encoding/json"
	"errors"
	"net/http"
	"path/filepath"
	"strings"

	"github.com/runnelhq/runnel/internal/action"
	"github.com/runnelhq/runnel/internal/check"
	"github.com/runnelhq/runnel/internal/composite"
	"github.com/runnelhq/runnel/internal/model"
	"github.com/runnelhq/runnel/internal/server/files"
	"github.com/runnelhq/runnel/internal/server/project"
	"github.com/runnelhq/runnel/internal/server/reply"
	"github.com/runnelhq/runnel/internal/yamledit"
)

// Saving a selection of a workflow as a building block (E45; mockup
// design/mockups/e45-extract.html): POST /api/v1/extract moves the selected actions into
// a new composite action. Without save it only shows both files; with save it writes
// them together.

// extractRequest moves the actions IDs of the workflow at Path, as the editor shows it
// (Content), into the new composite action File.
type extractRequest struct {
	Path    string `json:"path"`
	Content string `json:"content"`
	// File is the new composite action, e.g. actions/unpack.action.yaml; its name is
	// that of the building block (the type project.<name>).
	File string `json:"file"`
	// Save writes both files; ETag is that of the saved workflow the content is based on.
	Save bool   `json:"save,omitempty"`
	ETag string `json:"etag,omitempty"`
	yamledit.Extract
}

// ExtractResponse is the result: the texts of both files with what was found, and the
// problems of the files after the change.
type ExtractResponse struct {
	yamledit.Extracted
	File string `json:"file"`
	// Errors, Warnings and Problems are those of both files after the change.
	Errors   int               `json:"errors"`
	Warnings int               `json:"warnings"`
	Problems []project.Problem `json:"problems"`
	// Saved tells that both files were written; ETag is then that of the workflow.
	Saved bool   `json:"saved"`
	ETag  string `json:"etag,omitempty"`
}

// RefusedResponse tells why a selection cannot be moved.
type RefusedResponse struct {
	Error string `json:"error"`
	yamledit.Refusal
}

// Extract answers POST /api/v1/extract.
func (api *API) Extract(w http.ResponseWriter, r *http.Request) {
	var req extractRequest
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, project.MaxFileSize+64*1024))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil {
		if _, ok := errors.AsType[*http.MaxBytesError](err); ok {
			reply.Error(w, http.StatusRequestEntityTooLarge, "the request is too large")
			return
		}
		reply.Error(w, http.StatusBadRequest, "invalid request: "+err.Error())
		return
	}
	if err := req.paths(); err != nil {
		reply.Err(w, err)
		return
	}
	if req.Save {
		// The checks and the writing see the same files.
		api.Proj.Lock()
		defer api.Proj.Unlock()
	}
	res, err := api.extract(&req)
	if err == nil && req.Save {
		err = api.saveExtracted(&req, &res)
	}
	if err != nil {
		api.extractError(w, err)
		return
	}
	reply.JSON(w, http.StatusOK, res)
}

// paths checks the paths of the request and the name of the building block.
func (req *extractRequest) paths() error {
	var err error
	if req.Path, err = project.Path(req.Path); err != nil {
		return err
	}
	if files.Kind(req.Path) != "workflow" {
		return reply.Errorf(http.StatusBadRequest, "only actions of workflows (*.workflow.yaml) can be saved as a building block")
	}
	if req.File, err = project.Path(req.File); err != nil {
		return err
	}
	if files.Kind(req.File) != "action" {
		return reply.Errorf(http.StatusBadRequest, "the new file must be a composite action (<name>.action.yaml)")
	}
	switch name := model.NameOf(req.File); {
	case req.Name == "":
		req.Name = name
	case req.Name != name:
		return reply.Errorf(http.StatusBadRequest, "the name %q does not match the file %s", req.Name, req.File)
	}
	if req.Save && req.ETag == "" {
		return reply.Errorf(http.StatusPreconditionRequired, "saving needs the ETag of the workflow")
	}
	return nil
}

// extract moves the selection and checks both files against the project.
func (api *API) extract(req *extractRequest) (ExtractResponse, error) {
	blocks := api.blocks()
	x := req.Extract
	x.Catalog = registryCatalog{check.ProjectActions(api.Registry, api.Proj.Dir, blocks)}
	res, err := yamledit.ExtractWorkflow(req.Path, []byte(req.Content), x)
	_, refused := errors.AsType[*yamledit.Refusal](err)
	_, invalid := errors.AsType[model.Errors](err)
	if err != nil && !refused && !invalid {
		return ExtractResponse{}, reply.Errorf(http.StatusBadRequest, "%s", err.Error())
	}
	if err != nil {
		return ExtractResponse{}, err
	}
	after, ok := blocks.WithNew(req.File, []byte(res.Action))
	if !ok {
		return ExtractResponse{}, reply.Errorf(http.StatusConflict, "a composite action named %q already exists", req.Name)
	}
	after = after.WithContent(req.Path, []byte(res.Workflow))
	all, err := check.CompositeActions(api.Registry, api.Proj.Dir, after)
	if err != nil {
		return ExtractResponse{}, err
	}
	diags := all.Of(blocks.File(req.File))
	wf, err := model.ReadWorkflow(req.Path, []byte(res.Workflow))
	if err != nil {
		return ExtractResponse{}, err // the workflow was read before: not expected
	}
	_, more, err := api.checkWorkflow(req.Path, wf, wf.Validate(), after)
	if err != nil {
		return ExtractResponse{}, err
	}
	diags = append(diags, more...)
	diags.Sort()
	v := api.Response(diags)
	return ExtractResponse{Extracted: res, File: req.File, Errors: v.Errors, Warnings: v.Warnings, Problems: v.Problems}, nil
}

// saveExtracted writes both files: the new composite action first, which must not exist,
// then the workflow, which must be unchanged since the editor read it. Problems that
// make a file invalid prevent saving.
func (api *API) saveExtracted(req *extractRequest, res *ExtractResponse) error {
	if res.Errors > 0 {
		return reply.Errorf(http.StatusUnprocessableEntity, "the files would have errors; see the problems of the preview")
	}
	current, err := api.Proj.ReadFile(req.Path)
	if err != nil {
		return err
	}
	if project.ETag(current) != req.ETag {
		return reply.Errorf(http.StatusConflict, "the workflow was changed in the meantime; reload it first")
	}
	if _, err := api.Proj.Root.Stat(filepath.FromSlash(req.File)); err == nil {
		return reply.Errorf(http.StatusConflict, "%s already exists", req.File)
	}
	if err := api.Proj.WriteFile(req.File, []byte(res.Action)); err != nil {
		return err
	}
	if err := api.Proj.WriteFile(req.Path, []byte(res.Workflow)); err != nil {
		_ = api.Proj.Root.Remove(filepath.FromSlash(req.File)) // both or neither
		return err
	}
	res.Saved, res.ETag = true, project.ETag([]byte(res.Workflow))
	return nil
}

func (api *API) extractError(w http.ResponseWriter, err error) {
	var diags model.Errors
	refusal, refused := errors.AsType[*yamledit.Refusal](err)
	switch {
	case refused:
		reply.JSON(w, http.StatusUnprocessableEntity, RefusedResponse{Error: "the selection cannot be saved as a building block", Refusal: *refusal})
	case errors.As(err, &diags):
		reply.JSON(w, http.StatusUnprocessableEntity, StartProblems{
			Error:            "the workflow has errors that prevent moving actions out of it",
			ValidateResponse: api.Response(diags),
		})
	default:
		reply.Err(w, err)
	}
}

// registryCatalog answers the questions of yamledit.ExtractWorkflow from the action types
// of the project.
type registryCatalog struct{ reg *action.Registry }

func (registryCatalog) NotAllowed(typ string) string { return composite.NotAllowed(typ) }

// OutputType returns the type of a part of the output as the catalog names it; a part
// the catalog names only by its items (output[].path) is a list, by its fields an object.
func (c registryCatalog) OutputType(typ, path string) string {
	d, _ := c.reg.Descriptor(typ)
	inner := ""
	for _, o := range d.Outputs {
		switch {
		case o.Name == path:
			return o.Type
		case strings.HasPrefix(o.Name, path+"[]"):
			inner = "list"
		case strings.HasPrefix(o.Name, path+".") && inner == "":
			inner = "object"
		}
	}
	return inner
}

func (c registryCatalog) FieldType(typ, field string) string {
	d, _ := c.reg.Descriptor(typ)
	if d.Schema == nil {
		return ""
	}
	for _, p := range d.Schema.Properties {
		if p.Name == field && p.Schema != nil {
			return p.Schema.Type
		}
	}
	return ""
}
