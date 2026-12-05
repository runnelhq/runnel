package editing

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/shopspring/decimal"

	"github.com/runnelhq/runnel/internal/expr"
	"github.com/runnelhq/runnel/internal/model"
	"github.com/runnelhq/runnel/internal/server/files"
	"github.com/runnelhq/runnel/internal/server/reply"
	"github.com/runnelhq/runnel/internal/stepdata"
	"github.com/runnelhq/runnel/internal/vars"
)

// Limits of trying expressions (E25a).
const (
	MaxEvalBody       = 1 << 20
	MaxEvalExpression = 16 << 10
	MaxEvalResult     = 64 << 10
)

var (
	// EvalTimeout is how long the server waits for an evaluation.
	EvalTimeout = time.Second
	// EvalSlots limits the evaluations at once. A slot is free only when its evaluation
	// has ended: after EvalTimeout the evaluation stops at its next check (a function, a
	// round of a list function), soon after the answer.
	EvalSlots = make(chan struct{}, 2)
)

type evalRequest struct {
	Expression string `json:"expression"`
	File       struct {
		Path string `json:"path,omitempty"`
		// Kind is workflow or pipeline; without it, it follows from the path.
		Kind string `json:"kind,omitempty"`
	} `json:"file"`
	Field struct {
		Action    string `json:"action,omitempty"`
		Transform string `json:"transform,omitempty"`
		Key       string `json:"key,omitempty"`
		Link      *int   `json:"link,omitempty"`
		// ForEach tells that the action has forEach (only with own data; a run knows it).
		ForEach bool `json:"forEach,omitempty"`
	} `json:"field"`
	Environment string `json:"environment,omitempty"`
	Context     struct {
		// Source is run (the last run started in the editor) or data.
		Source string          `json:"source"`
		RunID  string          `json:"runId,omitempty"`
		Run    int             `json:"run,omitempty"`
		Entry  int             `json:"entry,omitempty"`
		Data   json.RawMessage `json:"data,omitempty"`
	} `json:"context"`
	// IncludeContext asks for the context built from the run (the tree of the test data).
	IncludeContext bool `json:"includeContext,omitempty"`
}

// EvalResponse is the result of trying an expression.
type EvalResponse struct {
	Value     any    `json:"value"`
	Type      string `json:"type,omitempty"`
	Size      int    `json:"size,omitempty"`
	Truncated bool   `json:"truncated,omitempty"`
	// KeepsType tells that the text is one expression, so that the value keeps its type.
	KeepsType      bool                `json:"keepsType"`
	AfterVariables string              `json:"afterVariables,omitempty"`
	Parts          []stepdata.LinkPart `json:"parts,omitempty"`
	Error          *evalError          `json:"error,omitempty"`
	Warnings       []evalWarning       `json:"warnings,omitempty"`
	Context        map[string]any      `json:"context,omitempty"`
}

type evalError struct {
	// Kind is syntax or runtime.
	Kind    string `json:"kind"`
	Message string `json:"message"`
	// Line and Column (in characters, from 1) are in the text after ${…}.
	Line       int      `json:"line"`
	Column     int      `json:"column"`
	Empty      string   `json:"empty,omitempty"`
	Keys       []string `json:"keys,omitempty"`
	Suggestion string   `json:"suggestion,omitempty"`
}

type evalWarning struct {
	// Kind is truncated, dropped, notRun, secret, env or result.
	Kind    string `json:"kind"`
	Message string `json:"message"`
	Path    string `json:"path,omitempty"`
}

