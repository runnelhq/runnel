package model

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/goccy/go-yaml"
	"github.com/goccy/go-yaml/ast"
	"github.com/goccy/go-yaml/parser"
	"github.com/goccy/go-yaml/token"
)

// source is a parsed YAML file. It decodes into Go values and resolves
// YAML paths (e.g. "$.actions[1].type") to positions for error messages.
type source struct {
	name string
	file *ast.File
	body ast.Node
}

// parseSource parses data as a single YAML document.
func parseSource(name string, data []byte) (src *source, err error) {
	defer recoverYAML(name, &err)
	data, err = normalizeEncoding(data)
	if err != nil {
		return nil, Errors{{File: name, Msg: err.Error()}}
	}
	file, err := parser.ParseBytes(data, 0)
	if err != nil {
		return nil, Errors{yamlError(name, err)}
	}
	var docs []*ast.DocumentNode
	for _, d := range file.Docs {
		if d.Body != nil {
			docs = append(docs, d)
		}
	}
	switch len(docs) {
	case 0:
		return nil, Errors{{File: name, Msg: "file is empty"}}
	case 1:
		return &source{name: name, file: file, body: docs[0].Body}, nil
	default:
		return nil, Errors{{File: name, Pos: tokenPos(docs[1].Body.GetToken()), Msg: "file must contain exactly one YAML document"}}
	}
}

// decode decodes the document into v. Unknown fields are rejected, all of them.
func (s *source) decode(v any) (err error) {
	defer recoverYAML(s.name, &err)
	// All unknown fields at once and in a fixed order; the library would report only one.
	if errs := unknownFields(s.name, s.body, reflect.TypeOf(v)); len(errs) > 0 {
		return errs
	}
	if err := yaml.NodeToValue(s.body, v, yaml.Strict()); err != nil {
		return Errors{s.decodeError(err)}
	}
	return nil
}

// decodeNode decodes a part of the document into v like decode, e.g. a field whose
// form depends on another field.
func (s *source) decodeNode(n ast.Node, v any) (err error) {
	defer recoverYAML(s.name, &err)
	if errs := unknownFields(s.name, n, reflect.TypeOf(v)); len(errs) > 0 {
		return errs
	}
	if err := yaml.NodeToValue(n, v, yaml.Strict()); err != nil {
		return Errors{s.decodeError(err)}
	}
	return nil
}

// decodeBlock decodes the file of a building block like decode; the field name, which
// the building blocks no longer have (ADR 0032), gets a hint: the name comes from the
// file name.
func (s *source) decodeBlock(v any) error {
	// A file whose kind is another building block than its ending says: only that is
	// reported, the fields of the other kind would be unknown here (ADR 0032).
	if n, ok := valueOf(entries(unwrap(s.body)), "kind").(*ast.StringNode); ok {
		if fileKind := KindOf(s.name); fileKind != "" && n.Value != fileKind && Ending(n.Value) != "" {
			return Errors{s.errorf("$.kind", "the file name ends with %s (%s), but the file is %s; rename it to %s",
				Ending(fileKind), article(fileKind), article(n.Value), FileName(n.Value, NameOf(s.name)))}
		}
	}
	err := s.decode(v)
	es, ok := errors.AsType[Errors](err)
	if !ok {
		return err
	}
	s.hintUnknown(es, "name", "the name comes from the file name: "+NameOf(s.name))
	return es
}

// hintUnknown replaces the suggestion of the error about the unknown top-level field by
// a hint, e.g. for a field the file format no longer has.
func (s *source) hintUnknown(es Errors, field, hint string) {
	kv := keyOf(entries(unwrap(s.body)), field)
	if kv == nil {
		return
	}
	pos := nodePos(kv.Key)
	for _, e := range es {
		if e.Pos == pos && strings.HasPrefix(e.Msg, fmt.Sprintf("unknown field %q", field)) {
			e.Msg = fmt.Sprintf("unknown field %q (%s)", field, hint)
		}
	}
}

// recoverYAML turns a panic of the YAML library on malformed input (found by fuzzing)
// into an error, so that a broken file cannot crash Runnel.
func recoverYAML(name string, err *error) {
	if r := recover(); r != nil {
		*err = Errors{{File: name, Msg: fmt.Sprintf("the file could not be read; check the YAML structure near unusual syntax such as tags (!) or anchors (internal error: %v)", r)}}
	}
}

// pos returns the position of the node at the given YAML path. If the node does not
// exist (e.g. a missing required field), the position of the closest existing parent is used.
func (s *source) pos(path string) Position {
	for p := path; p != ""; p = parentPath(p) {
		yp, err := yaml.PathString(p)
		if err != nil {
			continue
		}
		if n, err := yp.FilterFile(s.file); err == nil && n != nil {
			return nodePos(n)
		}
	}
	return Position{Line: 1, Column: 1}
}

