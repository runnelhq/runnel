// Package pipeline runs pipelines (KONZEPT, chapter 6.2): every transform runs in its
// own goroutine, every link is a buffered channel of record batches. Full buffers block
// the transform before them (backpressure), so memory stays constant however many
// records flow. A transform with several incoming links reads them as one stream; a
// transform with several outgoing links passes every record to each of them (copy).
package pipeline

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/runnelhq/runnel/internal/action"
	"github.com/runnelhq/runnel/internal/connection"
	"github.com/runnelhq/runnel/internal/model"
	"github.com/runnelhq/runnel/internal/record"
	"github.com/runnelhq/runnel/internal/schema"
	"github.com/runnelhq/runnel/internal/transform"
	"github.com/runnelhq/runnel/internal/vars"
)

// Defaults of Options (KONZEPT, chapter 6.2); configurable per pipeline with roadmap S17.
const (
	DefaultBatchSize  = 500
	DefaultBufferSize = 10000
)

// Options configure a run.
type Options struct {
	Registry *transform.Registry
	// Scope resolves ${…} references in the configuration of the transforms.
	Scope *vars.Scope
	// Environment is the name of the selected environment, for run.environment in expressions.
	Environment string
	// Observer receives the events of the run; it is called by one goroutine at a time.
	Observer func(Event)
	// BatchSize is the number of records passed over a link at once.
	BatchSize int
	// BufferSize is the number of records a link holds before the transform before it waits.
	BufferSize int
	// RunID is the id of the run; if empty, Run creates one.
	RunID string
	// Now returns the current time; defaults to time.Now.
	Now func() time.Time
	// Rows are records passed to the run, read by core.from-result (S24a); a run as
	// a mapping gets them as a stream instead (RunStream).
	Rows []record.Record
	// CallerSchema is the schema of the records the caller passes in, for Init of
	// core.from-result: that of a mapping (ADR 0021); nil when it is not known.
	CallerSchema *record.Schema
	// Mappings prepares the pipelines of mappings (core.run-pipeline, ADR 0021); nil:
	// their records count as unknown and they cannot run.
	Mappings transform.Mappings
	// Workflows prepares the workflows of core.workflow-executor (ADR 0021); nil: their
	// outputs count as unknown and they cannot run.
	Workflows transform.Workflows
	// Respond answers the waiting caller of an http trigger (http.response, S38c); nil if none.
	Respond action.Responder
	// Trigger is trigger in expressions (ADR 0035): run, the run that started an after
	// trigger or the failed run of an error workflow; nil otherwise.
	Trigger map[string]any
	// BaseDir is the folder relative paths of transforms refer to (ADR 0020): the
	// project folder, or the folder of the pipeline file; empty: the working directory.
	BaseDir string
	// InputLimit stops each input (a transform without incoming links) after that many
	// records, as if its input had ended (data preview, S44); its copies together emit
	// no more; 0: no limit.
	InputLimit int
	// SampleRows keeps the first records passed over each link in Result.Samples (data
	// preview, S44); 0: none.
	SampleRows int
	// Mask hides the values of secrets in events, errors and samples (ADR 0022); nil:
	// none. The result records (Rows) are data for the caller and stay as they are.
	Mask *vars.Mask
	// Connections resolves the connections named by transforms (ADR 0022); nil: none.
	Connections connection.Resolver
	// Plugins runs transforms of plugins (ADR 0019, S50a) and is closed when the run
	// ends; nil: none.
	Plugins transform.PluginRunner
	// Start is called when the run has started, to note in its log how the state of an outer
	// run starts; nil: nothing to do.
	Start func(log func(level slog.Level, msg string))
	// Finish is called when the run has succeeded, before it is reported as finished; an
	// error fails it. It stores the state set by the workflows the pipeline runs (ADR
	// 0036); nil: nothing to do.
	Finish func(ctx context.Context, log func(level slog.Level, msg string)) error
}