// Evaluate tries an expression for the expression editor (E25a, internal): with the
// context of a field in the last run started in the editor or with data from the editor.
// Nothing is kept or logged; ${secret:…} is never resolved.
func (api *API) Evaluate(w http.ResponseWriter, r *http.Request) {
	var req evalRequest
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, MaxEvalBody))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil {
		if _, ok := errors.AsType[*http.MaxBytesError](err); ok {
			reply.Error(w, http.StatusRequestEntityTooLarge, fmt.Sprintf("the request is larger than %d bytes", MaxEvalBody))
			return
		}
		reply.Error(w, http.StatusBadRequest, "invalid request: "+err.Error())
		return
	}
	if len(req.Expression) > MaxEvalExpression {
		reply.Error(w, http.StatusBadRequest, fmt.Sprintf("the expression is longer than %d bytes", MaxEvalExpression))
		return
	}
	kind := req.File.Kind
	if kind == "" {
		kind = files.Kind(req.File.Path)
	}
	if kind != "workflow" && kind != "pipeline" {
		reply.Error(w, http.StatusBadRequest, "expressions can be tried in workflows and pipelines (file.path or file.kind)")
		return
	}
	var (
		c   evalCtx
		err error
	)
	switch req.Context.Source {
	case "run":
		c, err = api.runContext(&req, kind)
	case "data":
		c, err = api.dataContext(&req, kind)
	default:
		err = reply.Errorf(http.StatusBadRequest, `invalid context.source %q (expected run or data)`, req.Context.Source)
	}
	if err != nil {
		reply.Err(w, err)
		return
	}
	select {
	case EvalSlots <- struct{}{}:
	default:
		reply.Error(w, http.StatusTooManyRequests, "other expressions are being evaluated; try again")
		return
	}
	text, warnings, problem := c.expand(req.Expression)
	res := EvalResponse{Warnings: append(c.warnings, warnings...)}
	if text != req.Expression {
		res.AfterVariables = text
	}
	if req.IncludeContext && req.Context.Source == "run" {
		res.Context = c.values
	}
	if problem != nil {
		<-EvalSlots
		res.Error = problem
		reply.JSON(w, http.StatusOK, res)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), EvalTimeout)
	defer cancel()
	done := make(chan expr.Trial, 1)
	go func() {
		defer func() { <-EvalSlots }()
		done <- expr.Try(ctx, text, c.roots, c.values)
	}()
	select {
	case tr := <-done:
		if ctx.Err() == nil {
			res.fill(tr, text)
			break
		}
		res.Error = &evalError{Kind: expr.KindRuntime, Message: fmt.Sprintf("the expression took longer than %s; it was given up", EvalTimeout), Line: 1, Column: 1}
	case <-ctx.Done():
		res.Error = &evalError{Kind: expr.KindRuntime, Message: fmt.Sprintf("the expression took longer than %s; it was given up", EvalTimeout), Line: 1, Column: 1}
	}
	reply.JSON(w, http.StatusOK, res)
}

// fill sets the value, the parts and the error of a trial of text.
func (res *EvalResponse) fill(tr expr.Trial, text string) {
	res.KeepsType = tr.Whole
	if e := tr.Err; e != nil {
		line, col := expr.LineColumn(text, e.Offset)
		res.Error = &evalError{Kind: e.Kind, Message: e.Msg, Line: line, Column: col, Empty: e.Empty, Keys: e.Keys, Suggestion: e.Suggestion}
	}
	for _, p := range tr.Parts {
		res.Parts = append(res.Parts, stepdata.NewLinkPart(p, nil))
	}
	if tr.Err != nil {
		return
	}
	info := stepdata.NewLinkPart(expr.Part{Value: tr.Value}, nil)
	res.Type, res.Size = info.Type, info.Size
	if s, ok := tr.Value.(string); ok {
		res.Size = utf8.RuneCountInString(s)
	}
	var cuts []stepdata.Truncation
	res.Value, cuts = stepdata.LimitValue(jsonReady(tr.Value), "result", MaxEvalResult, nil)
	if len(cuts) > 0 {
		res.Truncated = true
		res.Warnings = append(res.Warnings, evalWarning{Kind: "result", Message: fmt.Sprintf("Result larger than %d KB – shown up to %d KB", MaxEvalResult>>10, MaxEvalResult>>10)})
	}
}

// jsonReady turns values JSON does not write as expressions show them into texts or
// exact numbers: durations, decimals.
func jsonReady(v any) any {
	switch v := v.(type) {
	case time.Duration:
		return expr.Format(v)
	case decimal.Decimal:
		return json.Number(v.String())
	case []any:
		out := make([]any, len(v))
		for i, x := range v {
			out[i] = jsonReady(x)
		}
		return out
	case map[string]any:
		out := make(map[string]any, len(v))
		for k, x := range v {
			out[k] = jsonReady(x)
		}
		return out
	}
	return v
}

// evalCtx is the context of an evaluation: the names, the values and the variables.
type evalCtx struct {
	roots  []string
	values map[string]any
	// lookup returns the text of a variable for ${…}.
	lookup   func(name string) (string, error)
	warnings []evalWarning
}