// errorf creates an error located at the given YAML path.
func (s *source) errorf(path, format string, args ...any) *Error {
	return &Error{File: s.name, Pos: s.pos(path), Path: path, Msg: fmt.Sprintf(format, args...)}
}

// warnf creates a warning located at the given YAML path.
func (s *source) warnf(path, format string, args ...any) *Error {
	e := s.errorf(path, format, args...)
	e.Severity = SeverityWarning
	return e
}

// keyPath appends a mapping key to a YAML path, quoting it so that keys
// containing "." or "-" are addressed correctly.
func keyPath(parent, key string) string {
	if strings.ContainsAny(key, "'\\") {
		return parent
	}
	return parent + ".'" + key + "'"
}

// parentPath strips the last element from a YAML path: "$.a[1].b" → "$.a[1]" → "$.a" → "$" → "".
func parentPath(p string) string {
	if p == "$" {
		return ""
	}
	i := strings.LastIndexAny(p, ".[")
	if i <= 0 {
		return "$"
	}
	return p[:i]
}

// nodePos returns where a node starts. For mappings this is the first key, so that
// errors about a list item point to the item itself rather than to one of its values.
func nodePos(n ast.Node) Position {
	switch n := n.(type) {
	case *ast.MappingNode:
		if len(n.Values) > 0 {
			return nodePos(n.Values[0])
		}
	case *ast.MappingValueNode:
		return nodePos(n.Key)
	}
	return tokenPos(n.GetToken())
}

func tokenPos(t *token.Token) Position {
	if t == nil || t.Position == nil {
		return Position{}
	}
	return Position{Line: t.Position.Line, Column: t.Position.Column}
}

// yamlError converts an error of the YAML library into an Error with a
// user-facing message (no Go type names).
func yamlError(file string, err error) *Error {
	if typeErr, ok := errors.AsType[*yaml.TypeError](err); ok {
		return &Error{File: file, Pos: tokenPos(typeErr.Token), Msg: fmt.Sprintf("expected %s, got %s",
			yamlKind(typeErr.DstType), yamlKind(typeErr.SrcType))}
	}
	if nodeErr, ok := errors.AsType[*yaml.UnexpectedNodeTypeError](err); ok {
		return &Error{File: file, Pos: tokenPos(nodeErr.Token), Msg: fmt.Sprintf("expected %s, got %s",
			nodeKind(nodeErr.Expected), nodeKind(nodeErr.Actual))}
	}
	if overflowErr, ok := errors.AsType[*yaml.OverflowError](err); ok {
		return &Error{File: file, Pos: tokenPos(overflowErr.Token), Msg: fmt.Sprintf("%s is out of range (expected %s)",
			overflowErr.SrcNum, yamlKind(overflowErr.DstType))}
	}
	if syntaxErr, ok := errors.AsType[*yaml.SyntaxError](err); ok {
		return &Error{File: file, Pos: tokenPos(syntaxErr.Token), Msg: "syntax error: " + syntaxErr.Message}
	}
	if yerr, ok := errors.AsType[yaml.Error](err); ok {
		return &Error{File: file, Pos: tokenPos(yerr.GetToken()), Msg: yerr.GetMessage()}
	}
	return &Error{File: file, Msg: err.Error()}
}

// decodeError converts an error from decoding the document and names the field
// concerned, e.g. "actions[2].retry.attempts: expected an integer, got a text" (K5):
// the library reports only the token; its node in the document has the path.
func (s *source) decodeError(err error) *Error {
	e := yamlError(s.name, err)
	yerr, ok := errors.AsType[yaml.Error](err)
	if !ok {
		return e
	}
	if path := s.pathOf(yerr.GetToken()); path != "" {
		e.Path = path
		if field := fieldName(path); field != "" {
			e.Msg = field + ": " + e.Msg
		}
	}
	return e
}

// pathOf returns the YAML path of the outermost node that starts with the token, or "".
func (s *source) pathOf(tk *token.Token) string {
	if tk == nil {
		return ""
	}
	f := &tokenFinder{tk: tk}
	ast.Walk(f, s.body)
	if f.found == nil {
		return ""
	}
	return f.found.GetPath()
}

// tokenFinder finds the first node (outermost, in document order) with a given token.
type tokenFinder struct {
	tk    *token.Token
	found ast.Node
}

func (f *tokenFinder) Visit(n ast.Node) ast.Visitor {
	if f.found != nil {
		return nil
	}
	if n.GetToken() == f.tk {
		f.found = n
		return nil
	}
	return f
}

