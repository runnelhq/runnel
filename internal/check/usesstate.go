package check

import (
	"path/filepath"
	"slices"
	"strings"

	"github.com/runnelhq/runnel/internal/model"
)

// WorkflowUsesState reports whether a run of the workflow reads or sets the state (ADR
// 0036): itself, in composite actions of the project or in what it calls. A call whose
// target is only known when it runs counts as a call of every workflow or pipeline of the
// project. Files that cannot be read count as not using it.
func WorkflowUsesState(w *model.Workflow, blocks *model.Blocks) bool {
	u := stateUse{blocks: blocks, seen: map[string]bool{}}
	return w != nil && u.workflow(w)
}

// PipelineUsesState is WorkflowUsesState for a pipeline: the workflows it runs.
func PipelineUsesState(p *model.Pipeline, blocks *model.Blocks) bool {
	u := stateUse{blocks: blocks, seen: map[string]bool{}}
	return p != nil && u.pipeline(p)
}

type stateUse struct {
	blocks *model.Blocks
	seen   map[string]bool // files, each is read once
}

func (u stateUse) workflow(w *model.Workflow) bool {
	for _, a := range w.Actions {
		if a.Type == model.GetStateType || a.Type == model.SetStateType || u.call(CallKinds[a.Type], a.With) {
			return true
		}
		if name, ok := strings.CutPrefix(a.Type, "project."); ok && u.named(model.KindAction, name) {
			return true
		}
	}
	return false
}

func (u stateUse) pipeline(p *model.Pipeline) bool {
	for _, t := range p.Transforms {
		if u.call(TransformCallKinds[t.Type], t.With) {
			return true
		}
	}
	return false
}

// call follows a call of a workflow or pipeline; kind is empty for other steps.
func (u stateUse) call(kind string, with map[string]any) bool {
	if kind == "" || u.blocks == nil {
		return false
	}
	target := with[strings.ToLower(kind)]
	if name, ok := StaticText(target); ok || target == nil {
		return u.named(kind, name)
	}
	return slices.ContainsFunc(u.blocks.Of(kind), u.block)
}

func (u stateUse) named(kind, name string) bool {
	if u.blocks == nil {
		return false
	}
	b, ok := u.blocks.Find(kind, name)
	return ok && u.block(b)
}

func (u stateUse) block(b model.Block) bool {
	if u.seen[b.Path] {
		return false
	}
	u.seen[b.Path] = true
	file := filepath.FromSlash(u.blocks.File(b.Path))
	data, err := readBlock(file, strings.ToLower(b.Kind), b.Name)
	if err != nil {
		return false
	}
	switch b.Kind {
	case model.KindWorkflow:
		w, err := model.ParseWorkflow(file, data)
		return err == nil && u.workflow(w)
	case model.KindPipeline:
		p, err := model.ParsePipeline(file, data)
		return err == nil && u.pipeline(p)
	case model.KindAction:
		c, err := model.ParseCompositeAction(file, data)
		return err == nil && c.Content != nil && u.workflow(c.Content)
	}
	return false
}