// errInputLimit ends an input that has emitted Options.InputLimit records.
var errInputLimit = errors.New("input limit reached")

// Status is the final state of a run or a transform.
type Status string

// States.
const (
	Succeeded Status = "succeeded"
	Failed    Status = "failed"
	Cancelled Status = "cancelled"
)

// Counts are the numbers of records of a transform (transform.Counts, so that a
// mapping can report those of its pipeline).
type Counts = transform.Counts

// Result is the outcome of a run.
type Result struct {
	RunID    string
	Status   Status
	Err      error
	Duration time.Duration
	// Counts by transform id.
	Counts map[string]Counts
	// LinkRows are the numbers of records passed over each link, by index in the
	// list of links (S25a3).
	LinkRows []int64
	// Rows are the result records of the run, written by core.to-result (S24a).
	Rows []record.Record
	// Samples are the first records passed over each link, by index in the list of
	// links (Options.SampleRows).
	Samples [][]record.Record
}

// EventKind classifies events of a run.
type EventKind string

// Event kinds.
const (
	RunStarted        EventKind = "run.started"
	RunFinished       EventKind = "run.finished"
	TransformStarted  EventKind = "transform.started"
	TransformFinished EventKind = "transform.finished"
	Log               EventKind = "log"
)

// Event is something that happened during a run.
type Event struct {
	Time          time.Time
	Kind          EventKind
	RunID         string
	TransformID   string // empty for run events
	TransformType string
	Level         slog.Level // for Log
	Message       string
	Status        Status        // TransformFinished, RunFinished
	Err           error         // TransformFinished, RunFinished
	Duration      time.Duration // TransformFinished, RunFinished
	Counts        Counts        // TransformFinished
	// Mapping is the run of the pipeline of a mapping (core.run-pipeline; S56c2), when
	// the transform ran it (TransformFinished).
	Mapping *transform.MappingRun
	// LinkRows are the numbers of records passed over the outgoing links of the
	// transform, by link index (TransformFinished).
	LinkRows map[int]int64
}

// Runner runs a prepared pipeline.
type Runner struct {
	p          *model.Pipeline
	opts       Options
	graph      *graph
	transforms []transform.Transform
	// copies holds the further instances of transforms with copies > 1.
	copies [][]transform.Transform
	// schemas holds the schema of the output of each transform (ADR 0007).
	schemas []record.Schema
	// errSchemas holds the schema of the records each transform passes to error links.
	errSchemas []record.Schema
	// targetSchemas holds, for transforms that set them, the schemas of the records on
	// the data links to single targets (InitContext.SchemaTo); nil for the others.
	targetSchemas []map[string]record.Schema
	// inputs holds the merged schema of the incoming records of each transform; nil
	// for a transform without incoming links.
	inputs []*record.Schema
	// infos holds the schema of the records on the info link of each transform; nil
	// without one (S23b).
	infos []*record.Schema
	// maxErrors holds the resolved maxErrors of each transform, -1 for none; maxErrorsAll
	// that of the settings (S17d).
	maxErrors    []int64
	maxErrorsAll int64
	warnings     model.Errors
	emitMu       sync.Mutex
}

// Prepare creates the transforms of a pipeline: their types must exist and their
// configuration must be valid. The pipeline must have been validated (Pipeline.Validate)
// without errors. All problems are returned as model.Errors.
func Prepare(p *model.Pipeline, opts Options) (*Runner, error) {
	r, errs := build(p, opts)
	if err := errs.Err(); err != nil {
		return nil, err
	}
	diags := r.deriveSchemas()
	diags = append(diags, checkInfoLinks(p, opts.Registry)...)
	diags = append(diags, checkNamedInputs(p, opts.Registry)...)
	diags = append(diags, checkMaxErrors(p)...)
	diags = append(diags, checkErrorLinks(p, opts.Registry)...)
	if diags.HasErrors() {
		return nil, diags.Err()
	}
	diags.Sort()
	r.warnings = diags
	return r, nil
}

