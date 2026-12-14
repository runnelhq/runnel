// Package composite turns composite actions (ADR 0034) into action types: the descriptor
// from the head of the file, and the checks of the content against the action types it
// uses (allowed types, secrets, connections, calls in a circle).
package composite

import (
	"fmt"
	"slices"

	"github.com/runnelhq/runnel/internal/action"
	"github.com/runnelhq/runnel/internal/model"
	"github.com/runnelhq/runnel/internal/schema"
)

// Type returns the type name of a composite action in a namespace, e.g. project.send.
func Type(namespace string, c *model.CompositeAction) string { return namespace + "." + c.Name }

// Descriptor returns the descriptor of the composite action c as type typ: its fields
// under with: as JSON Schema, its outputs, errors, limits and example, like those of a
// built-in action (ADR 0014). A category Runnel does not know is left out.
func Descriptor(c *model.CompositeAction, typ string) action.Descriptor {
	category := c.Category
	if !slices.Contains(action.Categories, category) {
		category = ""
	}
	d := action.Descriptor{
		Type: typ, Kind: "action", Category: category, Label: c.Label, Description: c.Description,
		Schema: Schema(c), Example: c.Example, Internal: c.Internal,
		Reference: action.Reference{Errors: c.Errors, Limits: c.Limits},
	}
	for _, n := range c.OutputNames {
		o := c.Outputs[n]
		typ := o.Type
		if typ == "" {
			typ = "any"
		}
		d.Outputs = append(d.Outputs, action.OutputField{Name: "output." + n, Type: typ, Description: o.Description})
	}
	return d
}

// Schema returns the JSON Schema of the fields under with: in their order.
func Schema(c *model.CompositeAction) *schema.Schema {
	s := &schema.Schema{Schema: schema.Draft, Type: "object", AdditionalProperties: false}
	for _, n := range c.FieldNames {
		f := c.With[n]
		p := &schema.Schema{Type: f.Type, Description: f.Description, Default: f.Default, Enum: f.Enum}
		if p.Type == "" {
			p.Type = "string"
		}
		if f.Example != nil {
			p.Examples = []any{f.Example}
		}
		switch f.Format {
		case "connection":
			p.Format, p.Connection = schema.FormatConnection, f.ConnectionTypes
		case "secret":
			p.Format = schema.FormatSecret
		case "text":
			p.Format = schema.FormatText
		}
		s.Properties = append(s.Properties, schema.Property{Name: n, Schema: p})
		if f.Required {
			s.Required = append(s.Required, n)
		}
	}
	return s
}

// InternalUse is the message for a use of the internal composite action typ (internal:
// true, ADR 0034) outside composite actions of its namespace.
func InternalUse(typ string) string {
	owner := "the plugin " + model.TypeNamespace(typ)
	if model.TypeNamespace(typ) == model.ProjectNamespace {
		owner = "the project"
	}
	return fmt.Sprintf("%s is internal; only composite actions of %s can use it", typ, owner)
}
