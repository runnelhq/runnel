package files

import (
	"fmt"
	"net/http"
	"path"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/runnelhq/runnel/internal/check"
	"github.com/runnelhq/runnel/internal/model"
	"github.com/runnelhq/runnel/internal/server/project"
	"github.com/runnelhq/runnel/internal/server/reply"
)

// Renaming and moving files and folders (E11, E12) and the references other files make
// to them by name (ADR 0032): the workflow or pipeline of a trigger (and the one an
// after trigger waits for, ADR 0035; the connection of a mail trigger), calls with a fixed
// name (core.run-workflow, core.run-pipeline, also of transforms), tests, settings.onError of project.yaml,
// workflows and pipelines, and the names of connections (connection: in actions and
// transforms; S20b). The name is the file name: on request, renaming changes the
// references to the new name; moving to another folder keeps the name and changes none.

// Reference is a place in a file of the project that refers to another file by name.
type Reference struct {
	File string `json:"file"`
	// What tells how, e.g. "trigger", "error workflow" or "action sub (core.run-workflow)".
	What string `json:"what"`
	// Field is the field with the name: "workflow" or "pipeline" (a trigger or a call),
	// "onError" or "connection".
	Field string `json:"field"`
	// Target is the file referred to, relative to the project; for a folder one of its files.
	Target string `json:"target"`
	// Value is the name as written in the file, e.g. "count".
	Value string `json:"value"`
	Line  int    `json:"line"`
	// prefix comes before the name in Value: "project." for the type of a step that
	// calls a composite action (ADR 0034), so that renaming keeps it.
	prefix string
}

// RefKey names a reference to change when renaming: its file and line.
type RefKey struct {
	File string `json:"file"`
	Line int    `json:"line"`
}

// RenameRequest asks to rename or move a file or folder.
type RenameRequest struct {
	From string `json:"from"`
	To   string `json:"to"`
	// References to change to the new path (E12); the others stay as they are.
	References []RefKey `json:"references,omitempty"`
}

// NotUpdated is a reference that could not be changed, with the reason.
type NotUpdated struct {
	RefKey
	Reason string `json:"reason"`
}

// RenameResponse is the new path and the references changed or not.
type RenameResponse struct {
	Path string `json:"path"`
	// Updated are the files whose references were changed (at their new place).
	Updated    []string     `json:"updated"`
	NotUpdated []NotUpdated `json:"notUpdated"`
}

// Rename renames or moves a file or folder within the project; 409 if the new
// name exists. References given in the request are changed to the new path (E12).
func (api *API) Rename(w http.ResponseWriter, r *http.Request) {
	var req RenameRequest
	if !reply.DecodeSmall(w, r, &req) {
		return
	}
	from, err := project.Path(req.From)
	if err == nil {
		req.To, err = project.Path(req.To)
	}
	if err != nil {
		reply.Err(w, err)
		return
	}
	to := req.To
	switch {
	case from == to:
		reply.Error(w, http.StatusBadRequest, "the new name is the old one")
		return
	case from == model.ProjectFile:
		reply.Error(w, http.StatusConflict, ProjectFileNeeded)
		return
	case strings.HasPrefix(to, from+"/"):
		reply.Error(w, http.StatusBadRequest, "a folder cannot be moved into itself")
		return
	}
	api.Proj.Lock()
	defer api.Proj.Unlock()
	if _, err := api.Proj.Root.Stat(filepath.FromSlash(from)); err != nil {
		reply.Err(w, err)
		return
	}
	// Only a different case of the same name may exist (Windows ignores case).
	if _, err := api.Proj.Root.Stat(filepath.FromSlash(to)); err == nil && !strings.EqualFold(from, to) {
		reply.Error(w, http.StatusConflict, to+" already exists")
		return
	}
	// The references are found before the move, at the old paths.
	var refs []Reference
	if len(req.References) > 0 {
		refs = api.references(from)
	}
	if dir := path.Dir(to); dir != "." {
		if err := api.Proj.Root.MkdirAll(filepath.FromSlash(dir), 0o755); err != nil {
			reply.Err(w, err)
			return
		}
	}
	if err := api.Proj.Rename(filepath.FromSlash(from), filepath.FromSlash(to)); err != nil {
		reply.Err(w, err)
		return
	}
	res := RenameResponse{Path: to, Updated: []string{}, NotUpdated: []NotUpdated{}}
	if len(req.References) > 0 {
		api.updateReferences(&res, refs, req.References, from, to)
	}
	reply.JSON(w, http.StatusOK, res)
}

