package model

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/runnelhq/runnel/internal/vars"
)

// Project layout.
const (
	// ProjectFile is the fixed file in the project folder (ADR 0032): the anchor by which
	// Runnel finds the folder.
	ProjectFile = "project.yaml"
	// EnvironmentsDir is the folder runnel init suggests for environments.
	EnvironmentsDir = "environments"
)

// Project is the content of project.yaml plus the environments of the project.
type Project struct {
	Kind               string            `yaml:"kind" json:"kind" doc:"Type of the file" schema:"required,enum=Project"`
	APIVersion         string            `yaml:"apiVersion" json:"apiVersion" doc:"Version of the file format" schema:"required,enum=runnel/v1"`
	Name               string            `yaml:"name" json:"name" doc:"Name of the project" schema:"required,example=my-project"`
	Description        string            `yaml:"description,omitempty" json:"description,omitempty" doc:"What the project does; shown in the editor"`
	Requires           string            `yaml:"requires,omitempty" json:"requires,omitempty" doc:"Oldest version of Runnel the project works with, e.g. >=1.2; an older Runnel reports an error instead of running it" schema:"example=>=1.2"`
	DefaultEnvironment string            `yaml:"defaultEnvironment,omitempty" json:"defaultEnvironment,omitempty" doc:"Environment used when a run names none, e.g. dev; the name of a file <name>.environment.yaml" schema:"example=dev"`
	Variables          map[string]string `yaml:"variables,omitempty" json:"variables,omitempty" doc:"Variables for all environments, used as ${NAME}; an environment can override them. Values may use other variables, e.g. ${BASE}\\inbox"`
	SecretStore        string            `yaml:"secretStore,omitempty" json:"secretStore,omitempty" doc:"Where ${secret:NAME} reads secrets from, unless an environment sets its own: env (environment variables), inline (secrets: in the file, plain text) or local (the local secret store of the account, set with runnel secret set); empty: local" schema:"enum=env|inline|local"`
	Secrets            map[string]string `yaml:"secrets,omitempty" json:"-" doc:"Secrets in plain text for secretStore: inline, used as ${secret:NAME} where no environment has its own; only for development and simple APIs"`
	// Settings control the runs of the project as a whole (roadmap S37) and hold the
	// defaults for its workflows (R5b, before: the block workflow).
	Settings ProjectSettings `yaml:"settings,omitempty" json:"settings,omitzero" doc:"Defaults and limits for the runs of the project"`

	// Dir is the project directory as passed to LoadProject.
	Dir string `yaml:"-" json:"-"`
	// Environments by name (files <name>.environment.yaml, ADR 0032).
	Environments map[string]*Environment `yaml:"-" json:"environments,omitempty"`
	// Connections by name (files <name>.connection.yaml, ADR 0022); those without errors.
	Connections map[string]*Connection `yaml:"-" json:"-"`
	// Plugins by name (folders <name> with <name>.plugin.yaml, ADR 0019); those without errors.
	Plugins map[string]*Plugin `yaml:"-" json:"-"`
	// Blocks is the directory of the building blocks of the project (ADR 0032).
	Blocks *Blocks `yaml:"-" json:"-"`
	// Warnings of the files of the project when LoadProject found no errors (e.g. requires
	// in a development build); they do not keep the project from running, validate shows them.
	Warnings Errors `yaml:"-" json:"-"`

	src *source
}

