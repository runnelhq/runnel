package model

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/runnelhq/runnel/internal/expr"
	"github.com/runnelhq/runnel/internal/vars"
)

// File format constants.
const (
	APIVersion      = "runnel/v1"
	KindWorkflow    = "Workflow"
	KindProject     = "Project"
	KindEnvironment = "Environment"
)

// checkHeader validates the fields every file starts with.
func checkHeader(s *source, kind, wantKind, apiVersion string) Errors {
	var errs Errors
	switch {
	case kind == "":
		errs = append(errs, s.errorf("$.kind", `missing required field "kind" (expected %q)`, wantKind))
	case kind != wantKind:
		errs = append(errs, s.errorf("$.kind", "kind must be %q, got %q", wantKind, kind))
	}
	switch {
	case apiVersion == "":
		errs = append(errs, s.errorf("$.apiVersion", `missing required field "apiVersion" (expected %q)`, APIVersion))
	case apiVersion != APIVersion:
		errs = append(errs, s.errorf("$.apiVersion", "unsupported apiVersion %q (supported: %s)", apiVersion, APIVersion))
	}
	return errs
}

// Workflow is the content of a *.workflow.yaml file: actions connected by links.
type Workflow struct {
	Kind       string `yaml:"kind" json:"kind"`
	APIVersion string `yaml:"apiVersion" json:"apiVersion"`
	// Name comes from the file name (ADR 0032), e.g. import for import.workflow.yaml.
	Name        string           `yaml:"-" json:"name"`
	Description string           `yaml:"description,omitempty" json:"description,omitempty"`
	Parameters  []Parameter      `yaml:"parameters,omitempty" json:"parameters,omitempty"`
	Outputs     []Output         `yaml:"outputs,omitempty" json:"outputs,omitempty"`
	Settings    WorkflowSettings `yaml:"settings,omitempty" json:"settings,omitzero"`
	Actions     []Action         `yaml:"actions,omitempty" json:"actions,omitempty"`
	Links       []Link           `yaml:"links,omitempty" json:"links,omitempty"`
	// Layout holds editor coordinates per action ID; it has no effect on execution.
	Layout map[string]Point `yaml:"layout,omitempty" json:"layout,omitempty"`
	// Notes explain something on the canvas (E41); they have no effect on execution.
	Notes []Note `yaml:"notes,omitempty" json:"notes,omitempty"`

	src *source
}

// Parameter is an input of a workflow, set via CLI, trigger or calling action.
type Parameter struct {
	Name        string `yaml:"name" json:"name"`
	Description string `yaml:"description,omitempty" json:"description,omitempty"`
	// Type is string (default), integer, number, boolean or json.
	Type     ValueType `yaml:"type,omitempty" json:"type,omitempty"`
	Default  string    `yaml:"default,omitempty" json:"default,omitempty"`
	Required bool      `yaml:"required,omitempty" json:"required,omitempty"`
	// Enum lists the allowed values, if restricted.
	Enum []string `yaml:"enum,omitempty" json:"enum,omitempty"`
}

// Output is a result value of a workflow, evaluated when it ends successfully.
type Output struct {
	Name        string    `yaml:"name" json:"name"`
	Description string    `yaml:"description,omitempty" json:"description,omitempty"`
	Type        ValueType `yaml:"type,omitempty" json:"type,omitempty"`
	// Value is the text of the output, usually with variables, e.g. "${STATUS}".
	Value string `yaml:"value" json:"value"`
}

// WorkflowSettings control the execution of a workflow as a whole.
type WorkflowSettings struct {
	Timeout           Duration `yaml:"timeout,omitempty" json:"timeout,omitempty"`
	MaxConcurrentRuns int      `yaml:"maxConcurrentRuns,omitempty" json:"maxConcurrentRuns,omitempty"`
	// OnError is the name of the workflow started when a run fails (ADR 0027, 0032);
	// none turns off that of the project; empty: that of the project.
	OnError string `yaml:"onError,omitempty" json:"onError,omitempty" doc:"Workflow started when a run of this workflow fails, by name; none: no error workflow; empty: the one of project.yaml"`
}

