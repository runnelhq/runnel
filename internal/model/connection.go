package model

import (
	"fmt"
	"slices"
	"strings"
)

// Connections (ADR 0022): reusable settings of a database, server or API in files
// <name>.connection.yaml anywhere in the project (ADR 0032). The fields under with:
// depend on the type; their schema comes from the registry of connection types
// (internal/connection), which also checks them (check.Connections).
const (
	KindConnection = "Connection"
	// ConnectionsDir is the folder runnel init suggests for connections.
	ConnectionsDir = "connections"
)

// Connection is the content of a file <name>.connection.yaml.
type Connection struct {
	Kind       string `yaml:"kind" json:"kind" doc:"Type of the file" schema:"required,enum=Connection"`
	APIVersion string `yaml:"apiVersion" json:"apiVersion" doc:"Version of the file format" schema:"required,enum=runnel/v1"`
	// Name comes from the file name (ADR 0032), used as connection: <name>.
	Name        string         `yaml:"-" json:"name"`
	Description string         `yaml:"description,omitempty" json:"description,omitempty" doc:"What the connection is for, e.g. ERP database, read only"`
	Type        string         `yaml:"type" json:"type" doc:"Kind of connection, e.g. sqlite; it decides the fields under with:" schema:"required,example=sqlite"`
	With        map[string]any `yaml:"with,omitempty" json:"with,omitempty" doc:"Settings of the connection type; differences between environments come from variables, e.g. ${DB_HOST}"`

	src *source
}

// ReadConnection parses and checks a connection file; name is the file (the name of the
// connection comes from it) and is used in messages, e.g. the text shown in the editor.
// The fields under with: are checked against the type by the caller.
func ReadConnection(name string, data []byte) (*Connection, error) {
	src, err := parseSource(name, data)
	if err != nil {
		return nil, err
	}
	c := &Connection{src: src}
	if err := src.decodeBlock(c); err != nil {
		return nil, err
	}
	errs := checkHeader(src, c.Kind, KindConnection, c.APIVersion)
	var nameErrs Errors
	c.Name, nameErrs = blockName(src, KindConnection)
	errs = append(errs, nameErrs...)
	if c.Type == "" {
		errs = append(errs, src.errorf("$", `missing required field "type" (the kind of connection, e.g. sqlite)`))
	}
	errs = append(errs, checkReferenceSyntax(src)...)
	return c, errs.errOrNil()
}

// LoadConnections reads the connection files of a project (*.connection.yaml anywhere in
// it); problems of all files are returned at once as Errors, the connections without
// errors by name.
func LoadConnections(dir string) (map[string]*Connection, error) {
	blocks, err := ScanProject(dir)
	if err != nil {
		return nil, err
	}
	return blocks.LoadConnections()
}

// LoadConnections reads the connection files of the directory.
func (b *Blocks) LoadConnections() (map[string]*Connection, error) {
	list, errs, err := readBlocks(b, KindConnection, ReadConnection)
	if err != nil {
		return nil, err
	}
	out := make(map[string]*Connection, len(list))
	for _, c := range list {
		out[c.Name] = c
	}
	return out, errs.errOrNil()
}

// ErrorAt returns an error at a path of the connection file, e.g. "$.with.path".
func (c *Connection) ErrorAt(path, format string, args ...any) *Error {
	return c.src.errorf(path, format, args...)
}

// WarningAt returns a warning at a path of the connection file.
func (c *Connection) WarningAt(path, format string, args ...any) *Error {
	return c.src.warnf(path, format, args...)
}

// CheckSecrets reports ${secret:…} outside the fields for secrets of the connection type
// (isSecret tells whether a field under with: holds a secret) and secrets whose store
// cannot be read with the given default stores.
func (c *Connection) CheckSecrets(isSecret func(field string) bool, stores []string) Errors {
	return checkSecrets(c.src, func(path string) bool {
		field, ok := strings.CutPrefix(path, "$.with.")
		// A secret field may also be a mapping of texts (e.g. headers): its values count.
		if i := strings.IndexAny(field, ".["); i >= 0 {
			field = field[:i]
		}
		return ok && isSecret != nil && isSecret(field)
	}, stores)
}

// CheckVariables reports references to variables that are not defined in one or more
// of the contexts (warnings), like Workflow.CheckVariables.
func (c *Connection) CheckVariables(contexts []VarContext) Errors {
	return checkVarRefs(c.src, contexts)
}

// File returns the path of the connection file as read.
func (c *Connection) File() string { return c.src.name }

// ConnectionScope returns the variables a connection is resolved with: those of the
// project and the environment (no workflow parameters), with its secret stores (those
// of the store local from local, may be nil).
func ConnectionScope(p *Project, env *Environment, local LocalSecrets) VarContext {
	name := ""
	if env != nil {
		name = env.Name
	}
	return VarContext{Environment: name, Scope: scopeFor(nil, p, env, nil, local)}
}

// ConnectionContexts returns one variable context per environment of the project (or
// only the named one), as VarContexts does for workflows (no local secrets).
func ConnectionContexts(p *Project, only string) ([]VarContext, error) {
	if p == nil {
		return []VarContext{ConnectionScope(nil, nil, nil)}, nil
	}
	names := p.EnvironmentNames()
	if only != "" {
		if _, err := p.SelectEnvironment(only); err != nil {
			return nil, err
		}
		names = []string{only}
	}
	if len(names) == 0 {
		return []VarContext{ConnectionScope(p, nil, nil)}, nil
	}
	out := make([]VarContext, len(names))
	for i, n := range names {
		out[i] = ConnectionScope(p, p.Environments[n], nil)
	}
	return out, nil
}

// UnknownConnection is the message for connection: naming no connection of the project.
func UnknownConnection(p *Project, name string) string {
	names := p.ConnectionNames()
	hint := "the project has no connections"
	if len(names) > 0 {
		hint = "connections: " + strings.Join(names, ", ")
	}
	if p != nil {
		return fmt.Sprintf("connection %q not found (no file %s in the project; %s)", name, FileName(KindConnection, name), hint)
	}
	return fmt.Sprintf("connection %q not found (%s)", name, hint)
}

// ConnectionNames returns the names of the connections of the project, sorted.
func (p *Project) ConnectionNames() []string {
	if p == nil {
		return nil
	}
	names := make([]string, 0, len(p.Connections))
	for n := range p.Connections {
		names = append(names, n)
	}
	slices.Sort(names)
	return names
}