// ProjectSettings control the runs of a project.
type ProjectSettings struct {
	// DefaultJoin applies to actions without "join" (ADR 0003); empty means all. Until
	// R5b it was workflow.defaultJoin.
	DefaultJoin JoinMode `yaml:"defaultJoin,omitempty" json:"defaultJoin,omitempty" doc:"When an action with several incoming links starts, if it sets no join: all (every link decided), allSucceeded (every link fired, else skipped), first or each" schema:"enum=all|allSucceeded|first|each,default=all"`
	// MaxConcurrentRuns limits the runs of the server that run at the same time; a
	// start beyond it is rejected (KONZEPT, chapter 6.4). 0: no limit.
	MaxConcurrentRuns int `yaml:"maxConcurrentRuns,omitempty" json:"maxConcurrentRuns,omitempty" doc:"Most runs of the project at the same time on the server; a start beyond it is rejected. 0: no limit" schema:"default=0"`
	// History controls the run history of the project (ADR 0026).
	History HistorySettings `yaml:"history,omitempty" json:"history,omitzero" doc:"Run history of the project: which runs are kept"`
	// OnError is the workflow started after a failed run (ADR 0027), relative to the project.
	OnError string `yaml:"onError,omitempty" json:"onError,omitempty" doc:"Workflow started when a run of the project fails (not for runs in the editor), relative to the project; it gets the FAILED_… parameters it declares. A workflow or pipeline can set its own or none" schema:"example=workflows/on-error.workflow.yaml"`
}

// Limits of the run history (ADR 0026, S26c).
const (
	DefaultHistoryDays = 30
	DefaultHistoryRuns = 10000
	MaxHistoryDays     = 3650
	MaxHistoryRuns     = 1000000
)

// Retention returns how long and how many runs the history keeps, with the defaults.
func (h HistorySettings) Retention() (days, runs int) {
	days, runs = h.KeepDays, h.MaxRuns
	if days <= 0 {
		days = DefaultHistoryDays
	}
	if runs <= 0 {
		runs = DefaultHistoryRuns
	}
	return days, runs
}

// HistorySettings control the run history of a project (ADR 0026, S26b, S26c).
type HistorySettings struct {
	// KeepDays and MaxRuns limit the history (S26c): older runs and those beyond the
	// newest MaxRuns are removed. 0: the default.
	KeepDays int `yaml:"keepDays,omitempty" json:"keepDays,omitempty" doc:"Days ended runs are kept in the run history; older ones are removed" schema:"default=30"`
	MaxRuns  int `yaml:"maxRuns,omitempty" json:"maxRuns,omitempty" doc:"Most runs kept in the run history of the project; the oldest beyond it are removed" schema:"default=10000"`
	// CLI chooses which runs of runnel run are kept: all, errors or none.
	CLI string `yaml:"cli,omitempty" json:"cli,omitempty" doc:"Which ended runs of runnel run are kept in the run history: all, errors (only failed ones) or none; runnel run --history overrides it" schema:"enum=all|errors|none,default=all"`
}

// Environment is the content of a file <name>.environment.yaml: variables for one target system.
type Environment struct {
	Kind       string `yaml:"kind" json:"kind" doc:"Type of the file" schema:"required,enum=Environment"`
	APIVersion string `yaml:"apiVersion" json:"apiVersion" doc:"Version of the file format" schema:"required,enum=runnel/v1"`
	// Name comes from the file name (ADR 0032), e.g. prod for prod.environment.yaml.
	Name        string            `yaml:"-" json:"name"`
	Description string            `yaml:"description,omitempty" json:"description,omitempty" doc:"What the environment is for, e.g. the production system"`
	Variables   map[string]string `yaml:"variables,omitempty" json:"variables,omitempty" doc:"Variables of this environment, used as ${NAME}; they override those of project.yaml"`
	SecretStore string            `yaml:"secretStore,omitempty" json:"secretStore,omitempty" doc:"Where ${secret:NAME} reads secrets from in this environment, instead of secretStore of project.yaml: env (environment variables), inline (secrets: in this file, plain text) or local (the local secret store of the account, set with runnel secret set)" schema:"enum=env|inline|local"`
	Secrets     map[string]string `yaml:"secrets,omitempty" json:"-" doc:"Secrets of this environment in plain text for secretStore: inline, used as ${secret:NAME}; only for development and simple APIs"`

	src *source
}