// build creates the transforms of a pipeline; a transform that cannot be created
// (unknown type, invalid configuration) stays nil and its problem is returned.
func build(p *model.Pipeline, opts Options) (*Runner, model.Errors) {
	if opts.Now == nil {
		opts.Now = time.Now
	}
	if opts.BatchSize <= 0 {
		opts.BatchSize = cmp.Or(p.Settings.BatchSize, DefaultBatchSize)
	}
	if opts.BufferSize <= 0 {
		opts.BufferSize = cmp.Or(p.Settings.BufferSize, DefaultBufferSize)
	}
	r := &Runner{p: p, opts: opts, graph: newGraph(p), transforms: make([]transform.Transform, len(p.Transforms)),
		copies: make([][]transform.Transform, len(p.Transforms)), maxErrors: make([]int64, len(p.Transforms))}
	var errs model.Errors
	var err error
	if r.maxErrorsAll, err = resolveLimit(p.Settings.MaxErrors, opts.Scope); err != nil {
		errs = append(errs, p.ErrorAt("$.settings.maxErrors", "settings.maxErrors: %v", err))
	}
	names := nameValues(p, opts.Scope)
	for i, t := range p.Transforms {
		if r.maxErrors[i], err = resolveLimit(t.MaxErrors, opts.Scope); err != nil {
			errs = append(errs, p.ErrorAt(fmt.Sprintf("$.transforms[%d].maxErrors", i), "transform %q: maxErrors: %v", t.ID, err))
		}
		if e := r.create(i, names); e != nil {
			errs = append(errs, e)
		}
	}
	return r, errs
}

// create creates transform i with its copies; on a problem it stays nil.
func (r *Runner) create(i int, names map[string]any) *model.Error {
	p, reg, t := r.p, r.opts.Registry, r.p.Transforms[i]
	path := fmt.Sprintf("$.transforms[%d]", i)
	def, ok := reg.Lookup(t.Type)
	if hint := reg.Hint(t.Type); !ok && hint != "" {
		return p.ErrorAt(path+".type", "transform %q: %s", t.ID, hint)
	}
	if !ok {
		return p.ErrorAt(path+".type", "transform %q: unknown transform type %q (available: %v)", t.ID, t.Type, reg.Types())
	}
	with, err := r.config(t, def, names)
	if err == nil {
		r.transforms[i], err = def.New(asText(with, reg, t.Type))
	}
	if err != nil {
		return p.ErrorAt(withPath(path, err), "transform %q (%s): %v", t.ID, t.Type, err)
	}
	if t.Copies > 1 && !def.Parallel {
		return p.ErrorAt(path+".copies", "transform %q: %s cannot run in several copies (it would read or write the same data more than once)", t.ID, t.Type)
	}
	// Further copies are separate instances of the same configuration.
	for range t.Copies - 1 {
		c, err := def.New(asText(with, reg, t.Type))
		if err != nil {
			return p.ErrorAt(path+".with", "transform %q (%s): %v", t.ID, t.Type, err)
		}
		r.copies[i] = append(r.copies[i], c)
	}
	return nil
}

// config returns the configuration of a transform with its ${…} references resolved and,
// for built-in transforms, the names of other files resolved (ADR 0032).
func (r *Runner) config(t model.Transform, def transform.Definition, names map[string]any) (map[string]any, error) {
	reg := r.opts.Registry
	with, err := expandWith(t.With, r.opts.Scope, fieldsWith(reg, t.Type, schema.FormatSecret),
		fieldsWith(reg, t.Type, schema.FormatSQL, schema.FormatScript), fieldsWith(reg, t.Type, schema.FormatParams),
		expressionPaths(reg, t.Type))
	if err != nil || def.Plugin != "" {
		// The host passes the configuration of a plugin as it is (ADR 0019).
		return with, err
	}
	return expandNames(with, t.With, namePaths(reg, t.Type), names)
}

