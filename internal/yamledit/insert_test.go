package yamledit

import (
	"strings"
	"testing"
	"unicode/utf16"
)

func TestInsertField(t *testing.T) {
	// want holds the text with the selected part between « and ».
	for _, c := range []struct {
		name, text string
		field      NewField
		want       string
	}{
		{"top level, at the end", "kind: Trigger\nenabled: false\n", NewField{Key: "description", Text: `""`}, "kind: Trigger\nenabled: false\ndescription: \"«»\"\n"},
		{"without a line end", "kind: Trigger", NewField{Key: "type", Text: "cron"}, "kind: Trigger\ntype: «cron»\n"},
		{"empty file", "", NewField{Key: "kind", Text: "Trigger"}, "kind: «Trigger»\n"},
		{"only comments", "# mine\n", NewField{Key: "kind", Text: "Trigger"}, "# mine\nkind: «Trigger»\n"},
		{"last in its block", "with:\n  a: 1 # one\n\nenabled: true\n", NewField{Parent: "with", Key: "b", Text: "2"}, "with:\n  a: 1 # one\n  b: «2»\n\nenabled: true\n"},
		{"indentation of the block", "with:\n    a: 1\n", NewField{Parent: "with", Key: "b", Text: "2"}, "with:\n    a: 1\n    b: «2»\n"},
		{"after a text of several lines", "with:\n  a: |\n    x\n\n    y\nz: 1\n", NewField{Parent: "with", Key: "b", Text: "2"}, "with:\n  a: |\n    x\n\n    y\n  b: «2»\nz: 1\n"},
		{"empty parent", "with: # none yet\nz: 1\n", NewField{Parent: "with", Key: "b", Text: "2"}, "with: # none yet\n  b: «2»\nz: 1\n"},
		{"missing parent, CRLF", "kind: Environment\r\n", NewField{Parent: "variables", Key: "BASE", Block: "map"}, "kind: Environment\r\nvariables:\r\n  BASE:\r\n    «»\r\n"},
		{"list", "kind: Test\n", NewField{Key: "params", Block: "list"}, "kind: Test\nparams:\n  - «»\n"},
		{"missing parents", "with:\n  path: /a\nz: 1\n", NewField{Parent: "with.auth.hmac", Key: "header", Text: "X"}, "with:\n  path: /a\n  auth:\n    hmac:\n      header: «X»\nz: 1\n"},
		{"deeper block", "with:\n  auth:\n    hmac:\n      secret: x\n  path: /a\n", NewField{Parent: "with.auth.hmac", Key: "header", Text: "X"}, "with:\n  auth:\n    hmac:\n      secret: x\n      header: «X»\n  path: /a\n"},
		{"one line", "with: { a: 1 }\nx: 1\n", NewField{Parent: "with", Key: "b", Text: "2"}, "with: { a: 1, b: «2» }\nx: 1\n"},
		{"one line, empty", "with: {}  # none yet\n", NewField{Parent: "with", Key: "b", Text: "2"}, "with: { b: «2» }  # none yet\n"},
		{"one line, comma at the end", "with:\n  auth: { type: basic, }\n", NewField{Parent: "with.auth", Key: "b", Text: `""`}, "with:\n  auth: { type: basic, b: \"«»\" }\n"},
		{"one line, map", "with: { a: { c: 1 } }\n", NewField{Parent: "with", Key: "b", Block: "map"}, "with: { a: { c: 1 }, b: {«»} }\n"},
		{"one line, inner map", "with: { a: { c: 1 }, d: \"}\" }\n", NewField{Parent: "with.a", Key: "b", Text: "2"}, "with: { a: { c: 1, b: «2» }, d: \"}\" }\n"},
		{"one line, missing parents", "with: { a: 1 }\n", NewField{Parent: "with.auth.hmac", Key: "b", Text: "2"}, "with: { a: 1, auth: { hmac: { b: «2» } } }\n"},
		{"one line, other characters", "with: { a: ä😀 }\n", NewField{Parent: "with", Key: "b", Text: "2"}, "with: { a: ä😀, b: «2» }\n"},
		{"already there", "with:\n  a: 1\n  b: 2\n", NewField{Parent: "with", Key: "a", Text: "5"}, "with:\n  a: 1«»\n  b: 2\n"},
		{"already there in one line", "with: { a: 1 }\n", NewField{Parent: "with", Key: "a", Text: "5"}, "with: { a: 1 }«»\n"},
	} {
		t.Run(c.name, func(t *testing.T) {
			r, err := InsertField("a.trigger.yaml", []byte(c.text), c.field)
			if err != nil {
				t.Fatal(err)
			}
			lines := strings.SplitAfter(r.Content, "\n")
			line := utf16.Encode([]rune(lines[r.Line-1]))
			lines[r.Line-1] = string(utf16.Decode(line[:r.From])) + "«" + string(utf16.Decode(line[r.From:r.To])) + "»" + string(utf16.Decode(line[r.To:]))
			if got := strings.Join(lines, ""); got != c.want {
				t.Errorf("got\n%s\nwant\n%s", got, c.want)
			}
		})
	}
}

func TestInsertFieldRefused(t *testing.T) {
	for _, c := range []struct {
		text  string
		field NewField
		want  string
	}{
		{"kind: [\n", NewField{Key: "a"}, "a.trigger.yaml:1"},
		{"- a\n", NewField{Key: "a"}, "the file has no fields"},
		{"with: text\n", NewField{Parent: "with", Key: "a"}, `"with" has a value`},
		{"with: [a]\n", NewField{Parent: "with", Key: "a"}, `"with" has a value`},
		{"with: {\n  a: 1\n}\n", NewField{Parent: "with", Key: "b"}, "over several lines"},
		{"kind: Trigger\n", NewField{Key: "a b"}, "invalid name"},
		{"kind: Trigger\n", NewField{Parent: "with..x", Key: "a"}, "invalid name"},
		{"kind: Trigger\n", NewField{Parent: strings.Repeat("a.", 8) + "a", Key: "a"}, "too deep"},
		{"kind: Trigger\n", NewField{Key: "a", Text: "1\nb: 2"}, "on one line"},
		{"kind: Trigger\n", NewField{Key: "a", Text: "["}, "could not be applied"},
		{"kind: Trigger\n", NewField{Key: "a", Block: "set"}, "expected map or list"},
		{"kind: Trigger\rx: 1\n", NewField{Key: "a"}, "carriage return"},
	} {
		if _, err := InsertField("a.trigger.yaml", []byte(c.text), c.field); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%q %+v: %v, want %q", c.text, c.field, err, c.want)
		}
	}
}