// FindProjectDir searches start and its parent directories for project.yaml
// and returns the absolute path of the directory containing it.
func FindProjectDir(start string) (string, bool, error) {
	dir, err := filepath.Abs(start)
	if err != nil {
		return "", false, err
	}
	for {
		info, err := os.Stat(filepath.Join(dir, ProjectFile))
		switch {
		case err == nil && !info.IsDir():
			return dir, true, nil
		case err != nil && !errors.Is(err, fs.ErrNotExist):
			return "", false, err
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", false, nil
		}
		dir = parent
	}
}

// LoadProject reads project.yaml and the environments, connections and plugins of the
// project in dir, found by one walk of the folder (ScanProject, ADR 0032).
// Errors in the files are returned as Errors, covering all files at once (with the
// warnings among them); a project with only warnings loads without error and keeps them
// in Warnings, so that they never stop a run, the server or a trigger.
func LoadProject(dir string) (*Project, error) {
	return loadProject(dir, func() (*Blocks, error) { return ScanProject(dir) })
}

// LoadProject loads the project of the directory (its folder Dir) like LoadProject,
// without walking the folder again.
func (b *Blocks) LoadProject() (*Project, error) {
	return loadProject(b.Dir, func() (*Blocks, error) { return b, nil })
}

// loadProject is LoadProject with the directory from scan, called after project.yaml
// could be read.
func loadProject(dir string, scan func() (*Blocks, error)) (*Project, error) {
	var errs Errors
	collect := func(err error) error {
		if es, ok := errors.AsType[Errors](err); ok {
			errs = append(errs, es...)
			return nil
		}
		return err
	}

	p := &Project{}
	src, err := readSource(filepath.Join(dir, ProjectFile))
	if err == nil {
		err = src.decode(p)
	}
	if err != nil {
		if err := collect(err); err != nil {
			return nil, err
		}
		p = nil
	} else {
		p.src = src
		errs = append(errs, p.validate()...)
	}

	blocks, err := scan()
	if err != nil {
		return nil, err
	}
	// Problems with the names of workflows, pipelines and triggers belong to those files
	// (validate, LoadTriggers): they do not keep the project from loading.
	envs, err := blocks.LoadEnvironments()
	if err := collect(err); err != nil {
		return nil, err
	}
	conns, err := blocks.LoadConnections()
	if err := collect(err); err != nil {
		return nil, err
	}
	plugins, err := blocks.LoadPlugins()
	if err := collect(err); err != nil {
		return nil, err
	}

	if p != nil {
		p.Dir = dir
		p.Environments = envs
		p.Connections = conns
		p.Plugins = plugins
		p.Blocks = blocks
		if d := p.DefaultEnvironment; d != "" && envs[d] == nil {
			if _, found := blocks.Find(KindEnvironment, d); !found {
				errs = append(errs, p.src.errorf("$.defaultEnvironment", "%s", missingDefaultEnvironment(d)))
			}
		}
	}
	if errs.HasErrors() {
		return p, errs.errOrNil()
	}
	if p != nil && len(errs) > 0 {
		errs.Sort()
		p.Warnings = errs
	}
	return p, nil
}

// missingDefaultEnvironment is the message for a defaultEnvironment without its file.
func missingDefaultEnvironment(name string) string {
	return fmt.Sprintf("default environment %q not found (no file %s in the project)", name, FileName(KindEnvironment, name))
}

// LoadEnvironments reads the environment files of the directory; problems of all files
// are returned at once as Errors, the environments without errors by name.
func (b *Blocks) LoadEnvironments() (map[string]*Environment, error) {
	list, errs, err := readBlocks(b, KindEnvironment, ReadEnvironment)
	if err != nil {
		return nil, err
	}
	out := make(map[string]*Environment, len(list))
	for _, env := range list {
		out[env.Name] = env
	}
	return out, errs.errOrNil()
}

func readSource(path string) (*source, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return parseSource(filepath.ToSlash(path), data)
}

