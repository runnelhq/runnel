package editing

import (
	"errors"
	"fmt"
	"maps"
	"net/http"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/runnelhq/runnel/internal/action"
	"github.com/runnelhq/runnel/internal/check"
	"github.com/runnelhq/runnel/internal/connection"
	"github.com/runnelhq/runnel/internal/engine/pipeline"
	"github.com/runnelhq/runnel/internal/model"
	"github.com/runnelhq/runnel/internal/schema"
	"github.com/runnelhq/runnel/internal/server/files"
	"github.com/runnelhq/runnel/internal/server/project"
	"github.com/runnelhq/runnel/internal/server/reply"
	"github.com/runnelhq/runnel/internal/transform"
)

// Catalog lists the available building blocks: the actions of workflows, the transforms of
// pipelines and the connection types.
type Catalog struct {
	Actions []action.Descriptor `json:"actions"`
	// Transforms of pipelines (roadmap S13b); a separate namespace (ADR 0013).
	Transforms []transform.Descriptor `json:"transforms"`
	// ConnectionTypes are the connection types with those of trusted plugins, for the help
	// of the editor (E15g); runnel catalog --json lists the built-in ones (E15a).
	ConnectionTypes []connection.Descriptor `json:"connectionTypes,omitempty"`
}

// NewCatalog builds the catalog of the registries; transforms may be nil.
func NewCatalog(actions *action.Registry, transforms *transform.Registry) Catalog {
	c := Catalog{Actions: actions.Descriptors(), Transforms: []transform.Descriptor{}}
	if transforms != nil {
		c.Transforms = transforms.Descriptors()
	}
	return c
}

// ServeCatalog answers GET /catalog with the actions, transforms and connection types.
func (api *API) ServeCatalog(w http.ResponseWriter, _ *http.Request) {
	blocks := api.blocks()
	c := NewCatalog(check.ProjectActions(api.Registry, api.Proj.Dir, blocks), check.WithPluginTransforms(api.Transforms, api.Proj.Dir, blocks))
	c.ConnectionTypes = check.ConnectionTypes(api.Proj.Dir, blocks).Descriptors()
	reply.JSON(w, http.StatusOK, c)
}

// Schema returns the JSON Schema of a file kind (project, environment, trigger;
// roadmap S58), for the help of the editor and for other editors.
func (api *API) Schema(w http.ResponseWriter, r *http.Request) {
	format, ok := model.FileFormat(r.PathValue("kind"))
	if !ok {
		reply.Error(w, http.StatusNotFound, fmt.Sprintf("no schema for %q (kinds: %s)", r.PathValue("kind"), strings.Join(model.FileFormats(), ", ")))
		return
	}
	sc, err := schema.ForFile(format)
	if err != nil { // a bug in the tags of package model; the tests prevent it
		reply.Error(w, http.StatusInternalServerError, "cannot build the schema")
		return
	}
	switch r.PathValue("kind") {
	case "connection":
		connectionVariants(sc, check.ConnectionTypes(api.Proj.Dir, nil))
	case "trigger":
		triggerVariants(sc)
	}
	reply.JSON(w, http.StatusOK, sc)
}

// connectionVariants adds the connection types to the schema of connection files: the
// allowed values of type and the fields under with: for each type, the built-in ones and
// those of the trusted plugins of the project (S49c).
func connectionVariants(sc *schema.Schema, reg *connection.Registry) {
	for _, p := range sc.Properties {
		switch p.Name {
		case "type":
			for _, t := range reg.Types() {
				p.Schema.Enum = append(p.Schema.Enum, t)
			}
		case "with":
			p.Schema.Variants = map[string]*schema.Schema{}
			for _, t := range reg.Types() {
				d, _ := reg.Descriptor(t)
				v := *d.Schema
				v.Schema = ""
				v.Description = d.Label + ": " + d.Description
				p.Schema.Variants[t] = &v
			}
		}
	}
}

// triggerRequired are the fields under with: each trigger type needs (as checked by
// model.ParseTrigger).
var triggerRequired = map[string][]string{
	model.TriggerCron: {"schedule"}, model.TriggerInterval: {"every"},
	model.TriggerFile: {"folder"}, model.TriggerHTTP: {"method", "path", "auth"}, model.TriggerMail: {"connection"},
}

// mailDefaults are the defaults of a mail trigger for fields it shares with file triggers.
var mailDefaults = map[string]any{"folder": model.DefaultMailFolder, "interval": "1m"}

// triggerVariants adds the fields under with: for each trigger type to the schema of
// trigger files (E20a), like connectionVariants: the form and the help show only those
// of the chosen type.
func triggerVariants(sc *schema.Schema) {
	for _, p := range sc.Properties {
		if p.Name != "with" {
			continue
		}
		p.Schema.Variants = map[string]*schema.Schema{}
		for _, typ := range model.TriggerTypes() {
			v := &schema.Schema{Type: "object", AdditionalProperties: false}
			for _, f := range model.TriggerFields(typ) {
				if fs, ok := p.Schema.Properties.Lookup(f); ok {
					c := *fs
					c.Description = typeText(fs.Description, typ)
					if d, ok := mailDefaults[f]; ok && typ == model.TriggerMail {
						c.Default, c.Examples = d, nil
					}
					if f == "auth" {
						c.Properties = schema.Properties{{Name: "hmac", Schema: hmacSchema()}}
					}
					v.Properties = append(v.Properties, schema.Property{Name: f, Schema: &c})
				}
			}
			v.Required = triggerRequired[typ]
			p.Schema.Variants[typ] = v
		}
	}
}