// moved returns where a path is after from was renamed to to.
func moved(p, from, to string) string {
	if p == from {
		return to
	}
	if rest, ok := strings.CutPrefix(p, from+"/"); ok {
		return to + "/" + rest
	}
	return p
}

// updateReferences changes the chosen references to the new paths, one line each.
// A reference that is no longer there (e.g. the file changed) is reported, not guessed.
func (api *API) updateReferences(res *RenameResponse, refs []Reference, chosen []RefKey, from, to string) {
	byFile := map[string][]Reference{}
	var files []string
	for _, k := range chosen {
		i := -1
		for j, ref := range refs {
			if ref.File == k.File && ref.Line == k.Line {
				i = j
				break
			}
		}
		if i < 0 {
			res.NotUpdated = append(res.NotUpdated, NotUpdated{k, "the reference was not found (the file may have changed)"})
			continue
		}
		if byFile[k.File] == nil {
			files = append(files, k.File)
		}
		byFile[k.File] = append(byFile[k.File], refs[i])
	}
	for _, file := range files {
		at := moved(file, from, to)
		data, err := api.Proj.Root.ReadFile(filepath.FromSlash(at))
		if err == nil && !utf8.Valid(data) {
			err = fmt.Errorf("only UTF-8 files can be changed")
		}
		var lines []string
		changed := false
		if err == nil {
			lines = strings.Split(string(data), "\n")
			changed, err = changeReferences(lines, byFile[file], from, to)
		}
		if err == nil && !changed {
			continue
		}
		if err == nil {
			err = api.Proj.WriteFile(at, []byte(strings.Join(lines, "\n")))
		}
		if err != nil {
			for _, ref := range byFile[file] {
				res.NotUpdated = append(res.NotUpdated, NotUpdated{RefKey{ref.File, ref.Line}, publicReason(err)})
			}
			continue
		}
		res.Updated = append(res.Updated, at)
	}
}

// changeReferences changes the references refs in the lines of their file to the new
// name (the file name after from → to) and reports whether a line changed. A reference
// whose name stays (the file moved to another folder, ADR 0032) is left as it is.
func changeReferences(lines []string, refs []Reference, from, to string) (bool, error) {
	changed := false
	for _, ref := range refs {
		name := ref.prefix + model.NameOf(moved(ref.Target, from, to))
		if name == ref.Value {
			continue
		}
		if !replaceAfterField(lines, ref.Line, ref.Field, ref.Value, name) {
			return false, fmt.Errorf("%s was not found in line %d", ref.Value, ref.Line)
		}
		changed = true
	}
	return changed, nil
}

// publicReason is the reason for a reference not updated, without internal details.
func publicReason(err error) string {
	msg := err.Error()
	if strings.Contains(msg, "UTF-8") || strings.Contains(msg, "was not found in line") {
		return msg
	}
	return "the file could not be changed"
}

// replaceAfterField replaces the name old by repl after "field:" in a line, so that the
// same word elsewhere in the line (e.g. an id) stays as it is.
func replaceAfterField(lines []string, line int, field, old, repl string) bool {
	if line < 1 || line > len(lines) || old == "" {
		return false
	}
	l := lines[line-1]
	i := strings.Index(l, field+":")
	if i < 0 {
		return false
	}
	head, tail := l[:i+len(field)+1], l[i+len(field)+1:]
	before, after, ok := strings.Cut(tail, old)
	if !ok || strings.TrimLeft(strings.TrimSpace(before), `"'`) != "" {
		return false
	}
	lines[line-1] = head + before + repl + after
	return true
}

// References lists the saved files that refer to a file, or to a file in a folder.
// Used before deleting, renaming and moving (E11, E12).
func (api *API) References(w http.ResponseWriter, r *http.Request) {
	name, err := project.Path(r.PathValue("path"))
	if err != nil {
		reply.Err(w, err)
		return
	}
	reply.JSON(w, http.StatusOK, map[string][]Reference{"references": api.references(name)})
}

