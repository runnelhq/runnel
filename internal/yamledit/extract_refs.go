package yamledit

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/runnelhq/runnel/internal/vars"
)

// References in the lines of a workflow (E45): a chain of names after one of the roots
// of a workflow's expressions that a composite action does not have, or results of a
// step, inside {{ … }}; and variables ${…} outside of expressions.

var (
	chainRef = regexp.MustCompile(`(params|vars|env|request|results)((?:\??\.[A-Za-z_][A-Za-z0-9_]*|\[\s*(?:"[^"\]]*"|'[^'\]]*'|[0-9]+)\s*\])*)`)
	segment  = regexp.MustCompile(`\??\.([A-Za-z_][A-Za-z0-9_]*)|\[\s*(?:"([^"\]]*)"|'([^'\]]*)'|([0-9]+))\s*\]`)
	keyValue = regexp.MustCompile(`^\s*(?:-\s+)?([A-Za-z_][A-Za-z0-9_-]*):(?:\s+(.*?))?\s*$`)
	plainExp = regexp.MustCompile(`^(\s*(?:-\s+)?(?:[A-Za-z_][A-Za-z0-9_.-]*:[ \t]+)?)(\{\{.*)$`)
)

// ref is a reference found in a line: its text and position, its root and the names
// after it.
type ref struct {
	text       string
	start, end int
	root       string
	names      []string
	secret     bool
}

// refs returns the references of a line: chains inside expressions and variables
// outside of them. bad lists references that cannot be moved.
func refs(line string) (out []ref, bad []string) {
	spans := expressions.FindAllStringIndex(line, -1)
	for _, sp := range spans {
		for _, m := range chainRef.FindAllStringSubmatchIndex(line[sp[0]:sp[1]], -1) {
			s, end := sp[0]+m[0], sp[0]+m[1]
			if s > 0 && (line[s-1] == '.' || line[s-1] == '_' || isWordByte(line[s-1])) ||
				end < len(line) && (isWordByte(line[end]) || line[end] == '(') {
				continue // a member or function of another name
			}
			r := ref{text: line[s:end], start: s, end: end, root: line[sp[0]+m[2] : sp[0]+m[3]]}
			for _, sm := range segment.FindAllStringSubmatch(line[sp[0]+m[4]:sp[0]+m[5]], -1) {
				r.names = append(r.names, sm[1]+sm[2]+sm[3]+sm[4])
			}
			out = append(out, r)
		}
	}
	if !strings.Contains(line, "${") {
		return out, bad
	}
	vs, err := vars.Parse(line)
	if err != nil {
		return out, append(bad, strings.TrimSpace(line))
	}
	for _, v := range vs {
		text := v.String()
		if !strings.HasPrefix(line[v.Offset:], text) {
			bad = append(bad, text)
			continue
		}
		if slices.ContainsFunc(spans, func(sp []int) bool { return v.Offset >= sp[0] && v.Offset < sp[1] }) {
			bad = append(bad, text+" inside an expression")
			continue
		}
		out = append(out, ref{text: text, start: v.Offset, end: v.Offset + len(text), root: "${",
			names: []string{v.Name}, secret: v.Kind == vars.KindSecret})
	}
	slices.SortFunc(out, func(a, b ref) int { return a.start - b.start })
	return out, bad
}

func isWordByte(b byte) bool {
	return b == '_' || b >= '0' && b <= '9' || b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z'
}

// collectInside records the values from outside in a line of the selection.
func (e *extraction) collectInside(line string, use Use) {
	if isComment(line) {
		return
	}
	found, bad := refs(line)
	for _, b := range bad {
		e.problems = append(e.problems, Reason{Text: fmt.Sprintf("%s uses %s", use.Step, b),
			Hint: "A building block takes values from outside only as a whole; change the expression first."})
	}
	for _, r := range found {
		if r.root == "results" && len(r.names) > 0 && e.sel[r.names[0]] {
			continue // a result of a moved step
		}
		if len(r.names) == 0 {
			e.problems = append(e.problems, Reason{Text: fmt.Sprintf("%s uses %s as a whole", use.Step, r.text),
				Hint: "A building block takes single values from outside; name the value, e.g. params.NAME."})
			continue
		}
		v := e.fields.add(r.text, use)
		v.Secret = v.Secret || r.secret
		if v.Value == "" {
			v.Value = r.text
			if r.root != "${" {
				v.Value = "{{ " + r.text + " }}"
			}
			v.Name = proposeName(r, line)
		}
	}
}

// collectOutside records the outputs: references to results of moved steps in a line
// that stays.
func (e *extraction) collectOutside(line string, use Use) {
	found, _ := refs(line)
	for _, r := range found {
		if r.root != "results" || len(r.names) == 0 || !e.sel[r.names[0]] {
			continue
		}
		v := e.outputs.add(r.text, use)
		if v.Value == "" {
			v.Value = "{{ " + r.text + " }}"
			v.Name = proposeName(r, "")
		}
	}
}

