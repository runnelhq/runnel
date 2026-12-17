package templates

import (
	"fmt"
	"strings"

	"github.com/goccy/go-yaml"
)

// placeholder is replaced by the name the user chooses (ADR 0030, section 5).
const placeholder = "{name}"

// ValidName reports whether name may replace {name}: lower-case letters, digits and
// single dashes, starting with a letter, at most 40 characters (rules of the catalog).
func ValidName(name string) bool {
	return len(name) <= 40 && idPattern.MatchString(name)
}

// Render returns the files of the template with {name} replaced in paths and content.
// A {name} next to another brace stays: {{name}} is an expression.
func (t *Template) Render(name string) []Content {
	out := make([]Content, len(t.Files))
	for i, f := range t.Files {
		out[i] = Content{Path: replaceName(f.Path, name), Content: replaceName(f.Content, name)}
	}
	return out
}

func replaceName(s, name string) string {
	var b strings.Builder
	for {
		i := strings.Index(s, placeholder)
		if i < 0 {
			b.WriteString(s)
			return b.String()
		}
		end := i + len(placeholder)
		b.WriteString(s[:i])
		if (i > 0 && s[i-1] == '{') || (end < len(s) && s[end] == '}') {
			b.WriteString(placeholder)
		} else {
			b.WriteString(name)
		}
		s = s[end:]
	}
}

// checkTriggers checks that the triggers of a template are off (enabled: false): the
// user turns them on after checking the solution (ADR 0030, section 5).
func checkTriggers(files []Content) error {
	for _, f := range files {
		if !strings.HasSuffix(f.Path, ".trigger.yaml") && !strings.HasSuffix(f.Path, ".trigger.yml") {
			continue
		}
		var t struct {
			Enabled *bool `yaml:"enabled"`
		}
		if err := yaml.Unmarshal([]byte(f.Content), &t); err != nil || t.Enabled == nil || *t.Enabled {
			return fmt.Errorf("trigger %s is not turned off (enabled: false)", f.Path)
		}
	}
	return nil
}