// withPath returns the position of a problem with the configuration of the transform at
// path: the field of a transform.FieldError (e.g. with.path), else with.
func withPath(path string, err error) string {
	if fe, ok := errors.AsType[*transform.FieldError](err); ok && fe.Field != "" {
		return path + ".with." + fe.Field
	}
	return path + ".with"
}

// resolveLimit returns the value of a limit, -1 for none. A limit with ${…} is resolved
// with the scope; without one (runnel validate) it is checked when the run starts.
func resolveLimit(l model.Limit, scope *vars.Scope) (int64, error) {
	if l.Deferred() {
		if scope == nil {
			return -1, nil
		}
		s, err := scope.Expand(string(l))
		if err != nil {
			return -1, err
		}
		if l = model.Limit(s); l.Deferred() {
			return -1, fmt.Errorf("expected a whole number of 0 or more, got %q", s)
		}
	}
	n, ok, err := l.Value()
	if !ok || err != nil {
		return -1, err
	}
	return n, nil
}

// checkMaxErrors warns about maxErrors that has no effect: at a transform without an
// error link, and in the settings of a pipeline without any (S17d).
func checkMaxErrors(p *model.Pipeline) model.Errors {
	withLinks := map[string]bool{}
	for _, l := range p.Links {
		if l.Type == model.ErrorLink {
			withLinks[l.From] = true
		}
	}
	var diags model.Errors
	for i, t := range p.Transforms {
		if t.MaxErrors != "" && !withLinks[t.ID] {
			diags = append(diags, p.WarningAt(fmt.Sprintf("$.transforms[%d].maxErrors", i),
				"transform %q: maxErrors has no effect without an error link; a record with errors stops the pipeline", t.ID))
		}
	}
	if p.Settings.MaxErrors != "" && len(withLinks) == 0 {
		diags = append(diags, p.WarningAt("$.settings.maxErrors",
			"settings.maxErrors has no effect: no transform has an error link; a record with errors stops the pipeline"))
	}
	return diags
}

// checkErrorLinks warns about error links from transforms that never pass records with
// errors on.
func checkErrorLinks(p *model.Pipeline, reg *transform.Registry) model.Errors {
	var diags model.Errors
	for i, l := range p.Links {
		if l.Type != model.ErrorLink {
			continue
		}
		for _, t := range p.Transforms {
			if def, _ := reg.Lookup(t.Type); t.ID == l.From && !def.RecordErrors {
				diags = append(diags, p.WarningAt(fmt.Sprintf("$.links[%d].type", i),
					"link #%d (%s → %s): %s does not pass records with errors on; the error link is never used", i+1, l.From, l.To, t.Type))
			}
		}
	}
	return diags
}

// outLink is an outgoing link of a transform.
type outLink struct {
	ch     chan transform.Batch
	index  int    // index of the link in the pipeline
	to     int    // index of the transform it leads to
	target string // its id
	info   bool   // an info link: counted apart from the records read (S23b)
}

// port is a group of outgoing links that get the same records (e.g. all data links,
// the error links, or the links to one target), with the batch being collected for them.
type port struct {
	links []outLink
	batch transform.Batch
}

// values returns what expressions see besides the record (ADR 0006): vars, params, env,
// run and trigger. They are the same for all transforms and records of a run; each transform
// adds transform (node.values).
func (r *Runner) values(runID string, started time.Time) map[string]any {
	scope := r.opts.Scope
	if scope == nil {
		scope = model.PipelineScope(r.p, nil, nil, nil, nil)
	}
	variables, params := model.ExprValues(scope, r.p.Parameters)
	return map[string]any{
		"vars":   variables,
		"params": params,
		"env":    model.Environ(),
		"run":    map[string]any{"id": runID, "pipeline": r.p.Name, "environment": r.opts.Environment, "startedAt": started},
		// An untyped nil without one, so that trigger == nil holds.
		"trigger": triggerValue(r.opts.Trigger),
	}
}

func triggerValue(t map[string]any) any {
	if t == nil {
		return nil
	}
	return t
}
