package composite

import (
	"net/url"
	"slices"
	"strings"

	"github.com/runnelhq/runnel/internal/action"
	"github.com/runnelhq/runnel/internal/model"
	"github.com/runnelhq/runnel/internal/schema"
)

// Usage is what the composite actions of a plugin use, read from their files without
// running anything (ADR 0034, section Sicherheit): shown before a plugin is trusted.
// type contains no expressions, so the types are complete; hosts are those written in
// the files. Runnel does not enforce them when it runs.
type Usage struct {
	// Types are the action types of the inner steps, sorted.
	Types []string `json:"types"`
	// Highlighted are those that run programs or code or work with files: shell.*,
	// core.script, file.* and archive.*.
	Highlighted []string `json:"highlighted"`
	// Hosts are the fixed hosts of addresses, e.g. graph.microsoft.com, sorted.
	Hosts []string `json:"hosts"`
	// CallerHosts: a host comes from the caller, from a field under with: or a connection.
	CallerHosts bool `json:"callerHosts"`
	// Files is the number of composite actions read (S129d).
	Files int `json:"files"`
}

// urlFields are the fields with an address of the built-in action types.
var urlFields = map[string]string{"http.request": "url"}

// Highlighted reports whether a type runs programs or code or works with files, so
// that the approval of a plugin points it out.
func Highlighted(typ string) bool {
	switch model.TypeNamespace(typ) {
	case "shell", "file", "archive":
		return true
	}
	return typ == "core.script"
}

// Uses returns what the composite actions cs use; reg gives the schemas of the types
// to find their fields of format connection (nil: none known).
func Uses(cs []*model.CompositeAction, reg *action.Registry) Usage {
	types, hosts := map[string]bool{}, map[string]bool{}
	var caller bool
	for _, c := range cs {
		for _, a := range c.Actions {
			types[a.Type] = true
			if usesConnection(a, reg) {
				caller = true
			}
			field, ok := urlFields[a.Type]
			if !ok {
				continue
			}
			s, _ := a.With[field].(string)
			switch host := fixedHost(s); {
			case host != "":
				hosts[host] = true
			case s != "":
				caller = true
			}
		}
	}
	u := Usage{Types: sortedKeys(types), Hosts: sortedKeys(hosts), CallerHosts: caller, Highlighted: []string{}, Files: len(cs)}
	for _, t := range u.Types {
		if Highlighted(t) {
			u.Highlighted = append(u.Highlighted, t)
		}
	}
	return u
}

// usesConnection reports whether the inner step a names a connection: its host comes
// from the caller (a composite action of a plugin gets connections only under with:).
func usesConnection(a model.Action, reg *action.Registry) bool {
	if reg == nil {
		return false
	}
	d, ok := reg.Descriptor(a.Type)
	if !ok || d.Schema == nil {
		return false
	}
	for name, v := range a.With {
		if p, _ := d.Schema.Properties.Lookup(name); p != nil && p.Format == schema.FormatConnection && v != nil && v != "" {
			return true
		}
	}
	return false
}

// fixedHost returns the host of an address written in the file, e.g.
// graph.microsoft.com for https://graph.microsoft.com/v1.0/{{ with.path }}; "" if
// the host is not fixed (an expression before the end of the host, or an address
// relative to a connection).
func fixedHost(s string) string {
	scheme, rest, ok := strings.Cut(s, "://")
	if !ok || !slices.Contains([]string{"http", "https"}, strings.ToLower(scheme)) {
		return ""
	}
	end := strings.IndexAny(rest, "/?#")
	if end < 0 {
		end = len(rest)
	}
	if strings.Contains(rest[:end], "{{") {
		return ""
	}
	u, err := url.Parse(scheme + "://" + rest[:end])
	if err != nil {
		return ""
	}
	return strings.ToLower(u.Hostname())
}
