package secrets

import (
	"slices"
	"strings"

	"github.com/runnelhq/runnel/internal/action"
	"github.com/runnelhq/runnel/internal/check"
	"github.com/runnelhq/runnel/internal/model"
	"github.com/runnelhq/runnel/internal/transform"
)

// addNeededBy fills Use.NeededBy of the secrets without a value in the local store: the
// workflows and pipelines whose run reaches the file of the use, so that the editor warns
// before the run fails. Without such a secret no file is read again.
func (a *API) addNeededBy(list []Secret) {
	missing := func(s Secret) bool {
		for _, st := range s.Environments {
			if st.Store == model.SecretStoreLocal && st.State == model.SecretMissing {
				return true
			}
		}
		return false
	}
	if !slices.ContainsFunc(list, missing) {
		return
	}
	needed := a.neededBy()
	for _, s := range list {
		if !missing(s) {
			continue
		}
		for i := range s.Uses {
			s.Uses[i].NeededBy = needed[s.Uses[i].File]
		}
	}
}

// neededBy returns the workflows and pipelines whose run reaches a file of the project, by
// that file: the connections their steps name and the workflows, pipelines and composite
// actions they call, also through others. A connection named by variables counts with its
// value in each environment; other names with ${…} or {{ … }} are only known when the run
// starts and count for nothing, like files that cannot be read.
func (a *API) neededBy() map[string][]string {
	blocks := check.Blocks(a.Proj.Dir, "")
	if blocks == nil {
		return nil
	}
	next := a.references(blocks)
	out := map[string][]string{}
	for _, kind := range []string{model.KindWorkflow, model.KindPipeline} {
		for _, b := range blocks.Of(kind) {
			seen := map[string]bool{b.Path: true}
			for todo := []string{b.Path}; len(todo) > 0; {
				file := todo[0]
				todo = todo[1:]
				for _, f := range next[file] {
					if !seen[f] {
						seen[f] = true
						todo = append(todo, f)
						out[f] = append(out[f], b.Path)
					}
				}
			}
		}
	}
	for _, runs := range out {
		slices.Sort(runs)
	}
	return out
}

// references returns the files each workflow, pipeline and composite action names directly.
func (a *API) references(blocks *model.Blocks) map[string][]string {
	p, _ := model.LoadProject(a.Proj.Dir) // with errors it counts as far as it was read
	r := &references{p: p, blocks: blocks, next: map[string][]string{},
		actions:    check.ProjectActions(a.Actions, a.Proj.Dir, blocks),
		transforms: check.WithPluginTransforms(a.Transforms, a.Proj.Dir, blocks)}
	for _, b := range blocks.All() {
		if b.Kind != model.KindWorkflow && b.Kind != model.KindPipeline && b.Kind != model.KindAction {
			continue
		}
		data, err := a.Proj.ReadFile(b.Path)
		if err != nil {
			continue
		}
		switch b.Kind {
		case model.KindWorkflow:
			if w, _ := model.ReadWorkflow(b.Path, data); w != nil {
				r.ofActions(b.Path, w)
			}
		case model.KindAction:
			if c, _ := model.ReadCompositeAction(b.Path, data); c != nil {
				r.ofActions(b.Path, &model.Workflow{Actions: c.Actions})
			}
		case model.KindPipeline:
			if p, _ := model.ReadPipeline(b.Path, data); p != nil {
				r.ofTransforms(b.Path, p)
			}
		}
	}
	return r.next
}

// references collects the files that files of the project name directly.
type references struct {
	p          *model.Project
	blocks     *model.Blocks
	actions    *action.Registry
	transforms *transform.Registry
	next       map[string][]string // by the file that names them
}

// add notes that the file from names a block.
func (r *references) add(from, kind, name string) {
	if name == "" || model.IsDynamic(name) {
		return
	}
	if b, ok := r.blocks.Find(kind, name); ok {
		r.next[from] = append(r.next[from], b.Path)
	}
}

// call notes the workflow or pipeline a step calls; kind is empty for other steps.
func (r *references) call(from, kind string, with map[string]any) {
	if kind == "" {
		return
	}
	name, _ := with[strings.ToLower(kind)].(string)
	r.add(from, kind, name)
}

func (r *references) connections(from string, steps check.Steps) {
	steps.ConnectionNamesIn(r.p, func(name string) { r.add(from, model.KindConnection, name) })
}

func (r *references) ofActions(from string, w *model.Workflow) {
	r.connections(from, check.WorkflowSteps(w, r.actions))
	for _, s := range w.Actions {
		r.call(from, check.CallKinds[s.Type], s.With)
		if name, ok := strings.CutPrefix(s.Type, "project."); ok {
			r.add(from, model.KindAction, name)
		}
	}
}

func (r *references) ofTransforms(from string, p *model.Pipeline) {
	r.connections(from, check.PipelineSteps(p, r.transforms))
	for _, t := range p.Transforms {
		r.call(from, check.TransformCallKinds[t.Type], t.With)
	}
}
