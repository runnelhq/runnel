package check

import (
	"bytes"
	"fmt"
	"iter"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/runnelhq/runnel/internal/model"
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
		if err != nil || !bytes.Contains(data, []byte(model.SetStateType)) {
			continue
		}
		w, err := model.ParseWorkflow(file, data)
		if err != nil {
			continue
		}
		for i, a := range w.Actions {
			if a.Type != model.SetStateType {
				continue
			}
			for path, key := range stateKeys(a.With) {
				uses[key] = append(uses[key], use{w: w, path: fmt.Sprintf("$.actions[%d].with.%s", i, path), file: b.Path})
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

// stateKeys yields the fixed keys in the configuration of a state action with their path:
// key and those of the entries of values.
func stateKeys(with map[string]any) iter.Seq2[string, string] {
	return func(yield func(path, key string) bool) {
		if key, ok := StaticText(with["key"]); ok && key != "" && !yield("key", key) {
			return
		}
		list, _ := with["values"].([]any)
		for i, item := range list {
			m, _ := item.(map[string]any)
			if key, ok := StaticText(m["key"]); ok && key != "" && !yield(fmt.Sprintf("values[%d].key", i), key) {
				return
			}
		}
	}
}
