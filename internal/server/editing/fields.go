package editing

import (
	"encoding/json"
	"errors"
	"net/http"
	"path/filepath"
	"slices"
	"strings"

	"github.com/runnelhq/runnel/internal/check"
	"github.com/runnelhq/runnel/internal/connection"
	"github.com/runnelhq/runnel/internal/engine/pipeline"
	"github.com/runnelhq/runnel/internal/model"
	"github.com/runnelhq/runnel/internal/paths"
	"github.com/runnelhq/runnel/internal/runs/prepare"
	"github.com/runnelhq/runnel/internal/server/files"
	"github.com/runnelhq/runnel/internal/server/project"
	"github.com/runnelhq/runnel/internal/server/reply"
	"github.com/runnelhq/runnel/internal/transform"
)

// fieldsRequest asks an input transform of a pipeline to propose its fields (S46). The
// content is the text the editor shows, saved or not.
type fieldsRequest struct {
	Path      string `json:"path"`
	Content   string `json:"content"`
	Transform string `json:"transform"`
}

type fieldsResponse struct {
	*transform.Detection
	// Environment is the environment whose variables were used; empty without.
	Environment string `json:"environment,omitempty"`
	// Variables is set when the configuration has ${…} references (resolved here).
	Variables bool `json:"variables,omitempty"`
}

// fieldsProblem is the answer when the input cannot be read: the message and the
// folder relative paths refer to.
type fieldsProblem struct {
	Error   string `json:"error"`
	BaseDir string `json:"baseDir,omitempty"`
}

// DetectFields proposes the fields of an input transform from the first rows of
// its input (S46): its configuration with the variables resolved with the defaults of
// the parameters and the default environment, like a run without values.
func (api *API) DetectFields(w http.ResponseWriter, r *http.Request) {
	var req fieldsRequest
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, project.MaxFileSize+64*1024))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil {
		reply.Error(w, http.StatusBadRequest, "invalid request: "+err.Error())
		return
	}
	name, err := project.Path(req.Path)
	if err != nil {
		reply.Err(w, err)
		return
	}
	if files.Kind(name) != "pipeline" {
		reply.Error(w, http.StatusBadRequest, "fields can only be detected in pipeline files (*.pipeline.yaml)")
		return
	}
	p, err := model.ReadPipeline(name, []byte(req.Content))
	if p == nil {
		reply.Error(w, http.StatusUnprocessableEntity, "the pipeline cannot be read: "+err.Error())
		return
	}
	var t *model.Transform
	for i := range p.Transforms {
		if p.Transforms[i].ID == req.Transform {
			t = &p.Transforms[i]
		}
	}
	if t == nil {
		reply.Error(w, http.StatusNotFound, "the pipeline has no transform "+req.Transform)
		return
	}
	def, ok := check.WithPluginTransforms(api.Transforms, api.Proj.Dir).Lookup(t.Type)
	if !ok || def.DetectFields == nil {
		reply.Error(w, http.StatusBadRequest, "transform type "+t.Type+" cannot detect its fields")
		return
	}
	res := fieldsResponse{}
	project, err := api.Proj.Load()
	var diags model.Errors
	if (err != nil && !errors.As(err, &diags)) || diags.HasErrors() {
		reply.Error(w, http.StatusUnprocessableEntity, "the project has errors; check project.yaml")
		return
	}
	var env *model.Environment
	if project != nil {
		if env, err = project.SelectEnvironment(""); err != nil {
			reply.Error(w, http.StatusUnprocessableEntity, err.Error())
			return
		}
	}
	if env != nil {
		res.Environment = env.Name
	}
	with, err := pipeline.ExpandConfig(t.With, model.PipelineScope(p, project, env, nil, api.Secrets))
	if err != nil {
		reply.Error(w, http.StatusUnprocessableEntity, "the configuration of "+t.ID+" cannot be resolved: "+err.Error())
		return
	}
	res.Variables = hasVariables(t.With)
	// Transforms of plugins get the connections they name resolved (S50b).
	resolve, mask := prepare.ConnectionResolver(project, env, api.Secrets)
	ctx := connection.WithResolver(paths.WithBase(r.Context(), api.Proj.Dir), resolve)
	if res.Detection, err = def.DetectFields(ctx, with, transform.DetectLimit); err != nil {
		problem := fieldsProblem{Error: mask.String(err.Error()), BaseDir: filepath.Clean(api.Proj.Dir)}
		reply.JSON(w, http.StatusUnprocessableEntity, problem)
		return
	}
	reply.JSON(w, http.StatusOK, res)
}

// hasVariables reports ${…} references in a configuration.
func hasVariables(v any) bool {
	switch v := v.(type) {
	case string:
		return strings.Contains(v, "${")
	case map[string]any:
		for _, e := range v {
			if hasVariables(e) {
				return true
			}
		}
	case []any:
		if slices.ContainsFunc(v, hasVariables) {
			return true
		}
	}
	return false
}