// references returns the places that refer by name to the workflow, pipeline,
// connection or composite action file name, or to such files in the folder name. References within the
// folder itself count too.
func (api *API) references(name string) []Reference {
	refs := []Reference{}
	blocks, err := model.ScanProject(api.Proj.Dir)
	if err != nil {
		return refs
	}
	targets := referred(blocks, name)
	if len(targets) == 0 {
		return refs
	}
	found := func(kind, value string) (string, bool) {
		target, ok := targets[kind+"\x00"+value]
		return target, ok
	}
	triggers, _ := blocks.LoadTriggers() // files with problems are left out
	for _, t := range triggers {
		kind, value := t.Target()
		if target, ok := found(kind, value); ok {
			refs = append(refs, Reference{File: api.Proj.Relative(t.File()), What: "trigger", Field: strings.ToLower(kind), Target: target, Value: value,
				Line: t.ErrorAt(t.TargetField(), "").Pos.Line})
		}
		if t.Type == model.TriggerMail {
			if target, ok := found(model.KindConnection, t.With.Connection); ok {
				refs = append(refs, Reference{File: api.Proj.Relative(t.File()), What: "trigger (mail)", Field: "connection", Target: target, Value: t.With.Connection,
					Line: t.ErrorAt("$.with.connection", "").Pos.Line})
			}
		}
		if t.Type != model.TriggerAfter {
			continue
		}
		kind, value = t.Source()
		if target, ok := found(kind, value); ok {
			refs = append(refs, Reference{File: api.Proj.Relative(t.File()), What: "trigger (after)", Field: strings.ToLower(kind), Target: target, Value: value,
				Line: t.ErrorAt(t.SourceField(), "").Pos.Line})
		}
	}
	if data, err := api.Proj.Root.ReadFile(model.ProjectFile); err == nil {
		if p, _ := model.ReadProject(model.ProjectFile, data, nil); p != nil {
			refs = append(refs, onErrorRef(model.ProjectFile, p.Settings.OnError, p.ErrorAt, found)...)
		}
	}
	conns := false
	for key := range targets {
		conns = conns || strings.HasPrefix(key, model.KindConnection+"\x00")
	}
	for _, x := range blocks.All() {
		switch x.Kind {
		case model.KindWorkflow:
			refs = append(refs, api.workflowRefs(x.Path, found, conns)...)
		case model.KindPipeline:
			refs = append(refs, api.pipelineRefs(x.Path, found, conns)...)
		case model.KindAction:
			refs = append(refs, api.compositeRefs(x.Path, found)...)
		case model.KindTest:
			refs = append(refs, api.testRefs(x.Path, found)...)
		}
	}
	return refs
}

// lookup finds the file a reference by name refers to among the files asked about.
type lookup func(kind, name string) (target string, ok bool)

// referred returns the workflows, pipelines and connections at or in name (a file or a
// folder) by kind and name, with their files.
func referred(blocks *model.Blocks, name string) map[string]string {
	out := map[string]string{}
	add := func(kind, n, file string) {
		if kind == model.KindWorkflow || kind == model.KindPipeline || kind == model.KindConnection || kind == model.KindAction {
			out[kind+"\x00"+n] = file
		}
	}
	add(model.KindOf(name), model.NameOf(name), name) // also a file whose name has problems
	for _, x := range blocks.All() {
		if strings.HasPrefix(x.Path, name+"/") {
			add(x.Kind, x.Name, x.Path)
		}
	}
	return out
}

// onErrorRef returns the reference of settings.onError of a file if it names one of
// the workflows asked about.
func onErrorRef(file, value string, errorAt func(path, format string, args ...any) *model.Error, found lookup) []Reference {
	target, ok := found(model.KindWorkflow, value)
	if !ok {
		return nil
	}
	return []Reference{{File: file, What: "error workflow", Field: "onError", Target: target, Value: value,
		Line: errorAt("$.settings.onError", "").Pos.Line}}
}

// workflowRefs returns the places of the workflow file p that refer by name to the
// files asked about: calls with a fixed name, settings.onError and connections.
// Workflows that cannot be read or parsed have no references to update.
func (api *API) workflowRefs(p string, found lookup, conns bool) []Reference {
	data, err := api.Proj.Root.ReadFile(filepath.FromSlash(p))
	if err != nil {
		return nil
	}
	wf, err := model.ParseWorkflow(p, data)
	if err != nil {
		return nil
	}
	refs := onErrorRef(p, wf.Settings.OnError, wf.ErrorAt, found)
	refs = append(refs, typeRefs(p, wf.Actions, wf.ErrorAt, found)...)
	if conns {
		refs = append(refs, connectionRefs(p, check.WorkflowSteps(wf, check.ProjectActions(api.Registry, api.Proj.Dir, nil)), found)...)
	}
	for i, a := range wf.Actions {
		refs = append(refs, callRef(p, "action", a.ID, a.Type, check.CallKinds[a.Type], a.With, fmt.Sprintf("$.actions[%d]", i), wf.ErrorAt, found)...)
	}
	return refs
}

