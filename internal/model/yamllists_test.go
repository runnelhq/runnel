package model

import (
	"strings"
	"testing"
)

// A tag (!) without a list where a list is needed is an error with position, never a
// memory fault inside the YAML library (golang/go#81238, #799).
func TestTaggedValueForList(t *testing.T) {
	const head = "kind: Workflow\napiVersion: runnel/v1\n"
	const actions = "actions:\n  - { id: start, type: core.start }\n"
	for name, c := range map[string]struct{ text, want string }{
		"tag only":        {head + actions + "links: !\n", "w.workflow.yaml:5:8: links: expected a list, got an empty value"},
		"text":            {head + "actions: !!str x\n", "w.workflow.yaml:3:10: actions: expected a list, got a text"},
		"mapping":         {head + "actions: ! { a: b }\n", "w.workflow.yaml:3:10: actions: expected a list, got a mapping"},
		"behind anchor":   {head + actions + "links: &a !!str x\n", "expected a list, got a text"},
		"anchor in tag":   {head + actions + "links: ! &a []\n", "expected a list, got a value"},
		"alias to a tag":  {head + "description: &a !!str x\nactions: *a\n", "expected a list, got a text"},
		"tag before list": {head + "actions: !!seq\n  - { id: start, type: core.start }\n", ""},
	} {
		_, err := ReadWorkflow("w.workflow.yaml", []byte(c.text))
		got := ""
		if err != nil {
			got = err.Error()
		}
		if !strings.Contains(got, c.want) || c.want == "" && got != "" || strings.Contains(got, "internal error") {
			t.Errorf("%s: got %q, want %q", name, got, c.want)
		}
	}
}

// DecodeYAML ignores unknown fields and follows merge keys and aliases, also in circles.
func TestDecodeYAML(t *testing.T) {
	type entry struct {
		ID   string   `yaml:"id"`
		Tags []string `yaml:"tags"`
	}
	type doc struct {
		Actions []entry            `yaml:"actions"`
		By      map[string][]entry `yaml:"by"`
	}
	for text, fails := range map[string]bool{
		"": false, "other: 1\nactions: [{ id: a, tags: [x] }]\n": false,
		"actions: !\n":                                         true,
		"\"actions\": !\n":                                     true,
		"by: { a: ! x }":                                       true,
		"actions: [{ id: a, tags: ! x }]":                      true,
		"base: &b { tags: ! x }\nactions: [{ <<: *b }]":        true,
		"base: &b { tags: ! x }\nactions: [{ <<: [*b] }]":      true,
		"base: &b { tags: [x] }\nactions: [{ <<: *b, id: a }]": false,
		"actions: &a [*a]":                                     true,
		"a: [":                                                 true,
	} {
		var d doc
		if err := DecodeYAML([]byte(text), &d); (err != nil) != fails {
			t.Errorf("%q: error %v, want error: %v", text, err, fails)
		} else if err != nil && strings.Contains(err.Error(), "cannot be read") {
			t.Errorf("%q: the library panicked", text)
		}
	}
}
