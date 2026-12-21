package pipeline

import (
	"errors"
	"fmt"

	"github.com/runnelhq/runnel/internal/model"
	"github.com/runnelhq/runnel/internal/record"
	"github.com/runnelhq/runnel/internal/transform"
)

// TransformSchemas are the schemas around one transform, for the editor (roadmap S25a2).
type TransformSchemas struct {
	// Input is the merged schema of the incoming records; missing for a transform
	// without incoming links.
	Input *record.Schema `json:"input,omitempty"`
	// Output is the schema of the records on its data links.
	Output record.Schema `json:"output"`
	// Errors is the schema of the records on its error links (with _error, _errorField
	// and _errorTransform).
	Errors record.Schema `json:"errors"`
	// Info is the schema of the records on its info link (S23b); missing without one.
	Info *record.Schema `json:"info,omitempty"`
	// Mapped is, for a mapping (core.run-pipeline), the schema at core.to-result of its
	// pipeline before the renames of output (S56c1); missing otherwise.
	Mapped *record.Schema `json:"mapped,omitempty"`
	// Targets are the schemas of the records on the data links to single transforms
	// where they differ from Output, by the id of the transform (e.g. rows of
	// core.pipeline-executor); missing otherwise.
	Targets map[string]record.Schema `json:"targets,omitempty"`
}

// Schemas derives the schemas of all transforms by id, like Prepare does. Unlike
// Prepare, it also works when some transforms have errors: their records count as
// unknown (an open schema). The pipeline must pass Pipeline.Validate without errors.
func Schemas(p *model.Pipeline, opts Options) map[string]TransformSchemas {
	r, _ := build(p, opts)
	_ = r.deriveSchemas() // the problems are those of Check
	out := make(map[string]TransformSchemas, len(p.Transforms))
	for i, t := range p.Transforms {
		if _, dup := out[t.ID]; !dup {
			ts := TransformSchemas{Input: r.inputs[i], Output: r.schemas[i], Errors: r.errSchemas[i], Info: r.infos[i], Targets: r.targetSchemas[i]}
			if m, ok := r.transforms[i].(transform.Mapped); ok {
				if s, ok := m.MappedSchema(); ok {
					ts.Mapped = &s
				}
			}
			out[t.ID] = ts
		}
	}
	return out
}

// checkStrict reports links whose schema is open, which the strict mode does not allow
// (ADR 0007): once per transform for its data links, and per error link.
func (r *Runner) checkStrict() model.Errors {
	errSchemas := r.errSchemas
	p := r.p
	var diags model.Errors
	reported := map[int]bool{}
	for li, l := range p.Links {
		from := r.graph.index[l.From]
		if l.Type == model.ErrorLink {
			if errSchemas[from].Open {
				diags = append(diags, p.ErrorAt(fmt.Sprintf("$.links[%d]", li),
					"link #%d (%s → %s): the fields of the records with errors are not all known (settings.strict); %s has no input with known fields", li+1, l.From, l.To, l.From))
			}
			continue
		}
		if r.schemaTo(from, l.To).Open && !reported[from] {
			reported[from] = true
			diags = append(diags, p.ErrorAt(fmt.Sprintf("$.transforms[%d]", from),
				"transform %q: the fields of its records are not all known, but settings.strict requires it (e.g. list them with fields:)", l.From))
		}
	}
	return diags
}

// Warnings returns the warnings found by Prepare, e.g. fields that are not known in an open schema.
func (r *Runner) Warnings() model.Errors { return r.warnings }

// Schema returns the schema of the records a transform emits.
func (r *Runner) Schema(transformID string) (record.Schema, bool) {
	for i, t := range r.p.Transforms {
		if t.ID == transformID {
			return r.schemas[i], true
		}
	}
	return record.Schema{}, false
}

// schemaInput is an incoming link of a transform, for deriveSchemas.
type schemaInput struct {
	from  int
	error bool // an error link: the records the transform could not process
	info  bool // an info link: lookup data, not merged with the data links
}

// deriveSchemas calls Init of the transforms in the order of the links (the graph has
// no cycles): each gets the merged schemas of the transforms before it (ADR 0007).
func (r *Runner) deriveSchemas() model.Errors {
	p := r.p
	inputs := make([][]schemaInput, len(p.Transforms))
	for _, l := range p.Links {
		to := r.graph.index[l.To]
		inputs[to] = append(inputs[to], schemaInput{r.graph.index[l.From], l.Type == model.ErrorLink, l.Type == model.InfoLink})
	}
	r.schemas = make([]record.Schema, len(p.Transforms))
	r.errSchemas = make([]record.Schema, len(p.Transforms))
	r.inputs = make([]*record.Schema, len(p.Transforms))
	r.targetSchemas = make([]map[string]record.Schema, len(p.Transforms))
	r.infos = make([]*record.Schema, len(p.Transforms))
	var diags model.Errors
	for _, i := range r.graph.order {
		diags = append(diags, r.deriveSchema(i, inputs[i], r.graph.targets[i])...)
	}
	if p.Settings.Strict {
		diags = append(diags, r.checkStrict()...)
	}
	return diags
}

