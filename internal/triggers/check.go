package triggers

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/runnelhq/runnel/internal/check"
	"github.com/runnelhq/runnel/internal/connections"
	"github.com/runnelhq/runnel/internal/expr"
	"github.com/runnelhq/runnel/internal/model"
	"github.com/runnelhq/runnel/internal/runs/prepare"
)

// TargetParams finds the target of a trigger among the building blocks of the project
// (ADR 0032), keeps its file in the trigger (TargetFile) and returns its parameters and
// a description such as "workflow import"; the error is located at the field that names
// the target.
func TargetParams(t *model.Trigger, blocks *model.Blocks) ([]model.Parameter, string, error) {
	x, err := t.ResolveTarget(blocks)
	if err != nil {
		return nil, "", err
	}
	return readTargetParams(t, blocks.Dir, x)
}

// loadedTargetParams is TargetParams for the target found when the trigger was loaded,
// in the project folder dir; it does not change the trigger.
func loadedTargetParams(t *model.Trigger, dir string) ([]model.Parameter, string, error) {
	kind, name := t.Target()
	if t.TargetFile() == "" {
		return nil, "", t.ErrorAt(t.TargetField(), "%s %s was not found when the trigger was loaded", model.KindWord(kind), name)
	}
	return readTargetParams(t, dir, model.Block{Kind: kind, Name: name, Path: t.TargetFile()})
}

func readTargetParams(t *model.Trigger, dir string, x model.Block) ([]model.Parameter, string, error) {
	params, what, err := prepare.ReadParameters(dir, x)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return nil, "", t.ErrorAt(t.TargetField(), "%s not found in the project (its file was removed)", what)
	case errors.Is(err, prepare.ErrHasErrors):
		return nil, what, t.ErrorAt(t.TargetField(), "%s has errors; check it with \"runnel validate\"", what)
	case err != nil:
		return nil, "", t.ErrorAt(t.TargetField(), "cannot read %s: %v", what, err)
	}
	return params, what, nil
}

// CheckTrigger checks what a trigger refers to (roadmap S37): the target exists in the
// project (blocks, its building blocks) and has no errors, the environment exists and
// the parameters fit the target like those of a call (CheckCalls). p is the project of
// the trigger; it may be nil if the project could not be loaded. local is the store
// local the trigger reads its secrets from (ADR 0022); nil: not available. env is the
// environment of the server (ADR 0031), which a trigger without one runs with; empty:
// the default environment. It keeps the file of the target in the trigger (TargetFile).
func CheckTrigger(t *model.Trigger, p *model.Project, blocks *model.Blocks, local model.LocalSecrets, env string) model.Errors {
	var errs model.Errors
	if p != nil && t.Environment != "" && p.Environments[t.Environment] == nil {
		names := p.EnvironmentNames()
		hint := "the project has no environments"
		if len(names) > 0 {
			hint = "environments: " + strings.Join(names, ", ")
		}
		errs = append(errs, t.ErrorAt("$.environment", "environment %q not found (%s)", t.Environment, hint))
	}
	errs = append(errs, checkCatchUp(t)...)
	errs = append(errs, checkAfter(t, blocks, env)...)
	errs = append(errs, checkMail(t, p, env)...)
	t.UseSecrets(model.SecretLookup(p, triggerEnvironment(t, p, env), local))
	params, what, err := TargetParams(t, blocks)
	if located, ok := errors.AsType[*model.Error](err); ok {
		return append(errs, located)
	}
	given := t.Params
	if t.Type == model.TriggerFile {
		errs = append(errs, checkFileParam(t, params, what)...)
		if slices.ContainsFunc(params, func(p model.Parameter) bool { return p.Name == t.With.Param }) {
			given = maps.Clone(t.Params)
			if given == nil {
				given = map[string]any{}
			}
			given[t.With.Param] = nil // set at start; not a fixed value to check
		}
	}
	if t.Type == model.TriggerHTTP {
		errs = append(errs, checkHTTPTrigger(t, params, what)...)
		return errs // the required parameters may come with the request
	}
	return append(errs, check.GivenParams(t.ErrorAt, "$", "", params, what, given)...)
}

// checkCatchUp warns about catchUp settings of a cron trigger that have no effect:
// catchUp: latest needs the last run in the run history, catchUpWithin needs catchUp:
// latest.
func checkCatchUp(t *model.Trigger) model.Errors {
	if t.Type != model.TriggerCron {
		return nil
	}
	switch mode := t.HistoryMode(); {
	case t.CatchUpMode() == model.CatchUpLatest && mode != model.HistoryAll:
		return model.Errors{t.WarningAt("$.with.catchUp", "catchUp: latest has no effect with history: %s; the run history does not keep every run, so missed times are not caught up", mode)}
	case t.CatchUpMode() != model.CatchUpLatest && t.With.CatchUpWithin != "":
		return model.Errors{t.WarningAt("$.with.catchUpWithin", "catchUpWithin is only used with catchUp: latest")}
	}
	return nil
}

