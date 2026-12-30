package model

import (
	"errors"
	"strings"
	"testing"
)

// problems returns the messages of the problems of a workflow or composite action.
func problems(t *testing.T, err error) []string {
	t.Helper()
	var errs Errors
	if err != nil && !errors.As(err, &errs) {
		t.Fatalf("err = %v", err)
	}
	var got []string
	for _, e := range errs {
		got = append(got, e.Error())
	}
	return got
}

func TestSetValues(t *testing.T) {
	src := `kind: Workflow
apiVersion: runnel/v1
outputs:
  - { name: O, value: "{{ results.period.output.form }}" }
actions:
  - { id: start, type: core.start }
  - id: period
    type: core.set
    with:
      values:
        - { name: from, type: date, value: "{{ values.until }}" }
        - { name: until, type: date, value: "{{ addDays(values.from, values.until) }}" }
        - { name: "1x", value: x }
        - { name: from, type: money, value: "{{ values.frm }}" }
        - { name: ok, value: "{{ values.from }} {{ values['from'] }} {{ params.P }}" }
  - { id: log, type: core.log, with: { message: "{{ results.period.output.from }} {{ results.period.output.untl }} {{ values.from }}" } }
links:
  - { from: start, to: period }
  - { from: period, to: log, when: "{{ results.period.output.nope == 1 }}" }
`
	_, err := ParseWorkflow("x.workflow.yaml", []byte(src))
	want := []string{
		`x.workflow.yaml:4:23: output "O": results.period.output.form: core.set "period" has no value "form" (did you mean "from"?)`,
		`x.workflow.yaml:11:44: action "period": value "from": values.until is not set yet; only values above it can be used`,
		`x.workflow.yaml:12:45: action "period": value "until": values.until is not set yet; only values above it can be used`,
		`x.workflow.yaml:13:19: action "period": invalid value name "1x" (letters, digits and _, not starting with a digit)`,
		`x.workflow.yaml:14:19: action "period": duplicate value "from"`,
		`x.workflow.yaml:14:31: action "period": value "from": invalid type "money" (expected string, int, decimal, float, bool, date, datetime, json)`,
		`x.workflow.yaml:14:45: action "period": value "from": values.frm is not set (did you mean "from"?)`,
		`x.workflow.yaml:16:49: action "log": expression {{ values.from }}: unknown name values; values is only available in the value of an entry of with.values of core.set`,
		`x.workflow.yaml:16:49: action "log": results.period.output.untl: core.set "period" has no value "untl" (did you mean "until"?)`,
		`x.workflow.yaml:19:36: link #2: results.period.output.nope: core.set "period" has no value "nope"`,
	}
	got := problems(t, err)
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("got:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestSetValuesValid(t *testing.T) {
	src := `kind: Workflow
apiVersion: runnel/v1
parameters:
  - { name: MONTH }
outputs:
  - { name: file, value: "{{ results.period.output.file }}" }
actions:
  - { id: start, type: core.start }
  - id: period
    type: core.set
    with:
      values:
        - { name: from, type: date, value: "{{ parseDate(params.MONTH + '-01', 'yyyy-MM-dd') }}" }
        - { name: file, value: "out/{{ formatDate(values.from, 'yyyy-MM') }}-${MONTH}.xlsx" }
        - { name: days, type: int, value: 30 }
  - id: each
    type: core.set
    forEach: "{{ [1, 2] }}"
    with:
      values:
        - { name: n, type: int, value: "{{ row }}" }
  - { id: log, type: core.log, with: { message: "{{ results.period.output.from }} {{ results[params.MONTH].output.x }} {{ results.other.output.x }} {{ results.each.output.items }}" } }
links:
  - { from: start, to: period }
  - { from: period, to: each }
  - { from: each, to: log }
`
	if _, err := ParseWorkflow("x.workflow.yaml", []byte(src)); err != nil {
		t.Errorf("err = %v", err)
	}
}

func TestSetValuesInComposite(t *testing.T) {
	src := `apiVersion: runnel/v1
kind: Action
label: Period
with:
  month: { type: string }
outputs:
  from: { value: "{{ results.period.output.frm }}" }
actions:
  - { id: start, type: core.start }
  - id: period
    type: core.set
    with:
      values:
        - { name: from, type: date, value: "{{ parseDate(with.month, 'yyyy-MM') }}" }
        - { name: until, value: "{{ values.from }} {{ params.X }}" }
links:
  - { from: start, to: period }
`
	_, err := ParseCompositeAction("period.action.yaml", []byte(src))
	want := []string{
		`period.action.yaml:7:18: output "from": results.period.output.frm: core.set "period" has no value "frm" (did you mean "from"?)`,
		`period.action.yaml:15:33: action "period": value "until": expression {{ params.X }}: unknown name params; a composite action sees only the fields under with:, e.g. {{ with.name }}`,
	}
	got := problems(t, err)
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("got:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// The names of a core.get-state with values are checked where they are read (S166).
func TestStateValueNames(t *testing.T) {
	src := `kind: Workflow
apiVersion: runnel/v1
actions:
  - { id: start, type: core.start }
  - { id: one, type: core.get-state, with: { key: a } }
  - { id: each, type: core.get-state, forEach: "{{ [1] }}", with: { values: [{ name: n, key: "k{{ row }}" }] } }
  - { id: state, type: core.get-state, with: { values: [{ name: since, key: a }, { name: data, key: b, type: json }] } }
  - { id: ok, type: core.log, with: { message: "{{ results.state.output.values.data.x.y }} {{ results.state.output.found.since }} {{ results.one.output.value }} {{ results.each.output.items }}" } }
  - { id: bad, type: core.log, with: { message: "{{ results.state.output.values.sinc }} {{ results.state.output.updated.dta.x }} {{ results.state.output.value }}" } }
links:
  - { from: start, to: one }
  - { from: one, to: each }
  - { from: each, to: state }
  - { from: state, to: ok }
  - { from: ok, to: bad }
`
	_, err := ParseWorkflow("x.workflow.yaml", []byte(src))
	want := []string{
		`x.workflow.yaml:9:49: action "bad": results.state.output.values.sinc: core.get-state "state" has no value "sinc" (did you mean "since"?)`,
		`x.workflow.yaml:9:49: action "bad": results.state.output.updated.dta: core.get-state "state" has no value "dta" (did you mean "data"?)`,
		`x.workflow.yaml:9:49: action "bad": results.state.output.value: core.get-state "state" reads several values; use output.values.<name>`,
	}
	if err == nil || err.Error() != strings.Join(want, "\n") {
		t.Errorf("got:\n%v\nwant:\n%s", err, strings.Join(want, "\n"))
	}
}
