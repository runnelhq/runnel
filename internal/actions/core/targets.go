package core

import (
	"fmt"
	"path"
	"strings"
)

// Targets restricts the workflows or pipelines a call may reach when its name is only
// known at run time (ADR 0008, Nachtrag S25b), e.g. [import-*]. The patterns match
// names (ADR 0032), not paths; empty: every workflow or pipeline of the project.

// checkTargets checks the patterns of allowedTargets; patterns with ${…} or {{ … }}
// are checked when the action runs.
func checkTargets(patterns []string) error {
	for _, p := range patterns {
		if strings.Contains(p, "${") || strings.Contains(p, "{{") {
			continue
		}
		if err := checkPattern(p); err != nil {
			return err
		}
	}
	return nil
}

// checkPattern checks one pattern of allowedTargets: a name with wildcards.
func checkPattern(p string) error {
	switch {
	case p == "":
		return fmt.Errorf("allowedTargets: empty pattern")
	case strings.ContainsAny(p, `/\`) || strings.HasSuffix(p, ".yaml") || strings.HasSuffix(p, ".yml"):
		return fmt.Errorf("allowedTargets: %q is a path; give names with wildcards, e.g. import-*", p)
	}
	if _, err := path.Match(p, ""); err != nil {
		return fmt.Errorf("allowedTargets: invalid pattern %q", p)
	}
	return nil
}

// allowed checks a name against the patterns of allowedTargets; what is "workflow"
// or "pipeline".
func allowed(name string, patterns []string, what string) error {
	if len(patterns) == 0 {
		return nil
	}
	for _, p := range patterns {
		if err := checkPattern(p); err != nil {
			return err
		}
		if ok, _ := path.Match(p, strings.TrimSpace(name)); ok {
			return nil
		}
	}
	return fmt.Errorf("%s %s is not one of the allowed targets (%s)", what, name, strings.Join(patterns, ", "))
}
