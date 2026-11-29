package runs

import (
	"reflect"
	"time"
	"unicode/utf8"

	"github.com/runnelhq/runnel/internal/engine/workflow"
	"github.com/runnelhq/runnel/internal/expr"
	"github.com/runnelhq/runnel/internal/model"
	"github.com/runnelhq/runnel/internal/vars"
)

// maxPartChars limits the value of a part of a condition, in characters (E23d1).
const maxPartChars = 200

// LinkData is the result of a link in the last run started in the editor (E23d1): the
// last evaluation, with the value of the condition and of its parts. Secrets are masked.
type LinkData struct {
	// Index is the place of the link in the file (links[i]).
	Index    int                 `json:"index"`
	From     string              `json:"from"`
	To       string              `json:"to"`
	Kind     model.ConditionKind `json:"kind"`
	Loop     bool                `json:"loop,omitempty"`
	Disabled bool                `json:"disabled,omitempty"`
	// Result is empty while the link waits for its source (the run is still running) and
	// for disabled links.
	Result workflow.LinkResult `json:"result,omitempty"`
	Reason workflow.LinkReason `json:"reason,omitempty"`
	// Evaluations counts the evaluations (a source in a loop runs more than once); the
	// other fields are those of the last one.
	Evaluations int         `json:"evaluations"`
	Source      *LinkSource `json:"source,omitempty"`
	// ContinueOnError: the source failed, but continueOnError counts it as succeeded.
	ContinueOnError bool `json:"continueOnError,omitempty"`
	// When is the condition after ${…}, Value its value and Parts the values of its parts
	// (only for conditions with an expression); Error the error of the evaluation.
	When  string     `json:"when,omitempty"`
	Value *bool      `json:"value,omitempty"`
	Parts []LinkPart `json:"parts,omitempty"`
	Error string     `json:"error,omitempty"`
	// Dropped is set when the run had kept MaxStepDataBytes already: when and the parts
	// are left out.
	Dropped bool `json:"dropped,omitempty"`
}

// LinkSource is the execution of the source a link was evaluated after.
type LinkSource struct {
	Run        int             `json:"run"`
	Status     workflow.Status `json:"status"`
	DurationMs int64           `json:"durationMs"`
}

// LinkPart is a part of a condition with its value (expr.Part).
type LinkPart struct {
	Code string `json:"code"`
	// Path is set for a path in the operand before it.
	Path bool `json:"path,omitempty"`
	// Type is null, boolean, integer, number, text, date, duration, list or object.
	Type string `json:"type,omitempty"`
	// Value is the value; for lists and objects nil and Size the number of entries or
	// keys. Texts are cut to 200 characters (Truncated).
	Value     any    `json:"value"`
	Size      int    `json:"size,omitempty"`
	Truncated bool   `json:"truncated,omitempty"`
	Error     string `json:"error,omitempty"`
}

type linkData struct {
	link model.Link
	data LinkData
	src  *stepExec
	size int
}

// Link keeps the last evaluation of a link (workflow.StepRecorder).
func (r *stepRecorder) Link(ev workflow.LinkEval) {
	if ev.Link < 0 || ev.Link >= len(r.links) {
		return
	}
	d := LinkData{Result: ev.Result, Reason: ev.Reason, ContinueOnError: ev.IgnoredError, Error: limitError(ev.Err, r.mask)}
	if ev.When != "" {
		d.When = limitText(r.mask.String(ev.When))
	}
	if ev.Reason == workflow.ReasonCondition {
		v := ev.Result == workflow.LinkFollowed
		d.Value = &v
	}
	size := 96 + len(d.When) + len(d.Error)
	for _, p := range ev.Parts {
		lp := r.part(p)
		size += 48 + len(lp.Code) + len(lp.Error)
		if s, ok := lp.Value.(string); ok {
			size += len(s)
		}
		d.Parts = append(d.Parts, lp)
	}
	src, _ := ev.Source.(*stepExec)
	r.mu.Lock()
	defer r.mu.Unlock()
	l := &r.links[ev.Link]
	if src == nil {
		if execs := r.execs[l.link.From]; len(execs) > 0 {
			src = execs[len(execs)-1]
		}
	}
	d.Evaluations = l.data.Evaluations
	switch ev.Reason {
	case workflow.ReasonStatus, workflow.ReasonCondition, workflow.ReasonError:
		d.Evaluations++
	}
	r.used -= l.size
	if r.used+size > MaxStepDataBytes {
		d.When, d.Parts, d.Dropped = "", nil, true
		size = 96 + len(d.Error)
	}
	r.used += size
	l.data, l.src, l.size = d, src, size
}

// part copies a part of a condition: masked, texts cut to maxPartChars.
func (r *stepRecorder) part(p expr.Part) LinkPart { return NewLinkPart(p, r.mask) }

// NewLinkPart copies a part of an expression for the editor: masked, texts cut to 200
// characters, lists and objects as their size (also for trying expressions, E25a).
func NewLinkPart(p expr.Part, mask *vars.Mask) LinkPart {
	lp := LinkPart{Code: mask.String(p.Code), Path: p.Path}
	if p.Err != nil {
		lp.Error = limitError(p.Err, mask)
		return lp
	}
	text := func(typ, s string) {
		s = mask.String(s)
		if utf8.RuneCountInString(s) > maxPartChars {
			s, lp.Truncated = string([]rune(s)[:maxPartChars]), true
		}
		lp.Type, lp.Value = typ, s
	}
	switch v := p.Value.(type) {
	case nil:
		lp.Type = "null"
	case bool:
		lp.Type, lp.Value = "boolean", v
	case int, int8, int16, int32, int64, uint, uint8, uint16, uint32, uint64:
		lp.Type, lp.Value = "integer", v
	case float32, float64:
		lp.Type, lp.Value = "number", v
	case string:
		text("text", v)
	case time.Time:
		text("date", expr.Format(v))
	case time.Duration:
		text("duration", expr.Format(v))
	default:
		switch rv := reflect.ValueOf(v); rv.Kind() {
		case reflect.Slice, reflect.Array:
			lp.Type, lp.Size = "list", rv.Len()
		case reflect.Map:
			lp.Type, lp.Size = "object", rv.Len()
		default: // e.g. a decimal number
			text("number", expr.Format(v))
		}
	}
	return lp
}

// linkList returns the links of the workflow with their last result.
func (r *stepRecorder) linkList() []LinkData {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]LinkData, len(r.links))
	for i, l := range r.links {
		d := l.data
		kind, _ := l.link.Condition()
		d.Index, d.From, d.To, d.Kind, d.Loop, d.Disabled = i, l.link.From, l.link.To, kind, l.link.Loop, l.link.Disabled
		if e := l.src; e != nil {
			d.Source = &LinkSource{Run: e.run, Status: e.status, DurationMs: e.duration.Milliseconds()}
		}
		out[i] = d
	}
	return out
}

// Links lists the links of the last run started in the editor with their result (E23d1).
func (m *Manager) Links(runID string) ([]LinkData, error) {
	rec := m.stepsOf(runID)
	if rec == nil {
		return nil, ErrNoStepData
	}
	return rec.linkList(), nil
}
