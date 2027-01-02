// Package schema derives JSON Schemas (draft 2020-12) from the configuration structs
// of actions, so that code and schema cannot drift apart (ADR 0014). The editor builds
// its property dialogs from these schemas; the same schemas describe actions as tools.
//
// A configuration struct describes its fields with tags:
//
//		type wait struct {
//			Duration string `json:"duration" doc:"How long to wait" schema:"required,format=runnel-duration,example=30s"`
//		}
//
//	  - json: the field name as written in workflow files; fields without a json name
//	    or with json:"-" and unexported fields are not part of the schema.
//	  - doc: description of the field for editor and tools (English, one sentence).
//	  - schema: comma-separated options:
//	    required, default=<value>, enum=<a>|<b>|…, example=<value>, format=<name>,
//	    group=<name> (section of a form, "x-runnel-group", S39c2a).
//	    only=<field>:<a>|<b>|… (the field applies only when the sibling field has one of
//	    these values, e.g. only=function:concat; "x-runnel-only" in the schema, E14).
//	    connection=<type>|<type>|… (the name of a connection of one of these types, e.g.
//	    connection=sqlite; format runnel-connection and "x-runnel-connection", ADR 0022).
//	    expressions (a text whose {{ … }} the transform evaluates; "x-runnel-expressions",
//	    K22).
//	    path (a local file or folder, relative to the project folder or absolute, ADR
//	    0020; "x-runnel-path", for texts and lists of texts, S127c).
//	    Values must not contain commas.
package schema

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strconv"
	"strings"
)

// Draft is the JSON Schema dialect of all generated schemas.
const Draft = "https://json-schema.org/draft/2020-12/schema"

// FormatDuration marks a time span as written in workflow files, e.g. "30s", "5m",
// "1h30m". JSON Schema's own "duration" format means ISO 8601, so Runnel uses its own name.
const FormatDuration = "runnel-duration"

// FormatText marks a text that may span several lines (the editor shows a growing text
// field instead of a single line, decision for mockup E7).
const FormatText = "runnel-text"

// FormatField marks the name of a field of the incoming records (E14b): the editor offers
// the fields known on the incoming link. Names of new fields are FormatNewField.
const FormatField = "runnel-field"

// FormatNewField marks the name of a field that a transform adds or renames, e.g. name of
// core.calculate (S83). Like FormatField and FormatInfoField it may contain {{ … }} with
// values that are fixed before the run (vars, params, env).
const FormatNewField = "runnel-new-field"

// FormatInfoField marks the name of a field of the records on the info link (lookup data,
// S23b): the editor offers the fields known on the info link.
const FormatInfoField = "runnel-info-field"

// FormatSource marks the id of a transform that a data link to this transform comes from,
// e.g. left and right of core.merge-join (S23c): the editor offers the sources of the links.
const FormatSource = "runnel-source"

// FormatTarget marks the id of a transform that a data link of this transform leads to,
// e.g. "to" of core.switch (E14b): the editor offers the targets of the links.
const FormatTarget = "runnel-target"

// FormatConnection marks the name of a connection (<name>.connection.yaml, ADR 0022/0032);
// ConnectionKey lists the connection types the field accepts.
const FormatConnection = "runnel-connection"

// ConnectionKey is the schema keyword of the option connection=.
const ConnectionKey = "x-runnel-connection"

// FormatStateKey marks a key of the state between runs (ADR 0036); the editor offers the
// keys of the project (S165).
const FormatStateKey = "runnel-state-key"

// FormatSQL marks the text of an SQL statement (ADR 0022): it is passed as written,
// without ${…} or {{ … }}; values come in as parameters @name.
const FormatSQL = "runnel-sql"

// FormatProgram marks the program of shell.run (ADR 0023): it may use variables of the
// project and its environments, but no parameters of the workflow and no expressions, so
// that a caller (e.g. of an http trigger) cannot choose what runs.
const FormatProgram = "runnel-program"