// Action is a step of a workflow.
type Action struct {
	ID          string `yaml:"id" json:"id"`
	Type        string `yaml:"type" json:"type"`
	Description string `yaml:"description,omitempty" json:"description,omitempty"`
	// With is the type-specific configuration of the action.
	With            map[string]any `yaml:"with,omitempty" json:"with,omitempty"`
	Timeout         Duration       `yaml:"timeout,omitempty" json:"timeout,omitempty"`
	Retry           *Retry         `yaml:"retry,omitempty" json:"retry,omitempty"`
	ContinueOnError bool           `yaml:"continueOnError,omitempty" json:"continueOnError,omitempty"`
	// Join defines when an action with several incoming links starts (see ADR 0003).
	// Empty means the project default.
	Join        JoinMode `yaml:"join,omitempty" json:"join,omitempty"`
	JoinTimeout Duration `yaml:"joinTimeout,omitempty" json:"joinTimeout,omitempty"`
	// ForEach repeats the action for every entry of a list (an expression, e.g.
	// "{{ results.list.output }}"); the entry is "row" in its expressions (S24b).
	ForEach string `yaml:"forEach,omitempty" json:"forEach,omitempty"`
	// Parallel is the number of entries of forEach run at the same time; 0: 1.
	Parallel int `yaml:"parallel,omitempty" json:"parallel,omitempty"`
	// ContinueOnEntryError lets all entries of forEach run when one fails (the action
	// fails at the end); false: the first failed entry stops the others. Same polarity as
	// continueOnError (R5a).
	ContinueOnEntryError bool `yaml:"continueOnEntryError,omitempty" json:"continueOnEntryError,omitempty"`
}

// MaxParallel limits the entries of forEach that run at the same time.
const MaxParallel = 64

// Retry configures repeated attempts of a failed action.
type Retry struct {
	// Attempts is the total number of attempts, including the first one.
	Attempts int `yaml:"attempts" json:"attempts"`
	// Backoff is the wait before the second attempt.
	Backoff Duration `yaml:"backoff,omitempty" json:"backoff,omitempty"`
	// Strategy is "fixed" (default: always Backoff) or "exponential" (Backoff doubles after each attempt).
	Strategy RetryStrategy `yaml:"strategy,omitempty" json:"strategy,omitempty"`
}

// RetryStrategy defines how the wait between attempts develops.
type RetryStrategy string

// Retry strategies.
const (
	RetryFixed       RetryStrategy = "fixed"
	RetryExponential RetryStrategy = "exponential"
)

// Wait returns the wait before the given attempt (2 = first retry).
func (r Retry) Wait(attempt int) time.Duration {
	d, _ := r.Backoff.Value()
	if r.Strategy == RetryExponential {
		for i := 2; i < attempt && d < 24*time.Hour; i++ {
			d *= 2
		}
	}
	return d
}

// JoinMode defines when an action with several incoming links starts (see ADR 0003).
type JoinMode string

// Join modes.
const (
	JoinAll   JoinMode = "all"
	JoinFirst JoinMode = "first"
	JoinEach  JoinMode = "each"
	// JoinAllSucceeded starts once all incoming links fired; a dead one skips the action.
	JoinAllSucceeded JoinMode = "allSucceeded"
)

// JoinModesText lists the join modes for messages.
const JoinModesText = "all, allSucceeded, first or each"

// Valid reports whether j is a join mode; empty (the default) is valid.
func (j JoinMode) Valid() bool {
	switch j {
	case "", JoinAll, JoinAllSucceeded, JoinFirst, JoinEach:
		return true
	}
	return false
}

// Waits reports whether the mode waits for all incoming links (all, allSucceeded):
// only then does joinTimeout apply.
func (j JoinMode) Waits() bool {
	return j != JoinFirst && j != JoinEach
}

// Link connects two actions. It is followed when its condition holds.
type Link struct {
	From string `yaml:"from" json:"from"`
	To   string `yaml:"to" json:"to"`
	// When is "success" (default), "failure", "always" or an expression "{{ … }}".
	When string `yaml:"when,omitempty" json:"when,omitempty"`
	// Loop marks a link back to an earlier action (see ADR 0003).
	Loop     bool `yaml:"loop,omitempty" json:"loop,omitempty"`
	Disabled bool `yaml:"disabled,omitempty" json:"disabled,omitempty"`
}

// ConditionKind classifies the condition of a link.
type ConditionKind string

// Condition kinds.
const (
	OnSuccess    ConditionKind = "success"
	OnFailure    ConditionKind = "failure"
	Always       ConditionKind = "always"
	OnExpression ConditionKind = "expression"
)

