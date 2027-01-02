package model

import (
	"fmt"
	"maps"
	"slices"
	"strings"
)

// Validate checks the pipeline as a graph: at least one transform, unique ids, links
// between existing transforms, no cycles (records only flow forward) and transforms
// that are not connected to the others. It returns errors and warnings, sorted by
// position. It expects a pipeline returned by ParsePipeline or LoadPipeline.
func (p *Pipeline) Validate() Errors {
	c := &pipelineCheck{p: p, index: map[string]int{}, succ: map[string][]int{}, connected: map[string]bool{}}
	c.transforms()
	c.links()
	c.cycles()
	c.unconnected()
	for _, k := range slices.Sorted(maps.Keys(p.Layout)) {
		if _, ok := c.index[k]; !ok {
			c.warnf(keyPath("$.layout", k), "layout entry for unknown transform %q", k)
		}
	}
	c.diags.Sort()
	return c.diags
}

// pipelineCheck is a check of a pipeline as a graph.
type pipelineCheck struct {
	p         *Pipeline
	diags     Errors
	ids       []string         // of the transforms in the order of the file, each once
	index     map[string]int   // of the transforms by their id
	succ      map[string][]int // links that go on from a transform
	connected map[string]bool  // transforms with a link
}

func (c *pipelineCheck) errorf(path, format string, args ...any) {
	c.diags = append(c.diags, c.p.src.errorf(path, format, args...))
}

func (c *pipelineCheck) warnf(path, format string, args ...any) {
	c.diags = append(c.diags, c.p.src.warnf(path, format, args...))
}

func (c *pipelineCheck) label(i int) string {
	return fmt.Sprintf("link #%d (%s → %s)", i+1, c.p.Links[i].From, c.p.Links[i].To)
}

// transforms checks that there are transforms, with unique ids.
func (c *pipelineCheck) transforms() {
	if len(c.p.Transforms) == 0 {
		c.errorf("$", `pipeline has no transforms (add them under "transforms:")`)
	}
	for i, t := range c.p.Transforms {
		if first, dup := c.index[t.ID]; dup {
			c.errorf(fmt.Sprintf("$.transforms[%d].id", i), "duplicate transform id %q (first defined at line %d)",
				t.ID, c.p.src.pos(fmt.Sprintf("$.transforms[%d]", first)).Line)
			continue
		}
		c.index[t.ID] = i
		c.ids = append(c.ids, t.ID)
	}
}

// links checks the links: references, links to itself, duplicates.
func (c *pipelineCheck) links() {
	seen := map[[2]string]int{}
	for i, l := range c.p.Links {
		path := fmt.Sprintf("$.links[%d]", i)
		_, fromOK := c.index[l.From]
		_, toOK := c.index[l.To]
		if !fromOK && l.From != "" {
			c.errorf(path+".from", "%s: unknown transform %q%s", c.label(i), l.From, Suggest(l.From, c.ids))
		}
		if !toOK && l.To != "" {
			c.errorf(path+".to", "%s: unknown transform %q%s", c.label(i), l.To, Suggest(l.To, c.ids))
		}
		if !fromOK || !toOK {
			continue
		}
		c.connected[l.From], c.connected[l.To] = true, true
		if l.From == l.To {
			c.errorf(path, "%s: a transform cannot pass records to itself", c.label(i))
			continue
		}
		k := [2]string{l.From, l.To}
		if first, dup := seen[k]; dup {
			c.warnf(path, "%s: same link as link #%d", c.label(i), first+1)
			continue
		}
		seen[k] = i
		c.succ[l.From] = append(c.succ[l.From], i)
	}
}

// cycles checks that records flow only forward (KONZEPT, chapter 2.3).
func (c *pipelineCheck) cycles() {
	const (
		unvisited = iota
		inProgress
		done
	)
	state := map[string]int{}
	var stack []string
	var visit func(id string)
	visit = func(id string) {
		state[id] = inProgress
		stack = append(stack, id)
		for _, li := range c.succ[id] {
			to := c.p.Links[li].To
			switch state[to] {
			case unvisited:
				visit(to)
			case inProgress:
				cycle := append(slices.Clone(stack[slices.Index(stack, to):]), to)
				c.errorf(fmt.Sprintf("$.links[%d]", li), "%s closes a cycle (%s); records in a pipeline can only flow forward",
					c.label(li), strings.Join(cycle, " → "))
			}
		}
		stack = stack[:len(stack)-1]
		state[id] = done
	}
	for _, id := range c.ids {
		if state[id] == unvisited {
			visit(id)
		}
	}
}

// unconnected warns of transforms without any link: they do not take part in the flow of
// the others.
func (c *pipelineCheck) unconnected() {
	if len(c.ids) < 2 {
		return
	}
	for _, id := range c.ids {
		if !c.connected[id] {
			c.warnf(fmt.Sprintf("$.transforms[%d].id", c.index[id]), "transform %q is not connected to any other transform", id)
		}
	}
}