// FormatScript marks the script of shell.powershell or core.script or its file (ADR
// 0023, 0028): passed as written, values come as parameters. ${…} or {{ … }} in it are
// an error, except in the JavaScript of core.script, where they are plain text.
const FormatScript = "runnel-script"

// FormatParams marks the values for a script, e.g. params of core.script (ADR 0028): a
// mapping whose values may use ${…} and, in workflows, {{ … }}; a value that is
// ${secret:…} alone is resolved like a field for a secret.
const FormatParams = "runnel-params"

// FormatSecret marks a field that holds a secret, e.g. a password or token (ADR 0022):
// only such fields may use ${secret:…}; their values are resolved without expressions
// and never shown. The editor offers no value from the file.
const FormatSecret = "runnel-secret"

// VariantsKey is the schema keyword of a mapping whose fields depend on the sibling field
// type: the schema for each type, e.g. with: of a connection file (fields of sqlite,
// http …). Editors pick the variant by the type in the file.
const VariantsKey = "x-runnel-variants"

// OnlyKey is the schema keyword of the option only=: the field applies only when a
// sibling field has one of the given values. The editor hides it otherwise (mockup E14).
const OnlyKey = "x-runnel-only"

// Schema is a JSON Schema, limited to what configuration structs need.
type Schema struct {
	Schema      string     `json:"$schema,omitempty"`
	Type        string     `json:"type,omitempty"`
	Description string     `json:"description,omitempty"`
	Format      string     `json:"format,omitempty"`
	Enum        []any      `json:"enum,omitempty"`
	Default     any        `json:"default,omitempty"`
	Examples    []any      `json:"examples,omitempty"`
	Minimum     *int       `json:"minimum,omitempty"`
	Items       *Schema    `json:"items,omitempty"`
	Properties  Properties `json:"properties,omitempty"`
	Required    []string   `json:"required,omitempty"`
	// Only: see OnlyKey; sibling field name → values.
	Only map[string][]any `json:"x-runnel-only,omitempty"`
	// Connection: see ConnectionKey; the connection types a field of format
	// runnel-connection accepts.
	Connection []string `json:"x-runnel-connection,omitempty"`
	// Group names the section a form shows the field in, e.g. Sign-in (option group=,
	// connection forms of S39c2a); fields without one belong to the first section.
	Group string `json:"x-runnel-group,omitempty"`
	// Expressions marks a text whose {{ … }} the transform evaluates (option expressions):
	// the engine keeps values given at start text there (K22).
	Expressions bool `json:"x-runnel-expressions,omitempty"`
	// Path marks a local file or folder, or a list of them (option path): relative to
	// the project folder or absolute (ADR 0020). A composite action may only use fixed
	// paths in the project folder (ADR 0034).
	Path bool `json:"x-runnel-path,omitempty"`
	// Variants: see VariantsKey; the schema of this mapping by the value of the sibling
	// field type, e.g. with: of a connection file.
	Variants map[string]*Schema `json:"x-runnel-variants,omitempty"`
	// Deprecated marks a field that is renamed or deprecated (ADR 0029); Replacement
	// tells what to write instead, e.g. "use ifExists: replace (removed in 2.0)".
	Deprecated  bool   `json:"deprecated,omitempty"`
	Replacement string `json:"x-runnel-replacement,omitempty"`
	// AdditionalProperties is false for structs (unknown fields are errors) and the
	// value schema for maps.
	AdditionalProperties any `json:"additionalProperties,omitempty"`
}

// Property is a named field of an object schema.
type Property struct {
	Name   string
	Schema *Schema
}

// Properties are the fields of an object schema in the order of the struct,
// which is the order the editor shows them in.
type Properties []Property

// MarshalJSON writes the properties as a JSON object, keeping their order.
func (ps Properties) MarshalJSON() ([]byte, error) {
	var buf bytes.Buffer
	buf.WriteByte('{')
	for i, p := range ps {
		if i > 0 {
			buf.WriteByte(',')
		}
		name, err := json.Marshal(p.Name)
		if err != nil {
			return nil, err
		}
		value, err := json.Marshal(p.Schema)
		if err != nil {
			return nil, err
		}
		buf.Write(name)
		buf.WriteByte(':')
		buf.Write(value)
	}
	buf.WriteByte('}')
	return buf.Bytes(), nil
}

