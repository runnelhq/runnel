package editing

import (
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/runnelhq/runnel/internal/expr"
	"github.com/runnelhq/runnel/internal/model"
	"github.com/runnelhq/runnel/internal/schema"
	"github.com/runnelhq/runnel/internal/transform"
	"github.com/runnelhq/runnel/internal/transforms"
	"github.com/runnelhq/runnel/internal/vars"
)

// The editor applies some rules itself, e.g. while a name is typed. They are data in
// web/src/rules.json; this test compares them with the rules of the server.
func TestEditorRules(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", "..", "web", "src", "rules.json"))
	if err != nil {
		t.Fatal(err)
	}
	var rules struct {
		Names           map[string]string   `json:"names"`
		CompositeRoots  []string            `json:"compositeRoots"`
		OncePerRun      map[string][]string `json:"oncePerRun"`
		ExecutorOutputs map[string][]string `json:"executorOutputs"`
		ErrorFields     []string            `json:"errorFields"`
	}
	if err := json.Unmarshal(data, &rules); err != nil {
		t.Fatal(err)
	}

	// configKey is compared in internal/yamledit.
	valid := map[string]func(string) bool{"step": model.ValidID, "block": model.ValidName, "variable": vars.ValidName, "secret": vars.ValidSecretName}
	for name, ok := range valid {
		re, err := regexp.Compile(rules.Names[name])
		if err != nil || rules.Names[name] == "" {
			t.Errorf("names.%s: %q %v", name, rules.Names[name], err)
			continue
		}
		for _, s := range []string{"", "a", "A", "_", "-", ".", "1", "ab", "aB", "a_b", "a-b", "a.b", "a1", "1a", "_a", "-a", ".a", "a b", " a", "a\n", "ä", "aä", "a/b", "a$"} {
			if re.MatchString(s) != ok(s) {
				t.Errorf("names.%s: the editor says %v for %q, the server %v", name, re.MatchString(s), s, ok(s))
			}
		}
	}

	roots := append([]string{expr.ConnectionRoot}, expr.CompositeRowRoots...)
	roots = slices.DeleteFunc(roots, func(r string) bool { return r == "with" }) // the editor adds it with the fields of the action
	if !sameSet(rules.CompositeRoots, roots) {
		t.Errorf("compositeRoots %v, the server has %v", rules.CompositeRoots, roots)
	}
	if want := []string{transform.ErrorField, transform.ErrorFieldField, transform.ErrorTransformField}; !sameSet(rules.ErrorFields, want) {
		t.Errorf("errorFields %v, the server has %v", rules.ErrorFields, want)
	}

	// The descriptions of the fields say which are evaluated once per run.
	once, targets := map[string][]string{}, map[string][]string{}
	for _, d := range transforms.Builtin().Descriptors() {
		for _, p := range d.Schema.Properties {
			name, field := p.Name, p.Schema
			text, err := json.Marshal(field)
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(string(text), "evaluated once per run") {
				once[d.Type] = append(once[d.Type], name)
			}
			if field.Format == schema.FormatTarget && strings.HasSuffix(d.Type, "-executor") {
				targets[d.Type] = append(targets[d.Type], name)
			}
		}
	}
	if !maps.EqualFunc(rules.OncePerRun, once, sameSet) {
		t.Errorf("oncePerRun %v, the server has %v", rules.OncePerRun, once)
	}
	if !maps.EqualFunc(rules.ExecutorOutputs, targets, sameSet) {
		t.Errorf("executorOutputs %v, the server has %v", rules.ExecutorOutputs, targets)
	}
}

func sameSet(a, b []string) bool {
	return slices.Equal(slices.Sorted(slices.Values(a)), slices.Sorted(slices.Values(b)))
}
