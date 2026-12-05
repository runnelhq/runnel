package server

import (
	"net/http"
	"path"
	"slices"
	"strings"

	"github.com/runnelhq/runnel/internal/model"
	"github.com/runnelhq/runnel/internal/server/reply"
)

// variablesInfo answers GET /variables (E18a): every variable the project uses as
// ${NAME} or defines, where it is set (project.yaml, each environment) and where it is
// used, for the "Variables" list of the editor (mockup E18).
type variablesInfo struct {
	Environments       []string       `json:"environments"`
	DefaultEnvironment string         `json:"defaultEnvironment,omitempty"`
	Variables          []variableInfo `json:"variables"`
	// Truncated is set when files were left out because of the limits.
	Truncated bool `json:"truncated,omitempty"`
}

type variableInfo struct {
	Name string `json:"name"`
	// Project is the definition in project.yaml; nil if there is none.
	Project *variableValue `json:"project"`
	// Environments holds the definitions by environment; environments without one are
	// missing from the map.
	Environments map[string]*variableValue `json:"environments"`
	Uses         []variableUse             `json:"uses"`
}

type variableValue struct {
	// Value is the text as written in the file, with its own ${…} unresolved.
	Value string `json:"value"`
	File  string `json:"file"`
	Line  int    `json:"line"`
}

type variableUse struct {
	File   string `json:"file"`
	Line   int    `json:"line"`
	Column int    `json:"column"`
	// Parameter is set when the file declares a parameter of this name: the use is
	// covered by the parameter and needs no project variable.
	Parameter bool `json:"parameter,omitempty"`
	// Default is set for ${NAME:-text} (K1): the use has a default and needs no variable.
	Default bool `json:"default,omitempty"`
}

func (s *Server) handleVariables(w http.ResponseWriter, _ *http.Request) {
	info := variablesInfo{Environments: []string{}, Variables: []variableInfo{}}
	byName := map[string]*variableInfo{}
	get := func(name string) *variableInfo {
		v := byName[name]
		if v == nil {
			v = &variableInfo{Name: name, Environments: map[string]*variableValue{}, Uses: []variableUse{}}
			byName[name] = v
		}
		return v
	}
	if p, _ := s.proj.Load(); p != nil {
		// A project without environments lists none: [] in JSON, not null (the editor reads the list).
		info.Environments = append(info.Environments, p.EnvironmentNames()...)
		info.DefaultEnvironment = p.DefaultEnvironment
		for name, value := range p.Variables {
			get(name).Project = &variableValue{Value: value, File: model.ProjectFile, Line: p.VariablePos(name).Line}
		}
		for _, env := range info.Environments {
			e := p.Environments[env]
			for name, value := range e.Variables {
				get(name).Environments[env] = &variableValue{Value: value, File: path.Join(model.EnvironmentsDir, env+".yaml"), Line: e.VariablePos(name).Line}
			}
		}
	}

	truncated, err := s.proj.WalkYAML(func(p string, data []byte) {
		uses, params, err := model.ScanVariables(p, data)
		if err != nil {
			return // a broken file has no uses
		}
		for _, u := range uses {
			v := get(u.Name)
			v.Uses = append(v.Uses, variableUse{File: p, Line: u.Pos.Line, Column: u.Pos.Column, Parameter: slices.Contains(params, u.Name), Default: u.Default})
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
	slices.SortFunc(info.Variables, func(a, b variableInfo) int { return strings.Compare(a.Name, b.Name) })
	reply.JSON(w, http.StatusOK, info)
}