// runContext builds the context from the last run started in the editor.
func (api *API) runContext(req *evalRequest, kind string) (evalCtx, error) {
	f := req.Field
	if kind != "workflow" {
		return evalCtx{}, reply.Errorf(http.StatusBadRequest, "runs of pipelines keep no data; use own data")
	}
	field := stepdata.ExprField{Action: f.Action, Link: -1, Run: req.Context.Run, Entry: req.Context.Entry}
	switch {
	case f.Link != nil && *f.Link >= 0 && f.Action == "":
		field.Link = *f.Link
	case f.Link == nil && f.Action != "":
	default:
		return evalCtx{}, reply.Errorf(http.StatusBadRequest, "field: give an action or a link")
	}
	if req.Context.Run < 0 || req.Context.Entry < 0 {
		return evalCtx{}, reply.Errorf(http.StatusBadRequest, "context.run and context.entry count from 1")
	}
	rc, err := api.Runs.ExprContext(req.Context.RunID, field)
	if err != nil {
		return evalCtx{}, reply.Errorf(http.StatusNotFound, "%v", err)
	}
	c := evalCtx{roots: expr.WorkflowRoots, values: rc.Values, lookup: func(name string) (string, error) {
		if v, ok := rc.Vars[name]; ok {
			return v, nil
		}
		return "", fmt.Errorf("variable %q is %w", name, vars.ErrUndefined)
	}}
	switch {
	case rc.ForEach && f.Key != "forEach":
		c.roots = expr.RowRoots
	case f.Action != "":
		c.roots = expr.ActionRoots
	}
	if rc.NotRun {
		c.warnings = append(c.warnings, evalWarning{Kind: "notRun", Message: "the step did not run in this run; the data is that of the steps that ran"})
	}
	for _, t := range rc.Truncated {
		c.warnings = append(c.warnings, evalWarning{Kind: "truncated", Path: t.Path,
			Message: fmt.Sprintf("the data of the run was cut here (%d of %d kept); the result may differ from the run", t.Kept, t.Length)})
	}
	for _, id := range rc.Dropped {
		c.warnings = append(c.warnings, evalWarning{Kind: "dropped", Path: "results." + id, Message: "the run kept no data of this step (limit of the data of a run)"})
	}
	return c, nil
}

// dataContext builds the context from the data the editor sent (own data, a record of
// the preview); names that are not given are empty.
func (api *API) dataContext(req *evalRequest, kind string) (evalCtx, error) {
	c := evalCtx{roots: expr.ActionRoots, values: map[string]any{}}
	// action and transform have the id of the field unless the data gives them (S78);
	// the editor names a transform as action, too.
	self := map[string]any{"action": map[string]any{"id": req.Field.Action}}
	switch {
	case kind == "pipeline":
		c.roots = expr.RecordRoots
		self = map[string]any{"transform": map[string]any{"id": cmp.Or(req.Field.Transform, req.Field.Action)}}
	case req.Field.Link != nil:
		c.roots = expr.WorkflowRoots
	case req.Field.ForEach && req.Field.Key != "forEach":
		c.roots = expr.RowRoots
	}
	data := map[string]any{}
	if len(req.Context.Data) > 0 && !bytes.Equal(req.Context.Data, []byte("null")) {
		dec := json.NewDecoder(bytes.NewReader(req.Context.Data))
		dec.UseNumber()
		var v any
		if err := dec.Decode(&v); err != nil {
			return evalCtx{}, reply.Errorf(http.StatusBadRequest, "invalid context.data: %v", err)
		}
		var ok bool
		if data, ok = numbers(v).(map[string]any); !ok {
			return evalCtx{}, reply.Errorf(http.StatusBadRequest, "context.data must be an object with the names of expressions")
		}
	}
	for name := range data {
		if !slices.Contains(c.roots, name) {
			return evalCtx{}, reply.Errorf(http.StatusBadRequest, "context.data: unknown name %q (expected %s)", name, strings.Join(c.roots, ", "))
		}
	}
	for _, name := range c.roots {
		v, ok := data[name]
		switch {
		case ok:
		case self[name] != nil:
			v = self[name]
		case name != "result" && name != "row" && name != "request":
			v = map[string]any{}
		}
		c.values[name] = v
	}
	scope, err := api.dataScope(req.Environment, c.values)
	if err != nil {
		return evalCtx{}, err
	}
	c.lookup = func(name string) (string, error) { return scope.Expand("${" + name + "}") }
	return c, nil
}