// checkHTTPTrigger checks an http trigger against its target: the fixed params fit,
// each placeholder of the path is a parameter that is not fixed, and the environment
// variable or secret of the token or the HMAC secret is there.
func checkHTTPTrigger(t *model.Trigger, params []model.Parameter, what string) model.Errors {
	var errs model.Errors
	declared := map[string]bool{}
	for _, p := range params {
		declared[p.Name] = true
	}
	for _, key := range slices.Sorted(maps.Keys(t.Params)) {
		if !declared[key] {
			errs = append(errs, t.ErrorAt("$.params."+key, "parameter %s is not declared by %s (declared: %s)", key, what, check.DeclaredOf(params)))
		}
	}
	errs = append(errs, checkFixedValues(t, params, what)...)
	for _, name := range t.Placeholders() {
		switch {
		case !declared[name]:
			errs = append(errs, t.ErrorAt("$.with.path", "placeholder {%s} is not a parameter of %s (declared: %s)", name, what, check.DeclaredOf(params)))
		case t.Params[name] != nil:
			errs = append(errs, t.ErrorAt("$.with.path", "placeholder {%s} is also set under params; fixed values cannot come from the request", name))
		}
	}
	if t.HasToken() {
		if tok, err := t.Token(); err != nil {
			errs = append(errs, t.ErrorAt("$.with.auth.token", "%v", err))
		} else if shortToken(tok) {
			errs = append(errs, t.WarningAt("$.with.auth.token", "%s", shortTokenText))
		}
	}
	if t.HMAC() != nil {
		if _, err := t.HMACSecret(); err != nil {
			errs = append(errs, t.ErrorAt("$.with.auth.hmac.secret", "%v", err))
		}
	}
	return errs
}

// MinTokenLength is the shortest token of an http trigger without a warning: shorter
// ones could be guessed by anyone who reaches the listener (threat model, B2).
const MinTokenLength = 32

const shortTokenText = "the token has fewer than 32 characters and could be guessed; use a random value of at least 32 characters"

func shortToken(tok string) bool { return utf8.RuneCountInString(tok) < MinTokenLength }

// checkFixedValues checks the fixed values under params against the types of the target.
func checkFixedValues(t *model.Trigger, params []model.Parameter, what string) model.Errors {
	var errs model.Errors
	for _, p := range params {
		v, ok := t.Params[p.Name]
		if !ok {
			continue
		}
		if text, fixed := check.StaticText(v); fixed {
			if _, err := p.CheckValue(text); err != nil {
				errs = append(errs, t.ErrorAt("$.params."+p.Name, "parameter %s (%s) of %s: %v", p.Name, p.Type.OrString(), what, err))
			}
		}
	}
	return errs
}

// checkFileParam checks the parameter that receives the path (mode each, type string)
// or the paths as a JSON list (mode batch, type json) of a file trigger.
func checkFileParam(t *model.Trigger, params []model.Parameter, what string) model.Errors {
	name := t.With.Param
	if _, ok := t.Params[name]; ok {
		return model.Errors{t.ErrorAt("$.params."+name, "parameter %s is set by the file trigger (with.param); remove it from params", name)}
	}
	i := slices.IndexFunc(params, func(p model.Parameter) bool { return p.Name == name })
	if i < 0 {
		return model.Errors{t.ErrorAt("$.with.param", "parameter %s is not declared by %s (declared: %s)", name, what, check.DeclaredOf(params))}
	}
	want := model.TypeString
	if t.FileMode() == model.FileBatch {
		want = model.TypeJSON
	}
	if got := params[i].Type.OrString(); got != want {
		return model.Errors{t.ErrorAt("$.with.param", "parameter %s of %s has type %s; with mode: %s it gets %s, so it must have type %s",
			name, what, got, t.FileMode(), map[string]string{model.FileEach: "the path of a file", model.FileBatch: "a JSON list of paths"}[t.FileMode()], want)}
	}
	if len(params[i].Enum) > 0 {
		return model.Errors{t.ErrorAt("$.with.param", "parameter %s of %s allows only some values (enum); a file path cannot be one of them", name, what)}
	}
	return nil
}

// TriggerParams returns the parameters of a trigger as text, as given at start; those
// with an expression (after and mail triggers) are left out: ExprParams evaluates them.
func TriggerParams(t *model.Trigger) map[string]string {
	if len(t.Params) == 0 {
		return nil
	}
	out := make(map[string]string, len(t.Params))
	for k, v := range t.Params {
		if isExpr(v) {
			continue
		}
		if s, ok := check.StaticText(v); ok {
			out[k] = s
		} else {
			out[k] = fmt.Sprint(v) // ${…} is resolved like a value given at start
		}
	}
	return out
}