// UnmarshalJSON reads properties from a JSON object, keeping their order.
func (ps *Properties) UnmarshalJSON(data []byte) error {
	dec := json.NewDecoder(bytes.NewReader(data))
	if tok, err := dec.Token(); err != nil || tok != json.Delim('{') {
		return fmt.Errorf("properties must be a JSON object")
	}
	*ps = nil
	for dec.More() {
		tok, err := dec.Token()
		if err != nil {
			return err
		}
		name, _ := tok.(string)
		s := &Schema{}
		if err := dec.Decode(s); err != nil {
			return err
		}
		*ps = append(*ps, Property{Name: name, Schema: s})
	}
	_, err := dec.Token()
	return err
}

// Lookup returns the schema of a property.
func (ps Properties) Lookup(name string) (*Schema, bool) {
	for _, p := range ps {
		if p.Name == name {
			return p.Schema, true
		}
	}
	return nil, false
}

// For returns the schema of a configuration struct. config is a struct value or a
// pointer to one; nil stands for "no configuration" and yields an object schema
// without properties.
func For(config any) (*Schema, error) {
	return build(config, "json")
}

// ForFile returns the schema of a file format (Project, Environment, Trigger …): like
// For, but the field names come from the yaml tags, since the structs of package model
// also carry json names for the API that are not part of the files (S58).
func ForFile(format any) (*Schema, error) {
	return build(format, "yaml")
}

func build(config any, tag string) (*Schema, error) {
	s := &Schema{Type: "object", AdditionalProperties: false}
	if config != nil {
		t := reflect.TypeOf(config)
		for t.Kind() == reflect.Pointer {
			t = t.Elem()
		}
		if t.Kind() != reflect.Struct {
			return nil, fmt.Errorf("configuration must be a struct, not %s", t)
		}
		var err error
		if s, err = forType(t, "", nil, tag); err != nil {
			return nil, err
		}
	}
	s.Schema = Draft
	return s, nil
}

func forType(t reflect.Type, path string, seen []reflect.Type, tag string) (*Schema, error) {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	switch t.Kind() {
	case reflect.String:
		return &Schema{Type: "string"}, nil
	case reflect.Bool:
		return &Schema{Type: "boolean"}, nil
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return &Schema{Type: "integer"}, nil
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		zero := 0
		return &Schema{Type: "integer", Minimum: &zero}, nil
	case reflect.Float32, reflect.Float64:
		return &Schema{Type: "number"}, nil
	case reflect.Interface:
		return &Schema{}, nil // any value
	case reflect.Slice, reflect.Array:
		items, err := forType(t.Elem(), path+"[]", seen, tag)
		if err != nil {
			return nil, err
		}
		return &Schema{Type: "array", Items: items}, nil
	case reflect.Map:
		if t.Key().Kind() != reflect.String {
			return nil, fmt.Errorf("%s: map keys must be strings", describe(path))
		}
		values, err := forType(t.Elem(), path+"{}", seen, tag)
		if err != nil {
			return nil, err
		}
		return &Schema{Type: "object", AdditionalProperties: values}, nil
	case reflect.Struct:
		if slices.Contains(seen, t) {
			return nil, fmt.Errorf("%s: recursive type %s", describe(path), t)
		}
		return forStruct(t, path, append(seen, t), tag)
	default:
		return nil, fmt.Errorf("%s: unsupported type %s", describe(path), t)
	}
}

