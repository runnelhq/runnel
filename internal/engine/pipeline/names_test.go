package pipeline

import (
	"context"
	"strings"
	"testing"

	"github.com/runnelhq/runnel/internal/model"
)

const namesPipeline = `
parameters:
  - { name: vatField, default: vat }
  - { name: label, default: "{{ env.HOME }}" }
transforms:
  - { id: gen, type: core.generate-rows, with: { count: 2, numberField: "{{ params.vatField }}_n" } }
  - id: calc
    type: core.calculate
    with:
      fields:
        - { name: "{{ params.vatField }}", value: "{{ record[params.vatField + '_n'] * 2 }}" }
        - { name: "${label}", value: "1" }
  - id: rename
    type: core.select-fields
    with:
      fields:
        - { name: "{{ params.vatField }}", as: "{{ upper(params.vatField) }}" }
        - { name: "${label}" }
  - { id: sink, type: test.collect }
links:
  - { from: gen, to: calc }
  - { from: calc, to: rename }
  - { from: rename, to: sink }
`

// S83: names of fields evaluate {{ … }} with params, vars and env before the run; a value
// of a parameter with {{ … }} stays text.
func TestNamesWithExpressions(t *testing.T) {
	res, c, _ := run(context.Background(), t, namesPipeline, func(o *Options) {
		o.Scope = model.PipelineScope(parse(t, namesPipeline), nil, nil, nil, nil)
	})
	if res.Err != nil {
		t.Fatal(res.Err)
	}
	recs := c.recs["sink"]
	if len(recs) != 2 {
		t.Fatalf("got %d records", len(recs))
	}
	if got := strings.Join(recs[1].Names(), ","); got != "VAT,{{ env.HOME }}" {
		t.Errorf("fields %s", got)
	}
	if v, _ := recs[1].Get("VAT"); v != int64(4) {
		t.Errorf("VAT = %#v", v)
	}
}

// Without values (runnel validate) the names are only checked and stay as written.
func TestNamesCheckedWithoutValues(t *testing.T) {
	p := parse(t, namesPipeline)
	if diags := Check(p, Options{Registry: testRegistry(&collected{})}); diags.HasErrors() {
		t.Fatal(diags)
	}
	s := Schemas(p, Options{Registry: testRegistry(&collected{})})
	if got := strings.Join(s["calc"].Output.Names(), ","); !strings.Contains(got, "{{ params.vatField }}") {
		t.Errorf("fields of calc: %s", got)
	}
}

func TestNamesErrors(t *testing.T) {
	for _, tc := range []struct{ name, want string }{
		{`"{{ record.x }}"`, `fields[0].name: a field name is fixed before the run and cannot use record, run or transform; use params, vars or env`},
		{`"{{ run.id }}"`, `cannot use record, run or transform`},
		{`"{{ unknown.x }}"`, `fields[0].name: expression {{ unknown.x }}`},
		{`"{{ params.a }}_${b}"`, `fields[0].name: use either {{ … }} or ${…} in a field name`},
		{`"{{ params.missing }}"`, `fields[0].name: "{{ params.missing }}" gives an empty name`},
		{`'{{ "a\nb" }}'`, `contains a line break`},
	} {
		body := `
parameters:
  - { name: a, default: x }
  - { name: b, default: y }
transforms:
  - { id: gen, type: core.generate-rows, with: { count: 1 } }
  - id: calc
    type: core.calculate
    with:
      fields:
        - { name: ` + tc.name + `, value: "1" }
links:
  - { from: gen, to: calc }
`
		p := parse(t, body)
		_, err := Prepare(p, Options{Registry: testRegistry(&collected{}), Scope: model.PipelineScope(p, nil, nil, nil, nil)})
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: got %v, want %q", tc.name, err, tc.want)
		}
		if err != nil && !strings.Contains(err.Error(), "test.pipeline.yaml:14:19:") {
			t.Errorf("%s: position: %v", tc.name, err)
		}
	}
}
