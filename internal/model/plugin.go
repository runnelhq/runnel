package model

import (
	"fmt"
	"maps"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
)

// Plugins (ADR 0019): actions and transforms in their own processes, one folder per
// plugin with a file <name>.plugin.yaml, the folder named like the plugin; where the
// folder is in the project is free (ADR 0032). Which types a plugin offers it says
// itself (describe, S49b); the plugin file only names its namespace. A plugin may also
// bring composite actions, files <name>.action.yaml in its folder (ADR 0034); without an
// executable it has only those, and no process starts.

// KindPlugin is the kind of a plugin file.
const KindPlugin = "Plugin"

// pluginOS are the keys of executable as a mapping: the operating systems of Go.
var pluginOS = []string{"darwin", "linux", "windows"}

var (
	pluginNamePattern = regexp.MustCompile(`^[a-z][a-z0-9-]*$`)
	semverPattern     = regexp.MustCompile(`^\d+\.\d+\.\d+(-[0-9A-Za-z.-]+)?(\+[0-9A-Za-z.-]+)?$`)
)

// Plugin is the content of <name>/<name>.plugin.yaml.
type Plugin struct {
	Kind       string `yaml:"kind" json:"kind" doc:"Type of the file" schema:"required,enum=Plugin"`
	APIVersion string `yaml:"apiVersion" json:"apiVersion" doc:"Version of the file format" schema:"required,enum=runnel/v1"`
	// Name comes from the file name (ADR 0032); the folder of the plugin has the same name.
	Name        string `yaml:"-" json:"name"`
	Version     string `yaml:"version" json:"version" doc:"Version of the plugin (SemVer), e.g. 1.2.0" schema:"required,example=1.0.0"`
	Description string `yaml:"description,omitempty" json:"description,omitempty" doc:"What the plugin does"`
	Namespace   string `yaml:"namespace" json:"namespace" doc:"Namespace of the types the plugin offers, e.g. iban for iban.validate; not one of Runnel's own (core, file, http, …)" schema:"required,example=iban"`
	// Executable is a path or a mapping by operating system (windows, linux, darwin); nil
	// for a plugin with composite actions only (ADR 0034).
	Executable any      `yaml:"executable,omitempty" json:"executable,omitempty" doc:"Program of the plugin, relative to its folder (e.g. bin/iban.exe), a command of the computer (e.g. python), or a mapping by operating system: windows, linux, darwin; without it the plugin has only composite actions (files <name>.action.yaml in its folder)"`
	Args       []string `yaml:"args,omitempty" json:"args,omitempty" doc:"Arguments of the program, e.g. [main.py] for a script; files in the folder of the plugin are relative to it"`
	Requires   string   `yaml:"requires,omitempty" json:"requires,omitempty" doc:"Oldest version of Runnel the plugin works with, e.g. >=1.2; an older Runnel does not load the plugin" schema:"example=>=1.2"`

	// Dir is the folder of the plugin.
	Dir string `yaml:"-" json:"-"`

	src *source
}

// ReadPlugin parses and checks a plugin file; name is the path of the file, used in
// messages, for the name of the plugin and to compare it with the folder.
func ReadPlugin(name string, data []byte) (*Plugin, error) {
	src, err := parseSource(name, data)
	if err != nil {
		return nil, err
	}
	p := &Plugin{src: src, Dir: filepath.Dir(filepath.FromSlash(name))}
	if err := src.decodeBlock(p); err != nil {
		return nil, err
	}
	errs := checkHeader(src, p.Kind, KindPlugin, p.APIVersion)
	var nameErrs Errors
	p.Name, nameErrs = blockName(src, KindPlugin)
	errs = append(errs, nameErrs...)
	if folder := filepath.Base(p.Dir); KindOf(name) == KindPlugin && len(nameErrs) == 0 && p.Name != folder {
		errs = append(errs, &Error{File: name, Msg: fmt.Sprintf("the folder of plugin %q must have the same name (it is %q); rename the folder or the file", p.Name, folder)})
	}
	switch {
	case p.Version == "":
		errs = append(errs, src.errorf("$", `missing required field "version" (e.g. 1.0.0)`))
	case !semverPattern.MatchString(p.Version):
		errs = append(errs, src.errorf("$.version", "invalid version %q (expected SemVer, e.g. 1.2.0)", p.Version))
	}
	switch {
	case p.Namespace == "":
		errs = append(errs, src.errorf("$", `missing required field "namespace" (e.g. the name of the plugin)`))
	case !pluginNamePattern.MatchString(p.Namespace):
		errs = append(errs, src.errorf("$.namespace", "invalid namespace %q (lowercase letters, digits and -, starting with a letter)", p.Namespace))
	case p.Namespace == ProjectNamespace:
		errs = append(errs, src.errorf("$.namespace", "namespace %q is reserved for the building blocks of a project", p.Namespace))
	case IsReservedNamespace(p.Namespace):
		errs = append(errs, src.errorf("$.namespace", "namespace %q is reserved for Runnel's own actions and transforms", p.Namespace))
	}
	errs = append(errs, p.checkExecutable()...)
	errs = append(errs, checkRequires(src, p.Requires, "plugin "+strconv.Quote(p.Name))...)
	return p, errs.errOrNil()
}

