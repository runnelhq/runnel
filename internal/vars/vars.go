// Package vars implements variable references in texts ("${NAME}", "${env:NAME}",
// "${secret:NAME}") and their resolution over layered scopes.
//
// Syntax:
//
//	${NAME}         variable from the scope (project, environment, parameters, …)
//	${env:NAME}     environment variable of the operating system
//	${secret:NAME}  secret from the default secret store (ADR 0022)
//	${secret:STORE/NAME} secret from a named secret store, e.g. ${secret:env/API_TOKEN}
//	${NAME:-text}   NAME, or text if NAME is not set or empty (K1); also ${env:NAME:-text}
//	$${             literal "${" (escape)
//
// Variable values may reference other variables; they are expanded recursively. The
// default after ":-" is literal text: it cannot contain "}" or further references.
// Values of a literal layer (Layer.Literal, e.g. parameter values given at start) are
// data: they are inserted as they are, never expanded, and ExpandTemplate keeps them
// from becoming expressions {{ … }} (K22).
// Secrets have no default, so that no secret ends up in a project file.
package vars

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"regexp"
	"slices"
	"strings"
)

// Kind is the namespace of a reference.
type Kind string

// Reference kinds.
const (
	KindVar    Kind = ""
	KindEnv    Kind = "env"
	KindSecret Kind = "secret"
)

// Ref is a reference "${…}" found in a text.
type Ref struct {
	Kind Kind
	Name string
	// Store is the secret store named in ${secret:STORE/NAME}; empty for the default store.
	Store string
	// Default is the text after ":-" in ${NAME:-text}, used when the variable is not set or
	// empty; HasDefault tells an empty default (${NAME:-}) from none.
	Default    string
	HasDefault bool
	// Offset is the byte offset of "${" in the text.
	Offset int
}

func (r Ref) String() string {
	def := ""
	if r.HasDefault {
		def = ":-" + r.Default
	}
	if r.Kind == KindVar {
		return "${" + r.Name + def + "}"
	}
	if r.Store != "" {
		return "${" + string(r.Kind) + ":" + r.Store + "/" + r.Name + "}"
	}
	return "${" + string(r.Kind) + ":" + r.Name + def + "}"
}

var (
	varNamePattern    = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
	secretNamePattern = regexp.MustCompile(`^[A-Za-z0-9_.-]+$`)
)

// ValidSecretName reports whether name is a valid secret name: letters, digits, ".", "-" and "_".
func ValidSecretName(name string) bool {
	return secretNamePattern.MatchString(name)
}

// ValidName reports whether name is a valid variable name: letters, digits and "_",
// not starting with a digit.
func ValidName(name string) bool {
	return varNamePattern.MatchString(name)
}

// Parse returns all references in text. Escaped "$${" is skipped.
func Parse(text string) ([]Ref, error) {
	var refs []Ref
	err := scan(text, func(r Ref) {
		refs = append(refs, r)
	}, nil)
	return refs, err
}

// scan walks text, calls onRef for every reference and onText for every literal part
// (with escapes already resolved). Either callback may be nil.
func scan(text string, onRef func(Ref), onText func(string)) error {
	emit := func(s string) {
		if onText != nil && s != "" {
			onText(s)
		}
	}
	for i := 0; i < len(text); {
		j := strings.Index(text[i:], "${")
		if j < 0 {
			emit(text[i:])
			return nil
		}
		start := i + j
		if start > 0 && text[start-1] == '$' {
			// "$${" is an escaped "${": keep "${" literally.
			emit(text[i:start-1] + "${")
			i = start + 2
			continue
		}
		emit(text[i:start])
		end := strings.IndexByte(text[start:], '}')
		if end < 0 {
			return fmt.Errorf("unclosed %q at position %d", "${", start+1)
		}
		ref, err := parseRef(text[start+2:start+end], start)
		if err != nil {
			return err
		}
		if onRef != nil {
			onRef(ref)
		}
		i = start + end + 1
	}
	return nil
}

func parseRef(full string, offset int) (Ref, error) {
	body, def, hasDefault := strings.Cut(full, ":-")
	if hasDefault && strings.HasPrefix(body, string(KindSecret)+":") {
		return Ref{}, fmt.Errorf("a secret has no default: %q (set the secret instead)", "${"+full+"}")
	}
	if strings.Contains(def, "${") {
		return Ref{}, fmt.Errorf("the default in %q cannot contain a reference", "${"+full+"}")
	}
	kind, name := KindVar, body
	if k, n, ok := strings.Cut(body, ":"); ok {
		kind, name = Kind(k), n
	}
	switch kind {
	case KindVar:
		if !ValidName(name) {
			return Ref{}, fmt.Errorf("invalid variable name %q in %q (letters, digits and _, not starting with a digit)", name, "${"+full+"}")
		}
	case KindEnv:
		if name == "" || strings.ContainsAny(name, "${=") {
			return Ref{}, fmt.Errorf("invalid environment variable name %q in %q", name, "${"+full+"}")
		}
	case KindSecret:
		store := ""
		if s, n, ok := strings.Cut(name, "/"); ok {
			store, name = s, n
			if !varNamePattern.MatchString(store) {
				return Ref{}, fmt.Errorf("invalid secret store %q in %q (letters, digits and _)", store, "${"+full+"}")
			}
		}
		if !secretNamePattern.MatchString(name) {
			return Ref{}, fmt.Errorf("invalid secret name %q in %q (letters, digits, ., - and _)", name, "${"+full+"}")
		}
		return Ref{Kind: kind, Store: store, Name: name, Offset: offset}, nil
	default:
		return Ref{}, fmt.Errorf("unknown reference type %q in %q (expected ${NAME}, ${env:NAME} or ${secret:NAME})", kind, "${"+full+"}")
	}
	return Ref{Kind: kind, Name: name, Offset: offset, Default: def, HasDefault: hasDefault}, nil
}

