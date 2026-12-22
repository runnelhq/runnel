package textenc

import (
	"bytes"
	"encoding/csv"
	"slices"
	"testing"
)

func TestWriteCSVRow(t *testing.T) {
	for _, c := range []struct {
		row  []string
		want string
	}{
		{[]string{"a", "b c"}, "a;b c\r\n"},
		{[]string{"x\ry", "1"}, "\"x\ry\";1\r\n"},
		{[]string{"x\r"}, "\"x\r\"\r\n"},
		{[]string{"a\nb", "c\r\nd"}, "\"a\r\nb\";\"c\r\nd\"\r\n"},
		{[]string{"a\r\nb\rc\nd", "say \"x\";"}, "\"a\r\nb\rc\r\nd\";\"say \"\"x\"\";\"\r\n"},
		{[]string{"\r\r\n"}, "\"\r\r\n\"\r\n"},
	} {
		var b bytes.Buffer
		cw := csv.NewWriter(&b)
		cw.Comma, cw.UseCRLF = ';', true
		// Rows before and after stay in order.
		for _, row := range [][]string{{"first"}, c.row, {"last"}} {
			if err := WriteCSVRow(&b, cw, row); err != nil {
				t.Fatal(err)
			}
		}
		cw.Flush()
		if want := "first\r\n" + c.want + "last\r\n"; b.String() != want {
			t.Errorf("%q: %q, want %q", c.row, b.String(), want)
		}
	}
	// Without CRLF the package csv keeps every character.
	var b bytes.Buffer
	cw := csv.NewWriter(&b)
	if err := WriteCSVRow(&b, cw, []string{"x\ry"}); err != nil {
		t.Fatal(err)
	}
	cw.Flush()
	if b.String() != "\"x\ry\"\n" {
		t.Errorf("%q", b.String())
	}
}

// What is written is read back: only \r\n becomes \n, as encoding/csv reads it.
func FuzzWriteCSVRow(f *testing.F) {
	f.Add("x\ry", "a\r\nb")
	f.Add("\r", "")
	f.Fuzz(func(t *testing.T, a, c string) {
		var b bytes.Buffer
		cw := csv.NewWriter(&b)
		cw.UseCRLF = true
		if err := WriteCSVRow(&b, cw, []string{a, c, "end"}); err != nil {
			t.Fatal(err)
		}
		cw.Flush()
		got, err := csv.NewReader(&b).ReadAll()
		if err != nil || len(got) != 1 {
			t.Fatalf("%q %q: %q %v", a, c, got, err)
		}
		lf := func(s string) string { return string(bytes.ReplaceAll([]byte(s), []byte("\r\n"), []byte("\n"))) }
		if want := []string{lf(a), lf(c), "end"}; !slices.Equal(got[0], want) {
			t.Errorf("read %q, want %q", got[0], want)
		}
	})
}
