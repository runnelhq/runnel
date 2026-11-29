package model

import "github.com/goccy/go-yaml/ast"

// What the line editor of the editor (internal/yamledit) needs of the files: the parsed
// YAML document and the rules for ids.

// ParseYAML parses data as a single YAML document and returns its body. The problems
// are returned as Errors, as when reading a file.
func ParseYAML(name string, data []byte) (ast.Node, error) {
	src, err := parseSource(name, data)
	if err != nil {
		return nil, err
	}
	return src.body, nil
}

// Body returns the YAML document the workflow was read from; nil if it was not read
// from a file.
func (w *Workflow) Body() ast.Node {
	if w.src == nil {
		return nil
	}
	return w.src.body
}

// Body returns the YAML document the pipeline was read from; nil if it was not read
// from a file.
func (p *Pipeline) Body() ast.Node {
	if p.src == nil {
		return nil
	}
	return p.src.body
}

// ValidID reports whether id is a valid id of an action or a transform (letters,
// digits, - and _, starting with a letter).
func ValidID(id string) bool {
	return idPattern.MatchString(id)
}
