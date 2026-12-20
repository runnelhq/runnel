package pipeline

import (
	"fmt"
	"slices"
	"strings"

	"github.com/runnelhq/runnel/internal/model"
	"github.com/runnelhq/runnel/internal/transform"
)

// checkInfoLinks checks the info links of a pipeline (S23b): they lead to transforms that
// take lookup data, one each, and every such transform has one. The lookup data must not
// come from a transform that also feeds the data links of the same transform, directly or
// further back: the transform reads the info link to the end first, so the records on its
// data links would wait for it and the transform before both would stop (deadlock).
func checkInfoLinks(p *model.Pipeline, reg *transform.Registry) model.Errors {
	infoOf, errs := infoTargets(p, reg)
	for i, t := range p.Transforms {
		d, ok := reg.Lookup(t.Type)
		if !ok || !d.InfoInput {
			continue
		}
		li, has := infoOf[t.ID]
		if !has {
			errs = append(errs, p.ErrorAt(fmt.Sprintf("$.transforms[%d]", i), "transform %q: %s needs an info link with the lookup data", t.ID, t.Type))
			continue
		}
		errs = append(errs, sharedSources(p, t.ID, li)...)
	}
	return errs
}

// infoTargets returns the first info link of each transform it leads to and the problems
// of info links to transforms that take none or already have one.
func infoTargets(p *model.Pipeline, reg *transform.Registry) (map[string]int, model.Errors) {
	var errs model.Errors
	def := func(id string) (transform.Definition, bool) {
		for _, t := range p.Transforms {
			if t.ID == id {
				return reg.Lookup(t.Type)
			}
		}
		return transform.Definition{}, false
	}
	infoOf := map[string]int{} // target → index of its first info link
	for i, l := range p.Links {
		if l.Type != model.InfoLink {
			continue
		}
		path := fmt.Sprintf("$.links[%d]", i)
		d, ok := def(l.To)
		switch {
		case !ok:
			continue // unknown type, reported elsewhere
		case !d.InfoInput:
			errs = append(errs, p.ErrorAt(path+".type", "link #%d (%s → %s): %s takes no info link; %s", i+1, l.From, l.To, d.Type, infoTakers(p, reg)))
			continue
		}
		if first, dup := infoOf[l.To]; dup {
			errs = append(errs, p.ErrorAt(path+".type", "link #%d (%s → %s): %s takes one info link; link #%d already brings its lookup data", i+1, l.From, l.To, l.To, first+1))
			continue
		}
		infoOf[l.To] = i
	}
	return infoOf, errs
}

// infoTakers names the types of the pipeline that take an info link, for messages.
func infoTakers(p *model.Pipeline, reg *transform.Registry) string {
	var takers []string
	for _, t := range p.Transforms {
		if d, ok := reg.Lookup(t.Type); ok && d.InfoInput {
			takers = append(takers, t.Type)
		}
	}
	if len(takers) == 0 {
		return "only transforms for lookups do, e.g. core.stream-lookup"
	}
	slices.Sort(takers)
	return "only lookups do (" + strings.Join(slices.Compact(takers), ", ") + ")"
}

// sharedSources reports the data links of transform id whose records come from a
// transform that also feeds its info link li.
func sharedSources(p *model.Pipeline, id string, li int) model.Errors {
	var errs model.Errors
	info := before(p, p.Links[li].From)
	for k, l := range p.Links {
		if l.To != id || k == li {
			continue
		}
		for _, x := range p.Transforms { // in file order, for a stable message
			if info[x.ID] && before(p, l.From)[x.ID] {
				errs = append(errs, p.ErrorAt(fmt.Sprintf("$.links[%d]", li),
					"link #%d (%s → %s): the lookup data and the records of link #%d both come from %q; %s reads the lookup data completely first, so they must come from separate transforms",
					li+1, p.Links[li].From, id, k+1, x.ID, id))
				break
			}
		}
	}
	return errs
}

// before returns a transform and all transforms before it (over all links), to find
// shared sources.
func before(p *model.Pipeline, id string) map[string]bool {
	seen := map[string]bool{id: true}
	for changed := true; changed; {
		changed = false
		for _, l := range p.Links {
			if seen[l.To] && !seen[l.From] {
				seen[l.From], changed = true, true
			}
		}
	}
	return seen
}

// checkNamedInputs checks the inputs of transforms that read them in step (NamedInputs,
// S23c, e.g. core.merge-join): two inputs must not come from the same transform, directly
// or further back. The transform may read one input for a long time while the other waits;
// the transform before both would stop at a full buffer (deadlock).
func checkNamedInputs(p *model.Pipeline, reg *transform.Registry) model.Errors {
	var errs model.Errors
	for _, t := range p.Transforms {
		d, ok := reg.Lookup(t.Type)
		if !ok || !d.NamedInputs {
			continue
		}
		var in []int
		for i, l := range p.Links {
			if l.To == t.ID && l.Type != model.InfoLink {
				in = append(in, i)
			}
		}
	pairs:
		for a := range in {
			for b := a + 1; b < len(in); b++ {
				la, lb := p.Links[in[a]], p.Links[in[b]]
				first, second := before(p, la.From), before(p, lb.From)
				for _, x := range p.Transforms {
					if first[x.ID] && second[x.ID] {
						errs = append(errs, p.ErrorAt(fmt.Sprintf("$.links[%d]", in[b]),
							"link #%d (%s → %s): its records and those of link #%d both come from %q; %s reads its inputs in step, so they must come from separate transforms",
							in[b]+1, lb.From, t.ID, in[a]+1, x.ID, t.ID))
						continue pairs
					}
				}
			}
		}
	}
	return errs
}