// Condition returns the kind of the link's condition and, for expressions,
// the expression text without the surrounding "{{ }}".
func (l Link) Condition() (kind ConditionKind, expr string) {
	when := strings.TrimSpace(l.When)
	switch when {
	case "", string(OnSuccess):
		return OnSuccess, ""
	case string(OnFailure):
		return OnFailure, ""
	case string(Always):
		return Always, ""
	}
	if inner, ok := strings.CutPrefix(when, "{{"); ok {
		if inner, ok := strings.CutSuffix(inner, "}}"); ok && strings.TrimSpace(inner) != "" {
			return OnExpression, strings.TrimSpace(inner)
		}
	}
	return "", ""
}

// Point is a position on the editor canvas.
type Point struct {
	X float64 `yaml:"x" json:"x"`
	Y float64 `yaml:"y" json:"y"`
}

// LoadWorkflow reads and parses a workflow file.
func LoadWorkflow(path string) (*Workflow, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return ParseWorkflow(filepath.ToSlash(path), data)
}

// ParseWorkflow parses a workflow from YAML. name is used in error messages.
// The returned error is of type Errors and lists all problems found.
func ParseWorkflow(name string, data []byte) (*Workflow, error) {
	return parseFile(ReadWorkflow(name, data))
}

// ReadWorkflow parses a workflow like ParseWorkflow, but also returns it when only
// fields are invalid (e.g. an unknown join mode or an invalid duration): the editor can
// then still show the workflow and the errors at their fields. The workflow is nil if
// the file cannot be read at all (syntax error, wrong types, unknown fields); the
// returned error lists the problems in both cases.
func ReadWorkflow(name string, data []byte) (*Workflow, error) {
	return readFile(name, data, func(src *source) *Workflow { return &Workflow{src: src} })
}

