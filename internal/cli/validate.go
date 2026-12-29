package cli

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/runnelhq/runnel/internal/action"
	"github.com/runnelhq/runnel/internal/actions"
	"github.com/runnelhq/runnel/internal/check"
	"github.com/runnelhq/runnel/internal/model"
	"github.com/runnelhq/runnel/internal/transform"
	"github.com/runnelhq/runnel/internal/transforms"
	"github.com/runnelhq/runnel/internal/triggers"
	"github.com/runnelhq/runnel/internal/vars"
)

const (
	workflowSuffix = ".workflow.yaml"
	pipelineSuffix = ".pipeline.yaml"
)

func newValidateCommand() *cobra.Command {
	var opts validateOptions
	cmd := &cobra.Command{
		Use:   "validate [path...]",
		Short: "Check workflow and pipeline files for errors",
		Long: "Checks workflow files (*" + workflowSuffix + ") for syntax errors, invalid fields,\n" +
			"links to unknown actions, cycles, unreachable actions, undefined variables,\n" +
			"unknown action types and invalid action configurations (with:).\n" +
			"Pipeline files (*" + pipelineSuffix + ") are checked for syntax errors, invalid fields,\n" +
			"links to unknown transforms, cycles, unknown transform types and invalid configurations.\n" +
			"Trigger files (*" + model.TriggerEnding + " in a project) are checked for invalid fields and schedules,\n" +
			"missing targets and environments, and parameters the target does not declare.\n" +
			"Composite actions (*" + model.ActionEnding + " in a project) are checked for invalid fields,\n" +
			"their content against the action types, circles and fixed paths.\n" +
			"Test files (*" + model.TestEnding + " in a project) are checked for invalid fields, a missing target,\n" +
			"transforms the target does not have and files of test data that do not exist.\n\n" +
			"Paths can be files or directories; directories are searched recursively.\n" +
			"Without a path, the current directory is checked.\n\n" +
			"The project (project.yaml in the workflow's directory or above) and its environments\n" +
			"are checked as well. Variables are checked against every environment of the project,\n" +
			"or only against the one given with --environment.\n\n" +
			"Exit codes: 0 no errors, 1 an error was found (or a warning, with --strict),\n" +
			"2 nothing checked (invalid arguments, a path that does not exist, no files found).",
		RunE: func(cmd *cobra.Command, args []string) error {
			return notChecked(validate(cmd, args, opts))
		},
	}
	cmd.Flags().BoolVar(&opts.strict, "strict", false, "treat warnings as errors")
	cmd.Flags().StringVar(&opts.env, "environment", "", "check variables only against this environment of the project")
	cmd.Flags().StringArrayVar(&opts.params, "param", nil, "parameter `KEY=VALUE` passed at start (repeatable)")
	return cmd
}

// validate checks the files of args. Problems in files are reported and end with
// errExitCode(1); other errors mean nothing could be checked.
func validate(cmd *cobra.Command, args []string, opts validateOptions) error {
	if len(args) == 0 {
		args = []string{"."}
	}
	params, err := parseParams(opts.params)
	if err != nil {
		return err
	}
	files, err := findFiles(args)
	if err != nil {
		return err
	}
	if len(files) == 0 {
		return fmt.Errorf("no workflow, pipeline, trigger, action or test files (*%s, *%s, *%s, *%s, *%s) found in %s",
			workflowSuffix, pipelineSuffix, model.TriggerEnding, model.ActionEnding, model.TestEnding, strings.Join(args, ", "))
	}
	v := &validator{out: cmd.OutOrStdout(), opts: opts, params: params, projects: map[string]*model.Project{}, blocks: map[string]*model.Blocks{}, composites: map[string]model.Errors{},
		registry: actions.Builtin(), transforms: transforms.Builtin()}
	return v.run(files)
}

type validateOptions struct {
	strict bool
	env    string
	params []string
}

type validator struct {
	out    io.Writer
	opts   validateOptions
	params map[string]string
	// projects caches loaded projects by absolute directory; nil if loading failed.
	projects map[string]*model.Project
	// blocks caches the building blocks of projects by absolute directory (ADR 0032).
	blocks map[string]*model.Blocks
	// composites caches the problems of the composite actions of projects by directory.
	composites         map[string]model.Errors
	registry           *action.Registry
	transforms         *transform.Registry
	nErrors, nWarnings int
}