// checkExecutable checks executable: a text or a mapping by operating system, each a
// path inside the folder of the plugin, an absolute path or a command name.
func (p *Plugin) checkExecutable() Errors {
	var errs Errors
	check := func(path, value string) {
		switch {
		case value == "":
			errs = append(errs, p.src.errorf(path, "executable must not be empty"))
		case !filepath.IsAbs(value) && escapes(value):
			errs = append(errs, p.src.errorf(path, "executable %q must stay inside the folder of the plugin (no ..)", value))
		}
	}
	switch v := p.Executable.(type) {
	case nil: // composite actions only (ADR 0034)
	case string:
		check("$.executable", v)
	case map[string]any:
		if len(v) == 0 {
			errs = append(errs, p.src.errorf("$.executable", "executable needs at least one operating system (%s)", strings.Join(pluginOS, ", ")))
		}
		for _, os := range slices.Sorted(maps.Keys(v)) {
			s, ok := v[os].(string)
			switch {
			case !slices.Contains(pluginOS, os):
				errs = append(errs, p.src.errorf("$.executable."+os, "unknown operating system %q (expected %s)", os, strings.Join(pluginOS, ", ")))
			case !ok:
				errs = append(errs, p.src.errorf("$.executable."+os, "executable for %s must be a text", os))
			default:
				check("$.executable."+os, s)
			}
		}
	default:
		errs = append(errs, p.src.errorf("$.executable", "executable must be a text or a mapping by operating system (%s)", strings.Join(pluginOS, ", ")))
	}
	return errs
}

// escapes reports whether a relative path leaves its folder.
func escapes(rel string) bool {
	clean := filepath.Clean(filepath.FromSlash(rel))
	return clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator))
}

// HasProgram reports whether the plugin has a program (executable); a plugin without one
// has only composite actions and never starts a process (ADR 0034).
func (p *Plugin) HasProgram() bool { return p.Executable != nil }

// ExecutableFor returns the executable of the plugin for an operating system (runtime.GOOS
// if empty); false if the plugin has none for it.
func (p *Plugin) ExecutableFor(goos string) (string, bool) {
	if goos == "" {
		goos = runtime.GOOS
	}
	switch v := p.Executable.(type) {
	case string:
		return v, v != ""
	case map[string]any:
		s, ok := v[goos].(string)
		return s, ok && s != ""
	}
	return "", false
}

// File returns the path of the plugin file as read.
func (p *Plugin) File() string { return p.src.name }

// ErrorAt returns an error at a path of the plugin file.
func (p *Plugin) ErrorAt(path, format string, args ...any) *Error {
	return p.src.errorf(path, format, args...)
}

// LoadPlugins reads the plugins of a project (folders with a *.plugin.yaml anywhere in
// it, ADR 0032). Problems of all plugins are returned at once as Errors, the plugins
// without errors by name; a namespace claimed by two plugins is an error at both, and
// neither is loaded.
func LoadPlugins(dir string) (map[string]*Plugin, error) {
	blocks, err := ScanProject(dir)
	if err != nil {
		return nil, err
	}
	return blocks.LoadPlugins()
}

// LoadPlugins reads the plugins of the directory, see LoadPlugins.
func (b *Blocks) LoadPlugins() (map[string]*Plugin, error) {
	plugins, errs, err := readBlocks(b, KindPlugin, ReadPlugin)
	if err != nil {
		return nil, err
	}
	out := map[string]*Plugin{}
	for _, p := range plugins {
		var others []string
		for _, q := range plugins {
			if q != p && q.Namespace == p.Namespace {
				others = append(others, q.Name)
			}
		}
		if len(others) > 0 {
			errs = append(errs, p.ErrorAt("$.namespace", "namespace %q is also used by plugin %s; each plugin needs its own namespace", p.Namespace, strings.Join(others, ", ")))
			continue
		}
		out[p.Name] = p
	}
	return out, errs.errOrNil()
}

// PluginNames returns the names of the plugins of the project without errors, sorted.
func (p *Project) PluginNames() []string {
	return slices.Sorted(maps.Keys(p.Plugins))
}
