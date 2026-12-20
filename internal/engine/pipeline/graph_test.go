package pipeline

import (
	"reflect"
	"testing"
)

func TestNewGraph(t *testing.T) {
	p := parse(t, `transforms:
  - { id: z, type: core.dummy }
  - { id: a, type: core.generate-rows, with: { count: 1 } }
  - { id: b, type: core.dummy }
  - { id: lookup, type: core.generate-rows, with: { count: 1 } }
links:
  - { from: a, to: b }
  - { from: a, to: b }
  - { from: b, to: z, type: error }
  - { from: lookup, to: z, type: info }
  - { from: a, to: z }
`)
	g := newGraph(p)
	want := &graph{
		index:   map[string]int{"z": 0, "a": 1, "b": 2, "lookup": 3},
		ins:     [][]int{{2, 4}, nil, {0, 1}, nil},
		outs:    [][]int{nil, {0, 1, 4}, {2}, {3}},
		info:    map[int]int{0: 3},
		targets: [][]string{nil, {"b", "z"}, nil, nil},
		order:   []int{1, 3, 2, 0},
	}
	if !reflect.DeepEqual(g, want) {
		t.Errorf("graph:\n got %+v\nwant %+v", g, want)
	}
}
