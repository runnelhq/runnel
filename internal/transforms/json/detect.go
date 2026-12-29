package json

import (
	"context"

	"github.com/runnelhq/runnel/internal/jsonrecord"
	"github.com/runnelhq/runnel/internal/transform"
)

// detectFields proposes the fields of json.input from its first records (S46): the keys
// of the objects in the order they appear, with the type of their values.
func detectFields(ctx context.Context, with map[string]any, limit int) (*transform.Detection, error) {
	n, err := newInput(with)
	if err != nil {
		return nil, err
	}
	t := n.(*input)
	d := &transform.Detection{Source: []transform.Fact{{Name: "File", Value: t.Path}, {Name: "Format", Value: t.mode()}}}
	if t.Records != "" {
		d.Source = append(d.Source, transform.Fact{Name: "Records", Value: t.Records})
	}
	var det jsonrecord.Detector
	complete := true
	err = t.read(ctx, func(it item) (bool, error) {
		if d.Rows == limit {
			complete = false
			return false, nil
		}
		if it.err != nil {
			return false, it.err
		}
		d.Rows++
		det.Add(it.r, it.line)
		return true, nil
	})
	if err != nil {
		return nil, err
	}
	d.Complete = complete
	d.Fields = det.Fields()
	if err := transform.MergeFields(d, with["fields"]); err != nil {
		return nil, err
	}
	return d, nil
}