// deriveSchema derives the schemas of transform i from those of the transforms before
// it and calls its Init.
func (r *Runner) deriveSchema(i int, inputs []schemaInput, targets []string) model.Errors {
	p := r.p
	errSchemas := r.errSchemas
	var in []record.Schema
	for _, x := range inputs {
		if x.info {
			if r.infos[i] == nil { // a second info link is reported by checkInfoLinks
				s := r.schemaTo(x.from, p.Transforms[i].ID)
				r.infos[i] = &s
			}
			continue
		}
		if x.error {
			in = append(in, errSchemas[x.from])
		} else {
			in = append(in, r.schemaTo(x.from, p.Transforms[i].ID))
		}
	}
	// Merged once: schemas are not changed in place (With and Merge return new ones,
	// Init only reads ic.In), so the input, Init and the copies can share it.
	merged := record.Merge(in...)
	// On error links: the incoming records with the error fields; for a transform
	// without input (e.g. csv.input) the values as read, so nothing is known.
	errSchemas[i] = record.OpenSchema()
	if len(in) > 0 {
		r.inputs[i] = &merged
		errSchemas[i] = merged.
			With(transform.ErrorField, record.String).
			With(transform.ErrorFieldField, record.String).
			With(transform.ErrorTransformField, record.String)
	}
	named := map[string]record.Schema{}
	for _, x := range inputs {
		switch {
		case x.info:
		case x.error:
			named[p.Transforms[x.from].ID] = errSchemas[x.from]
		default:
			named[p.Transforms[x.from].ID] = r.schemaTo(x.from, p.Transforms[i].ID)
		}
	}
	r.schemas[i] = record.OpenSchema()
	init, ok := r.transforms[i].(transform.Initializer)
	if !ok {
		return nil
	}
	t := p.Transforms[i]
	ic := transform.NewInitContext(merged)
	ic.Targets = targets
	ic.Strict = p.Settings.Strict
	ic.Info = r.infos[i]
	ic.Inputs = named
	ic.Caller, ic.Mappings, ic.Workflows = r.opts.CallerSchema, r.opts.Mappings, r.opts.Workflows
	ic.Copies = max(t.Copies, 1)
	out, err := init.Init(ic)
	// The copies get the same Init; their problems are those of the first one.
	for _, c := range r.copies[i] {
		if ci, ok := c.(transform.Initializer); ok {
			cic := transform.NewInitContext(merged)
			cic.Targets, cic.Strict, cic.Info, cic.Inputs = targets, ic.Strict, ic.Info, named
			cic.Caller, cic.Mappings, cic.Workflows, cic.Copies = ic.Caller, ic.Mappings, ic.Workflows, ic.Copies
			_, _ = ci.Init(cic)
		}
	}
	base := fmt.Sprintf("$.transforms[%d].with", i)
	var diags model.Errors
	for _, pr := range ic.Problems() {
		path := base
		if pr.Path != "" {
			path += "." + pr.Path
		}
		if pr.Warning {
			diags = append(diags, p.WarningAt(path, "transform %q: %s", t.ID, pr.Message))
		} else {
			diags = append(diags, p.ErrorAt(path, "transform %q: %s", t.ID, pr.Message))
		}
	}
	if err != nil {
		diags = append(diags, p.ErrorAt(base, "transform %q (%s): %v", t.ID, t.Type, err))
	} else {
		r.schemas[i] = out
		r.targetSchemas[i] = ic.TargetSchemas()
	}
	return diags
}

// schemaTo returns the schema of the records transform from passes to the transform with
// the id to: the one set for that target, else that of its output.
func (r *Runner) schemaTo(from int, to string) record.Schema {
	if s, ok := r.targetSchemas[from][to]; ok {
		return s
	}
	return r.schemas[from]
}

// Check returns the problems Prepare finds – errors and warnings –, e.g. for "runnel validate".
func Check(p *model.Pipeline, opts Options) model.Errors {
	r, err := Prepare(p, opts)
	if diags, ok := errors.AsType[model.Errors](err); ok {
		return diags
	}
	if err != nil {
		return model.Errors{p.ErrorAt("$", "%v", err)}
	}
	return r.Warnings()
}