// ReadEnvironment parses and checks an environment file; name is the file (the name of
// the environment comes from it) and is used in messages, e.g. the text shown in the
// editor (E10).
func ReadEnvironment(name string, data []byte) (*Environment, error) {
	src, err := parseSource(name, data)
	if err != nil {
		return nil, err
	}
	env := &Environment{src: src}
	if err := src.decodeBlock(env); err != nil {
		return nil, err
	}
	errs := checkHeader(src, env.Kind, KindEnvironment, env.APIVersion)
	var nameErrs Errors
	env.Name, nameErrs = blockName(src, KindEnvironment)
	errs = append(errs, nameErrs...)
	errs = append(errs, checkVariables(src, env.Variables)...)
	errs = append(errs, checkReferenceSyntax(src)...)
	errs = append(errs, checkSecretStore(src, env.SecretStore)...)
	errs = append(errs, checkSecretNames(src, env.Secrets)...)
	errs = append(errs, checkSecrets(src, nil, nil)...)
	if err := errs.errOrNil(); err != nil {
		return nil, err
	}
	return env, nil
}

// ReadProject parses and checks project.yaml from data, e.g. the text shown in the editor
// (E10); name is used in messages. envExists reports whether an environment exists, for
// defaultEnvironment (nil: not checked).
func ReadProject(name string, data []byte, envExists func(env string) bool) (*Project, error) {
	src, err := parseSource(name, data)
	if err != nil {
		return nil, err
	}
	p := &Project{src: src}
	if err := src.decode(p); err != nil {
		return nil, err
	}
	errs := p.validate()
	if d := p.DefaultEnvironment; d != "" && envExists != nil && !envExists(d) {
		errs = append(errs, src.errorf("$.defaultEnvironment", "%s", missingDefaultEnvironment(d)))
	}
	return p, errs.errOrNil()
}

func (p *Project) validate() Errors {
	errs := checkHeader(p.src, p.Kind, KindProject, p.APIVersion)
	if strings.TrimSpace(p.Name) == "" {
		errs = append(errs, p.src.errorf("$.name", `missing required field "name"`))
	}
	errs = append(errs, checkRequires(p.src, p.Requires, "the project")...)
	if !p.Settings.DefaultJoin.Valid() {
		errs = append(errs, p.src.errorf("$.settings.defaultJoin", "invalid defaultJoin %q (expected %s)", p.Settings.DefaultJoin, JoinModesText))
	}
	if p.Settings.MaxConcurrentRuns < 0 {
		errs = append(errs, p.src.errorf("$.settings.maxConcurrentRuns", "maxConcurrentRuns must not be negative"))
	}
	if h := p.Settings.History; h.KeepDays < 0 || h.KeepDays > MaxHistoryDays {
		errs = append(errs, p.src.errorf("$.settings.history.keepDays", "keepDays must be between 1 and %d (0 or missing: %d)", MaxHistoryDays, DefaultHistoryDays))
	}
	if h := p.Settings.History; h.MaxRuns < 0 || h.MaxRuns > MaxHistoryRuns {
		errs = append(errs, p.src.errorf("$.settings.history.maxRuns", "maxRuns must be between 1 and %d (0 or missing: %d)", MaxHistoryRuns, DefaultHistoryRuns))
	}
	switch p.Settings.History.CLI {
	case "", HistoryAll, HistoryErrors, HistoryNone:
	default:
		errs = append(errs, p.src.errorf("$.settings.history.cli", "invalid history %q (expected all, errors or none)", p.Settings.History.CLI))
	}
	if p.Settings.OnError == OnErrorNone {
		errs = append(errs, p.src.errorf("$.settings.onError", "onError: none is only for workflows and pipelines (to turn off the setting of the project); leave settings.onError out instead"))
	} else if msg := CheckOnErrorPath(p.Settings.OnError); msg != "" {
		errs = append(errs, p.src.errorf("$.settings.onError", "%s", msg))
	}
	errs = append(errs, checkVariables(p.src, p.Variables)...)
	errs = append(errs, checkReferenceSyntax(p.src)...)
	errs = append(errs, checkSecretStore(p.src, p.SecretStore)...)
	errs = append(errs, checkSecretNames(p.src, p.Secrets)...)
	errs = append(errs, checkSecrets(p.src, nil, nil)...)
	return errs
}

