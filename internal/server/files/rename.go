package files

import (
	"fmt"
	"io/fs"
	"net/http"
	"path"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/runnelhq/runnel/internal/check"
	"github.com/runnelhq/runnel/internal/model"
	"github.com/runnelhq/runnel/internal/schema"
	"github.com/runnelhq/runnel/internal/server/project"
	"github.com/runnelhq/runnel/internal/server/reply"
)

// Renaming and moving files and folders (E11, E12) and the references other files make
// to them: trigger targets and calls with a fixed path (core.run-workflow,
// core.run-pipeline), and the names of connections (connection: in actions and
// transforms, name: in the connection file; S20b). On request, the references are
// changed to the new path or name.

// Reference is a place in a file of the project that refers to another file.
type Reference struct {
	File string `json:"file"`
	// What tells how, e.g. "target" or "action call (core.run-workflow)".
	What string `json:"what"`
	// Field is the field with the path ("target", "workflow" or "pipeline") or with the
	// name of a connection ("connection", "name").
	Field string `json:"field"`
	// Target is the file referred to, relative to the project; for a folder one of its files.
	Target string `json:"target"`
	// Value is the path as written in the file, e.g. "./pipelines/count.pipeline.yaml".
	Value string `json:"value"`
	Line  int    `json:"line"`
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
	if err := api.Proj.Root.Rename(filepath.FromSlash(from), filepath.FromSlash(to)); err != nil {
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
		if err == nil {
			lines = strings.Split(string(data), "\n")
			for _, ref := range byFile[file] {
				ok := false
				if ref.Field == "connection" || ref.Field == "name" {
					ok = replaceAfterField(lines, ref.Line, ref.Field, ref.Value, connectionName(moved(ref.Target, from, to)))
				} else {
					ok = replaceInLine(lines, ref.Line, ref.Value, moved(ref.Target, from, to))
				}
				if !ok {
					err = fmt.Errorf("%s was not found in line %d", ref.Value, ref.Line)
					break
				}
			}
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

// publicReason is the reason for a reference not updated, without internal details.
func publicReason(err error) string {
	msg := err.Error()
	if strings.Contains(msg, "UTF-8") || strings.Contains(msg, "was not found in line") {
		return msg
	}
	return "the file could not be changed"
}

// replaceInLine replaces the path old by repl in a line (1-based) and reports whether it
// was there.
func replaceInLine(lines []string, line int, old, repl string) bool {
	if line < 1 || line > len(lines) || old == "" {
		return false
	}
	l := lines[line-1]
	before, after, ok := strings.Cut(l, old)
	if !ok {
		return false
	}
	lines[line-1] = before + repl + after
	return true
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

// connectionName is the name of a connection file: its base name without .yaml.
func connectionName(file string) string {
	return strings.TrimSuffix(path.Base(file), ".yaml")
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

// references returns the trigger targets and the calls with a fixed path
// (core.run-workflow, core.run-pipeline) that refer to name or to a file in the folder
// name. References within the folder itself count too, as their targets move.
func (api *API) references(name string) []Reference {
	refs := []Reference{}
	within := func(target string) bool { return target == name || strings.HasPrefix(target, name+"/") }
	// A connection file: its name in the file and connection: in workflows and pipelines.
	conn := ""
	if path.Dir(name) == model.ConnectionsDir && strings.HasSuffix(name, ".yaml") {
		conn = connectionName(name)
		if data, err := api.Proj.Root.ReadFile(filepath.FromSlash(name)); err == nil {
			if c, err := model.ReadConnection(name, data); c != nil && (err == nil || c.Name == conn) {
				refs = append(refs, Reference{File: name, What: "name of the connection", Field: "name", Target: name, Value: conn,
					Line: c.ErrorAt("$.name", "").Pos.Line})
			}
		}
	}
	triggers, _ := model.LoadTriggers(api.Proj.Dir) // files with problems are left out
	for _, t := range triggers {
		if target := path.Clean(filepath.ToSlash(t.Target)); within(target) {
			refs = append(refs, Reference{File: api.Proj.Relative(t.File()), What: "target", Field: "target", Target: target, Value: t.Target,
				Line: t.ErrorAt("$.target", "").Pos.Line})
		}
	}
	_ = fs.WalkDir(api.Proj.Root.FS(), ".", func(p string, d fs.DirEntry, err error) error {
		switch {
		case err != nil:
			return nil //nolint:nilerr // folders that cannot be read are skipped
		case d.IsDir() && p != "." && strings.HasPrefix(d.Name(), "."):
			return fs.SkipDir
		case d.IsDir():
			return nil
		case strings.HasSuffix(p, ".pipeline.yaml") && conn != "":
			refs = append(refs, api.pipelineConnectionRefs(p, name, conn)...)
			return nil
		case !strings.HasSuffix(p, ".workflow.yaml"):
			return nil
		}
		// Workflows that cannot be read or parsed have no references to update.
		data, err := api.Proj.Root.ReadFile(filepath.FromSlash(p))
		if err != nil {
			return nil //nolint:nilerr // skipped, see above
		}
		wf, err := model.ParseWorkflow(p, data)
		if err != nil {
			return nil //nolint:nilerr // skipped, see above
		}
		if conn != "" {
			refs = append(refs, connectionRefs(p, name, conn, wf.ErrorAt, "actions", "action", api.actionSchema, func(yield func(id, typ string, with map[string]any)) {
				for _, a := range wf.Actions {
					yield(a.ID, a.Type, a.With)
				}
			})...)
		}
		for i, a := range wf.Actions {
			key := map[string]string{"core.run-workflow": "workflow", "core.run-pipeline": "pipeline"}[a.Type]
			if key == "" {
				continue
			}
			value, ok := check.StaticText(a.With[key])
			if !ok || value == "" {
				continue
			}
			if _, target := check.Resolve(api.Proj.Dir, filepath.Join(api.Proj.Dir, p), value); within(target) && target != p {
				at := fmt.Sprintf("$.actions[%d].with.%s", i, key)
				refs = append(refs, Reference{File: p, What: fmt.Sprintf("action %s (%s)", a.ID, a.Type), Field: key, Target: target, Value: value,
					Line: wf.ErrorAt(at, "").Pos.Line})
			}
		}
		return nil
	})
	return refs
}

// actionSchema and transformSchema return the schema of a step type (nil if unknown).
func (api *API) actionSchema(typ string) *schema.Schema {
	if api.Registry == nil {
		return nil
	}
	d, _ := check.WithPlugins(api.Registry, api.Proj.Dir).Descriptor(typ)
	return d.Schema
}

func (api *API) transformSchema(typ string) *schema.Schema {
	if api.Transforms == nil {
		return nil
	}
	d, _ := check.WithPluginTransforms(api.Transforms, api.Proj.Dir).Descriptor(typ)
	return d.Schema
}

// pipelineConnectionRefs returns the transforms of a pipeline file that name the connection.
func (api *API) pipelineConnectionRefs(p, name, conn string) []Reference {
	data, err := api.Proj.Root.ReadFile(filepath.FromSlash(p))
	if err != nil {
		return nil
	}
	pl, err := model.ParsePipeline(p, data)
	if err != nil {
		return nil
	}
	return connectionRefs(p, name, conn, pl.ErrorAt, "transforms", "transform", api.transformSchema, func(yield func(id, typ string, with map[string]any)) {
		for _, t := range pl.Transforms {
			yield(t.ID, t.Type, t.With)
		}
	})
}

// connectionRefs returns the steps of a file whose fields of format runnel-connection
// name the connection conn (the file name) with a fixed name.
func connectionRefs(file, name, conn string, errorAt func(path, format string, args ...any) *model.Error, list, noun string,
	schemaOf func(typ string) *schema.Schema, steps func(yield func(id, typ string, with map[string]any))) []Reference {
	var refs []Reference
	i := 0
	steps(func(id, typ string, with map[string]any) {
		defer func() { i++ }()
		sc := schemaOf(typ)
		if sc == nil {
			return
		}
		for _, p := range sc.Properties {
			if v, ok := with[p.Name].(string); ok && p.Schema.Format == schema.FormatConnection && v == conn {
				at := fmt.Sprintf("$.%s[%d].with.%s", list, i, p.Name)
				refs = append(refs, Reference{File: file, What: fmt.Sprintf("%s %s (%s)", noun, id, typ), Field: "connection", Target: name, Value: conn,
					Line: errorAt(at, "").Pos.Line})
			}
		}
	})
	return refs
}
