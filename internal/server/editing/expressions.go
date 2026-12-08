package editing

import (
	"errors"
	"net/http"
	"path/filepath"
	"slices"
	"strings"

	"github.com/runnelhq/runnel/internal/expr"
	"github.com/runnelhq/runnel/internal/model"
	"github.com/runnelhq/runnel/internal/server/reply"
)

// Expressions is the reference of expressions: their names and functions. The server and
// "runnel catalog --expressions" (roadmap E15a) return it.
type Expressions struct {
	Roots     []expr.Doc `json:"roots"`
	Functions []expr.Doc `json:"functions"`
}

// NewExpressions returns the reference of the built-in names and functions.
func NewExpressions() Expressions {
	return Expressions{Roots: expr.Roots, Functions: expr.Functions}
}

// ExpressionsResponse is the reference for the expression editor (roadmap S35): the
// names and functions of expressions and the variables of the project.
type ExpressionsResponse struct {
	Expressions
	// Variables of the project and the default environment, as written in the files.
	Variables []VariableDoc `json:"variables"`
}

// VariableDoc is a variable of the project with its value and the file that sets it.
type VariableDoc struct {
	Name  string `json:"name"`
	Value string `json:"value"`
	// Source is the file that sets the value, e.g. "project.yaml" or "environments/dev.environment.yaml".
	Source string `json:"source"`
}

// ServeExpressions answers GET /expressions with the reference and the variables of the project.
func (api *API) ServeExpressions(w http.ResponseWriter, _ *http.Request) {
	res := ExpressionsResponse{Expressions: NewExpressions(), Variables: []VariableDoc{}}
	p, err := api.Proj.Load()
	var diags model.Errors
	if errors.As(err, &diags) && diags.HasErrors() || err != nil && !errors.As(err, &diags) {
		// Without a readable project there are no variables; the editor still gets the rest.
		reply.JSON(w, http.StatusOK, res)
		return
	}
	vars := map[string]VariableDoc{}
	// The built-in folder of the project (ADR 0020); project and environment may override it.
	if dir, err := filepath.Abs(api.Proj.Dir); err == nil {
		vars[model.ProjectDirVariable] = VariableDoc{Name: model.ProjectDirVariable, Value: dir, Source: "built-in"}
	}
	for name, v := range p.Variables {
		vars[name] = VariableDoc{Name: name, Value: v, Source: model.ProjectFile}
	}
	if env, err := p.SelectEnvironment(""); err == nil && env != nil {
		file, _ := p.Blocks.Find(model.KindEnvironment, env.Name)
		for name, v := range env.Variables {
			vars[name] = VariableDoc{Name: name, Value: v, Source: file.Path}
		}
	}
	for _, v := range vars {
		res.Variables = append(res.Variables, v)
	}
	slices.SortFunc(res.Variables, func(a, b VariableDoc) int { return strings.Compare(a.Name, b.Name) })
	reply.JSON(w, http.StatusOK, res)
}
