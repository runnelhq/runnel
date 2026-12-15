package yamledit

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestSetTestRecords(t *testing.T) {
	src := "kind: Test\napiVersion: runnel/v1\npipeline: p\nexpect:\n  # first\n  a:\n    records:   # old\n      - { x: 1 }\n      # between\n      - { x: 2 }\n    order: any\n  b:\n    records: [{ y: 1 }]\n"
	recs := [][]KeyValue{
		{{Key: "nr", Value: json.Number("1")}, {Key: "name", Value: "Smith, Jr."}, {Key: "text", Value: "123"}, {Key: "none", Value: nil}},
		{{Key: "ok", Value: true}, {Key: "list", Value: []any{json.Number("2.5"), "<a>"}}, {Key: "a key", Value: "null"}},
		{},
	}
	out, err := SetTestRecords("t.test.yaml", []byte(src), "a", recs)
	if err != nil {
		t.Fatal(err)
	}
	want := "kind: Test\napiVersion: runnel/v1\npipeline: p\nexpect:\n  # first\n  a:\n    records:\n" +
		`      - { nr: 1, name: "Smith, Jr.", text: "123", none: null }` + "\n" +
		`      - { ok: true, list: [2.5,"<a>"], a key: "null" }` + "\n" +
		"      - {}\n    order: any\n  b:\n    records: [{ y: 1 }]\n"
	if string(out) != want {
		t.Errorf("got:\n%s\nwant:\n%s", out, want)
	}

	out, err = SetTestRecords("t.test.yaml", []byte(strings.ReplaceAll(src, "\n", "\r\n")), "b", nil)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(string(out), "  b:\r\n    records: []\r\n") || strings.Count(string(out), "\n") != strings.Count(string(out), "\r\n") {
		t.Errorf("CRLF or empty list lost:\n%q", out)
	}
}

func TestSetTestRecordsRefusals(t *testing.T) {
	head := "kind: Test\napiVersion: runnel/v1\npipeline: p\n"
	for _, c := range []struct {
		name, src, id, want string
	}{
		{"no entry", head + "expect:\n  a:\n    records: []\n", "b", `expect has no entry "b"`},
		{"no expect", head, "a", `expect has no entry "a"`},
		{"file", head + "expect:\n  a:\n    file: x.csv\n", "a", `expect of "a" has no records`},
		{"flow", head + "expect:\n  a: { records: [] }\n", "a", "flow style"},
		{"shared line", head + "expect: { a: { records: [] } }\n", "a", "flow style"},
		{"invalid", "a: [\n", "a", ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			_, err := SetTestRecords("t.test.yaml", []byte(c.src), c.id, nil)
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Errorf("error %v, want %q", err, c.want)
			}
		})
	}
}

func TestSetTestOutputs(t *testing.T) {
	src := "kind: Test\nworkflow: w\nexpect:\n  outputs:\n    COUNT: 1 # old\n    MAP:\n      a: 1\n    KEEP: \"{{ value > 0 }}\"\n  ran: [x]\n"
	got, err := SetTestOutputs("t.test.yaml", []byte(src), []KeyValue{
		{Key: "COUNT", Value: json.Number("2")}, {Key: "MAP", Value: map[string]any{"b": "x: y"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	want := "kind: Test\nworkflow: w\nexpect:\n  outputs:\n    COUNT: 2\n    MAP: {\"b\":\"x: y\"}\n    KEEP: \"{{ value > 0 }}\"\n  ran: [x]\n"
	if string(got) != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
	for _, c := range []struct{ src, want string }{
		{"kind: Test\nexpect:\n  outputs: { COUNT: 1 }\n", "flow style"},
		{"kind: Test\nexpect:\n  outputs:\n    OTHER: 1\n", `no entry "COUNT"`},
		{"kind: Test\nexpect:\n  status: success\n", "has no outputs"},
	} {
		if _, err := SetTestOutputs("t.test.yaml", []byte(c.src), []KeyValue{{Key: "COUNT", Value: "2"}}); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%q: error %v, want %q", c.src, err, c.want)
		}
	}
}
