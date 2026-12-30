package check

import (
	"bytes"
	"fmt"
	"iter"
	"maps"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/runnelhq/runnel/internal/expr"
	"github.com/runnelhq/runnel/internal/model"
)

// StateUse is a step that reads or sets a key of the state (core.get-state,
// core.set-state) in a workflow or composite action of the project (ADR 0036).
type StateUse struct {
	Key string
	// Computed: the key contains ${…} or {{ … }} and is only known when the step runs.
	Computed bool
	// File is relative to the project, with "/".
	File string
	Step string
	Set  bool
	// Type is the type a core.get-state step names; empty: string or, when setting, open.
	Type string

	pattern *regexp.Regexp // of a computed key
	warn    func(format string, args ...any) *model.Error
}

// Matches reports whether the step uses key; for a computed key whether it can.
func (u StateUse) Matches(key string) bool {
	if u.Computed {
		return u.pattern.MatchString(key)
	}
	return u.Key == key
}

// StateUses returns the steps of the project that read or set the state, by file and in
// their order. Files that cannot be read are reported elsewhere.
func StateUses(blocks *model.Blocks) []StateUse {
	if blocks == nil {
		return nil
	}
	var out []StateUse
	for _, kind := range []string{model.KindWorkflow, model.KindAction} {
		for _, b := range blocks.Of(kind) {
			w := stateWorkflow(blocks, b)
			if w == nil {
				continue
			}
			for i, a := range w.Actions {
				if a.Type != model.SetStateType && a.Type != model.GetStateType {
					continue
				}
				for path, e := range stateEntries(a.With) {
					u := newStateUse(e)
					u.File, u.Step, u.Set = b.Path, a.ID, a.Type == model.SetStateType
					at := fmt.Sprintf("$.actions[%d].with.%s", i, path)
					u.warn = func(format string, args ...any) *model.Error { return w.WarningAt(at, format, args...) }
					out = append(out, u)
				}
			}
		}
	}
	slices.SortStableFunc(out, func(a, b StateUse) int { return strings.Compare(a.File, b.File) })
	return out
}

// stateWorkflow reads a workflow or the content of a composite action; nil if it does not
// use the state or cannot be read.
func stateWorkflow(blocks *model.Blocks, b model.Block) *model.Workflow {
	file := filepath.FromSlash(blocks.File(b.Path))
	data, err := readBlock(file, strings.ToLower(b.Kind), b.Name)
	if err != nil || !bytes.Contains(data, []byte(model.SetStateType)) && !bytes.Contains(data, []byte(model.GetStateType)) {
		return nil
	}
	// A file with an error in another field still uses its keys.
	if b.Kind == model.KindAction {
		if c, _ := model.ReadCompositeAction(file, data); c != nil {
			return c.Content
		}
		return nil
	}
	w, _ := model.ReadWorkflow(file, data)
	return w
}

// stateEntries yields the keys in the configuration of a state action with their path and
// the map they are in: with itself and the entries of values.
func stateEntries(with map[string]any) iter.Seq2[string, map[string]any] {
	return func(yield func(path string, entry map[string]any) bool) {
		if hasKey(with) && !yield("key", with) {
			return
		}
		list, _ := with["values"].([]any)
		for i, item := range list {
			if m, _ := item.(map[string]any); hasKey(m) && !yield(fmt.Sprintf("values[%d].key", i), m) {
				return
			}
		}
	}
}

func hasKey(entry map[string]any) bool { return entry["key"] != nil && entry["key"] != "" }

// computedPart is a variable or an expression in a key.
var computedPart = regexp.MustCompile(`(?s)\$\{[^}]*\}|\{\{.*?\}\}`)

func newStateUse(entry map[string]any) StateUse {
	var u StateUse
	u.Type, _ = entry["type"].(string)
	if key, ok := StaticText(entry["key"]); ok {
		u.Key = key
		return u
	}
	u.Key, u.Computed = expr.Format(entry["key"]), true
	var p strings.Builder
	at := 0
	for _, m := range computedPart.FindAllStringIndex(u.Key, -1) {
		p.WriteString(regexp.QuoteMeta(u.Key[at:m[0]]) + ".*")
		at = m[1]
	}
	u.pattern = regexp.MustCompile("^" + p.String() + regexp.QuoteMeta(u.Key[at:]) + "$")
	return u
}

// StateSetters returns the files that set key with a fixed name, sorted.
func StateSetters(uses []StateUse, key string) []string {
	files := map[string]bool{}
	for _, u := range uses {
		if u.Set && !u.Computed && u.Key == key {
			files[u.File] = true
		}
	}
	return slices.Sorted(maps.Keys(files))
}

// StateKeys warns about fixed keys that several files of a project set with
// core.set-state (ADR 0036): keys belong to the project, so each would replace the value
// of the other.
func StateKeys(blocks *model.Blocks) model.Errors {
	uses := StateUses(blocks)
	slices.SortStableFunc(uses, func(a, b StateUse) int { return strings.Compare(a.Key, b.Key) })
	var out model.Errors
	for _, u := range uses {
		if !u.Set || u.Computed {
			continue
		}
		others := slices.DeleteFunc(StateSetters(uses, u.Key), func(f string) bool { return f == u.File })
		if len(others) > 0 {
			out = append(out, u.warn("state %q is also set by %s; a key belongs to the whole project, so they replace each other's value",
				u.Key, strings.Join(others, ", ")))
		}
	}
	return out
}
