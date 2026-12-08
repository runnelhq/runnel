package files

import (
	"net/http"
	"slices"
	"strings"

	"github.com/runnelhq/runnel/internal/model"
	"github.com/runnelhq/runnel/internal/server/reply"
)

// VariablesInfo answers GET /variables (E18a): every variable the project uses as
// ${NAME} or defines, where it is set (project.yaml, each environment) and where it is
// used, for the "Variables" list of the editor (mockup E18).
type VariablesInfo struct {
	Environments       []string       `json:"environments"`
	DefaultEnvironment string         `json:"defaultEnvironment,omitempty"`
	Variables          []VariableInfo `json:"variables"`
	// Truncated is set when files were left out because of the limits.
	Truncated bool `json:"truncated,omitempty"`
}

// VariableInfo is one variable with its definitions and uses.
type VariableInfo struct {
	Name string `json:"name"`
	// Project is the definition in project.yaml; nil if there is none.
	Project *VariableValue `json:"project"`
	// Environments holds the definitions by environment; environments without one are
	// missing from the map.
	Environments map[string]*VariableValue `json:"environments"`
	Uses         []VariableUse             `json:"uses"`
}

// VariableValue is the definition of a variable in a file.
type VariableValue struct {
	// Value is the text as written in the file, with its own ${…} unresolved.
	Value string `json:"value"`
	File  string `json:"file"`
	Line  int    `json:"line"`
}

// VariableUse is a place where a variable is used.
type VariableUse struct {
	File   string `json:"file"`
	Line   int    `json:"line"`
	Column int    `json:"column"`
	// Parameter is set when the file declares a parameter of this name: the use is
	// covered by the parameter and needs no project variable.
	Parameter bool `json:"parameter,omitempty"`
	// Default is set for ${NAME:-text} (K1): the use has a default and needs no variable.
	Default bool `json:"default,omitempty"`
}

// Variables answers GET /variables.
func (api *API) Variables(w http.ResponseWriter, _ *http.Request) {
	info := VariablesInfo{Environments: []string{}, Variables: []VariableInfo{}}
	byName := map[string]*VariableInfo{}
	get := func(name string) *VariableInfo {
		v := byName[name]
		if v == nil {
			v = &VariableInfo{Name: name, Environments: map[string]*VariableValue{}, Uses: []VariableUse{}}
			byName[name] = v
		}
		return v
	}
	if p, _ := api.Proj.Load(); p != nil {
		// A project without environments lists none: [] in JSON, not null (the editor reads the list).
		info.Environments = append(info.Environments, p.EnvironmentNames()...)
		info.DefaultEnvironment = p.DefaultEnvironment
		for name, value := range p.Variables {
			get(name).Project = &VariableValue{Value: value, File: model.ProjectFile, Line: p.VariablePos(name).Line}
		}
		for _, env := range info.Environments {
			e := p.Environments[env]
			file, _ := p.Blocks.Find(model.KindEnvironment, env)
			for name, value := range e.Variables {
				get(name).Environments[env] = &VariableValue{Value: value, File: file.Path, Line: e.VariablePos(name).Line}
			}
		}
	}

	truncated, err := api.Proj.WalkYAML(func(p string, data []byte) {
		uses, params, err := model.ScanVariables(p, data)
		if err != nil {
			return // a broken file has no uses
		}
		for _, u := range uses {
			v := get(u.Name)
			v.Uses = append(v.Uses, VariableUse{File: p, Line: u.Pos.Line, Column: u.Pos.Column, Parameter: slices.Contains(params, u.Name), Default: u.Default})
		}
	})
	if err != nil {
		reply.Err(w, err)
		return
	}
	info.Truncated = truncated
	for _, v := range byName {
		info.Variables = append(info.Variables, *v)
	}
	slices.SortFunc(info.Variables, func(a, b VariableInfo) int { return strings.Compare(a.Name, b.Name) })
	reply.JSON(w, http.StatusOK, info)
}
