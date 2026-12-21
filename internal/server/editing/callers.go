package editing

import (
	"net/http"
	"path/filepath"
	"slices"
	"strings"

	"github.com/runnelhq/runnel/internal/check"
	"github.com/runnelhq/runnel/internal/engine/pipeline"
	"github.com/runnelhq/runnel/internal/model"
	"github.com/runnelhq/runnel/internal/record"
	"github.com/runnelhq/runnel/internal/server/files"
	"github.com/runnelhq/runnel/internal/server/project"
	"github.com/runnelhq/runnel/internal/server/reply"
)

// mappingCaller is a mapping (core.run-pipeline) or an executor (core.pipeline-executor,
// S25c2) that runs a pipeline (S56c3): the panel of its core.from-result shows the fields
// it passes in.
type mappingCaller struct {
	// Path is the file of the calling pipeline relative to the project, Name its name.
	Path string `json:"path"`
	Name string `json:"name"`
	// Transform is the id of the mapping in it, Type its type.
	Transform string `json:"transform"`
	Type      string `json:"type"`
	// Fields are the incoming fields of the mapping before the renames of input;
	// missing when they are not known (the calling pipeline has errors).
	Fields *record.Schema `json:"fields,omitempty"`
	// Input are the renames on the way in: name in the incoming records, as in the pipeline.
	Input []mappingRename `json:"input"`
}

type mappingRename struct {
	Name string `json:"name"`
	As   string `json:"as"`
}

// Callers returns the mappings of the project that run a pipeline (S56c3), for the panel
// of its core.from-result: GET /pipelines/callers?path=<pipeline file>. Only saved files
// count; files that cannot be read are left out (/validate reports them).
func (api *API) Callers(w http.ResponseWriter, r *http.Request) {
	name, err := project.Path(r.URL.Query().Get("path"))
	if err != nil {
		reply.Err(w, err)
		return
	}
	if files.Kind(name) != "pipeline" {
		reply.Error(w, http.StatusBadRequest, "callers can only be listed for pipeline files (*.pipeline.yaml)")
		return
	}
	blocks := api.blocks()
	callers := []mappingCaller{}
	for _, b := range blocks.Of(model.KindPipeline) {
		callers = append(callers, api.callersIn(blocks, b, name)...)
	}
	reply.JSON(w, http.StatusOK, map[string]any{"callers": callers})
}

// callersIn returns the mappings of the pipeline b that run the pipeline file target.
func (api *API) callersIn(blocks *model.Blocks, b model.Block, target string) []mappingCaller {
	data, err := api.Proj.ReadFile(b.Path)
	if err != nil {
		return nil
	}
	p, err := model.ReadPipeline(b.Path, data)
	if p == nil {
		return nil
	}
	var out []mappingCaller
	for _, t := range p.Transforms {
		if !runsPipeline[t.Type] || !callsPipeline(blocks, t.With["pipeline"], target) {
			continue
		}
		out = append(out, mappingCaller{Path: b.Path, Name: b.Name, Transform: t.ID, Type: t.Type, Input: renamesIn(t.With["input"])})
	}
	if len(out) == 0 || err != nil || api.Transforms == nil || p.Validate().HasErrors() {
		return out
	}
	// The schemas only for a pipeline that calls the target: they look into its other mappings.
	reg := check.WithPluginTransforms(api.Transforms, api.Proj.Dir)
	file := filepath.Join(api.Proj.Dir, filepath.FromSlash(b.Path))
	schemas := pipeline.Schemas(p, pipeline.Options{Registry: reg, Mappings: check.Mappings(blocks, reg, check.CallerOf(file))})
	for i := range out {
		out[i].Fields = schemas[out[i].Transform].Input
	}
	return out
}

// runsPipeline are the transforms that run a pipeline with its records at core.from-result.
var runsPipeline = map[string]bool{check.ActionTypeRunPipeline: true, "core.pipeline-executor": true}

// callsPipeline reports whether the value of the field pipeline of a mapping names the pipeline
// file target; names with ${…} or {{ … }} are not resolved.
func callsPipeline(blocks *model.Blocks, value any, target string) bool {
	name, ok := value.(string)
	if !ok || strings.Contains(name, "${") || strings.Contains(name, "{{") {
		return false
	}
	x, ok := blocks.Find(model.KindPipeline, name)
	return ok && x.Path == target
}

// renamesIn returns the entries of input of a mapping with a name and a new name.
func renamesIn(value any) []mappingRename {
	list, _ := value.([]any)
	out := make([]mappingRename, 0, len(list))
	for _, v := range list {
		m, _ := v.(map[string]any)
		name, _ := m["name"].(string)
		as, _ := m["as"].(string)
		if name != "" && as != "" {
			out = append(out, mappingRename{Name: name, As: as})
		}
	}
	return slices.Clip(out)
}