func (v *validator) run(files []string) error {
	for _, file := range files {
		if err := v.file(file); err != nil {
			return err
		}
		v.duplicate(file)
	}
	var workflows, pipelines, triggers, actionFiles, tests int
	for _, f := range files {
		switch {
		case strings.HasSuffix(f, pipelineSuffix):
			pipelines++
		case isTriggerFile(f):
			triggers++
		case isActionFile(f):
			actionFiles++
		case isTestFile(f):
			tests++
		default:
			workflows++
		}
	}
	var parts []string
	for _, c := range []struct {
		n    int
		noun string
	}{{workflows, "workflow file"}, {pipelines, "pipeline file"}, {triggers, "trigger file"}, {actionFiles, "action file"}, {tests, "test file"}} {
		if c.n > 0 {
			parts = append(parts, plural(c.n, c.noun))
		}
	}
	checked := parts[len(parts)-1]
	if len(parts) > 1 {
		checked = strings.Join(parts[:len(parts)-1], ", ") + " and " + checked
	}
	_, _ = fmt.Fprintf(v.out, "%s checked: %s, %s\n", checked, plural(v.nErrors, "error"), plural(v.nWarnings, "warning"))
	if v.nErrors > 0 || (v.opts.strict && v.nWarnings > 0) {
		return errExitCode(1)
	}
	return nil
}

// file checks one workflow or pipeline file. The returned error is only set for problems
// unrelated to the content (e.g. unreadable files or invalid command line flags).
func (v *validator) file(file string) error {
	if strings.HasSuffix(file, pipelineSuffix) {
		return v.pipeline(file)
	}
	if isTriggerFile(file) {
		return v.trigger(file)
	}
	if isActionFile(file) {
		return v.action(file)
	}
	if isTestFile(file) {
		return v.test(file)
	}
	w, err := model.LoadWorkflow(file)
	if err != nil {
		var diags model.Errors
		if !errors.As(err, &diags) {
			return err
		}
		v.report(diags)
		return nil
	}
	diags := w.Validate()

	p, found, err := v.project(filepath.Dir(file))
	if err != nil {
		return err
	}
	if !found && v.opts.env != "" {
		return fmt.Errorf("--environment %s: no project (%s) found for %s", v.opts.env, model.ProjectFile, file)
	}
	projectDir := ""
	var blocks *model.Blocks
	if root, found, _ := model.FindProjectDir(filepath.Dir(file)); found {
		projectDir, blocks = root, v.scan(root)
	}
	diags, err = check.Workflow(w, diags, check.WorkflowCheck{Variables: !found || p != nil, Project: p,
		Env: v.opts.env, Params: v.params, Registry: v.registry, ProjectDir: projectDir, File: file, Blocks: blocks})
	if err != nil {
		return err
	}
	v.report(diags)
	return nil
}

// pipeline checks a pipeline file: fields and graph (roadmap S12), then the types and
// configurations of its transforms (S13b), like before a run.
func (v *validator) pipeline(file string) error {
	p, err := model.LoadPipeline(file)
	if err != nil {
		var diags model.Errors
		if !errors.As(err, &diags) {
			return err
		}
		v.report(diags)
		return nil
	}
	project, _, err := v.project(filepath.Dir(file))
	if err != nil {
		return err
	}
	v.report(check.Pipeline(p, p.Validate(), v.transforms, project, v.opts.env, file))
	return nil
}

// trigger checks a trigger file: its fields and schedule, and against the project its
// target, environment and parameters (roadmap S37).
func (v *validator) trigger(file string) error {
	t, err := model.LoadTrigger(file)
	if err != nil {
		var diags model.Errors
		if !errors.As(err, &diags) {
			return err
		}
		v.report(diags)
		return nil
	}
	root, ok := model.TriggerProjectDir(file)
	if !ok {
		v.report(model.Errors{{File: filepath.ToSlash(file), Msg: fmt.Sprintf("a trigger needs a project: no %s in its folder or above", model.ProjectFile)}})
		return nil
	}
	p, _, err := v.project(root)
	if err != nil {
		return err
	}
	diags := triggers.CheckTrigger(t, p, v.scan(root), userSecrets(), "")
	diags.Sort()
	v.report(diags)
	return nil
}