// hmacSchema is the schema of auth: { hmac: … } of an http trigger (E24a): the help of
// the editor lists its fields below auth.
func hmacSchema() *schema.Schema {
	sc, err := schema.ForFile(model.HMACFields{})
	if err != nil { // a bug in the tags of package model; the tests prevent it
		return &schema.Schema{Type: "object"}
	}
	sc.Schema = ""
	sc.Description = "A signature of the body in a header, checked with a shared secret"
	return sc
}

// typePrefix is the start of a part of a description that names the trigger types it is
// for, e.g. "cron, interval, file: ".
var typePrefix = regexp.MustCompile(`^((` + strings.Join(model.TriggerTypes(), "|") + `)(, )?)+: `)

// typeText keeps the parts of the description of a field under with: that are for the
// given trigger type, without naming the types: "file: folder …; http: path …" gives
// "path …" for http.
func typeText(desc, typ string) string {
	var out []string
	for part := range strings.SplitSeq(desc, "; ") {
		if m := typePrefix.FindString(part); m != "" {
			if !slices.Contains(strings.Split(strings.TrimSuffix(m, ": "), ", "), typ) {
				continue
			}
			part = part[len(m):]
		}
		out = append(out, part)
	}
	if len(out) == 0 {
		return desc
	}
	text := strings.Join(out, "; ")
	return strings.ToUpper(text[:1]) + text[1:]
}

// ConnectionInfo names a connection of the project for the editor (GET /connections).
type ConnectionInfo struct {
	Name string `json:"name"`
	Type string `json:"type"`
	File string `json:"file"`
}

// Connections lists the connections of the project with their types, e.g. for the
// choice of connection: in the panel; files with errors are left out.
func (api *API) Connections(w http.ResponseWriter, _ *http.Request) {
	list := []ConnectionInfo{}
	if p, _ := model.LoadProject(api.Proj.Dir); p != nil {
		for _, name := range slices.Sorted(maps.Keys(p.Connections)) {
			b, _ := p.Blocks.Find(model.KindConnection, name)
			list = append(list, ConnectionInfo{Name: name, Type: p.Connections[name].Type, File: b.Path})
		}
	}
	reply.JSON(w, http.StatusOK, map[string]any{"connections": list})
}

// validateRequest names the workflow to check. Content, if given, is checked instead
// of the saved file – the editor sends its unsaved state.
type validateRequest struct {
	Path    string  `json:"path"`
	Content *string `json:"content,omitempty"`
}

// StartProblems is the response when a workflow cannot be started, edited or previewed
// because of problems in its files.
type StartProblems struct {
	Error string `json:"error"`
	ValidateResponse
}

// ValidateResponse lists the problems of a file and its parsed content.
type ValidateResponse struct {
	Errors   int               `json:"errors"`
	Warnings int               `json:"warnings"`
	Problems []project.Problem `json:"problems"`
	// Workflow is the parsed workflow (actions, links, layout …) for the canvas; it is
	// missing if the file cannot be read as a workflow (syntax or field errors).
	Workflow *model.Workflow `json:"workflow,omitempty"`
	// Pipeline is the parsed pipeline (transforms, links, layout …), for pipeline files (S25a).
	Pipeline *model.Pipeline `json:"pipeline,omitempty"`
	// Action is the head of a composite action (ADR 0034: label, fields under with:,
	// outputs …); its content, the inner actions, is in Workflow (E44b1).
	Action *model.CompositeAction `json:"action,omitempty"`
	// Schemas are the fields of the records around each transform of a pipeline, by
	// transform id (S25a2); missing if the pipeline has errors in its fields or graph.
	Schemas map[string]pipeline.TransformSchemas `json:"schemas,omitempty"`
	// UsesState reports whether a workflow or pipeline keeps values between runs (ADR
	// 0036), also through what it calls: the run dialog then offers the choice (S104c1).
	UsesState bool `json:"usesState,omitempty"`
}

