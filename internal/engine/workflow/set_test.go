package workflow

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/runnelhq/runnel/internal/expr"
	"github.com/runnelhq/runnel/internal/vars"
)

// TestSetValues runs core.set (S133a): the engine passes with.values as written, the
// action evaluates each value with ${…}, the values of the run, row and the values above;
// later actions and the outputs read them with their type.
func TestSetValues(t *testing.T) {
	w := parse(t, `
parameters:
  - { name: MONTH }
outputs:
  - { name: file, value: "{{ results.period.output.file }}" }
  - { name: days, type: int, value: "{{ results.period.output.days }}" }
actions:
  - { id: start, type: core.start }
  - id: period
    type: core.set
    with:
      values:
        - { name: from, type: date, value: "{{ parseDate(params.MONTH + '-01', 'yyyy-MM-dd') }}" }
        - { name: until, type: date, value: "{{ addDays(addMonths(values.from, 1), -1) }}" }
        - { name: file, value: "out/${PREFIX}-{{ formatDate(values.from, 'yyyy-MM') }}.xlsx" }
        - { name: days, type: int, value: "{{ int(formatDate(values.until, 'dd')) }}" }
  - id: each
    type: core.set
    forEach: "{{ [1, 2] }}"
    with:
      values:
        - { name: n, type: int, value: "{{ row * results.period.output.days }}" }
  - { id: log, type: test.ok, with: { value: "{{ formatDate(results.period.output.until, 'dd.MM.yyyy') }} {{ results.each.output.items[1].output.n }}" } }
links:
  - { from: start, to: period }
  - { from: period, to: each }
  - { from: each, to: log }
`)
	scope := vars.NewScope(vars.Layer{Name: "test", Values: map[string]string{"MONTH": "2024-02", "PREFIX": "report"}})
	res, trace := runWorkflow(t, w, scope)
	if res.Status != Succeeded {
		t.Fatalf("result = %+v\n%s", res, strings.Join(trace, "\n"))
	}
	if res.Outputs["file"] != "out/report-2024-02.xlsx" || res.Outputs["days"] != int64(29) {
		t.Errorf("outputs = %v", res.Outputs)
	}
	if !strings.Contains(strings.Join(trace, "|"), "log log: 29.02.2024 58") {
		t.Errorf("trace:\n%s", strings.Join(trace, "\n"))
	}
}

// TestSetValueFails stops at the value that cannot be converted and names it.
func TestSetValueFails(t *testing.T) {
	w := parse(t, `
actions:
  - { id: start, type: core.start }
  - id: limits
    type: core.set
    with:
      values:
        - { name: minAmount, type: decimal, value: "250,00" }
        - { name: never, value: "{{ values.minAmount * 2 }}" }
links:
  - { from: start, to: limits }
`)
	res, _ := runWorkflow(t, w, nil)
	want := `action "limits" failed: value "minAmount": "250,00" is not a number (expected e.g. 1234.5)`
	if res.Status != Failed || res.Err == nil || res.Err.Error() != want {
		t.Errorf("result = %+v, want error %q", res, want)
	}
}

// TestValuesRootOnlyInSet: values is a known name only where the file check allows it;
// the engine compiles it everywhere, as row and connection.
func TestValuesRootOnlyInSet(t *testing.T) {
	r := &Runner{opts: Options{}}
	if _, err := r.template("{{ values.x }}"); err != nil {
		t.Errorf("template: %v", err)
	}
	if expr.ValuesRoot != "values" {
		t.Errorf("root %q", expr.ValuesRoot)
	}
}

// benchLog is a chain of 20 core.log actions with an expression each: the cost of
// evaluating the configuration of actions with a schema (S133a: fields the action
// evaluates itself are found per execution).
func benchLog() string {
	var b, links strings.Builder
	b.WriteString("actions:\n  - { id: start, type: core.start }\n")
	prev := "start"
	for i := 1; i <= 20; i++ {
		fmt.Fprintf(&b, "  - { id: l%d, type: core.log, with: { message: \"step {{ run.id }} %d\", level: debug } }\n", i, i)
		fmt.Fprintf(&links, "  - { from: %s, to: l%d }\n", prev, i)
		prev = fmt.Sprintf("l%d", i)
	}
	return b.String() + "links:\n" + links.String()
}

func BenchmarkActionConfig(b *testing.B) {
	r, err := Prepare(parse(&testing.T{}, benchLog()), Options{Registry: testRegistry(&testing.T{})})
	if err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	for b.Loop() {
		if res := r.Run(context.Background()); res.Status != Succeeded {
			b.Fatal(res.Err)
		}
	}
}
