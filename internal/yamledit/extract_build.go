package yamledit

import (
	"fmt"
	"slices"
	"strings"

	"github.com/runnelhq/runnel/internal/model"
)

// Reasons against moving a selection and the two files written from it (E45).

// reasons returns why the selection cannot be moved, in the order of the file.
func (e *extraction) reasons() []Reason {
	var out []Reason
	for i, a := range e.w.Actions {
		switch {
		case e.sel[a.ID] && a.Type == "core.start":
			out = append(out, Reason{Text: fmt.Sprintf("%s is the start of the workflow", a.ID), Hint: "Leave it out of the selection."})
		case e.sel[a.ID] && (i >= len(e.steps) || e.steps[i][0] == 0):
			out = append(out, Reason{Text: fmt.Sprintf("%s shares a line with other actions", a.ID), Hint: "Change it in the YAML file first."})
		case a.ID == e.x.Step:
			out = append(out, Reason{Text: fmt.Sprintf("an action %q already exists", a.ID), Hint: "Choose another id for the new step."})
		}
	}
	if gap := e.gap(); len(gap) > 0 {
		out = append(out, Reason{Text: fmt.Sprintf("%s lies between the selected actions but is not selected", strings.Join(gap, ", ")),
			Hint: "A selection must be one connected piece: select it too.", Select: gap})
	}
	out = append(out, e.typeReasons()...)
	return append(out, e.linkReasons()...)
}

// gap returns the actions outside the selection on a way from the selection back into it.
func (e *extraction) gap() []string {
	next, prev := map[string][]string{}, map[string][]string{}
	for _, l := range e.w.Links {
		if !l.Loop {
			next[l.From] = append(next[l.From], l.To)
			prev[l.To] = append(prev[l.To], l.From)
		}
	}
	after, before := e.reach(next), e.reach(prev)
	var out []string
	for _, a := range e.w.Actions {
		if after[a.ID] && before[a.ID] {
			out = append(out, a.ID)
		}
	}
	return out
}

// reach returns the actions outside the selection reached from it over edges, without
// passing through it.
func (e *extraction) reach(edges map[string][]string) map[string]bool {
	seen := map[string]bool{}
	var todo []string
	for id := range e.sel {
		todo = append(todo, edges[id]...)
	}
	for len(todo) > 0 {
		id := todo[len(todo)-1]
		todo = todo[:len(todo)-1]
		if e.sel[id] || seen[id] {
			continue
		}
		seen[id] = true
		todo = append(todo, edges[id]...)
	}
	return seen
}

// linkReasons checks the links across the border of the selection.
func (e *extraction) linkReasons() []Reason {
	var out []Reason
	var exits, entries []string
	for _, l := range e.w.Links {
		in, leaves := !e.sel[l.From] && e.sel[l.To], e.sel[l.From] && !e.sel[l.To]
		if (in || leaves) && l.Loop {
			out = append(out, Reason{Text: fmt.Sprintf("the loop from %s to %s crosses the border of the selection", l.From, l.To),
				Hint: "Select both actions or neither."})
		}
		if leaves && !slices.Contains(exits, l.From) {
			exits = append(exits, l.From)
		}
		if in && !slices.Contains(entries, l.To) {
			entries = append(entries, l.To)
		}
	}
	if len(exits) > 1 {
		out = append(out, Reason{Text: fmt.Sprintf("links leave the selection from %s", strings.Join(exits, " and ")),
			Hint: "Only one action of a building block can lead on; select the actions after them too, or fewer."})
	}
	if len(entries) > 1 {
		for _, a := range e.w.Actions {
			if slices.Contains(entries, a.ID) && a.Join != "" && a.Join != model.JoinAll {
				out = append(out, Reason{Text: fmt.Sprintf("%s waits for its links with join: %s", a.ID, a.Join),
					Hint: "With more than one action that links lead into, only the default join is kept."})
			}
		}
	}
	return out
}

// actionText writes the composite action from the moved lines.
func (e *extraction) actionText(steps, links []string) string {
	out := []string{"# Moved from " + e.name, "apiVersion: runnel/v1", "kind: Action", "label: " + yamlScalar(e.x.Label)}
	if e.x.Description != "" {
		out = append(out, "description: "+yamlScalar(e.x.Description))
	}
	if len(e.fields.order) > 0 {
		out = append(out, "with:")
		for _, v := range e.fields.order {
			out = append(out, "  "+v.Name+":", "    type: "+cmpOr(v.Type, "string"), "    required: true")
			if v.Secret {
				out = append(out, "    format: secret")
			}
		}
	}
	if len(e.outputs.order) > 0 {
		out = append(out, "outputs:")
		for _, v := range e.outputs.order {
			out = append(out, "  "+v.Name+":")
			if v.Type != "" {
				out = append(out, "    type: "+v.Type)
			}
			out = append(out, "    value: "+yamlScalar(v.Value))
		}
	}
	start := "start"
	if e.sel[start] {
		start = freeID(start, e.sel)
	}
	out = append(out, "actions:", "  - id: "+start, "    type: core.start")
	out = append(append(out, steps...), "links:")
	for _, id := range e.entries() {
		out = append(out, fmt.Sprintf("  - { from: %s, to: %s }", start, id))
	}
	out = append(out, links...)
	return strings.Join(append(append(out, e.innerLayout(start)...), e.innerNotes()...), "\n") + "\n"
}

func cmpOr(s, def string) string {
	if s == "" {
		return def
	}
	return s
}