// dataScope resolves ${…} with own data: the variables of the project and the chosen
// environment (as /variables), overridden by vars of the data; ${env:…} reads env of
// the data, never the environment of the server.
func (api *API) dataScope(envName string, values map[string]any) (*vars.Scope, error) {
	var layers []vars.Layer
	if p, err := api.Proj.Load(); err == nil {
		if dir, err := filepath.Abs(api.Proj.Dir); err == nil {
			layers = append(layers, vars.Layer{Name: "built-in", Values: map[string]string{model.ProjectDirVariable: dir}})
		}
		layers = append(layers, vars.Layer{Name: "project", Values: p.Variables})
		env, err := p.SelectEnvironment(envName)
		if err != nil {
			return nil, reply.Errorf(http.StatusBadRequest, "%v", err)
		}
		if env != nil {
			layers = append(layers, vars.Layer{Name: "environment", Values: env.Variables})
		}
	}
	own := map[string]string{}
	if m, ok := values["vars"].(map[string]any); ok {
		for k, v := range m {
			own[k] = expr.Format(v)
		}
	}
	scope := vars.NewScope(append(layers, vars.Layer{Name: "data", Values: own})...)
	env, _ := values["env"].(map[string]any)
	scope.LookupEnv = func(name string) (string, bool) {
		v, ok := env[name]
		return expr.Format(v), ok
	}
	return scope, nil
}

// refPattern finds ${…} references, with the "$" of an escaped "$${".
var refPattern = regexp.MustCompile(`\$?\$\{[^}]*\}`)

// expand replaces the ${…} references of text like a run, but ${secret:…} by *** and
// ${env:…} only from env of the context.
func (c *evalCtx) expand(text string) (string, []evalWarning, *evalError) {
	var warnings []evalWarning
	warned := map[string]bool{}
	warn := func(kind, msg string) {
		if !warned[kind] {
			warned[kind] = true
			warnings = append(warnings, evalWarning{Kind: kind, Message: msg})
		}
	}
	var b strings.Builder
	last := 0
	for _, loc := range refPattern.FindAllStringIndex(text, -1) {
		ref := text[loc[0]:loc[1]]
		b.WriteString(text[last:loc[0]])
		last = loc[1]
		if strings.HasPrefix(ref, "$$") { // escaped: the text stays, with one "$"
			b.WriteString(ref[1:])
			continue
		}
		refs, err := vars.Parse(ref)
		if err != nil || len(refs) != 1 {
			line, col := expr.LineColumn(text, loc[0])
			return text, warnings, &evalError{Kind: expr.KindSyntax, Message: errText(err, "invalid reference "+ref), Line: line, Column: col}
		}
		v, err := c.resolve(refs[0], warn)
		if err != nil {
			line, col := expr.LineColumn(text, loc[0])
			return text, warnings, &evalError{Kind: expr.KindRuntime, Message: err.Error(), Line: line, Column: col}
		}
		b.WriteString(v)
	}
	b.WriteString(text[last:])
	return b.String(), warnings, nil
}

func (c *evalCtx) resolve(r vars.Ref, warn func(kind, msg string)) (string, error) {
	switch r.Kind {
	case vars.KindSecret:
		warn("secret", "secrets (${secret:…}) are never resolved when trying expressions; *** stands for the value")
		return vars.Masked, nil
	case vars.KindEnv:
		env, _ := c.values["env"].(map[string]any)
		if v, ok := env[r.Name]; ok && (expr.Format(v) != "" || !r.HasDefault) {
			return expr.Format(v), nil
		}
		if r.HasDefault {
			return r.Default, nil
		}
		warn("env", "environment variables of the server are not used when trying expressions; ${env:…} is empty unless env is in own data")
		return "", nil
	}
	v, err := c.lookup(r.Name)
	switch {
	case errors.Is(err, vars.ErrSecretNotAllowed):
		warn("secret", "secrets (${secret:…}) are never resolved when trying expressions; *** stands for the value")
		return vars.Masked, nil
	case err != nil && r.HasDefault && errors.Is(err, vars.ErrUndefined):
		return r.Default, nil
	case err == nil && v == "" && r.HasDefault:
		return r.Default, nil
	}
	return v, err
}

func errText(err error, fallback string) string {
	if err != nil {
		return err.Error()
	}
	return fallback
}

// numbers turns the numbers of JSON into whole numbers (int) where they are, like the
// values of a run, and into float64 otherwise.
func numbers(v any) any {
	switch v := v.(type) {
	case json.Number:
		if i, err := v.Int64(); err == nil {
			return int(i)
		}
		f, _ := v.Float64()
		return f
	case []any:
		for i, x := range v {
			v[i] = numbers(x)
		}
	case map[string]any:
		for k, x := range v {
			v[k] = numbers(x)
		}
	}
	return v
}
