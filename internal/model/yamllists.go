package model

import (
	"errors"
	"reflect"

	"github.com/goccy/go-yaml"
	"github.com/goccy/go-yaml/ast"
	"github.com/goccy/go-yaml/parser"
)

// DecodeYAML decodes a YAML text into v, like yaml.Unmarshal: unknown fields are
// ignored. A panic of the library on malformed input becomes an error.
func DecodeYAML(data []byte, v any) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = errors.New("the YAML structure cannot be read")
		}
	}()
	file, err := parser.ParseBytes(data, 0)
	if err != nil {
		return err
	}
	for _, d := range file.Docs {
		if d.Body == nil {
			continue
		}
		return DecodeYAMLNode(d.Body, v)
	}
	return nil
}

// DecodeYAMLNode is yaml.NodeToValue for a part of a document that may be malformed.
// Use it (or DecodeYAML) instead of the library for all input of users, see checkLists.
func DecodeYAMLNode(n ast.Node, v any, opts ...yaml.DecodeOption) error {
	return decodeIn(n, n, v, opts...)
}

// decodeIn is DecodeYAMLNode for a part n of the document root.
func decodeIn(root, n ast.Node, v any, opts ...yaml.DecodeOption) error {
	if err := checkLists(root, n, reflect.TypeOf(v)); err != nil {
		return err
	}
	return yaml.NodeToValue(n, v, opts...)
}

// checkLists reports a value with a tag (!) that is not a list where the type t has a
// list, e.g. "links: !" or "links: !!str x". The library accesses a nil pointer there.
// The panic can be recovered, but on Windows a recovered memory fault may damage the
// memory of the whole program (golang/go#81238), so it must not happen in the first
// place. root is the document with the anchors that aliases in node refer to.
func checkLists(root, node ast.Node, t reflect.Type) error {
	c := &listCheck{root: root, seen: map[listCheckKey]bool{}}
	c.walk(node, t)
	return c.err
}

type listCheckKey struct {
	node ast.Node
	t    reflect.Type
}

type listCheck struct {
	root    ast.Node
	anchors map[string]ast.Node
	// seen keeps aliases from being followed twice, also in circles.
	seen map[listCheckKey]bool
	err  error // the first problem
}

func (c *listCheck) walk(node ast.Node, t reflect.Type) {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	key := listCheckKey{node, t}
	if c.err != nil || node == nil || c.seen[key] {
		return
	}
	c.seen[key] = true
	isList := t.Kind() == reflect.Slice || t.Kind() == reflect.Array
	switch n := node.(type) {
	case *ast.AnchorNode:
		c.walk(n.Value, t)
	case *ast.AliasNode:
		c.walk(c.anchor(n), t)
	case *ast.TagNode:
		if isList && n.ArrayRange() == nil {
			actual := ast.NullType
			if n.Value != nil {
				actual = n.Value.Type()
			}
			c.err = &yaml.UnexpectedNodeTypeError{Actual: actual, Expected: ast.SequenceType, Token: n.GetToken()}
			return
		}
		c.walk(n.Value, t)
	case *ast.SequenceNode:
		if isList {
			for _, v := range n.Values {
				c.walk(v, t.Elem())
			}
		}
		// The mappings of a merge key: <<: [*a, *b].
		if t.Kind() == reflect.Struct || t.Kind() == reflect.Map {
			for _, v := range n.Values {
				c.walk(v, t)
			}
		}
	case *ast.MappingNode, *ast.MappingValueNode:
		c.mapping(entries(n), t)
	}
}

func (c *listCheck) mapping(es []*ast.MappingValueNode, t reflect.Type) {
	var fields map[string]reflect.Type
	switch t.Kind() {
	case reflect.Struct:
		fields = yamlFields(t)
	case reflect.Map:
	default:
		return
	}
	for _, kv := range es {
		if kv.Key.IsMergeKey() {
			c.walk(kv.Value, t)
			continue
		}
		if fields == nil {
			c.walk(kv.Value, t.Elem())
		} else if tk := kv.Key.GetToken(); tk != nil && fields[tk.Value] != nil {
			c.walk(kv.Value, fields[tk.Value])
		}
	}
}

// anchor returns the value of the anchor an alias refers to, or nil.
func (c *listCheck) anchor(alias *ast.AliasNode) ast.Node {
	if c.anchors == nil {
		c.anchors = map[string]ast.Node{}
		for _, n := range ast.Filter(ast.AnchorType, c.root) {
			if a, ok := n.(*ast.AnchorNode); ok && a.Name != nil {
				c.anchors[a.Name.GetToken().Value] = a.Value
			}
		}
	}
	if alias.Value == nil {
		return nil
	}
	return c.anchors[alias.Value.GetToken().Value]
}
