package pipeline

import (
	"slices"

	"github.com/runnelhq/runnel/internal/model"
)

// graph is the structure of the links of a pipeline by the index of its transforms. It
// is derived once by Prepare and is the same for every run, so that a run only creates
// its channels and counters.
type graph struct {
	index map[string]int // transform id → index
	ins   [][]int        // the incoming data and error links of each transform
	outs  [][]int        // the outgoing links of each transform
	info  map[int]int    // transform → its info link, read apart from its data links (S23b)
	// targets are the ids of the transforms the data links of each transform lead to,
	// in the order of the links, each once (InitContext.Targets).
	targets [][]string
	// order lists the transforms so that each comes after those before it; transforms
	// on a cycle are missing (Pipeline.Validate reports cycles).
	order []int
}

// newGraph derives the structure of the links of a pipeline.
func newGraph(p *model.Pipeline) *graph {
	n := len(p.Transforms)
	g := &graph{index: make(map[string]int, n), ins: make([][]int, n), outs: make([][]int, n),
		info: map[int]int{}, targets: make([][]string, n)}
	for i, t := range p.Transforms {
		g.index[t.ID] = i
	}
	pending := make([]int, n)
	next := make([][]int, n)
	for li, l := range p.Links {
		from, to := g.index[l.From], g.index[l.To]
		g.outs[from] = append(g.outs[from], li)
		if l.Type == model.InfoLink {
			g.info[to] = li
		} else {
			g.ins[to] = append(g.ins[to], li)
		}
		if (l.Type == model.DataLink || l.Type == "") && !slices.Contains(g.targets[from], l.To) {
			g.targets[from] = append(g.targets[from], l.To)
		}
		next[from] = append(next[from], to)
		pending[to]++
	}
	for i := range n {
		if pending[i] == 0 {
			g.order = append(g.order, i)
		}
	}
	for k := 0; k < len(g.order); k++ {
		for _, to := range next[g.order[k]] {
			if pending[to]--; pending[to] == 0 {
				g.order = append(g.order, to)
			}
		}
	}
	return g
}