// Validate checks a workflow like "runnel validate" does: fields, links, graph,
// variables against every environment of the project, and – as before a run – action
// types and their configuration.
func (api *API) Validate(w http.ResponseWriter, r *http.Request) {
	var req validateRequest
	if !reply.Decode(w, r, &req, project.MaxFileSize+1024) {
		return
	}
	name, err := project.Path(req.Path)
	if err != nil {
		reply.Err(w, err)
		return
	}
	kind := files.Kind(name)
	if kind == "other" {
		reply.Error(w, http.StatusBadRequest, "only workflows, pipelines, composite actions, tests, project.yaml, environments, triggers, connections and plugins can be validated")
		return
	}
	var data []byte
	if req.Content != nil {
		data = []byte(*req.Content)
	} else if data, err = api.Proj.ReadFile(name); err != nil {
		reply.Err(w, err)
		return
	}
	if kind == "project" || kind == "environment" || kind == "trigger" || kind == "connection" || kind == "plugin" || kind == "test" {
		diags, err := api.validateText(kind, name, data)
		if err != nil {
			reply.Err(w, err)
			return
		}
		reply.JSON(w, http.StatusOK, api.Response(diags))
		return
	}
	if kind == "action" {
		c, diags, err := api.validateAction(name, data)
		if err != nil {
			reply.Err(w, err)
			return
		}
		res := api.Response(diags)
		if c != nil {
			res.Action, res.Workflow = c, c.Content
		}
		reply.JSON(w, http.StatusOK, res)
		return
	}
	if kind == "pipeline" {
		p, schemas, diags, err := api.validatePipeline(name, data)
		if err != nil {
			reply.Err(w, err)
			return
		}
		res := api.Response(diags)
		res.Pipeline, res.Schemas = p, schemas
		res.UsesState = check.PipelineUsesState(p, api.blocks())
		reply.JSON(w, http.StatusOK, res)
		return
	}
	wf, diags, err := api.validate(name, data)
	if err != nil {
		reply.Err(w, err)
		return
	}
	res := api.Response(diags)
	res.Workflow = wf
	res.UsesState = check.WorkflowUsesState(wf, api.blocks())
	reply.JSON(w, http.StatusOK, res)
}

// validatePipeline checks a pipeline like "runnel validate": fields, graph and – as
// before a run – the types, configurations and fields of its transforms (ADR 0007).
// It returns the parsed pipeline (nil if it cannot be decoded), the schemas of its
// transforms (nil if its fields or graph have errors) and all problems.
func (api *API) validatePipeline(name string, data []byte) (*model.Pipeline, map[string]pipeline.TransformSchemas, model.Errors, error) {
	p, err := model.ReadPipeline(name, data)
	var diags model.Errors
	if err != nil && !errors.As(err, &diags) {
		return nil, nil, nil, err
	}
	if p == nil {
		return nil, nil, diags, nil
	}
	diags = append(diags, p.Validate()...)
	blocks := api.blocks()
	diags = append(diags, duplicateName(name, blocks)...)
	file := filepath.Join(api.Proj.Dir, filepath.FromSlash(name))
	var schemas map[string]pipeline.TransformSchemas
	if !diags.HasErrors() && api.Transforms != nil {
		reg := check.WithPluginTransforms(api.Transforms, api.Proj.Dir, nil)
		schemas = pipeline.Schemas(p, check.PipelineOptions(blocks, reg, file))
	}
	project, _ := api.loadProject(blocks) // for the connections; a project with errors still counts
	return p, schemas, check.Pipeline(p, diags, api.Transforms, project, "", file), nil
}

// validate returns the parsed workflow (nil if it cannot be parsed) and all problems.
func (api *API) validate(name string, data []byte) (*model.Workflow, model.Errors, error) {
	// Workflows with field errors are returned as well, so that the editor can show them.
	wf, err := model.ReadWorkflow(name, data)
	var diags model.Errors
	if err != nil && !errors.As(err, &diags) {
		return nil, nil, err
	}
	if wf == nil {
		return nil, diags, nil
	}
	diags = append(diags, wf.Validate()...)
	return api.checkWorkflow(name, wf, diags, api.blocks())
}

// checkWorkflow checks a workflow read from name against the project with blocks, after
// the problems of its fields diags.
func (api *API) checkWorkflow(name string, wf *model.Workflow, diags model.Errors, blocks *model.Blocks) (*model.Workflow, model.Errors, error) {
	diags = append(diags, duplicateName(name, blocks)...)

	p, err := api.loadProject(blocks)
	if projectDiags, ok := errors.AsType[model.Errors](err); ok {
		diags = append(diags, projectDiags...)
		if projectDiags.HasErrors() {
			p = nil
		}
	} else if err != nil {
		return nil, nil, err
	}
	if p != nil {
		diags = append(diags, p.Warnings...)
	}
	diags, err = check.Workflow(wf, diags, check.WorkflowCheck{Variables: p != nil, Project: p, Registry: api.Registry,
		ProjectDir: api.Proj.Dir, Blocks: blocks, File: filepath.Join(api.Proj.Dir, filepath.FromSlash(name))})
	if err != nil {
		return nil, nil, err
	}
	return wf, diags, nil
}

// Response turns problems into the answer for the editor, with paths relative to the project.
func (api *API) Response(diags model.Errors) ValidateResponse {
	res := ValidateResponse{Problems: []project.Problem{}}
	for _, d := range diags {
		res.Problems = append(res.Problems, project.Problem{
			File:     api.Proj.Relative(d.File),
			Line:     d.Pos.Line,
			Column:   d.Pos.Column,
			Path:     d.Path,
			Severity: d.Severity.String(),
			Message:  d.Msg,
		})
		if d.Severity == model.SeverityWarning {
			res.Warnings++
		} else {
			res.Errors++
		}
	}
	return res
}
