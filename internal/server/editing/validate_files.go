package editing

import (
	"errors"

	"github.com/runnelhq/runnel/internal/check"
	"github.com/runnelhq/runnel/internal/model"
	"github.com/runnelhq/runnel/internal/triggers"
)

// validateText checks project.yaml, an environment or a trigger file from the text in the
// editor (E10), like "runnel validate": fields and, for a trigger, its target, environment
// and parameters against the project and its name against the other trigger files.
func (api *API) validateText(kind, name string, data []byte) (model.Errors, error) {
	diags, err := api.validateKind(kind, name, data)
	if es, ok := errors.AsType[model.Errors](err); ok {
		diags, err = es, nil
	}
	if err != nil {
		return nil, err
	}
	diags = append(diags, api.duplicateName(name)...)
	diags.Sort()
	return diags, nil
}

func (api *API) validateKind(kind, name string, data []byte) (model.Errors, error) {
	var err error
	switch kind {
	case "project":
		var p *model.Project
		if p, err = model.ReadProject(name, data, api.environmentExists); err == nil {
			return append(p.InlineSecretWarnings(), check.OnError(p.ErrorAt, p.WarningAt, p.Settings.OnError, check.Blocks(api.Proj.Dir, ""), "")...), nil
		}
	case "environment":
		var env *model.Environment
		if env, err = model.ReadEnvironment(name, data); err == nil {
			return env.InlineSecretWarnings(), nil
		}
	case "connection":
		var c *model.Connection
		if c, err = model.ReadConnection(name, data); err == nil {
			p, _ := model.LoadProject(api.Proj.Dir)
			return check.Connection(c, p, ""), nil
		}
	case "plugin":
		_, err = model.ReadPlugin(name, data)
	case "trigger":
		var t *model.Trigger
		if t, err = model.ParseTrigger(name, data); err == nil {
			blocks := check.Blocks(api.Proj.Dir, "")
			var p *model.Project
			if blocks != nil {
				p, _ = blocks.LoadProject()
			}
			return triggers.CheckTrigger(t, p, blocks, api.Secrets, api.Proj.Environment), nil
		}
	}
	return nil, err
}

// environmentExists reports whether the project has an environment file of a name (for
// defaultEnvironment); true if the project folder cannot be walked (not checked then).
func (api *API) environmentExists(env string) bool {
	blocks, err := model.ScanProject(api.Proj.Dir)
	if err != nil {
		return true
	}
	return len(blocks.Others(model.KindEnvironment, env, "")) > 0
}

// duplicateName reports the saved files of the same kind with the name of the file
// name (relative to the project), e.g. a second trigger nightly.trigger.yaml in another
// folder (ADR 0032).
func (api *API) duplicateName(name string) model.Errors {
	kind := model.KindOf(name)
	if kind == "" {
		return nil
	}
	// A project folder that cannot be walked is reported with the project.
	if blocks, err := model.ScanProject(api.Proj.Dir); err == nil {
		if others := blocks.Others(kind, model.NameOf(name), name); len(others) > 0 {
			return model.Errors{{File: name, Msg: model.DuplicateName(kind, model.NameOf(name), others)}}
		}
	}
	return nil
}