func checkVariables(s *source, values map[string]string) Errors {
	var errs Errors
	for _, name := range slices.Sorted(maps.Keys(values)) {
		if !vars.ValidName(name) {
			errs = append(errs, s.errorf(keyPath("$.variables", name),
				"invalid variable name %q (letters, digits and _, not starting with a digit)", name))
		}
	}
	return errs
}

// SelectEnvironment returns the environment with the given name, or the default
// environment if name is empty. It returns nil (and no error) if neither is set.
func (p *Project) SelectEnvironment(name string) (*Environment, error) {
	if name == "" {
		name = p.DefaultEnvironment
	}
	if name == "" {
		return nil, nil
	}
	if env := p.Environments[name]; env != nil {
		return env, nil
	}
	return nil, fmt.Errorf("environment %q not found in project %q (available: %s)",
		name, p.Name, strings.Join(p.EnvironmentNames(), ", "))
}

// EnvironmentNames returns the names of all environments, sorted.
func (p *Project) EnvironmentNames() []string {
	return slices.Sorted(maps.Keys(p.Environments))
}

// ProjectDirVariable is the built-in variable with the absolute path of the project
// folder (ADR 0020), e.g. for paths put together in expressions. A variable of the same
// name in the project, an environment or the parameters takes precedence.
const ProjectDirVariable = "PROJECT_DIR"

// BuiltinLayer is the name of the variable layer of the built-in variables (the lowest).
const BuiltinLayer = "runnel"

// absDir returns dir as an absolute path, or as it is if that fails.
func absDir(dir string) string {
	if abs, err := filepath.Abs(dir); err == nil {
		return abs
	}
	return dir
}

// ParametersLayer is the name of the variable layer with the parameter values given at
// start (highest priority); its values are literal (vars.Layer.Literal).
const ParametersLayer = "parameters"

// ParameterDefaultsLayer is the name of the variable layer with the default values of
// the workflow parameters (lowest but for the built-in variables).
const ParameterDefaultsLayer = "workflow parameters"

// Scope returns the variables available to a workflow, from lowest to highest priority:
// the built-in PROJECT_DIR (with a project), defaults of the workflow parameters, project variables, environment variables and
// parameter values passed at start (see docs/KONZEPT.md, chapter 2.5). Secrets of the
// store local come from local (SecretLookup). p, env, params and local may be nil.
func Scope(w *Workflow, p *Project, env *Environment, params map[string]string, local LocalSecrets) *vars.Scope {
	return scopeFor(w.Parameters, p, env, params, local)
}

// PipelineScope is Scope for a pipeline.
func PipelineScope(pl *Pipeline, p *Project, env *Environment, params map[string]string, local LocalSecrets) *vars.Scope {
	return scopeFor(pl.Parameters, p, env, params, local)
}

func scopeFor(parameters []Parameter, p *Project, env *Environment, params map[string]string, local LocalSecrets) *vars.Scope {
	defaults := map[string]string{}
	for _, param := range parameters {
		defaults[param.Name] = param.Default
	}
	var layers []vars.Layer
	if p != nil && p.Dir != "" {
		layers = append(layers, vars.Layer{Name: BuiltinLayer, Values: map[string]string{ProjectDirVariable: absDir(p.Dir)}})
	}
	layers = append(layers, vars.Layer{Name: ParameterDefaultsLayer, Values: defaults})
	if p != nil {
		layers = append(layers, vars.Layer{Name: "project", Values: p.Variables})
	}
	if env != nil {
		layers = append(layers, vars.Layer{Name: "environment " + env.Name, Values: env.Variables})
	}
	// Values given at start are data (K22): ${…} and {{ … }} in them stay text.
	layers = append(layers, vars.Layer{Name: ParametersLayer, Values: params, Literal: true})
	s := vars.NewScope(layers...)
	s.LookupSecret = SecretLookup(p, env, local)
	return s
}

