package editing

import (
	"errors"
	"net/http"

	"github.com/runnelhq/runnel/internal/check"
	"github.com/runnelhq/runnel/internal/model"
	"github.com/runnelhq/runnel/internal/schema"
	"github.com/runnelhq/runnel/internal/server/files"
	"github.com/runnelhq/runnel/internal/server/project"
	"github.com/runnelhq/runnel/internal/server/reply"
	"github.com/runnelhq/runnel/internal/yamledit"
)

// editRequest applies changes made on the canvas to the text the editor shows.
type editRequest struct {
	Path    string `json:"path"`
	Content string `json:"content"`
	// Paste appends copied actions (E16); it cannot be combined with other changes.
	Paste *yamledit.Paste `json:"paste,omitempty"`
	yamledit.WorkflowEdit
}

// EditResponse is the changed text of a workflow or pipeline with its problems.
type EditResponse struct {
	Content string `json:"content"`
	// Pasted tells what was pasted (E16).
	Pasted *yamledit.Pasted `json:"pasted,omitempty"`
}

// actionsFile is a kind of file whose canvas holds actions.
type actionsFile struct {
	kind, noun, refused string
	edit                func(name string, data []byte, edit yamledit.WorkflowEdit) ([]byte, error)
	paste               func(name string, data []byte, p yamledit.Paste) ([]byte, yamledit.Pasted, error)
}

// EditWorkflow changes the text of a workflow (move, delete) and returns the new
// text; it does not save. Comments and formatting of untouched lines stay as they are.
func (api *API) EditWorkflow(w http.ResponseWriter, r *http.Request) {
	api.editActions(w, r, actionsFile{kind: "workflow", noun: "workflow",
		refused: "only workflow files (*.workflow.yaml) can be edited on the canvas",
		edit:    yamledit.EditWorkflow, paste: yamledit.PasteWorkflow})
}

// EditAction changes the text of a composite action (<name>.action.yaml, E44b1) like
// EditWorkflow: its content on the canvas, the fields of its head (setWorkflow) and the
// entries under with: and outputs:. It does not save.
func (api *API) EditAction(w http.ResponseWriter, r *http.Request) {
	api.editActions(w, r, actionsFile{kind: "action", noun: "composite action",
		refused: "only composite actions (*.action.yaml) can be edited here",
		edit:    yamledit.EditAction, paste: yamledit.PasteAction})
}

func (api *API) editActions(w http.ResponseWriter, r *http.Request, f actionsFile) {
	var req editRequest
	if !reply.Decode(w, r, &req, project.MaxFileSize+yamledit.MaxPasteSize+64*1024) {
		return
	}
	name, err := project.Path(req.Path)
	if err != nil {
		reply.Err(w, err)
		return
	}
	if files.Kind(name) != f.kind {
		reply.Error(w, http.StatusBadRequest, f.refused)
		return
	}
	if req.Paste != nil {
		out, pasted, err := f.paste(name, []byte(req.Content), *req.Paste)
		writeEdit(w, api, f.noun, out, &pasted, err)
		return
	}
	out, err := f.edit(name, []byte(req.Content), req.WorkflowEdit)
	writeEdit(w, api, f.noun, out, nil, err)
}

// pipelineEditRequest applies changes made on the canvas of a pipeline (S25a).
type pipelineEditRequest struct {
	Path    string          `json:"path"`
	Content string          `json:"content"`
	Paste   *yamledit.Paste `json:"paste,omitempty"`
	yamledit.PipelineEdit
}

// EditPipeline changes the text of a pipeline like EditWorkflow; it does not save.
func (api *API) EditPipeline(w http.ResponseWriter, r *http.Request) {
	var req pipelineEditRequest
	if !reply.Decode(w, r, &req, project.MaxFileSize+yamledit.MaxPasteSize+64*1024) {
		return
	}
	name, err := project.Path(req.Path)
	if err != nil {
		reply.Err(w, err)
		return
	}
	if files.Kind(name) != "pipeline" {
		reply.Error(w, http.StatusBadRequest, "only pipeline files (*.pipeline.yaml) can be edited here")
		return
	}
	if req.Paste != nil {
		req.Paste.Targets = api.targetFields()
		out, pasted, err := yamledit.PastePipeline(name, []byte(req.Content), *req.Paste)
		writeEdit(w, api, "pipeline", out, &pasted, err)
		return
	}
	if len(req.Rename) > 0 {
		req.Targets = api.targetFields() // renaming also changes to, default, else …
	}
	out, err := yamledit.EditPipeline(name, []byte(req.Content), req.PipelineEdit)
	writeEdit(w, api, "pipeline", out, nil, err)
}

// targetFields returns the fields of a transform type that name other transforms
// (format runnel-target in its schema), for renaming and pasting.
func (api *API) targetFields() func(typ string) [][]string {
	reg := check.WithPluginTransforms(api.Transforms, api.Proj.Dir, nil)
	return func(typ string) [][]string {
		if d, ok := reg.Descriptor(typ); ok {
			return d.Schema.Paths(schema.FormatTarget)
		}
		return nil
	}
}

// writeEdit answers a paste (E16) like the other edits.
func writeEdit(w http.ResponseWriter, api *API, noun string, out []byte, pasted *yamledit.Pasted, err error) {
	var diags model.Errors
	switch {
	case errors.As(err, &diags):
		reply.JSON(w, http.StatusUnprocessableEntity, StartProblems{
			Error:            "the " + noun + " has errors that prevent editing it on the canvas",
			ValidateResponse: api.Response(diags),
		})
	case err != nil:
		reply.Error(w, http.StatusBadRequest, err.Error())
	default:
		reply.JSON(w, http.StatusOK, EditResponse{Content: string(out), Pasted: pasted})
	}
}

// copyRequest copies actions or transforms with the links between them (E16).
type copyRequest struct {
	Path    string   `json:"path"`
	Content string   `json:"content"`
	IDs     []string `json:"ids"`
	// Notes are the indexes of the notes to copy (E41).
	Notes []int `json:"notes"`
}

// Copy returns the selected actions or transforms of the text the editor shows as
// YAML text for the clipboard.
func (api *API) Copy(w http.ResponseWriter, r *http.Request) {
	var req copyRequest
	if !reply.Decode(w, r, &req, project.MaxFileSize+64*1024) {
		return
	}
	name, err := project.Path(req.Path)
	if err != nil {
		reply.Err(w, err)
		return
	}
	var clip yamledit.Clip
	switch files.Kind(name) {
	case "workflow":
		clip, err = yamledit.CopyWorkflow(name, []byte(req.Content), req.IDs, req.Notes)
	case "action":
		clip, err = yamledit.CopyAction(name, []byte(req.Content), req.IDs, req.Notes)
	case "pipeline":
		clip, err = yamledit.CopyPipeline(name, []byte(req.Content), req.IDs, req.Notes)
	default:
		reply.Error(w, http.StatusBadRequest, "only actions of workflows and composite actions and transforms of pipelines can be copied")
		return
	}
	var diags model.Errors
	switch {
	case errors.As(err, &diags):
		reply.JSON(w, http.StatusUnprocessableEntity, StartProblems{
			Error:            "the file has errors that prevent copying from it",
			ValidateResponse: api.Response(diags),
		})
	case err != nil:
		reply.Error(w, http.StatusBadRequest, err.Error())
	default:
		reply.JSON(w, http.StatusOK, clip)
	}
}