func forStruct(t reflect.Type, path string, seen []reflect.Type, tag string) (*Schema, error) {
	s := &Schema{Type: "object", AdditionalProperties: false}
	for _, f := range fieldsBy(t, tag) {
		if f.inline {
			values, err := forType(f.typ.Elem(), path+"{}", seen, tag)
			if err != nil {
				return nil, err
			}
			s.AdditionalProperties = values
			continue
		}
		fieldPath := join(path, f.name)
		if f.options.err != nil {
			return nil, fmt.Errorf("%s: %w", describe(fieldPath), f.options.err)
		}
		fs, err := forType(schemaType(t, f), fieldPath, seen, tag)
		if err != nil {
			return nil, err
		}
		fs.Description = f.doc
		if err := applyOptions(fs, f.options, fieldPath); err != nil {
			return nil, err
		}
		if _, dup := s.Properties.Lookup(f.name); dup {
			return nil, fmt.Errorf("%s: field name used twice", describe(fieldPath))
		}
		s.Properties = append(s.Properties, Property{f.name, fs})
		if f.options.required {
			s.Required = append(s.Required, f.name)
		}
	}
	for _, p := range s.Properties {
		for sibling := range p.Schema.Only {
			if _, ok := s.Properties.Lookup(sibling); !ok || sibling == p.Name {
				return nil, fmt.Errorf("%s: only= names %q, which is not another field", describe(join(path, p.Name)), sibling)
			}
		}
	}
	return s, nil
}

func applyOptions(s *Schema, o options, path string) error {
	s.Group = o.group
	s.Expressions = o.expressions
	if o.expressions && s.Type != "string" && s.Type != "" && (s.Type != "object" || !isMap(s.AdditionalProperties)) {
		return fmt.Errorf("%s: expressions is only allowed for texts, mappings and values of any type", describe(path))
	}
	if o.path {
		if s.Type != "string" && (s.Type != "array" || s.Items == nil || s.Items.Type != "string") {
			return fmt.Errorf("%s: path is only allowed for texts and lists of texts", describe(path))
		}
		s.Path = true
	}
	if err := applyOnly(s, o.only, path); err != nil {
		return err
	}
	if len(o.connection) > 0 {
		if s.Type != "string" || (o.format != "" && o.format != FormatConnection) {
			return fmt.Errorf("%s: connection= is only allowed for a text without another format", describe(path))
		}
		s.Connection, o.format = o.connection, FormatConnection
	}
	if err := applyFormat(s, o.format, path); err != nil {
		return err
	}
	return applyValues(s, o, path)
}

// applyOnly sets the option only: the field counts only for these values of another one.
func applyOnly(s *Schema, only, path string) error {
	if only == "" {
		return nil
	}
	field, values, ok := strings.Cut(only, ":")
	if !ok || field == "" || values == "" {
		return fmt.Errorf("%s: only must be <field>:<value>|<value>…", describe(path))
	}
	s.Only = map[string][]any{}
	for v := range strings.SplitSeq(values, "|") {
		s.Only[field] = append(s.Only[field], v)
	}
	return nil
}

// applyFormat sets the format of a text, or of the texts in a list or mapping.
func applyFormat(s *Schema, format, path string) error {
	switch {
	case format == "":
	case s.Type == "string":
		s.Format = format
	case s.Type == "array" && s.Items != nil && s.Items.Type == "string":
		// A list of texts: the format describes each text, e.g. field names (E14b).
		s.Items.Format = format
	case s.Type == "object" && isTextMap(s.AdditionalProperties):
		// A mapping of texts: the format describes each value, e.g. secrets in env
		// (ADR 0023); it stands on the mapping too, so that checks find it by field.
		s.Format = format
		s.AdditionalProperties.(*Schema).Format = format
	case s.Type == "object" && format == FormatParams:
		// Values of any type for a script (ADR 0028).
		s.Format = format
	default:
		return fmt.Errorf("%s: format is only allowed for strings, lists of strings and mappings of strings", describe(path))
	}
	return nil
}