// callRef returns the reference of a step of the file p that calls a workflow or pipeline
// (kind; empty: it calls none) by a fixed name; what is action or transform, at the YAML
// path of the step.
func callRef(p, what, id, typ, kind string, with map[string]any, at string, errorAt func(path, format string, args ...any) *model.Error, found lookup) []Reference {
	if kind == "" {
		return nil
	}
	key := strings.ToLower(kind)
	value, ok := check.StaticText(with[key])
	if !ok || value == "" {
		return nil
	}
	target, ok := found(kind, value)
	if !ok || target == p {
		return nil
	}
	return []Reference{{File: p, What: fmt.Sprintf("%s %s (%s)", what, id, typ), Field: key, Target: target, Value: value,
		Line: errorAt(at+".with."+key, "").Pos.Line}}
}

// testRefs returns the reference of the test file p to the workflow or pipeline it tests
// (ADR 0033). Files that cannot be read have none.
func (api *API) testRefs(p string, found lookup) []Reference {
	data, err := api.Proj.Root.ReadFile(filepath.FromSlash(p))
	if err != nil {
		return nil
	}
	t, err := model.ParseTest(p, data)
	if err != nil {
		return nil
	}
	kind, value := t.Target()
	target, ok := found(kind, value)
	if !ok {
		return nil
	}
	return []Reference{{File: p, What: "test", Field: strings.ToLower(kind), Target: target, Value: value,
		Line: t.ErrorAt(t.TargetField(), "").Pos.Line}}
}

// compositeRefs returns the steps of the composite action file p that call one of the
// composite actions asked about (ADR 0034). Files that cannot be read have none.
func (api *API) compositeRefs(p string, found lookup) []Reference {
	data, err := api.Proj.Root.ReadFile(filepath.FromSlash(p))
	if err != nil {
		return nil
	}
	c, err := model.ParseCompositeAction(p, data)
	if err != nil {
		return nil
	}
	return typeRefs(p, c.Actions, c.ErrorAt, found)
}

// typeRefs returns the steps of the file p whose type project.<name> names one of the
// composite actions asked about (ADR 0034); renaming the file changes the type.
func typeRefs(p string, actions []model.Action, errorAt func(path, format string, args ...any) *model.Error, found lookup) []Reference {
	var refs []Reference
	for i, a := range actions {
		name, ok := strings.CutPrefix(a.Type, compositePrefix)
		if !ok {
			continue
		}
		if target, ok := found(model.KindAction, name); ok && target != p {
			refs = append(refs, Reference{File: p, What: "action " + a.ID, Field: "type", Target: target, Value: a.Type, prefix: compositePrefix,
				Line: errorAt(fmt.Sprintf("$.actions[%d].type", i), "").Pos.Line})
		}
	}
	return refs
}

// compositePrefix starts the type of a composite action of the project (ADR 0034).
const compositePrefix = "project."

// pipelineRefs returns the places of the pipeline file p that refer by name to the
// files asked about: settings.onError, mappings and executors with a fixed name, and
// connections.
func (api *API) pipelineRefs(p string, found lookup, conns bool) []Reference {
	data, err := api.Proj.Root.ReadFile(filepath.FromSlash(p))
	if err != nil {
		return nil
	}
	pl, err := model.ParsePipeline(p, data)
	if err != nil {
		return nil
	}
	refs := onErrorRef(p, pl.Settings.OnError, pl.ErrorAt, found)
	for i, t := range pl.Transforms {
		refs = append(refs, callRef(p, "transform", t.ID, t.Type, check.TransformCallKinds[t.Type], t.With, fmt.Sprintf("$.transforms[%d]", i), pl.ErrorAt, found)...)
	}
	if !conns {
		return refs
	}
	return append(refs, connectionRefs(p, check.PipelineSteps(pl, check.WithPluginTransforms(api.Transforms, api.Proj.Dir, nil)), found)...)
}

// connectionRefs returns the steps of a file whose fields of format runnel-connection
// name one of the connections asked about with a fixed name.
func connectionRefs(file string, steps check.Steps, found lookup) []Reference {
	var refs []Reference
	steps.ConnectionNames(func(step, path, name string) {
		if target, ok := found(model.KindConnection, name); ok {
			refs = append(refs, Reference{File: file, What: step, Field: "connection", Target: target, Value: name,
				Line: steps.ErrorAt(path).Pos.Line})
		}
	})
	return refs
}
