package schema

import (
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

var update = flag.Bool("update", false, "update golden files")

type target struct {
	Host string `json:"host" doc:"Server name" schema:"required"`
	Port uint16 `json:"port" doc:"TCP port" schema:"default=22"`
}

type Common struct {
	Comment string `json:"comment" doc:"Free text"`
}

type sample struct {
	Common
	Source    string            `json:"source" doc:"File to copy" schema:"required,example=C:\\in\\data.csv"`
	Timeout   string            `json:"timeout" doc:"Maximum time" schema:"format=runnel-duration,default=5m"`
	Mode      string            `json:"mode" doc:"What to do" schema:"enum=copy|move,default=copy"`
	Count     int               `json:"count,omitempty" doc:"Number of tries" schema:"enum=1|2|3"`
	Ratio     float64           `json:"ratio" doc:"Share" schema:"default=0.5"`
	Overwrite bool              `json:"overwrite" doc:"Replace existing files" schema:"default=false"`
	Patterns  []string          `json:"patterns" doc:"File patterns"`
	Targets   []target          `json:"targets" doc:"Where to copy to"`
	Headers   map[string]string `json:"headers" doc:"Extra headers"`
	Main      *target           `json:"main" doc:"Primary target"`
	Extra     any               `json:"extra" doc:"Anything"`
	Skipped   string            `json:"-"`
	NoName    string
	internal  string
}

func TestFor(t *testing.T) {
	_ = sample{}.internal
	s, err := For(&sample{})
	if err != nil {
		t.Fatal(err)
	}
	got, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	golden(t, "sample.golden.json", append(got, '\n'))
}

func TestRoundTrip(t *testing.T) {
	s, err := For(sample{})
	if err != nil {
		t.Fatal(err)
	}
	data, _ := json.Marshal(s)
	var back Schema
	if err := json.Unmarshal(data, &back); err != nil {
		t.Fatal(err)
	}
	again, _ := json.Marshal(&back)
	if string(again) != string(data) {
		t.Errorf("round trip changed the schema:\n%s\n%s", data, again)
	}
	if err := json.Unmarshal([]byte(`{"properties": []}`), &back); err == nil {
		t.Error("properties as array accepted")
	}
}

func TestForNoConfiguration(t *testing.T) {
	s, err := For(nil)
	if err != nil {
		t.Fatal(err)
	}
	got, _ := json.Marshal(s)
	want := `{"$schema":"https://json-schema.org/draft/2020-12/schema","type":"object","additionalProperties":false}`
	if string(got) != want {
		t.Errorf("got %s\nwant %s", got, want)
	}
}

func TestForErrors(t *testing.T) {
	type recursive struct {
		Next *recursive `json:"next"`
	}
	tests := []struct {
		config any
		want   string
	}{
		{"text", "configuration must be a struct, not string"},
		{struct {
			C chan int `json:"c"`
		}{}, `field "c": unsupported type chan int`},
		{struct {
			M map[int]string `json:"m"`
		}{}, `field "m": map keys must be strings`},
		{recursive{}, `field "next": recursive type`},
		{struct {
			N int `json:"n" schema:"default=many"`
		}{}, `field "n": default: strconv.ParseInt`},
		{struct {
			B bool `json:"b" schema:"enum=yes|no"`
		}{}, `field "b": enum:`},
		{struct {
			N int `json:"n" schema:"format=runnel-duration"`
		}{}, `field "n": format is only allowed for strings`},
		{struct {
			S string `json:"s" schema:"requird"`
		}{}, `field "s": unknown schema option "requird"`},
		{struct {
			N int `json:"n" schema:"path"`
		}{}, `field "n": path is only allowed for texts and lists of texts`},
		{struct {
			M map[string]string `json:"m" schema:"path"`
		}{}, `field "m": path is only allowed for texts and lists of texts`},
		{struct {
			L []string `json:"l" schema:"expressions"`
		}{}, `field "l": expressions is only allowed for texts, mappings and values of any type`},
		{struct {
			S struct {
				A string `json:"a"`
			} `json:"s" schema:"expressions"`
		}{}, `field "s": expressions is only allowed for texts, mappings and values of any type`},
		{struct {
			L []string `json:"l" schema:"default=a"`
		}{}, `field "l": default: values are only supported`},
		{struct {
			Common
			Comment string `json:"comment"`
		}{}, `field "comment": field name used twice`},
	}
	for _, tt := range tests {
		if _, err := For(tt.config); err == nil || !strings.Contains(err.Error(), tt.want) {
			t.Errorf("%T: error %v, want containing %q", tt.config, err, tt.want)
		}
	}
}

func TestMissingRequired(t *testing.T) {
	tests := []struct {
		data map[string]any
		want string
	}{
		{map[string]any{"source": "a"}, ""},
		{map[string]any{}, "source"},
		{map[string]any{"source": nil}, "source"},
		{map[string]any{"source": "a", "main": map[string]any{"port": 1}}, "main.host"},
		{map[string]any{"source": "a", "targets": []any{map[string]any{"host": "x"}, map[string]any{}}}, "targets[1].host"},
		{map[string]any{"source": "a", "main": "not an object"}, ""}, // type errors are reported by the decoder
	}
	for _, tt := range tests {
		if got := MissingRequired(sample{}, tt.data); got != tt.want {
			t.Errorf("%v: got %q, want %q", tt.data, got, tt.want)
		}
	}
	if got := MissingRequired(nil, map[string]any{"x": 1}); got != "" {
		t.Errorf("no configuration: %q", got)
	}
}

func golden(t *testing.T, name string, got []byte) {
	t.Helper()
	path := filepath.Join("testdata", name)
	if *update {
		if err := os.WriteFile(path, got, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("missing golden file (run with -update): %v", err)
	}
	if string(got) != strings.ReplaceAll(string(want), "\r\n", "\n") {
		t.Errorf("result differs from %s (run with -update if intended)\n--- got:\n%s", path, got)
	}
}

// TestOnly: only=<field>:<values> marks a field that applies to some values of a sibling (E14).
func TestOnly(t *testing.T) {
	type agg struct {
		Function  string `json:"function" schema:"enum=sum|concat"`
		Separator string `json:"separator" schema:"only=function:concat|join"`
	}
	s, err := For(agg{})
	if err != nil {
		t.Fatal(err)
	}
	sep, _ := s.Properties.Lookup("separator")
	if got := sep.Only["function"]; len(got) != 2 || got[0] != "concat" || got[1] != "join" {
		t.Errorf("only: %v", sep.Only)
	}
	data, _ := json.Marshal(sep)
	if !strings.Contains(string(data), `"x-runnel-only":{"function":["concat","join"]}`) {
		t.Errorf("json: %s", data)
	}
	type bad struct {
		A string `json:"a" schema:"only=b:x"`
	}
	if _, err := For(bad{}); err == nil || !strings.Contains(err.Error(), "not another field") {
		t.Errorf("unknown sibling: %v", err)
	}
	type malformed struct {
		A string `json:"a" schema:"only=b"`
		B string `json:"b"`
	}
	if _, err := For(malformed{}); err == nil {
		t.Error("only without values must fail")
	}
}

func TestSchemaForFileUsesYAMLNames(t *testing.T) {
	type file struct {
		Name     string `yaml:"name" json:"name" doc:"Name"`
		Computed string `yaml:"-" json:"computed"`
	}
	sc, err := ForFile(file{})
	if err != nil || len(sc.Properties) != 1 || sc.Properties[0].Name != "name" {
		t.Fatalf("%+v, %v", sc, err)
	}
}

func TestPathOption(t *testing.T) {
	s, err := For(struct {
		File  string   `json:"file" schema:"path"`
		Files []string `json:"files" schema:"path"`
		Name  string   `json:"name"`
	}{})
	if err != nil {
		t.Fatal(err)
	}
	data, _ := json.Marshal(s.Properties)
	want := `{"file":{"type":"string","x-runnel-path":true},"files":{"type":"array","items":{"type":"string"},"x-runnel-path":true},"name":{"type":"string"}}`
	if string(data) != want {
		t.Errorf("schema = %s\nwant     %s", data, want)
	}
}

// The values of a list of texts with enum are those of each text (ADR 0035).
func TestEnumOfList(t *testing.T) {
	s, err := For(struct {
		Status []string `json:"status" schema:"enum=succeeded|failed"`
	}{})
	if err != nil {
		t.Fatal(err)
	}
	data, _ := json.Marshal(s.Properties)
	if want := `{"status":{"type":"array","items":{"type":"string","enum":["succeeded","failed"]}}}`; string(data) != want {
		t.Errorf("schema = %s\nwant     %s", data, want)
	}
	if _, err := For(struct {
		N []int `json:"n" schema:"enum=1|x"`
	}{}); err == nil {
		t.Error("enum of a list of numbers")
	}
}

// typedFile has a field of type any whose shape SchemaTypes gives (S117c).
type typedFile struct {
	Expect any `yaml:"expect" doc:"What is expected"`
	Other  any `yaml:"other"`
}

type typedExpect struct {
	Status string `yaml:"status" doc:"Status"`
	// The other keys of expect: records by id.
	Records map[string]struct {
		File string `yaml:"file"`
	} `yaml:",inline"`
}

func (typedFile) SchemaTypes() map[string]any { return map[string]any{"expect": typedExpect{}} }

func TestSchemaTypesAndInlineMap(t *testing.T) {
	sc, err := ForFile(typedFile{})
	if err != nil {
		t.Fatal(err)
	}
	expect, _ := sc.Properties.Lookup("expect")
	if expect == nil || expect.Description != "What is expected" || expect.Type != "object" {
		t.Fatalf("expect: %+v", expect)
	}
	if st, _ := expect.Properties.Lookup("status"); st == nil || st.Type != "string" || len(expect.Properties) != 1 {
		t.Errorf("properties: %+v", expect.Properties)
	}
	rest, ok := expect.AdditionalProperties.(*Schema)
	if !ok || rest.Type != "object" || rest.Properties[0].Name != "file" {
		t.Errorf("additionalProperties: %#v", expect.AdditionalProperties)
	}
	if other, _ := sc.Properties.Lookup("other"); other == nil || other.Type != "" {
		t.Errorf("other stays any: %+v", other)
	}
}
