package model

import (
	"errors"
	"fmt"
	"strings"
)

// References between building blocks by name (ADR 0032, section 3): core.run-workflow,
// core.run-pipeline, workflow: and pipeline: of a trigger and settings.onError name a
// workflow or pipeline by its name (the file name without the ending), never by a path.
// Workflows and pipelines are separate namespaces.

// IsDynamic reports whether a value holds ${…} or {{ … }}: a value only known at run
// time, e.g. a name only known when the action runs (ADR 0017).
func IsDynamic(value string) bool {
	return strings.Contains(value, "${") || strings.Contains(value, "{{")
}

// KindWord returns the kind in lowercase for messages, e.g. "workflow" for Workflow,
// without allocating for workflows and pipelines (once per request of an http trigger).
func KindWord(kind string) string {
	switch kind {
	case KindWorkflow:
		return "workflow"
	case KindPipeline:
		return "pipeline"
	}
	return strings.ToLower(kind)
}

// looksLikePath reports whether a reference is written as a path: with / or \, or with
// the ending .yaml or .yml.
func looksLikePath(value string) bool {
	v := strings.ToLower(strings.TrimSpace(value))
	return strings.ContainsAny(v, `/\`) || strings.HasSuffix(v, ".yaml") || strings.HasSuffix(v, ".yml")
}

// CheckRefName checks a fixed reference by name to a building block of a kind (Workflow
// or Pipeline) and returns a message, or "" if it is a valid name. A path gets a hint
// with the name to use, e.g. `workflow "workflows/import.workflow.yaml" is a path; use
// the name: import`.
func CheckRefName(kind, value string) string {
	what := KindWord(kind)
	switch {
	case looksLikePath(value):
		if name := NameOf(value); ValidName(name) {
			return fmt.Sprintf("%s %q is a path; use the name: %s", what, value, name)
		}
		return fmt.Sprintf("%s %q is a path; use the name of the %s (its file name without %s)", what, value, what, Ending(kind))
	case !ValidName(value):
		return fmt.Sprintf("invalid %s name %q (%s)", what, value, nameRule)
	}
	return ""
}

// Resolve returns the building block of a kind that a reference by name refers to. The
// error tells why there is none: a path instead of a name, an invalid name, a name used
// by more than one file, a block of the other kind with that name, or an unknown name
// with a suggestion.
func (b *Blocks) Resolve(kind, name string) (Block, error) {
	if msg := CheckRefName(kind, name); msg != "" {
		return Block{}, errors.New(msg)
	}
	if x, ok := b.Find(kind, name); ok {
		return x, nil
	}
	return Block{}, errors.New(b.unknown(kind, name))
}

// unknown is the message for a name of a kind that is not in the project.
func (b *Blocks) unknown(kind, name string) string {
	what := KindWord(kind)
	msg := fmt.Sprintf("unknown %s %q", what, name)
	if others := b.Others(kind, name, ""); len(others) > 1 {
		return msg + fmt.Sprintf(" (the name is used by more than one file: %s)", strings.Join(others, ", "))
	}
	for _, other := range []string{KindWorkflow, KindPipeline} {
		if _, ok := b.Find(other, name); ok && other != kind {
			return msg + fmt.Sprintf(" (%s is %s)", name, article(other))
		}
	}
	return msg + Suggest(name, b.Names(kind))
}
