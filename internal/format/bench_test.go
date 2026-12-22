package format

import (
	"testing"
	"time"

	"github.com/runnelhq/runnel/internal/record"
)

// One value per iteration, as csv.input, csv.output and the convert transform do per field.
func BenchmarkCodec(b *testing.B) {
	day := time.Date(2026, 12, 24, 18, 30, 5, 0, time.Local)
	for _, c := range []struct {
		name, pattern string
		typ           record.Type
		text          string // Parse; else Format
		value         any
	}{
		{name: "FormatInt", typ: record.Int, value: int64(1234567)},
		{name: "FormatDateTime", typ: record.DateTime, pattern: "dd.MM.yyyy HH:mm:ss", value: day},
		{name: "ParseDate", typ: record.DateType, pattern: "dd.MM.yyyy", text: "24.12.2026"},
		{name: "ParseDateTime", typ: record.DateTime, pattern: "dd.MM.yyyy HH:mm:ss", text: "24.12.2026 18:30:05"},
	} {
		b.Run(c.name, func(b *testing.B) {
			codec, err := New(c.typ, c.pattern)
			if err != nil {
				b.Fatal(err)
			}
			b.ReportAllocs()
			for b.Loop() {
				if c.text != "" {
					_, err = codec.Parse(c.text)
				} else {
					_, err = codec.Format(c.value)
				}
				if err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
