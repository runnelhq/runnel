package connections_test

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/runnelhq/runnel/internal/check"
	"github.com/runnelhq/runnel/internal/connection"
	"github.com/runnelhq/runnel/internal/connections"
	"github.com/runnelhq/runnel/internal/model"
)

// TestContract checks the texts of every built-in connection type for the catalog and the
// help (E15e): the example is a connection file that validate accepts without errors, and
// errors and test are sentences. Every built-in type has a test (package conntest).
func TestContract(t *testing.T) {
	r := connections.Builtin()
	for _, typ := range r.Types() {
		t.Run(typ, func(t *testing.T) {
			d, _ := r.Descriptor(typ)
			if d.Label == "" || d.Description == "" || strings.HasSuffix(d.Description, ".") {
				t.Errorf("label %q and description %q: both needed, the description without a final period", d.Label, d.Description)
			}
			if d.Category != connection.CategoryDatabase && d.Category != connection.CategoryNetwork {
				t.Errorf("category %q: database or network needed", d.Category)
			}
			if !slices.Contains(connection.Groups, d.Group) {
				t.Errorf("group %q: one of %v needed", d.Group, connection.Groups)
			}
			if strings.HasSuffix(d.Note, ".") || len(d.Note) > 40 {
				t.Errorf("note %q: a few words without a final period", d.Note)
			}
			if !slices.Contains(connection.Icons, d.Icon) {
				t.Errorf("icon %q: one of %v needed", d.Icon, connection.Icons)
			}
			for what, text := range map[string]string{"Errors": d.Errors, "Test": d.Test} {
				if strings.TrimSpace(text) == "" || !strings.HasSuffix(text, ".") {
					t.Errorf("%s %q must be English sentences ending with a period", what, text)
				}
			}
			if _, err := json.Marshal(d); err != nil {
				t.Errorf("descriptor cannot be written as JSON: %v", err)
			}
			checkExample(t, typ, d.Example)
		})
	}
}

// warned are the types whose example validate warns about by design: ftp always warns
// that it is unencrypted.
var warned = map[string]bool{connections.TypeFTP: true}

// checkExample reads the example as the file connections/<name>.yaml and checks it like
// validate does: fields, secrets only in fields for secrets, warnings.
func checkExample(t *testing.T, typ, example string) {
	t.Helper()
	if !strings.HasSuffix(example, "\n") {
		t.Fatalf("missing Example (a connection file ending with a line break): %q", example)
	}
	name := "example"
	for line := range strings.SplitSeq(example, "\n") {
		if v, ok := strings.CutPrefix(line, "name: "); ok {
			name = v
		}
	}
	c, err := model.ReadConnection("connections/"+name+".yaml", []byte(example))
	if err != nil {
		t.Fatalf("example is no valid connection file: %v", err)
	}
	if c.Type != typ {
		t.Errorf("example has type %q", c.Type)
	}
	if !strings.Contains(example, "${secret:") && typ != connections.TypeSQLite && typ != connections.TypeLocal {
		t.Error("the example should show a secret field with ${secret:NAME}")
	}
	errs := check.Connection(c, nil, "")
	if errs.HasErrors() || (len(errs) > 0) != warned[typ] {
		t.Errorf("validate reports for the example: %v", errs.Error())
	}
}