// Layer is a named set of variables, e.g. the variables of the project or of an environment.
type Layer struct {
	Name   string
	Values map[string]string
	// Literal marks values that come from outside the files of the project, e.g. the
	// values of parameters given at start by a trigger, a request or the command line
	// (K22): ${…} in them is not resolved, and ExpandTemplate keeps their {{ … }} text.
	Literal bool
}

// Scope resolves variables over layers; later layers override earlier ones.
type Scope struct {
	layers []Layer
	// LookupEnv reads environment variables; defaults to os.LookupEnv.
	LookupEnv func(name string) (string, bool)
	// LookupSecret reads a secret from a store (empty: the default store); nil means
	// secrets are not available. Only ExpandSecret uses it.
	LookupSecret func(store, name string) (string, error)
}

// NewScope creates a scope from layers, ordered from lowest to highest priority.
func NewScope(layers ...Layer) *Scope {
	return &Scope{layers: layers, LookupEnv: os.LookupEnv}
}

// Lookup returns the raw (unexpanded) value of a variable and the name of the layer it comes from.
func (s *Scope) Lookup(name string) (value, layer string, ok bool) {
	v, l, ok := s.lookup(name)
	return v, l.Name, ok
}

func (s *Scope) lookup(name string) (string, Layer, bool) {
	for _, l := range slices.Backward(s.layers) {
		if v, ok := l.Values[name]; ok {
			return v, l, true
		}
	}
	return "", Layer{}, false
}

// Has reports whether a variable is defined in any layer.
func (s *Scope) Has(name string) bool {
	_, _, ok := s.Lookup(name)
	return ok
}

// ErrUndefined is returned (wrapped) by Expand for references to undefined variables.
var ErrUndefined = errors.New("undefined")

// ErrSecretNotAllowed is returned (wrapped) for ${secret:…} where secrets may not be used.
var ErrSecretNotAllowed = errors.New("secrets (${secret:…}) are only allowed in fields for secrets")

// Expand replaces all references in text. Variable values are expanded recursively.
// Secrets are refused (ErrSecretNotAllowed): they may only reach fields for secrets
// (ExpandSecret), never texts that end up in logs or files (ADR 0022).
func (s *Scope) Expand(text string) (string, error) {
	return s.expand(text, nil, mode{})
}

// ExpandTemplate is Expand for a text whose expressions {{ … }} are evaluated afterwards
// (K22): a value of a literal layer stays text. Outside {{ … }} each "{" of it that
// could start an expression becomes {{ "{" }}, which gives "{" again, and each "$" that
// could start ${…} becomes {{ "$" }}; inside {{ … }} it may only be a number or
// true/false, anything else is an error that names the variable.
func (s *Scope) ExpandTemplate(text string) (string, error) {
	return s.expand(text, nil, mode{template: true})
}

// ExpandSecret is Expand for a field that holds a secret, e.g. a password or token:
// ${secret:…} written directly in the text is resolved. Variables that contain a secret
// are still refused, so that a secret cannot travel through a variable into other texts.
func (s *Scope) ExpandSecret(text string) (string, error) {
	return s.expand(text, nil, mode{secrets: true})
}

// mode is how a text is expanded: with secrets (ExpandSecret), for a template
// (ExpandTemplate), and whether the text stands inside an expression {{ … }}.
type mode struct {
	secrets, template, code bool
}

func (s *Scope) expand(text string, chain []string, m mode) (string, error) {
	var b strings.Builder
	var firstErr error
	var code [][2]int
	if m.template {
		code = codeRanges(text)
	}
	err := scan(text, func(r Ref) {
		if firstErr != nil {
			return
		}
		rm := m
		rm.code = m.code || inRanges(code, r.Offset)
		v, err := s.resolve(r, chain, rm)
		if err != nil {
			firstErr = err
			return
		}
		b.WriteString(v)
	}, func(lit string) {
		b.WriteString(lit)
	})
	if err == nil {
		err = firstErr
	}
	if err != nil {
		return "", err
	}
	return b.String(), nil
}