// applyValues sets the default, the example and the allowed values.
func applyValues(s *Schema, o options, path string) error {
	var err error
	if o.defaultValue != nil {
		if s.Default, err = parseValue(s.Type, *o.defaultValue); err != nil {
			return fmt.Errorf("%s: default: %w", describe(path), err)
		}
	}
	if o.example != nil {
		v, err := parseValue(s.Type, *o.example)
		if err != nil {
			return fmt.Errorf("%s: example: %w", describe(path), err)
		}
		s.Examples = []any{v}
	}
	// The values of a list of texts are the values of each text, e.g. the states of an
	// after trigger (ADR 0035).
	target := s
	if s.Type == "array" && s.Items != nil && s.Items.Type == "string" {
		target = s.Items
	}
	for _, e := range o.enum {
		v, err := parseValue(target.Type, e)
		if err != nil {
			return fmt.Errorf("%s: enum: %w", describe(path), err)
		}
		target.Enum = append(target.Enum, v)
	}
	return nil
}

// parseValue converts a tag value to the JSON type of the field.
func parseValue(typ, text string) (any, error) {
	switch typ {
	case "string":
		return text, nil
	case "boolean":
		return strconv.ParseBool(text)
	case "integer":
		return strconv.ParseInt(text, 10, 64)
	case "number":
		return strconv.ParseFloat(text, 64)
	}
	return nil, fmt.Errorf("values are only supported for strings, numbers and booleans, not %q", typ)
}

type field struct {
	name    string
	doc     string
	typ     reflect.Type
	options options
	// inline marks a map with the tag ",inline": its keys are further fields of the
	// mapping, their values of the type of the map (additionalProperties).
	inline bool
}

// Types is implemented by a struct with fields of type any whose shape is known:
// the value of a field name is a struct that describes the field in the schema, e.g.
// expect: of a test file (S117c). Reading the file still decodes into the field itself.
type Types interface {
	SchemaTypes() map[string]any
}

// schemaType returns the type that describes field f of struct t in the schema.
func schemaType(t reflect.Type, f field) reflect.Type {
	if f.typ.Kind() != reflect.Interface {
		return f.typ
	}
	if st, ok := reflect.TypeAssert[Types](reflect.Zero(t)); ok {
		if v, ok := st.SchemaTypes()[f.name]; ok {
			return reflect.TypeOf(v)
		}
	}
	return f.typ
}

type options struct {
	required     bool
	defaultValue *string
	example      *string
	enum         []string
	format       string
	only         string
	group        string
	connection   []string
	expressions  bool
	path         bool
	err          error
}

// fields returns the configuration fields of a struct, including those of embedded
// structs, in declaration order – the fields encoding/json decodes.
func fields(t reflect.Type) []field { return fieldsBy(t, "json") }

// fieldsBy is fields with the names from the given tag (json or yaml).
func fieldsBy(t reflect.Type, tag string) []field {
	var out []field
	for f := range t.Fields() {
		name, opts, _ := strings.Cut(f.Tag.Get(tag), ",")
		if name == "" && opts == "inline" && f.Type.Kind() == reflect.Map && f.Type.Key().Kind() == reflect.String {
			out = append(out, field{typ: f.Type, inline: true})
			continue
		}
		if f.Anonymous && name == "" {
			et := f.Type
			if et.Kind() == reflect.Pointer {
				et = et.Elem()
			}
			if et.Kind() == reflect.Struct {
				out = append(out, fieldsBy(et, tag)...)
				continue
			}
		}
		if !f.IsExported() || name == "" || name == "-" {
			continue
		}
		out = append(out, field{
			name:    name,
			doc:     f.Tag.Get("doc"),
			typ:     f.Type,
			options: parseOptions(f.Tag.Get("schema")),
		})
	}
	return out
}

func parseOptions(tag string) options {
	var o options
	if tag == "" {
		return o
	}
	for opt := range strings.SplitSeq(tag, ",") {
		key, value, hasValue := strings.Cut(opt, "=")
		switch {
		case key == "required" && !hasValue:
			o.required = true
		case key == "default" && hasValue:
			o.defaultValue = &value
		case key == "example" && hasValue:
			o.example = &value
		case key == "enum" && hasValue:
			o.enum = strings.Split(value, "|")
		case key == "format" && hasValue:
			o.format = value
		case key == "only" && hasValue:
			o.only = value
		case key == "group" && hasValue:
			o.group = value
		case key == "connection" && hasValue:
			o.connection = strings.Split(value, "|")
		case key == "expressions" && !hasValue:
			o.expressions = true
		case key == "path" && !hasValue:
			o.path = true
		default:
			o.err = fmt.Errorf("unknown schema option %q", opt)
		}
	}
	return o
}