// fieldName turns a YAML path into the name of a field as written in messages:
// "$.actions[2].retry.attempts" → "actions[2].retry.attempts"; "" for the document itself.
func fieldName(path string) string {
	return strings.TrimPrefix(strings.TrimPrefix(path, "$"), ".")
}

// nodeKind describes a node of the document in the same words as yamlKind.
func nodeKind(t ast.NodeType) string {
	switch t {
	case ast.StringType, ast.LiteralType:
		return "a text"
	case ast.BoolType:
		return "true or false"
	case ast.IntegerType:
		return "an integer"
	case ast.FloatType, ast.InfinityType, ast.NanType:
		return "a number"
	case ast.SequenceType:
		return "a list"
	case ast.MappingType, ast.MappingValueType:
		return "a mapping"
	case ast.NullType:
		return "an empty value"
	default:
		return "a value"
	}
}

// yamlKind describes a Go type in the words of Runnel's messages ("a text" as in
// "must be a text", "true or false" as for parameters).
func yamlKind(t reflect.Type) string {
	if t == nil {
		return "a value"
	}
	// Kept as text in the file, but meant as something else.
	switch t {
	case reflect.TypeFor[Duration]():
		return "a duration (e.g. 30s, 5m)"
	case reflect.TypeFor[Limit]():
		return "a whole number of 0 or more"
	}
	switch t.Kind() {
	case reflect.String:
		return "a text"
	case reflect.Bool:
		return "true or false"
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return "an integer"
	case reflect.Float32, reflect.Float64:
		return "a number"
	case reflect.Slice, reflect.Array:
		return "a list"
	case reflect.Map, reflect.Struct:
		return "a mapping"
	case reflect.Pointer:
		return yamlKind(t.Elem())
	default:
		return "a value"
	}
}

// normalizeEncoding returns the file content as UTF-8 without byte order mark.
// Windows editors often save UTF-8 with BOM or UTF-16 ("Unicode" in Notepad).
func normalizeEncoding(data []byte) ([]byte, error) {
	switch {
	case bytes.HasPrefix(data, []byte{0xEF, 0xBB, 0xBF}):
		return data[3:], nil
	case bytes.HasPrefix(data, []byte{0xFF, 0xFE}):
		return decodeUTF16(data[2:], binary.LittleEndian)
	case bytes.HasPrefix(data, []byte{0xFE, 0xFF}):
		return decodeUTF16(data[2:], binary.BigEndian)
	}
	if !utf8.Valid(data) {
		return nil, errors.New("the file is not valid UTF-8; save it as UTF-8 (in Notepad: \"Save as\" → Encoding \"UTF-8\")")
	}
	return data, nil
}

func decodeUTF16(data []byte, order binary.ByteOrder) ([]byte, error) {
	if len(data)%2 != 0 {
		return nil, errors.New("the file looks like UTF-16 but has an odd length; save it as UTF-8")
	}
	units := make([]uint16, len(data)/2)
	for i := range units {
		units[i] = order.Uint16(data[2*i:])
	}
	return []byte(string(utf16.Decode(units))), nil
}

// entries returns the key/value pairs of a mapping node (a mapping with one key is
// represented by a single MappingValueNode).
func entries(n ast.Node) []*ast.MappingValueNode {
	switch n := n.(type) {
	case *ast.MappingNode:
		return n.Values
	case *ast.MappingValueNode:
		return []*ast.MappingValueNode{n}
	}
	return nil
}

func keyOf(es []*ast.MappingValueNode, key string) *ast.MappingValueNode {
	for _, e := range es {
		if t := e.Key.GetToken(); t != nil && t.Value == key {
			return e
		}
	}
	return nil
}

func valueOf(es []*ast.MappingValueNode, key string) ast.Node {
	if e := keyOf(es, key); e != nil {
		return e.Value
	}
	return nil
}

func seqValues(n ast.Node) []ast.Node {
	if seq, ok := n.(*ast.SequenceNode); ok {
		return seq.Values
	}
	return nil
}

// readFile reads a workflow or pipeline: newBlock makes the value for the parsed source.
// The value is returned also when only fields are invalid (with the problems as error),
// and is nil only if the file cannot be decoded at all.
func readFile[T interface{ validate() error }](name string, data []byte, newBlock func(*source) T) (T, error) {
	var none T
	src, err := parseSource(name, data)
	if err != nil {
		return none, err
	}
	v := newBlock(src)
	if err := src.decodeBlock(v); err != nil {
		return none, err
	}
	return v, v.validate()
}

// parseFile returns the value of readFile only if it has no problems.
func parseFile[T any](v T, err error) (T, error) {
	if err != nil {
		var none T
		return none, err
	}
	return v, nil
}