func (s *Scope) resolve(r Ref, chain []string, m mode) (string, error) {
	switch r.Kind {
	case KindEnv:
		lookup := s.LookupEnv
		if lookup == nil {
			lookup = os.LookupEnv
		}
		v, ok := lookup(r.Name)
		if r.HasDefault && v == "" {
			return r.Default, nil
		}
		if !ok {
			return "", fmt.Errorf("environment variable %q is %w", r.Name, ErrUndefined)
		}
		return v, nil
	case KindSecret:
		switch {
		case len(chain) > 0:
			return "", fmt.Errorf("variable %q contains a secret; write %s directly into the field for the secret: %w", chain[len(chain)-1], r, ErrSecretNotAllowed)
		case !m.secrets:
			return "", fmt.Errorf("%s: %w", r, ErrSecretNotAllowed)
		case s.LookupSecret == nil:
			return "", fmt.Errorf("secret %q: secrets are not available", r.Name)
		}
		return s.LookupSecret(r.Store, r.Name)
	}
	if slices.Contains(chain, r.Name) {
		return "", fmt.Errorf("variable cycle: %s → %s", strings.Join(chain, " → "), r.Name)
	}
	v, layer, ok := s.lookup(r.Name)
	if !ok && !r.HasDefault {
		return "", fmt.Errorf("variable %q is %w", r.Name, ErrUndefined)
	}
	if layer.Literal {
		if v == "" && r.HasDefault {
			return r.Default, nil
		}
		return literal(r.Name, v, m)
	}
	if v, err := s.expand(v, append(chain, r.Name), m); err != nil || v != "" || !r.HasDefault {
		return v, err
	}
	return r.Default, nil
}

// plainValue is what a value of a literal layer may be inside an expression {{ … }}.
var plainValue = regexp.MustCompile(`^\s*(-?[0-9]+(\.[0-9]+)?|true|false)\s*$`)

// ErrLiteralInExpression is returned (wrapped) for a value of a literal layer inside an
// expression {{ … }} that is not a number or true/false.
var ErrLiteralInExpression = errors.New("a value given at start can only be a number or true/false inside {{ … }}")

// literal returns the value v of a literal layer for the place m (see ExpandTemplate).
func literal(name, v string, m mode) (string, error) {
	switch {
	case !m.template:
		return v, nil
	case m.code:
		if !plainValue.MatchString(v) {
			return "", fmt.Errorf("variable %q: %w; use params.%s or vars.%s instead of ${%s}", name, ErrLiteralInExpression, name, name, name)
		}
		return v, nil
	}
	if !strings.ContainsAny(v, "{$") {
		return v, nil
	}
	var b strings.Builder
	for i := range len(v) {
		switch {
		case v[i] == '{' && (i == 0 || i == len(v)-1 || v[i-1] == '{' || v[i-1] == '$' || v[i+1] == '{'):
			// A "{" next to another one, or at either end (where the text around it
			// could add one), could start {{; after "$" it would look like ${…} to the
			// transform. It becomes an expression that gives "{".
			b.WriteString(`{{ "{" }}`)
		case v[i] == '$' && (i == len(v)-1 || v[i+1] == '{'):
			b.WriteString(`{{ "$" }}`)
		default:
			b.WriteByte(v[i])
		}
	}
	return b.String(), nil
}

// codeRanges returns the byte ranges of the expressions {{ … }} in text, found like
// expr.Compile does: from "{{" to the next "}}", or to the end if there is none.
func codeRanges(text string) [][2]int {
	var out [][2]int
	for i := 0; i < len(text); {
		j := strings.Index(text[i:], "{{")
		if j < 0 {
			break
		}
		start := i + j
		end := strings.Index(text[start+2:], "}}")
		if end < 0 {
			out = append(out, [2]int{start, len(text)})
			break
		}
		stop := start + 2 + end + 2
		out = append(out, [2]int{start, stop})
		i = stop
	}
	return out
}

func inRanges(ranges [][2]int, offset int) bool {
	for _, r := range ranges {
		if offset >= r[0] && offset < r[1] {
			return true
		}
	}
	return false
}

// Names returns the names of all variables of all layers, sorted.
func (s *Scope) Names() []string {
	seen := map[string]bool{}
	for _, l := range s.layers {
		for k := range l.Values {
			seen[k] = true
		}
	}
	return slices.Sorted(maps.Keys(seen))
}

// ReplaceLayer returns a copy of the scope in which the values of the layer with the
// given name are replaced (e.g. parameter defaults computed at the start of a run).
func (s *Scope) ReplaceLayer(name string, values map[string]string) *Scope {
	c := *s
	c.layers = slices.Clone(s.layers)
	for i, l := range c.layers {
		if l.Name == name {
			c.layers[i].Values = values
		}
	}
	return &c
}

// InsertBefore returns a copy of the scope with l inserted just below the layer with the
// given name (or on top without one), e.g. the parameter values of a trigger file below
// those given from outside.
func (s *Scope) InsertBefore(name string, l Layer) *Scope {
	c := *s
	i := slices.IndexFunc(s.layers, func(x Layer) bool { return x.Name == name })
	if i < 0 {
		i = len(s.layers)
	}
	c.layers = slices.Insert(slices.Clone(s.layers), i, l)
	return &c
}