// duplicate reports a file whose name another file of the same kind in its project uses
// too (ADR 0032). Invalid names are reported when the file is read.
func (v *validator) duplicate(file string) {
	kind, name := model.KindOf(file), model.NameOf(file)
	if kind == "" || !model.ValidName(name) {
		return
	}
	root, found, err := model.FindProjectDir(filepath.Dir(file))
	if err != nil || !found {
		return
	}
	blocks := v.scan(root)
	abs, err := filepath.Abs(file)
	if err != nil {
		return
	}
	rel, err := filepath.Rel(root, abs)
	if err != nil {
		return
	}
	if others := blocks.Others(kind, name, filepath.ToSlash(rel)); len(others) > 0 {
		v.report(model.Errors{{File: filepath.ToSlash(file), Msg: model.DuplicateName(kind, name, others)}})
	}
}

// scan returns the building blocks of the project in root, walked on first use; nil if
// the folder cannot be walked (reported with the project).
func (v *validator) scan(root string) *model.Blocks {
	blocks, seen := v.blocks[root]
	if !seen {
		blocks, _ = model.ScanProject(root)
		v.blocks[root] = blocks
	}
	return blocks
}

// isTriggerFile reports whether a file is a trigger file (*.trigger.yaml, ADR 0032).
func isTriggerFile(file string) bool {
	return model.KindOf(file) == model.KindTrigger
}

// project returns the project of a directory, loading and reporting it on first use.
// p is nil if no project was found or it could not be loaded.
func (v *validator) project(dir string) (p *model.Project, found bool, err error) {
	root, found, err := model.FindProjectDir(dir)
	if err != nil || !found {
		return nil, false, err
	}
	if p, seen := v.projects[root]; seen {
		return p, true, nil
	}
	p, err = model.LoadProject(displayPath(root))
	if diags, ok := errors.AsType[model.Errors](err); ok {
		v.report(diags)
		if diags.HasErrors() {
			p = nil
		}
	} else if err != nil {
		return nil, true, err
	}
	if p != nil {
		v.report(p.Warnings)
		if msg := v.scan(root).Size().Warning(); msg != "" {
			v.report(model.Errors{p.WarningAt("$", "%s", msg)})
		}
		v.report(p.InlineSecretWarnings())
		v.report(check.Connections(p, v.opts.env))
		v.report(check.OnError(p.ErrorAt, p.WarningAt, p.Settings.OnError, v.scan(root), ""))
		v.report(check.StateKeys(v.scan(root)))
	}
	v.projects[root] = p
	return p, true, nil
}

func (v *validator) report(diags model.Errors) {
	for _, d := range diags {
		_, _ = fmt.Fprintln(v.out, formatDiagnostic(d))
		if d.Severity == model.SeverityWarning {
			v.nWarnings++
		} else {
			v.nErrors++
		}
	}
}

// parseParams parses "KEY=VALUE" arguments.
func parseParams(args []string) (map[string]string, error) {
	params := map[string]string{}
	for _, a := range args {
		k, val, ok := strings.Cut(a, "=")
		if !ok || !vars.ValidName(k) {
			return nil, fmt.Errorf("invalid --param %q (expected KEY=VALUE, KEY: letters, digits and _)", a)
		}
		params[k] = val
	}
	return params, nil
}

// displayPath shortens an absolute path to a path relative to the working directory, if it lies below it.
func displayPath(abs string) string {
	wd, err := os.Getwd()
	if err != nil {
		return abs
	}
	rel, err := filepath.Rel(wd, abs)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return abs
	}
	return rel
}

func formatDiagnostic(d *model.Error) string {
	loc := d.File
	if d.Pos.Line != 0 {
		loc += ":" + d.Pos.String()
	}
	return fmt.Sprintf("%s: %s: %s", loc, d.Severity, d.Msg)
}

func plural(n int, word string) string {
	if n == 1 {
		return "1 " + word
	}
	return fmt.Sprintf("%d %ss", n, word)
}

// findFiles expands the given paths: files are taken as they are,
// directories are searched recursively for workflow, pipeline, trigger, action and test files (hidden directories are skipped).
func findFiles(paths []string) ([]string, error) {
	var files []string
	for _, p := range paths {
		info, err := os.Stat(p)
		if err != nil {
			return nil, err
		}
		if !info.IsDir() {
			files = append(files, p)
			continue
		}
		err = filepath.WalkDir(p, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() && path != p && strings.HasPrefix(d.Name(), ".") {
				return filepath.SkipDir
			}
			if !d.IsDir() && (strings.HasSuffix(d.Name(), workflowSuffix) || strings.HasSuffix(d.Name(), pipelineSuffix) || isTriggerFile(path) || isActionFile(path) || isTestFile(path)) {
				files = append(files, path)
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	slices.Sort(files)
	return slices.Compact(files), nil
}
