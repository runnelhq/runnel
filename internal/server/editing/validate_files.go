package editing

import (
	"errors"
	"slices"

	"github.com/runnelhq/runnel/internal/check"
	"github.com/runnelhq/runnel/internal/model"
	"github.com/runnelhq/runnel/internal/testrun"
	"github.com/runnelhq/runnel/internal/triggers"
)

// validateText checks project.yaml, an environment, a trigger, a connection, a plugin or a
// test file from the text in the editor (E10, S117c), like "runnel validate": fields and, for
// a trigger, its target, environment and parameters against the project, for a test its
// target, IDs and files; and its name against the other files of its kind.
func (api *API) validateText(kind, name string, data []byte) (model.Errors, error) {
	blocks := api.blocks()
	diags, err := api.validateKind(kind, name, data, blocks)
	if es, ok := errors.AsType[model.Errors](err); ok {
		diags, err = es, nil
	}
	if err != nil {
		return nil, err
	}
	diags = append(diags, duplicateName(name, blocks)...)
	diags.Sort()
	return diags, nil
}

func (api *API) validateKind(kind, name string, data []byte, blocks *model.Blocks) (model.Errors, error) {
	var err error
	switch kind {
	case "project":
		var p *model.Project
		if p, err = model.ReadProject(name, data, environmentExists(blocks)); err == nil {
			return append(p.InlineSecretWarnings(), check.OnError(p.ErrorAt, p.WarningAt, p.Settings.OnError, blocks, "")...), nil
		}
	case "environment":
		var env *model.Environment
		if env, err = model.ReadEnvironment(name, data); err == nil {
			return env.InlineSecretWarnings(), nil
		}
	case "connection":
		var c *model.Connection
		if c, err = model.ReadConnection(name, data); err == nil {
			p, _ := api.loadProject(blocks)
			return check.Connection(c, p, ""), nil
		}
	case "plugin":
		_, err = model.ReadPlugin(name, data)
	case "test":
		var t *model.Test
		if t, err = model.ParseTest(name, data); err == nil {
			return testrun.Check(t, blocks, api.Transforms), nil
		}
	case "trigger":
		var t *model.Trigger
		if t, err = model.ParseTrigger(name, data); err == nil {
			var p *model.Project
			if blocks != nil {
				p, _ = blocks.LoadProject()
			}
			return triggers.CheckTrigger(t, p, blocks, api.Secrets, api.Proj.Environment), nil
		}
	}
	return nil, err
}

// blocks returns the building blocks of the project, walked once for a request; nil if
// the folder cannot be walked (that is reported with the project).
func (api *API) blocks() *model.Blocks { return check.Blocks(api.Proj.Dir, "") }

// loadProject loads the project from blocks without walking the folder again; nil blocks:
// loaded from the folder, which gives the error of the project.
func (api *API) loadProject(blocks *model.Blocks) (*model.Project, error) {
	if blocks == nil {
		return model.LoadProject(api.Proj.Dir)
	}
	return blocks.LoadProject()
}

// environmentExists reports whether the project has an environment file of a name (for
// defaultEnvironment); always true if the project folder cannot be walked (not checked then).
func environmentExists(blocks *model.Blocks) func(env string) bool {
	return func(env string) bool {
		return blocks == nil || len(blocks.Others(model.KindEnvironment, env, "")) > 0
	}
}

// duplicateName reports the saved files of the same kind with the name of the file
// name (relative to the project), e.g. a second trigger nightly.trigger.yaml in another
// folder (ADR 0032). A project folder that cannot be walked (nil blocks) is reported with
// the project.
func duplicateName(name string, blocks *model.Blocks) model.Errors {
	kind := model.KindOf(name)
	if kind == "" || blocks == nil {
		return nil
	}
	if others := blocks.Others(kind, model.NameOf(name), name); len(others) > 0 {
		return model.Errors{{File: name, Msg: model.DuplicateName(kind, model.NameOf(name), others)}}
	}
	return nil
}

// validateAction checks a composite action like "runnel validate" (ADR 0034): its fields,
// and with the other composite actions of the project its content against the action
// types, circles and fixed paths – with data instead of the saved file. It returns the
// parsed composite action (nil if it cannot be read) and the problems of this file.
func (api *API) validateAction(name string, data []byte) (*model.CompositeAction, model.Errors, error) {
	blocks := api.blocks()
	file := blocks.File(name)
	c, err := model.ReadCompositeAction(file, data)
	var diags model.Errors
	if err != nil && !errors.As(err, &diags) {
		return nil, nil, err
	}
	if !slices.ContainsFunc(blocks.Of(model.KindAction), func(b model.Block) bool { return b.Path == name }) {
		// Not a block of the project: one of a trusted plugin (read only in the editor, S129c)
		// has the problems runnel validate reports for the saved file; others (e.g. a name
		// that is not allowed) only their own fields.
		if all, err := check.CompositeActions(api.Registry, api.Proj.Dir, blocks); err == nil && len(all.Of(file)) > 0 {
			return c, all.Of(file), nil
		}
		return c, append(diags, blocks.Errors(model.KindAction).Of(file)...), nil
	}
	all, err := check.CompositeActions(api.Registry, api.Proj.Dir, blocks.WithContent(name, data))
	if err != nil {
		return nil, nil, err
	}
	return c, all.Of(file), nil
}
