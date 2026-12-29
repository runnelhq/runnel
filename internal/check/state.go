package check

import (
	"bytes"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/runnelhq/runnel/internal/model"
)

const (
	getStateType = "core.get-state"
	setStateType = "core.set-state"
)

// StateKeys warns about fixed keys that several workflows of a project set with
// core.set-state (ADR 0036): keys belong to the project, so each would replace the value
// of the other. Files that cannot be read are reported elsewhere.
func StateKeys(blocks *model.Blocks) model.Errors {
	if blocks == nil {
		return nil
	}
	type use struct {
		w    *model.Workflow
		path string // of the action
		file string
	}
	uses := map[string][]use{}
	for _, b := range blocks.Of(model.KindWorkflow) {
		file := filepath.FromSlash(blocks.File(b.Path))
		data, err := os.ReadFile(file) //nolint:gosec // a workflow of the project
		if err != nil || !bytes.Contains(data, []byte(setStateType)) {
			continue
		}
		w, err := model.ParseWorkflow(file, data)
		if err != nil {
			continue
		}
		for i, a := range w.Actions {
			if a.Type != setStateType {
				continue
			}
			if key, ok := StaticText(a.With["key"]); ok && key != "" {
				uses[key] = append(uses[key], use{w: w, path: fmt.Sprintf("$.actions[%d].with.key", i), file: b.Path})
			}
		}
	}
	var out model.Errors
	for _, key := range slices.Sorted(maps.Keys(uses)) {
		files := map[string]bool{}
		for _, u := range uses[key] {
			files[u.file] = true
		}
		if len(files) < 2 {
			continue
		}
		for _, u := range uses[key] {
			others := slices.DeleteFunc(slices.Sorted(maps.Keys(files)), func(f string) bool { return f == u.file })
			out = append(out, u.w.WarningAt(u.path, "state %q is also set by %s; a key belongs to the whole project, so they replace each other's value",
				key, strings.Join(others, ", ")))
		}
	}
	return out
}