var (
	idPattern         = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_-]*$`)
	actionTypePattern = regexp.MustCompile(`^[a-z][a-z0-9-]*(\.[a-z][a-z0-9-]*)+$`)
)

// validate checks each field on its own. References between elements
// (e.g. links to existing actions) are checked separately.
func (w *Workflow) validate() error {
	c := &workflowCheck{s: w.src, roots: workflowRoots}
	c.errs = append(c.errs, checkHeader(c.s, w.Kind, KindWorkflow, w.APIVersion)...)
	var nameErrs Errors
	w.Name, nameErrs = blockName(c.s, KindWorkflow)
	c.errs = append(c.errs, nameErrs...)
	c.errs = append(c.errs, checkParameters(c.s, w.Parameters, expr.WorkflowRoots)...)
	c.outputs(w.Outputs)
	c.settings(w.Settings)
	for i := range w.Actions {
		c.action(i, &w.Actions[i])
	}
	for i, l := range w.Links {
		c.link(i, l)
	}
	texts := actionTexts(w.Actions, w.Links)
	for i, o := range w.Outputs {
		texts = append(texts, exprText{fmt.Sprintf("$.outputs[%d].value", i), fmt.Sprintf("output %q", o.Name), o.Value})
	}
	c.setRefs(texts)
	c.errs = append(c.errs, checkNotes(c.s, w.Notes)...)
	return c.errs.errOrNil()
}

// workflowCheck collects the problems found by (*Workflow).validate in file order.
type workflowCheck struct {
	s     *source
	errs  Errors
	roots rootSet
	// sets are the names of the values of the core.set actions by id (S133a).
	sets map[string][]string
	// states are those of the core.get-state actions with values (S166).
	states map[string][]string
}

// rootSet are the names expressions may use: in links and outputs, in the configuration
// of an action and in that of an action with forEach.
// hint adds to the message of an expression with an unknown name, if it has something to say.
type rootSet struct {
	workflow, action, row []string
	hint                  func(msg string) string
}

// workflowRoots are the names of a workflow (ADR 0006).
var workflowRoots = rootSet{expr.WorkflowRoots, expr.ActionRoots, expr.RowRoots, workflowHint}

// workflowHint explains with, which only composite actions have (ADR 0034).
func workflowHint(msg string) string {
	if strings.HasSuffix(msg, "unknown name with") {
		return "; with is only available in composite actions"
	}
	if hint := valuesHint(msg); hint != "" {
		return hint
	}
	return connectionHint(msg)
}

// connectionHint explains connection, which only some actions have (S95).
func connectionHint(msg string) string {
	if strings.HasSuffix(msg, "unknown name "+expr.ConnectionRoot) {
		return "; connection is only available in http.request with a connection of type m365, not in its field connection"
	}
	return ""
}

func (c *workflowCheck) add(path, format string, args ...any) {
	c.errs = append(c.errs, c.s.errorf(path, format, args...))
}

// Expressions {{ … }} are compiled when the file is read, so that mistakes show up
// before a run (ADR 0006); they are evaluated by the engine.
func (c *workflowCheck) checkExprIn(path, label, text string, roots []string) {
	if !expr.Contains(text) {
		return
	}
	if err := expr.Check(text, roots); err != nil {
		c.add(path, "%s: %v%s", label, err, c.roots.hint(err.Error()))
	}
}

func (c *workflowCheck) checkExpr(path, label, text string) {
	c.checkExprIn(path, label, text, c.roots.workflow)
}

// checkWith checks the expressions in the configuration of an action. The
// configuration of an action with forEach may use row, the current entry.
func (c *workflowCheck) checkWith(path, label string, v any, roots []string) {
	switch v := v.(type) {
	case string:
		c.checkExprIn(path, label, v, roots)
	case map[string]any:
		for _, k := range slices.Sorted(maps.Keys(v)) {
			c.checkWith(path+"."+k, label, v[k], roots)
		}
	case []any:
		for i, e := range v {
			c.checkWith(fmt.Sprintf("%s[%d]", path, i), label, e, roots)
		}
	}
}

// duration checks a fixed duration; one with ${…} is checked when the run starts (K2).
func (c *workflowCheck) duration(path, label string, d Duration) {
	if d.Deferred() {
		return
	}
	if _, err := d.Value(); err != nil {
		c.add(path, "%s: %v", label, err)
	}
}

func (c *workflowCheck) outputs(list []Output) {
	seen := map[string]bool{}
	for i, o := range list {
		path := fmt.Sprintf("$.outputs[%d]", i)
		switch {
		case o.Name == "":
			c.add(path, `output: missing required field "name"`)
		case !vars.ValidName(o.Name):
			c.add(path+".name", "invalid output name %q (letters, digits and _, not starting with a digit)", o.Name)
		}
		// A missing name has its own message; an invalid one can still be a duplicate.
		if o.Name != "" {
			if seen[o.Name] {
				c.add(path+".name", "duplicate output %q", o.Name)
			}
			seen[o.Name] = true
		}
		if !o.Type.Valid() {
			c.add(path+".type", "output %q: invalid type %q (expected %s)", o.Name, o.Type, typeNames())
		}
		switch {
		case o.Value == "":
			c.add(path, `output %q: missing required field "value"`, o.Name)
		case o.Type.Valid() && !IsDynamic(o.Value):
			if _, err := o.Type.Parse(o.Value); err != nil {
				c.add(path+".value", "output %q: value %v", o.Name, err)
			}
		default:
			c.checkExpr(path+".value", fmt.Sprintf("output %q", o.Name), o.Value)
		}
	}
}

func (c *workflowCheck) settings(s WorkflowSettings) {
	c.duration("$.settings.timeout", "settings.timeout", s.Timeout)
	if s.MaxConcurrentRuns < 0 {
		c.add("$.settings.maxConcurrentRuns", "maxConcurrentRuns must not be negative")
	}
	if msg := CheckOnErrorName(s.OnError); msg != "" {
		c.add("$.settings.onError", "%s", msg)
	}
}

// action checks the action at index i; the checks of its parts follow in file order.
func (c *workflowCheck) action(i int, a *Action) {
	path := fmt.Sprintf("$.actions[%d]", i)
	label := c.actionHeader(path, i, a)
	c.duration(path+".timeout", label+" timeout", a.Timeout)
	c.duration(path+".joinTimeout", label+" joinTimeout", a.JoinTimeout)
	roots := c.actionForEach(path, label, a)
	with := a.With
	if fields, ok := CodeFields[a.Type]; ok && with != nil {
		with = maps.Clone(with)
		for _, field := range fields {
			delete(with, field) // code, not expressions (ADR 0028)
		}
	}
	if ConnectionRootTypes[a.Type] && with != nil {
		// The connection of the action in its other fields (S95).
		with = maps.Clone(with)
		if conn, ok := with["connection"]; ok {
			c.checkWith(path+".with.connection", label, conn, roots)
			delete(with, "connection")
		}
		roots = append(slices.Clone(roots), expr.ConnectionRoot)
	}
	if a.Type == SetType && with != nil {
		// The values may use the values above them (S133a).
		with = maps.Clone(with)
		names := c.setValues(path+".with.values", label, with["values"], roots)
		// With forEach, output holds the items of the entries (output.items[].output).
		if a.ID != "" && a.ForEach == "" {
			if c.sets == nil {
				c.sets = map[string][]string{}
			}
			c.sets[a.ID] = names
		}
		delete(with, "values")
	}
	if list, ok := with["values"].([]any); ok && a.Type == GetStateType && a.ID != "" && a.ForEach == "" {
		if c.states == nil {
			c.states = map[string][]string{}
		}
		c.states[a.ID] = setNames(list)
	}
	c.checkWith(path+".with", label, with, roots)
	if !a.Join.Valid() {
		c.add(path+".join", "%s: invalid join %q (expected %s)", label, a.Join, JoinModesText)
	}
	if a.Retry != nil {
		c.actionRetry(path, label, a.Retry)
	}
}

// actionHeader checks id and type of an action and returns the label for its messages.
func (c *workflowCheck) actionHeader(path string, i int, a *Action) string {
	label := fmt.Sprintf("action #%d", i+1)
	switch {
	case a.ID == "":
		c.add(path, `%s: missing required field "id"`, label)
	case !idPattern.MatchString(a.ID):
		c.add(path+".id", "invalid action id %q (letters, digits, - and _, starting with a letter)", a.ID)
	default:
		label = fmt.Sprintf("action %q", a.ID)
	}
	switch {
	case a.Type == "":
		c.add(path, `%s: missing required field "type"`, label)
	case !actionTypePattern.MatchString(a.Type):
		c.add(path+".type", `%s: invalid type %q (expected "<namespace>.<name>", e.g. "file.copy")`, label, a.Type)
	}
	return label
}

// actionForEach checks forEach, parallel and continueOnEntryError and returns the
// roots allowed in expressions of the configuration.
func (c *workflowCheck) actionForEach(path, label string, a *Action) []string {
	if a.ForEach == "" {
		// Without forEach, parallel is wrong whatever its value: one message.
		if a.Parallel != 0 {
			c.add(path+".parallel", "%s: parallel is only possible with forEach", label)
		}
		if a.ContinueOnEntryError {
			c.add(path+".continueOnEntryError", "%s: continueOnEntryError is only possible with forEach", label)
		}
		return c.roots.action
	}
	if !expr.Contains(a.ForEach) {
		c.add(path+".forEach", "%s: forEach must be an expression that returns a list, e.g. \"{{ results.list.output }}\"", label)
	} else {
		c.checkExprIn(path+".forEach", label+" forEach", a.ForEach, c.roots.action)
	}
	if a.Parallel < 0 || a.Parallel > MaxParallel {
		c.add(path+".parallel", "%s: parallel must be between 1 and %d (0 or missing: 1)", label, MaxParallel)
	}
	// Even an invalid forEach is meant as a loop: with may use row, so that the
	// mistake is reported once at forEach and not again as "unknown name row".
	return c.roots.row
}

func (c *workflowCheck) actionRetry(path, label string, r *Retry) {
	if r.Attempts < 1 {
		c.add(path+".retry.attempts", "%s: retry attempts must be at least 1", label)
	}
	c.duration(path+".retry.backoff", label+" retry backoff", r.Backoff)
	switch r.Strategy {
	case "", RetryFixed, RetryExponential:
	default:
		c.add(path+".retry.strategy", "%s: invalid retry strategy %q (expected fixed or exponential)", label, r.Strategy)
	}
}

func (c *workflowCheck) link(i int, l Link) {
	path := fmt.Sprintf("$.links[%d]", i)
	label := fmt.Sprintf("link #%d", i+1)
	if l.From == "" {
		c.add(path, `%s: missing required field "from"`, label)
	}
	if l.To == "" {
		c.add(path, `%s: missing required field "to"`, label)
	}
	switch kind, _ := l.Condition(); kind {
	case "":
		c.add(path+".when", `%s: invalid condition %q (expected success, failure, always or an expression "{{ … }}")`, label, l.When)
	case OnExpression:
		c.checkExpr(path+".when", label, l.When)
	}
}

// WarningAt creates a warning located at a YAML path of the workflow file.
func (w *Workflow) WarningAt(path, format string, args ...any) *Error {
	if w.src == nil {
		return &Error{Severity: SeverityWarning, Msg: fmt.Sprintf(format, args...)}
	}
	return w.src.warnf(path, format, args...)
}

// ErrorAt creates an error located at a YAML path of the workflow file, e.g. "$.actions[2].type".
// It is meant for checks outside this package, e.g. by the engine before a run.
func (w *Workflow) ErrorAt(path, format string, args ...any) *Error {
	if w.src == nil {
		return &Error{Msg: fmt.Sprintf(format, args...)}
	}
	return w.src.errorf(path, format, args...)
}
