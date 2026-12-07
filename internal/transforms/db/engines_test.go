package db

import (
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/runnelhq/runnel/internal/action"
	actiondb "github.com/runnelhq/runnel/internal/actions/db"
	"github.com/runnelhq/runnel/internal/sqldb"
	"github.com/runnelhq/runnel/internal/transform"
)

// Every db action and transform names exactly the databases of sqldb in its field
// connection, so that the editor and validate offer what sqldb.Open accepts.
func TestEngineTypesInDefinitions(t *testing.T) {
	configs := map[string]any{}
	tr := transform.NewRegistry()
	Register(tr)
	for _, typ := range tr.Types() {
		def, _ := tr.Lookup(typ)
		configs[typ] = def.Config
	}
	ar := action.NewRegistry()
	actiondb.Register(ar)
	for _, typ := range ar.Types() {
		def, _ := ar.Lookup(typ)
		configs[typ] = def.Config
	}
	if len(configs) != 6 {
		t.Fatalf("%d definitions", len(configs))
	}
	for typ, cfg := range configs {
		field, ok := reflect.TypeOf(cfg).FieldByName("Connection")
		if !ok {
			t.Errorf("%s has no field Connection", typ)
			continue
		}
		var got []string
		for opt := range strings.SplitSeq(field.Tag.Get("schema"), ",") {
			if v, ok := strings.CutPrefix(opt, "connection="); ok {
				got = strings.Split(v, "|")
			}
		}
		slices.Sort(got)
		if !slices.Equal(got, sqldb.Types()) {
			t.Errorf("%s: connection=%v, sqldb has %v", typ, got, sqldb.Types())
		}
	}
}
