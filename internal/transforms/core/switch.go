package core

import (
	"context"
	"fmt"
	"log/slog"
	"slices"
	"strings"

	"github.com/runnelhq/runnel/internal/action"
	"github.com/runnelhq/runnel/internal/model"
	"github.com/runnelhq/runnel/internal/record"
	"github.com/runnelhq/runnel/internal/transform"
)

// core.switch passes each record to one of its outgoing links: the first case whose
// condition is true decides, else the transform of else (as in core.filter; until R5b:
// default).
var switchDefinition = transform.Definition{
	Parallel:     true,
	Type:         "core.switch",
	Category:     transform.CategoryFlow,
	Reach:        action.Inside,
	Label:        "Switch",
	Description:  "Passes each record to the link of the first case whose condition is true",
	Example:      "cases:\n  - { when: \"{{ record.umsatz >= 10000 }}\", to: key-accounts }\n  - { when: \"{{ record.umsatz > 0 }}\", to: standard }\nelse: others\n",
	Config:       switchRecords{},
	New:          newSwitch,
	RecordErrors: true,
	Reference: action.Reference{
		Records: "Passes each record to the transform of the first case whose condition is true, else to the transform of else; without else, the others are dropped and counted in the log.",
		Errors:  "A record whose condition cannot be evaluated goes to the error link; without one, the pipeline stops.",
	},
}

type switchRecords struct {
	Cases []switchCase `json:"cases" doc:"Conditions in order; the first one that is true decides" schema:"required"`
	Else  string       `json:"else" doc:"Transform for records that match no case; empty: they are dropped" schema:"format=runnel-target,example=others"`

	conds []*transform.Expression
}

type switchCase struct {
	When string `json:"when" doc:"Condition, e.g. {{ record.country == 'DE' }}; a comparison with an empty value is false" schema:"required,format=runnel-text,example={{ record.amount > 0 }},expressions"`
	To   string `json:"to" doc:"Id of the transform the record goes to; a data link must lead there" schema:"required,format=runnel-target,example=germany"`
}

func newSwitch(with map[string]any) (transform.Transform, error) {
	t := &switchRecords{}
	if err := transform.DecodeConfig(with, t); err != nil {
		return nil, err
	}
	if len(t.Cases) == 0 {
		return nil, fmt.Errorf("cases: list at least one case")
	}
	for i, c := range t.Cases {
		cond, err := transform.CompileExpression(c.When)
		if err != nil {
			return nil, fmt.Errorf("cases[%d].when: %w", i, err)
		}
		t.conds = append(t.conds, cond)
	}
	return t, nil
}

// Init checks the conditions and the targets: every "to" and else must be reached
// by a data link, and a data link no case leads to gets a warning. The records stay as
// they are.
func (t *switchRecords) Init(ic *transform.InitContext) (record.Schema, error) {
	used := map[string]bool{}
	check := func(target, path string) {
		used[target] = true
		if !slices.Contains(ic.Targets, target) {
			known := "none"
			if len(ic.Targets) > 0 {
				known = strings.Join(ic.Targets, ", ")
			}
			ic.Error(path, fmt.Sprintf("no data link leads to %q%s (links to: %s)", target, model.Suggest(target, ic.Targets), known))
		}
	}
	for i, c := range t.Cases {
		for _, f := range t.conds[i].Fields() {
			ic.Use(f, fmt.Sprintf("cases[%d].when", i))
		}
		check(c.To, fmt.Sprintf("cases[%d].to", i))
	}
	if t.Else != "" {
		check(t.Else, "else")
	}
	for _, target := range ic.Targets {
		if !used[target] {
			ic.Warn("", fmt.Sprintf("the link to %q gets no records: no case and not else leads there", target))
		}
	}
	return ic.In, nil
}

func (t *switchRecords) Process(ctx context.Context, in <-chan transform.Batch, out *transform.Output) error {
	n := switchCounts{cases: make([]int64, len(t.Cases))}
	for b := range in {
		for _, r := range b {
			if err := t.route(ctx, out, r, &n); err != nil {
				return err
			}
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	out.Logf(slog.LevelInfo, "%s", t.summary(&n))
	return nil
}

// switchCounts are the records of a run per case, else, dropped and failed.
type switchCounts struct {
	cases                           []int64
	read, defaults, dropped, failed int64
}

// route sends one record to the target of the first case that holds, else to else.
func (t *switchRecords) route(ctx context.Context, out *transform.Output, r record.Record, n *switchCounts) error {
	n.read++
	for i, cond := range t.conds {
		ok, err := cond.Bool(ctx, out, r)
		if err != nil {
			n.failed++
			return out.Fail(r, "", fmt.Errorf("record %d: case %d: %w", n.read, i+1, err))
		}
		if ok {
			n.cases[i]++
			return out.EmitTo(t.Cases[i].To, r)
		}
	}
	if t.Else == "" {
		n.dropped++
		return nil
	}
	n.defaults++
	return out.EmitTo(t.Else, r)
}

// summary is the log per target, e.g. "germany 3, eu 2, others 1, dropped 0".
func (t *switchRecords) summary(n *switchCounts) string {
	perTarget := map[string]int64{}
	var order []string
	add := func(target string, count int64) {
		if _, ok := perTarget[target]; !ok {
			order = append(order, target)
		}
		perTarget[target] += count
	}
	for i, c := range t.Cases {
		add(c.To, n.cases[i])
	}
	if t.Else != "" {
		add(t.Else, n.defaults)
	}
	parts := make([]string, 0, len(order)+2)
	for _, target := range order {
		parts = append(parts, fmt.Sprintf("%s %d", target, perTarget[target]))
	}
	if t.Else == "" {
		parts = append(parts, fmt.Sprintf("dropped %d", n.dropped))
	}
	if n.failed > 0 {
		parts = append(parts, fmt.Sprintf("errors %d", n.failed))
	}
	return strings.Join(parts, ", ")
}