// isExpr reports whether a parameter of a trigger file is an expression {{ … }}.
func isExpr(v any) bool {
	s, ok := v.(string)
	return ok && expr.Contains(s)
}

// ExprParams evaluates the parameters of a trigger that are expressions {{ … }}; trigger is
// StartRequest.Trigger, e.g. the run that started an after trigger; nil for
// "Run target now". The values are data: given at start like the values of a
// request, never expanded again.
func ExprParams(ctx context.Context, t *model.Trigger, trigger map[string]any) (map[string]string, error) {
	var out map[string]string
	var root any
	if trigger != nil {
		root = trigger
	}
	for _, k := range slices.Sorted(maps.Keys(t.Params)) {
		v := t.Params[k]
		if !isExpr(v) {
			continue
		}
		tpl, err := expr.Compile(v.(string), expr.TriggerParamRoots)
		if err == nil {
			v, err = tpl.Eval(ctx, map[string]any{"trigger": root})
		}
		if err != nil {
			return nil, fmt.Errorf("parameter %s of trigger %s: %w", k, t.Name, err)
		}
		if out == nil {
			out = map[string]string{}
		}
		out[k] = expr.Format(v)
	}
	return out, nil
}

// triggerEnvironment returns the environment the runs of a trigger use: its own, else
// that of the server, else the default environment of the project; nil without one.
func triggerEnvironment(t *model.Trigger, p *model.Project, server string) *model.Environment {
	if p == nil {
		return nil
	}
	name := t.Environment
	if name == "" {
		name = server
	}
	if name == "" {
		name = p.DefaultEnvironment
	}
	return p.Environments[name]
}

// checkAfter checks an after trigger against the project (ADR 0035): the run it waits
// for is a workflow or pipeline of the project, and runs started by after triggers do
// not start each other without end. Only the triggers that start runs on a server with
// the environment env count; t replaces the one with its name.
func checkAfter(t *model.Trigger, blocks *model.Blocks, env string) model.Errors {
	if t.Type != model.TriggerAfter || blocks == nil {
		return nil
	}
	if _, err := t.ResolveSource(blocks); err != nil {
		if located, ok := errors.AsType[*model.Error](err); ok {
			return model.Errors{located}
		}
		return nil
	}
	all, _ := blocks.LoadTriggers() // files with problems are reported for themselves
	var active []*model.Trigger
	for _, u := range all {
		if u.Environment == "" || env == "" || u.Environment == env {
			active = append(active, u)
		}
	}
	if t.Environment != "" && env != "" && t.Environment != env {
		return nil // starts no runs on this server
	}
	if cycle, via := model.AfterCycle(t, active); cycle != nil {
		return model.Errors{t.ErrorAt(t.SourceField(), "runs would start each other without end: %s; remove one of the after triggers of this cycle: %s", strings.Join(cycle, " → "), orList(via))}
	}
	return nil
}

// orList joins names as "a", "a or b" or "a, b or c"; a name that repeats counts once.
func orList(names []string) string {
	var list []string
	for _, n := range names {
		if !slices.Contains(list, n) {
			list = append(list, n)
		}
	}
	if len(list) < 2 {
		return strings.Join(list, "")
	}
	return strings.Join(list[:len(list)-1], ", ") + " or " + list[len(list)-1]
}

// checkMail checks a mail trigger against the project (ADR 0037): its connection is there and
// opens a mailbox, and its filters are valid.
func checkMail(t *model.Trigger, p *model.Project, env string) model.Errors {
	if t.Type != model.TriggerMail {
		return nil
	}
	var errs model.Errors
	if err := watchOf(t).Check(); err != nil {
		field, _, _ := strings.Cut(err.Error(), ":")
		errs = append(errs, t.ErrorAt("$.with."+field, "%v", err))
	}
	if t.MailAfter() == model.MailRead {
		errs = append(errs, t.WarningAt("$.with.after", "after: read only sees unread mails: one that someone opens first is never processed; after: move is safer"))
	}
	if p == nil {
		return errs
	}
	name, err := mailConnection(t, p, triggerEnvironment(t, p, env))
	if err != nil {
		return append(errs, t.ErrorAt("$.with.connection", "%v", err))
	}
	c := p.Connections[name]
	switch {
	case c == nil:
		errs = append(errs, t.ErrorAt("$.with.connection", "%s", model.UnknownConnection(p, name)))
	case c.Type != connections.TypeIMAP && c.Type != connections.TypeM365:
		errs = append(errs, t.ErrorAt("$.with.connection", "connection %s has type %s, not imap or m365", name, c.Type))
	case c.Type == connections.TypeM365 && strings.TrimSpace(fmt.Sprint(cmp.Or(c.With["mailbox"], any("")))) == "":
		errs = append(errs, t.ErrorAt("$.with.connection", "connection %s names no mailbox: set mailbox in it", name))
	}
	return errs
}