// VarContexts returns the variable contexts to check a workflow against: one per
// environment of the project, or only the environment named only (if not empty).
// p may be nil (workflow without project); params are the values passed at start.
// The contexts are for checking references and read no local secrets.
func VarContexts(w *Workflow, p *Project, only string, params map[string]string) ([]VarContext, error) {
	if p == nil {
		return []VarContext{{Scope: Scope(w, nil, nil, params, nil)}}, nil
	}
	envs := p.EnvironmentNames()
	if only != "" {
		if _, err := p.SelectEnvironment(only); err != nil {
			return nil, err
		}
		envs = []string{only}
	}
	if len(envs) == 0 {
		return []VarContext{{Scope: Scope(w, p, nil, params, nil)}}, nil
	}
	contexts := make([]VarContext, len(envs))
	for i, name := range envs {
		contexts[i] = VarContext{Environment: name, Scope: Scope(w, p, p.Environments[name], params, nil)}
	}
	return contexts, nil
}

// OnErrorNone in settings.onError of a workflow or pipeline turns off the error workflow
// of the project for it (ADR 0027).
const OnErrorNone = "none"

// CheckOnErrorPath checks the syntax of settings.onError (ADR 0027): a path relative to
// the project (ADR 0020) of a workflow file. It returns a message, or "" if it is fine.
// Whether the file exists is checked against the project (check.OnError).
func CheckOnErrorPath(value string) string {
	if value == "" || value == OnErrorNone {
		return ""
	}
	switch {
	case strings.Contains(value, "${") || strings.Contains(value, "{{"):
		return fmt.Sprintf("onError %q: variables and expressions are not allowed here; give the path of a workflow of the project", value)
	case filepath.IsAbs(value) || strings.HasPrefix(slash(value), "/") || len(value) > 1 && value[1] == ':' ||
		slices.Contains(strings.Split(slash(value), "/"), ".."):
		return fmt.Sprintf("onError %q must be a path inside the project, relative to its directory (e.g. workflows/on-error.workflow.yaml)", value)
	case !strings.HasSuffix(value, ".workflow.yaml"):
		return fmt.Sprintf("onError %q must be a workflow file (*.workflow.yaml), not a pipeline or another file", value)
	}
	return ""
}

// OnErrorTarget returns the workflow to start after a failed run (ADR 0027): the
// setting of the file (none: no workflow), else that of the project; "" if none or if
// the setting is invalid (CheckOnErrorPath), e.g. of a project with errors. The path is
// relative to the project with "/".
func OnErrorTarget(project *Project, file string) string {
	if file == "" && project != nil {
		file = project.Settings.OnError
	}
	if file == "" || file == OnErrorNone || CheckOnErrorPath(file) != "" {
		return ""
	}
	return path.Clean(slash(file))
}

// slash returns a path with "/" as separator, also for "\" on Linux (files written on Windows).
func slash(p string) string { return strings.ReplaceAll(p, "\\", "/") }

// ErrorAt creates an error located at a YAML path of project.yaml.
func (p *Project) ErrorAt(path, format string, args ...any) *Error {
	if p.src == nil {
		return &Error{Msg: fmt.Sprintf(format, args...)}
	}
	return p.src.errorf(path, format, args...)
}

// WarningAt creates a warning located at a YAML path of project.yaml.
func (p *Project) WarningAt(path, format string, args ...any) *Error {
	if p.src == nil {
		return &Error{Severity: SeverityWarning, Msg: fmt.Sprintf(format, args...)}
	}
	return p.src.warnf(path, format, args...)
}
