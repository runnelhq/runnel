package pipeline

import (
	"errors"
	"fmt"
	"slices"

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
			out[t.ID] = TransformSchemas{Input: r.inputs[i], Output: r.schemas[i], Errors: r.errSchemas[i], Info: r.infos[i]}
		}
	}
	return out
}

// checkStrict reports links whose schema is open, which the strict mode does not allow
// (ADR 0007): once per transform for its data links, and per error link.
func (r *Runner) checkStrict() model.Errors {
	errSchemas := r.errSchemas
	p := r.p
	index := map[string]int{}
	for i, t := range p.Transforms {
		index[t.ID] = i
	}
	var diags model.Errors
	reported := map[int]bool{}
	for li, l := range p.Links {
		from := index[l.From]
		if l.Type == model.ErrorLink {
			if errSchemas[from].Open {
				diags = append(diags, p.ErrorAt(fmt.Sprintf("$.links[%d]", li),
					"link #%d (%s → %s): the fields of the records with errors are not all known (settings.strict); %s has no input with known fields", li+1, l.From, l.To, l.From))
			}
			continue
		}
		if r.schemas[from].Open && !reported[from] {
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
	index := map[string]int{}
	for i, t := range p.Transforms {
		index[t.ID] = i
	}
	inputs := make([][]schemaInput, len(p.Transforms))
	pending := make([]int, len(p.Transforms))
	next := make([][]int, len(p.Transforms))
	targets := make([][]string, len(p.Transforms))
	for _, l := range p.Links {
		from, to := index[l.From], index[l.To]
		inputs[to] = append(inputs[to], schemaInput{from, l.Type == model.ErrorLink, l.Type == model.InfoLink})
		if (l.Type == model.DataLink || l.Type == "") && !slices.Contains(targets[from], l.To) {
			targets[from] = append(targets[from], l.To)
		}
		next[from] = append(next[from], to)
		pending[to]++
	}
	var queue []int
	for i := range p.Transforms {
		if pending[i] == 0 {
			queue = append(queue, i)
		}
	}
	r.schemas = make([]record.Schema, len(p.Transforms))
	r.errSchemas = make([]record.Schema, len(p.Transforms))
	r.inputs = make([]*record.Schema, len(p.Transforms))
	r.infos = make([]*record.Schema, len(p.Transforms))
	var diags model.Errors
	for len(queue) > 0 {
		i := queue[0]
		queue = queue[1:]
		diags = append(diags, r.deriveSchema(i, inputs[i], targets[i])...)
		for _, to := range next[i] {
			if pending[to]--; pending[to] == 0 {
				queue = append(queue, to)
			}
		}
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
				s := r.schemas[x.from]
				r.infos[i] = &s
			}
			continue
		}
		if x.error {
			in = append(in, errSchemas[x.from])
		} else {
			in = append(in, r.schemas[x.from])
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
			named[p.Transforms[x.from].ID] = r.schemas[x.from]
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
	out, err := init.Init(ic)
	// The copies get the same Init; their problems are those of the first one.
	for _, c := range r.copies[i] {
		if ci, ok := c.(transform.Initializer); ok {
			cic := transform.NewInitContext(merged)
			cic.Targets, cic.Strict, cic.Info, cic.Inputs = targets, ic.Strict, ic.Info, named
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
	}
	return diags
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