// inward rewrites a line of the selection for the building block: values from outside
// become with.<field>.
func (e *extraction) inward(line string) string {
	if isComment(line) {
		return line
	}
	found, _ := refs(line)
	changed := false
	for _, r := range slices.Backward(found) {
		v := e.fields.get(r.text)
		if v == nil {
			continue
		}
		to := "with." + v.Name
		if r.root == "${" {
			to = "{{ " + to + " }}"
		}
		line = line[:r.start] + to + line[r.end:]
		changed = true
	}
	if m := plainExp.FindStringSubmatch(line); changed && m != nil {
		line = m[1] + strconv.Quote(m[2]) // a plain value cannot start with {
	}
	return line
}

// outward rewrites a line that stays: results of moved steps become outputs of step.
func (e *extraction) outward(line, step string) (string, int) {
	found, _ := refs(line)
	n := 0
	for _, r := range slices.Backward(found) {
		v := e.outputs.get(r.text)
		if v == nil || r.root != "results" {
			continue
		}
		to := "results." + step
		if !identifier.MatchString(step) {
			quote := `"` // the quotes that do not end a double-quoted value around the reference
			if strings.Count(line[:r.start], `"`)%2 == 1 {
				quote = `'`
			}
			to = "results[" + quote + step + quote + "]"
		}
		if strings.Contains(r.text, "?.") {
			to += "?.output?." + v.Name
		} else {
			to += ".output." + v.Name
		}
		line = line[:r.start] + to + line[r.end:]
		n++
	}
	return line, n
}

// proposeName proposes the name of a field or output: the key of the line if the
// reference is its whole value, else the last name of the reference.
func proposeName(r ref, line string) string {
	if m := keyValue.FindStringSubmatch(line); m != nil {
		v := strings.Trim(m[2], `"'`)
		if v == r.text || strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(v, "{{"), "}}")) == r.text {
			if n := fieldName(m[1]); n != "" {
				return n
			}
		}
	}
	names := r.names
	if r.root == "results" {
		names = slices.DeleteFunc(slices.Clone(names), func(s string) bool { return s == "output" })
	}
	for _, name := range slices.Backward(names) {
		if n := fieldName(name); n != "" {
			return n
		}
	}
	return "value"
}

// fieldName turns a name into a field name: MAX_WAIT → maxWait, file-name → fileName;
// "" if nothing usable is left.
func fieldName(s string) string {
	if strings.ToUpper(s) == s {
		s = strings.ToLower(s)
	}
	var b strings.Builder
	up := false
	for _, c := range s {
		switch {
		case c == '_' || c == '-':
			up = b.Len() > 0
		case c < unicode.MaxASCII && (unicode.IsLetter(c) || unicode.IsDigit(c) && b.Len() > 0):
			if up {
				c = unicode.ToUpper(c)
			}
			b.WriteRune(c)
			up = false
		}
	}
	if !vars.ValidName(b.String()) {
		return ""
	}
	return b.String()
}

// values are fields or outputs in the order found, by key.
type values struct {
	order []*ExtractValue
}

func (vs *values) get(key string) *ExtractValue {
	for _, v := range vs.order {
		if v.Key == key {
			return v
		}
	}
	return nil
}

func (vs *values) add(key string, use Use) *ExtractValue {
	v := vs.get(key)
	if v == nil {
		v = &ExtractValue{Key: key}
		vs.order = append(vs.order, v)
	}
	if !slices.Contains(v.UsedBy, use) {
		v.UsedBy = append(v.UsedBy, use)
	}
	return v
}

// name applies the chosen names and types and makes the proposed names unique.
func (vs *values) name(chosen map[string]ValueName, typeOf func(*ExtractValue) string, noun string) error {
	used := map[string]bool{}
	for _, v := range vs.order {
		if c := chosen[v.Key]; c.Name != "" {
			if used[c.Name] {
				return fmt.Errorf("two %ss are named %q", noun, c.Name)
			}
			used[c.Name] = true
		}
	}
	for _, v := range vs.order {
		c := chosen[v.Key]
		switch {
		case c.Type != "":
			v.Type = c.Type
		case typeOf != nil:
			v.Type = typeOf(v)
		}
		if c.Name != "" {
			v.Name = c.Name
			continue
		}
		base, n := v.Name, 2
		for used[v.Name] {
			v.Name = base + strconv.Itoa(n)
			n++
		}
		used[v.Name] = true
	}
	return nil
}

func (vs *values) list() []ExtractValue {
	out := make([]ExtractValue, len(vs.order))
	for i, v := range vs.order {
		out[i] = *v
	}
	return out
}
