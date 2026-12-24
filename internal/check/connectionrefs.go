package check

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/runnelhq/runnel/internal/model"
	"github.com/runnelhq/runnel/internal/vars"
)

// envName is the name of a connection in an environment (empty without environments);
// missing is set instead if a variable of the name is not defined there.
type envName struct {
	env, name, missing string
}

// connectionProblem is a problem of a step with its connection, at the YAML path.
type connectionProblem struct {
	path, msg string
	isError   bool
}

// checkConnectionRefs reports connections named by the steps that the project does not
// have or whose type does not fit. A name of variables (connection: ${PARTNER}) is checked
// with its value in every environment, or only in env if set; its problems are warnings
// that name the environment, like a variable that is not defined there: the other
// environments still run. Names only known when the run starts (parameters, also those
// of given, ${env:…} and {{ … }}) get a warning, like dynamic targets.
func checkConnectionRefs(s Steps, p *model.Project, env string, given map[string]string) model.Errors {
	var errs model.Errors
	contexts, _ := model.ConnectionContexts(p, env)
	s.connections(func(i int, path, name string, types []string) {
		if !model.IsDynamic(name) {
			for _, pr := range s.connectionProblems(p, i, path, name, types) {
				at := s.warningAt
				if pr.isError {
					at = s.errorAt
				}
				errs = append(errs, at(pr.path, "%s %q: %s", s.noun, s.ids[i], pr.msg))
			}
			return
		}
		names, ok := s.namesIn(name, contexts, given)
		if !ok {
			errs = append(errs, s.warningAt(path, "%s %q: the connection is only known when the run starts; it is checked then", s.noun, s.ids[i]))
			return
		}
		// The same problem in several environments is reported once.
		envs := map[connectionProblem][]string{}
		var order []connectionProblem
		for _, n := range names {
			var found []connectionProblem
			switch {
			case n.missing == "":
				found = s.connectionProblems(p, i, path, n.name, types)
			case s.list == "transforms": // in workflows CheckVariables reports it
				found = []connectionProblem{{path: path, msg: fmt.Sprintf("the connection is not known: variable %q is not defined", n.missing)}}
			}
			for _, pr := range found {
				if envs[pr] == nil {
					order = append(order, pr)
				}
				envs[pr] = append(envs[pr], n.env)
			}
		}
		for _, pr := range order {
			errs = append(errs, s.warningAt(pr.path, "%s %q: %s%s", s.noun, s.ids[i], inEnvironments(envs[pr]), pr.msg))
		}
	})
	return errs
}

// inEnvironments is the start of a message about some environments, e.g.
// `environments "dev", "prod": `; empty without environments.
func inEnvironments(envs []string) string {
	if len(envs) == 1 && envs[0] == "" {
		return ""
	}
	quoted := make([]string, len(envs))
	for i, e := range envs {
		quoted[i] = fmt.Sprintf("%q", e)
	}
	noun := "environment"
	if len(envs) > 1 {
		noun = "environments"
	}
	return noun + " " + strings.Join(quoted, ", ") + ": "
}

// connectionProblems checks the connection name of step i against the types its field
// accepts and against the step.
func (s Steps) connectionProblems(p *model.Project, i int, path, name string, types []string) []connectionProblem {
	c := p.Connections[name]
	switch {
	case c == nil:
		return []connectionProblem{{path: path, msg: model.UnknownConnection(p, name), isError: true}}
	case len(types) > 0 && !slices.Contains(types, c.Type):
		return []connectionProblem{{path: path, isError: true,
			msg: fmt.Sprintf("connection %q is of type %s; %s needs %s", name, c.Type, s.types[i], strings.Join(types, " or "))}}
	}
	var out []connectionProblem
	for _, pr := range connectionTypes(p).Uses(c.Type, s.types[i], c.With, s.withs[i]) {
		out = append(out, connectionProblem{path: fmt.Sprintf("$.%s[%d].with.%s", s.list, i, pr.Field),
			msg: fmt.Sprintf("connection %q: %s", name, pr.Message), isError: pr.Error})
	}
	return out
}

// namesIn returns what a connection name of variables is in each context. ok is false if
// it is only known when the run starts: it uses a parameter (of the file or given), an
// environment variable of the machine or an expression, or cannot be expanded.
func (s Steps) namesIn(name string, contexts []model.VarContext, given map[string]string) (names []envName, ok bool) {
	refs, err := vars.Parse(name)
	if err != nil {
		return nil, false // reported with the syntax of the file
	}
	for _, r := range refs {
		_, isGiven := given[r.Name]
		if r.Kind != vars.KindVar || isGiven || slices.ContainsFunc(s.params, func(p model.Parameter) bool { return p.Name == r.Name }) {
			return nil, false
		}
	}
	for _, c := range contexts {
		n := envName{env: c.Environment}
		for _, r := range refs {
			if !r.HasDefault && !c.Scope.Has(r.Name) {
				n.missing = r.Name
			}
		}
		if n.missing == "" {
			machine := false
			c.Scope.LookupEnv = func(string) (string, bool) { machine = true; return "", true }
			n.name, err = c.Scope.Expand(name)
			if err != nil || machine || strings.Contains(n.name, "{{") {
				return nil, false
			}
		}
		names = append(names, n)
	}
	return names, len(names) > 0
}

// ConnectionNamesIn calls fn once for every connection the steps name: fixed names and,
// for names of variables, their value in each environment of the project.
func (s Steps) ConnectionNamesIn(p *model.Project, fn func(name string)) {
	contexts, _ := model.ConnectionContexts(p, "")
	found := map[string]bool{}
	s.connections(func(_ int, _, name string, _ []string) {
		if !model.IsDynamic(name) {
			found[name] = true
			return
		}
		names, _ := s.namesIn(name, contexts, nil)
		for _, n := range names {
			if n.missing == "" {
				found[n.name] = true
			}
		}
	})
	for _, name := range slices.Sorted(maps.Keys(found)) {
		fn(name)
	}
}
