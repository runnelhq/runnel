package cli

import (
	"context"
	"fmt"
	"io"
	"runtime"
	"strings"
	"text/tabwriter"

	"github.com/runnelhq/runnel/internal/actions"
	"github.com/runnelhq/runnel/internal/composite"
	"github.com/runnelhq/runnel/internal/model"
	"github.com/runnelhq/runnel/internal/plugin"
	"github.com/runnelhq/runnel/internal/plugintrust"
)

// pluginEntry is a plugin as runnel plugins shows it (also with --json).
type pluginEntry struct {
	Name      string `json:"name"`
	Version   string `json:"version"`
	Namespace string `json:"namespace"`
	// Program is the program for this computer; empty: none (or composite actions only).
	Program string `json:"program,omitempty"`
	Status  string `json:"status"`
	// Types are those the plugin offers, only when trusted; Error says why they are missing.
	Types []pluginType `json:"types,omitempty"`
	Error string       `json:"error,omitempty"`
	// Composite is what its composite actions use, read from their files (ADR 0034).
	Composite *composite.Usage `json:"composite,omitempty"`

	program string // for the table
	trusted bool
}

// pluginList is the output of runnel plugins --json.
type pluginList struct {
	Plugins []pluginEntry `json:"plugins"`
}

type pluginType struct {
	Type        string `json:"type"`
	Kind        string `json:"kind"`
	Description string `json:"description,omitempty"`
}

func listPlugins(ctx context.Context, out io.Writer, dir string, asJSON bool) error {
	root, plugins, err := projectPlugins(out, dir, nil)
	if err != nil {
		return err
	}
	store, err := trustStore()
	if err != nil {
		return err
	}
	entries := make([]pluginEntry, 0, len(plugins))
	for _, p := range plugins {
		entries = append(entries, describeEntry(ctx, root, p, store))
	}
	if asJSON {
		return writeJSON(out, pluginList{entries})
	}
	if len(entries) == 0 {
		_, _ = fmt.Fprintf(out, "No plugins in %s.\n", displayPath(root))
		return nil
	}
	tw := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "NAME\tVERSION\tNAMESPACE\tPROGRAM\tSTATUS")
	for _, e := range entries {
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\n", e.Name, e.Version, e.Namespace, e.program, e.Status)
	}
	if err := tw.Flush(); err != nil {
		return err
	}
	for _, e := range entries {
		printEntry(out, e)
	}
	return nil
}

// describeEntry collects what runnel plugins shows of p: trusted plugins are started to
// list their types (describe, S49b1); composite actions are read from the files.
func describeEntry(ctx context.Context, root string, p *model.Plugin, store plugintrust.Store) pluginEntry {
	e := pluginEntry{Name: p.Name, Version: p.Version, Namespace: p.Namespace, Status: statusText(store, root, p), program: programText(p)}
	e.Program, _ = p.ExecutableFor("")
	e.trusted = strings.HasPrefix(e.Status, string(plugintrust.Trusted))
	if u, ok, err := plugin.Uses(p, actions.Builtin()); err != nil {
		e.Error = err.Error()
	} else if ok {
		e.Composite = &u
	}
	if !e.trusted {
		return e
	}
	plugin.Forget(p) // started again, not from a cache of this process
	d, hint := plugin.Types(ctx, root, p, store)
	if hint != "" {
		e.Error = hint
		return e
	}
	e.Types = []pluginType{}
	for _, a := range d.Actions {
		e.Types = append(e.Types, pluginType{a.Type, "action", a.Description})
	}
	for _, t := range d.Transforms {
		e.Types = append(e.Types, pluginType{t.Type, "transform", t.Description})
	}
	for _, c := range d.Connections {
		e.Types = append(e.Types, pluginType{c.Type, "connection", c.Description})
	}
	return e
}

// printEntry prints the types of a trusted plugin and what its composite actions use.
func printEntry(out io.Writer, e pluginEntry) {
	if e.trusted {
		_, _ = fmt.Fprintf(out, "\nTypes of %s:\n", e.Name)
		tw := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
		for _, t := range e.Types {
			_, _ = fmt.Fprintf(tw, "  %s\t%s\t%s\n", t.Type, t.Kind, t.Description)
		}
		switch {
		case e.Error != "":
			_, _ = fmt.Fprintf(tw, "  error: %s\n", e.Error)
		case len(e.Types) == 0:
			_, _ = fmt.Fprintln(tw, "  (none)")
		}
		_ = tw.Flush()
	}
	if e.Composite != nil {
		_, _ = fmt.Fprintf(out, "\nComposite actions of %s (read from their files):\n", e.Name)
		printUsage(out, *e.Composite)
	}
}

// printUsage prints the types and hosts the composite actions of a plugin use; types
// that run programs or code or work with files are marked (ADR 0034).
func printUsage(out io.Writer, u composite.Usage) {
	types := make([]string, len(u.Types))
	for i, t := range u.Types {
		types[i] = t
		if composite.Highlighted(t) {
			types[i] += " (!)"
		}
	}
	hosts := append([]string{}, u.Hosts...)
	if u.CallerHosts {
		hosts = append(hosts, "host from the caller")
	}
	if len(hosts) == 0 {
		hosts = []string{"none"}
	}
	_, _ = fmt.Fprintf(out, "  uses:    %s\n  hosts:   %s\n", strings.Join(types, ", "), strings.Join(hosts, ", "))
	if len(u.Highlighted) > 0 {
		_, _ = fmt.Fprintln(out, "  (!) runs programs or code or works with files")
	}
}

// programText is the program of p for this computer as the list shows it.
func programText(p *model.Plugin) string {
	program, ok := p.ExecutableFor("")
	switch {
	case !p.HasProgram():
		return "– (composite actions only)"
	case !ok:
		return "– (none for " + runtime.GOOS + ")"
	}
	return program
}