// entries are the selected actions without a link from another selected action.
func (e *extraction) entries() []string {
	var out []string
	for _, a := range e.w.Actions {
		if e.sel[a.ID] && !slices.ContainsFunc(e.w.Links, func(l model.Link) bool { return l.To == a.ID && e.sel[l.From] && !l.Loop }) {
			out = append(out, a.ID)
		}
	}
	return out
}

// corner returns the top-left position of the selected actions on the canvas.
func (e *extraction) corner() (model.Point, bool) {
	var p model.Point
	found := false
	for id := range e.sel {
		if q, ok := e.w.Layout[id]; ok {
			if !found || q.X < p.X {
				p.X = q.X
			}
			if !found || q.Y < p.Y {
				p.Y = q.Y
			}
			found = true
		}
	}
	return p, found
}

// innerLayout keeps the positions of the moved actions, shifted to the right of start.
func (e *extraction) innerLayout(start string) []string {
	c, ok := e.corner()
	if !ok {
		return nil
	}
	out := []string{"layout:", fmt.Sprintf("  %s: { x: 40, y: 120 }", start)}
	for _, a := range e.w.Actions {
		if p, ok := e.w.Layout[a.ID]; ok && e.sel[a.ID] {
			out = append(out, fmt.Sprintf("  %s: { x: %s, y: %s }", a.ID, coord(p.X-c.X+280), coord(p.Y-c.Y+120)))
		}
	}
	return out
}

// noteIndexes are the selected notes in the order of the file.
func (e *extraction) noteIndexes() []int {
	return slices.Compact(slices.Sorted(slices.Values(e.x.Notes)))
}

// innerNotes writes the notes that move, shifted like the actions.
func (e *extraction) innerNotes() []string {
	c, ok := e.corner()
	if !ok {
		c = model.Point{X: 280, Y: 120}
	}
	var items [][]string
	for _, i := range e.noteIndexes() {
		n := e.w.Notes[i]
		n.X, n.Y = n.X-c.X+280, n.Y-c.Y+120
		if lines, err := noteLines(noteMap(n)); err == nil {
			items = append(items, lines)
		}
	}
	if len(items) == 0 {
		return nil
	}
	return append([]string{"notes:"}, itemLines("  ", items)...)
}

// workflowText rewrites the references to the selection and replaces it by the new step.
func (e *extraction) workflowText() (string, []ExtractLink, int, error) {
	step := e.x.Step
	lines := slices.Clone(e.lines)
	refs := 0
	for i, l := range lines {
		if e.owner(i+1) != "" && !isComment(l) {
			var n int
			lines[i], n = e.outward(l, step)
			refs += n
		}
	}
	for i, a := range slices.Backward(e.w.Actions) {
		if e.sel[a.ID] {
			lines = slices.Delete(lines, e.leading(i)-1, e.steps[i][0]-1)
		}
	}
	links := e.newLinks()
	g := &graphEdit{Delete: e.x.IDs, Insert: []rawStep{{ID: step, Type: "project." + e.x.Name, Lines: e.stepLines()}}}
	for _, l := range links {
		g.AddLinks = append(g.AddLinks, workflowLinkItem(model.Link{From: l.From, To: l.To, When: l.When}))
	}
	for _, i := range e.noteIndexes() {
		g.Notes = append(g.Notes, NoteEdit{Op: "delete", Index: i})
	}
	if p, ok := e.corner(); ok {
		g.Move = map[string]model.Point{step: p}
	}
	out, err := editText(e.name, []byte(strings.Join(lines, "\n")), func(text []byte) (*graphDoc, *graphEdit, error) {
		d, _, err := workflowDoc(e.name, text)
		if d == nil {
			return nil, nil, err
		}
		return d, g, nil
	})
	if err != nil {
		return "", nil, 0, fmt.Errorf("cannot change %s: %w", e.name, err)
	}
	if _, err := model.ReadWorkflow(e.name, []byte(strings.ReplaceAll(string(out), "\r\n", "\n"))); err != nil {
		return "", nil, 0, fmt.Errorf("the changed workflow would not be valid: %w", err)
	}
	return string(out), links, refs, nil
}

// stepLines writes the new step: its id, type, the join of its only entry and the
// values it passes.
func (e *extraction) stepLines() []string {
	out := []string{"id: " + e.x.Step, "type: project." + e.x.Name}
	if en := e.entries(); len(en) == 1 {
		for _, a := range e.w.Actions {
			if a.ID == en[0] && a.Join != "" {
				out = append(out, "join: "+string(a.Join))
			}
		}
	}
	if len(e.fields.order) > 0 {
		out = append(out, "with:")
		for _, v := range e.fields.order {
			out = append(out, "  "+v.Name+": "+yamlScalar(v.Value))
		}
	}
	return out
}

// newLinks are the links into and out of the selection, now to and from the new step;
// equal ones are merged.
func (e *extraction) newLinks() []ExtractLink {
	var out []ExtractLink
	for _, l := range e.w.Links {
		var n ExtractLink
		switch {
		case !e.sel[l.From] && e.sel[l.To]:
			n = ExtractLink{From: l.From, To: e.x.Step, When: l.When}
		case e.sel[l.From] && !e.sel[l.To]:
			when, _ := e.outward(l.When, e.x.Step)
			n = ExtractLink{From: e.x.Step, To: l.To, When: when}
		default:
			continue
		}
		if n.When == "success" {
			n.When = ""
		}
		was := l.From + " → " + l.To
		if i := slices.IndexFunc(out, func(o ExtractLink) bool { return o.From == n.From && o.To == n.To && o.When == n.When }); i >= 0 {
			out[i].Was = append(out[i].Was, was)
			continue
		}
		n.Was = []string{was}
		out = append(out, n)
	}
	return out
}
