package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"

	"github.com/goccy/go-yaml"
	"github.com/goccy/go-yaml/ast"
	"github.com/goccy/go-yaml/parser"

	"github.com/runnelhq/runnel/internal/textenc"
	"github.com/runnelhq/runnel/internal/vars"
)

// maxParamsFile is the largest file --params-file reads (S118).
const maxParamsFile = 1 << 20

// runParams returns the parameters of "runnel run": those of --params-file, overridden
// by --param.
func runParams(opts runOptions) (map[string]string, error) {
	params, err := parseParams(opts.params)
	if err != nil || opts.paramsFile == "" {
		return params, err
	}
	fromFile, err := readParamsFile(opts.paramsFile, opts.in)
	if err != nil {
		return nil, fmt.Errorf("--params-file %s: %w", opts.paramsFile, err)
	}
	maps.Copy(fromFile, params)
	return fromFile, nil
}

// readParamsFile reads a JSON or YAML object of parameter values from a file, or from
// stdin for "-". Text, numbers and booleans are taken as written; objects and lists
// become JSON text (for parameters of type json).
func readParamsFile(name string, stdin io.Reader) (map[string]string, error) {
	var r io.Reader
	if name == "-" {
		if stdin == nil {
			stdin = os.Stdin
		}
		r = stdin
	} else {
		f, err := os.Open(name) //nolint:gosec // a file the caller names
		if err != nil {
			return nil, err
		}
		defer func() { _ = f.Close() }()
		r = f
	}
	dec, err := textenc.Decoder(io.LimitReader(r, maxParamsFile+1), textenc.Auto)
	if err != nil {
		return nil, err
	}
	data, err := io.ReadAll(dec)
	if err != nil {
		return nil, err
	}
	if len(data) > maxParamsFile {
		return nil, fmt.Errorf("larger than %d bytes", maxParamsFile)
	}
	return parseParamsFile(data)
}

// parseParamsFile parses the content of a parameters file.
func parseParamsFile(data []byte) (params map[string]string, err error) {
	defer func() {
		if r := recover(); r != nil {
			params, err = nil, fmt.Errorf("the file could not be read (internal error: %v)", r)
		}
	}()
	file, err := parser.ParseBytes(data, 0)
	if err != nil {
		return nil, errors.New(yaml.FormatError(err, false, false))
	}
	var body ast.Node
	for _, d := range file.Docs {
		if d.Body == nil {
			continue
		}
		if body != nil {
			return nil, errors.New("expected a single object of parameter names and values")
		}
		body = d.Body
	}
	var pairs []*ast.MappingValueNode
	switch n := body.(type) {
	case nil:
		return map[string]string{}, nil
	case *ast.MappingNode:
		pairs = n.Values
	case *ast.MappingValueNode:
		pairs = []*ast.MappingValueNode{n}
	default:
		return nil, errors.New("expected an object of parameter names and values")
	}
	params = make(map[string]string, len(pairs))
	for _, kv := range pairs {
		name, err := paramName(kv.Key)
		if err != nil {
			return nil, err
		}
		if _, dup := params[name]; dup {
			return nil, fmt.Errorf("parameter %q is given twice", name)
		}
		v, err := paramValue(kv.Value)
		if err != nil {
			return nil, fmt.Errorf("parameter %q: %w", name, err)
		}
		params[name] = v
	}
	return params, nil
}

func paramName(key ast.MapKeyNode) (string, error) {
	var name string
	if s, ok := key.(*ast.StringNode); ok {
		name = s.Value
	} else if t := key.GetToken(); t != nil {
		name = t.Value
	}
	if !vars.ValidName(name) {
		return "", fmt.Errorf("invalid parameter name %q (letters, digits and _)", name)
	}
	return name, nil
}

// paramValue returns the text of a value: scalars as written, objects and lists as JSON.
func paramValue(n ast.Node) (string, error) {
	switch v := n.(type) {
	case *ast.StringNode:
		return v.Value, nil
	case *ast.IntegerNode, *ast.FloatNode, *ast.BoolNode, *ast.InfinityNode, *ast.NanNode:
		return v.GetToken().Value, nil
	case *ast.NullNode:
		return "", errors.New("no value (null); give a value or leave the parameter out")
	}
	var value any
	if err := yaml.NodeToValue(n, &value); err != nil {
		return "", errors.New(yaml.FormatError(err, false, false))
	}
	switch value := value.(type) {
	case nil:
		return "", errors.New("no value (null); give a value or leave the parameter out")
	case string:
		return value, nil
	}
	data, err := json.Marshal(value)
	if err != nil {
		return "", err
	}
	return string(data), nil
}