func join(path, name string) string {
	if path == "" {
		return name
	}
	return path + "." + name
}

func describe(path string) string {
	if path == "" {
		return "configuration"
	}
	return fmt.Sprintf("field %q", path)
}

// MissingRequired returns the path of the first required field that is missing in
// data, the decoded configuration of the struct config (e.g. "duration" or
// "target.host"), or "" if all required fields are present. A field set to null
// counts as missing. Nested objects are checked where data contains them.
func MissingRequired(config any, data map[string]any) string {
	if config == nil {
		return ""
	}
	return missing(reflect.TypeOf(config), data, "")
}

func missing(t reflect.Type, value any, path string) string {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	switch t.Kind() {
	case reflect.Struct:
		if data, ok := value.(map[string]any); ok {
			return missingField(t, data, path)
		}
	case reflect.Slice, reflect.Array:
		items, _ := value.([]any)
		for i, item := range items {
			if m := missing(t.Elem(), item, fmt.Sprintf("%s[%d]", path, i)); m != "" {
				return m
			}
		}
	case reflect.Map:
		entries, _ := value.(map[string]any)
		for _, key := range slices.Sorted(maps.Keys(entries)) {
			if m := missing(t.Elem(), entries[key], join(path, key)); m != "" {
				return m
			}
		}
	}
	return ""
}

// missingField is missing for the fields of a struct.
func missingField(t reflect.Type, data map[string]any, path string) string {
	for _, f := range fields(t) {
		fieldPath := join(path, f.name)
		v := data[f.name]
		if v == nil {
			if f.options.required {
				return fieldPath
			}
			continue
		}
		if m := missing(f.typ, v, fieldPath); m != "" {
			return m
		}
	}
	return ""
}

// isMap reports whether the values of an object are those of a mapping (map[string]…),
// not of a struct.
func isMap(values any) bool {
	_, ok := values.(*Schema)
	return ok
}

// isTextMap reports whether the values of a mapping are texts.
func isTextMap(values any) bool {
	v, ok := values.(*Schema)
	return ok && v.Type == "string"
}

// CheckConfig checks a configuration as written against a schema that does not come
// from a struct (actions of plugins, ADR 0019): the required fields and, with
// additionalProperties false, no unknown ones. Types are checked by the plugin, because
// values may still hold variables.
func CheckConfig(s *Schema, with map[string]any) error {
	if s == nil {
		return nil
	}
	for _, name := range s.Required {
		if _, ok := with[name]; !ok {
			return fmt.Errorf("missing required field %q", name)
		}
	}
	if closed, ok := s.AdditionalProperties.(bool); ok && !closed {
		for _, name := range slices.Sorted(maps.Keys(with)) {
			if _, known := s.Properties.Lookup(name); !known {
				return fmt.Errorf("unknown field %q", name)
			}
		}
	}
	return nil
}

// ExpressionPaths returns the paths of the texts marked with the option expressions, like
// Paths.
func (s *Schema) ExpressionPaths() [][]string {
	return s.paths(func(s *Schema) bool { return s.Expressions })
}

// Paths returns the paths of the fields with the given format in a configuration, e.g.
// [else] and [cases * to] for FormatTarget in core.switch; "*" stands for every item
// of a list.
func (s *Schema) Paths(format string) [][]string {
	return s.paths(func(s *Schema) bool { return s.Format == format })
}

func (s *Schema) paths(match func(*Schema) bool) [][]string {
	var out [][]string
	var walk func(s *Schema, at []string)
	walk = func(s *Schema, at []string) {
		if s == nil {
			return
		}
		if match(s) && len(at) > 0 {
			out = append(out, slices.Clone(at))
		}
		for _, p := range s.Properties {
			walk(p.Schema, append(at, p.Name))
		}
		walk(s.Items, append(at, "*"))
	}
	walk(s, nil)
	return out
}
