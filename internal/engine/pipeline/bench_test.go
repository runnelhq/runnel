package pipeline

import (
	"context"
	"testing"
)

// BenchmarkRunChain measures the cost per record of a chain of transforms (generate →
// dummy → dummy), without collecting the records.
func BenchmarkRunChain(b *testing.B) {
	p := parse(b, `transforms:
  - { id: gen, type: core.generate-rows, with: { count: 100000, numberField: n } }
  - { id: a, type: core.dummy }
  - { id: z, type: core.dummy }
links:
  - { from: gen, to: a }
  - { from: a, to: z }
`)
	b.ReportAllocs()
	for b.Loop() {
		r, err := Prepare(p, Options{Registry: testRegistry(&collected{})})
		if err != nil {
			b.Fatal(err)
		}
		if res := r.Run(context.Background()); res.Status != Succeeded {
			b.Fatal(res.Err)
		}
	}
}

// BenchmarkRunBranches measures the cost per record of a transform with three links:
// all but one get copies.
func BenchmarkRunBranches(b *testing.B) {
	p := parse(b, `transforms:
  - { id: gen, type: core.generate-rows, with: { count: 100000, numberField: n } }
  - { id: x, type: core.dummy }
  - { id: y, type: core.dummy }
  - { id: z, type: core.dummy }
links:
  - { from: gen, to: x }
  - { from: gen, to: y }
  - { from: gen, to: z }
`)
	b.ReportAllocs()
	for b.Loop() {
		r, err := Prepare(p, Options{Registry: testRegistry(&collected{})})
		if err != nil {
			b.Fatal(err)
		}
		if res := r.Run(context.Background()); res.Status != Succeeded {
			b.Fatal(res.Err)
		}
	}
}

// BenchmarkRunSamples measures the cost per record of the data preview (S44): a chain
// with the samples of each link kept (SampleRows), also with copies of the transforms
// passing records over the same links, and with small batches (one sample check each).
func BenchmarkRunSamples(b *testing.B) {
	for _, bc := range []struct {
		name, copies string
		batch        int
	}{
		{"chain", "", 0},
		{"copies", ", copies: 4", 0},
		{"smallBatches", ", copies: 4", 10},
	} {
		b.Run(bc.name, func(b *testing.B) {
			p := parse(b, `transforms:
  - { id: gen, type: core.generate-rows, with: { count: 100000, numberField: n } }
  - { id: a, type: core.dummy`+bc.copies+` }
  - { id: z, type: core.dummy`+bc.copies+` }
links:
  - { from: gen, to: a }
  - { from: a, to: z }
`)
			b.ReportAllocs()
			for b.Loop() {
				r, err := Prepare(p, Options{Registry: testRegistry(&collected{}), SampleRows: 100, BatchSize: bc.batch})
				if err != nil {
					b.Fatal(err)
				}
				if res := r.Run(context.Background()); res.Status != Succeeded {
					b.Fatal(res.Err)
				}
			}
		})
	}
}

// BenchmarkRunErrorLink measures the cost per record of the error link (generate →
// test.odd, half of the records to the error link), without and with maxErrors (S17d).
func BenchmarkRunErrorLink(b *testing.B) {
	for _, bc := range []struct{ name, settings, check string }{
		{"unlimited", "", ""},
		{"maxErrors", "settings: { maxErrors: 1000000 }\n", ", maxErrors: 1000000"},
	} {
		b.Run(bc.name, func(b *testing.B) {
			p := parse(b, bc.settings+`transforms:
  - { id: gen, type: core.generate-rows, with: { count: 100000, numberField: n } }
  - { id: check, type: test.odd`+bc.check+` }
  - { id: bad, type: core.dummy }
links:
  - { from: gen, to: check }
  - { from: check, to: bad, type: error }
`)
			b.ReportAllocs()
			for b.Loop() {
				r, err := Prepare(p, Options{Registry: testRegistry(&collected{})})
				if err != nil {
					b.Fatal(err)
				}
				if res := r.Run(context.Background()); res.Status != Succeeded {
					b.Fatal(res.Err)
				}
			}
		})
	}
}
