package prepare

import (
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/runnelhq/runnel/internal/check"
	"github.com/runnelhq/runnel/internal/connection"
	"github.com/runnelhq/runnel/internal/model"
	"github.com/runnelhq/runnel/internal/vars"
)

// connectionTypes are the connection types of a project: the built-in ones and those of
// its trusted plugins (S49c); the built-in ones without a project.
func connectionTypes(p *model.Project) *connection.Registry {
	if p == nil {
		return check.ConnectionTypes("", nil)
	}
	return check.ConnectionTypes(p.Dir, p.Blocks)
}

// ConnectionResolver resolves the connections of a project for an environment (may be
// nil) outside a run, e.g. for "Detect fields" (S50b), with local as the store local
// (see Spec.Secrets); the mask holds their secrets.
func ConnectionResolver(p *model.Project, env *model.Environment, local model.LocalSecrets) (connection.Resolver, *vars.Mask) {
	mask := &vars.Mask{}
	return connectionResolver(p, env, local, mask), mask
}

// connectionResolver resolves the connections of a run for its environment: variables of
// the project and environment, secrets from the stores of the environment (added to the
// mask of the run, like the values of ${env:…} in the connection, ADR 0022); local is
// the store local.
func connectionResolver(p *model.Project, env *model.Environment, local model.LocalSecrets, mask *vars.Mask) connection.Resolver {
	return func(_ context.Context, name string) (connection.Resolved, error) {
		if p == nil {
			return connection.Resolved{}, connection.ErrNotAvailable
		}
		c := p.Connections[name]
		if c == nil {
			return connection.Resolved{}, fmt.Errorf("%s", model.UnknownConnection(p, name))
		}
		types := connectionTypes(p)
		if err := types.Check(c.Type, c.With); err != nil {
			return connection.Resolved{}, fmt.Errorf("connection %s: %w", name, err)
		}
		scope := model.ConnectionScope(p, env, local).Scope
		scope.LookupSecret = mask.Lookup(scope.LookupSecret)
		with := make(map[string]any, len(c.With))
		for field, v := range c.With {
			expand := scope.Expand
			if types.SecretField(c.Type, field) {
				expand = scope.ExpandSecret
			}
			one := func(key, text string) (string, error) {
				x, err := expand(text)
				if err != nil {
					return "", fmt.Errorf("connection %s: %s: %w", name, key, err)
				}
				maskEnv(mask, text)
				return x, nil
			}
			switch v := v.(type) {
			case string:
				x, err := one(field, v)
				if err != nil {
					return connection.Resolved{}, err
				}
				with[field] = x
			case map[string]any:
				// Mappings of texts, e.g. the headers of an http connection.
				m := make(map[string]any, len(v))
				for k, item := range v {
					text, ok := item.(string)
					if !ok {
						m[k] = item
						continue
					}
					x, err := one(field+"."+k, text)
					if err != nil {
						return connection.Resolved{}, err
					}
					m[k] = x
				}
				with[field] = m
			default:
				with[field] = v
			}
		}
		return connection.Resolved{Name: name, Type: c.Type, With: with}, nil
	}
}

// ResolveConnection resolves one connection of a project for an environment ("" for
// none), e.g. to test it in the editor. The mask holds its secrets and the values of
// ${env:…}, so that messages can be cleaned before they leave.
func ResolveConnection(ctx context.Context, p *model.Project, env, name string, local model.LocalSecrets) (connection.Resolved, *vars.Mask, error) {
	var e *model.Environment
	if env != "" {
		if e = p.Environments[env]; e == nil {
			return connection.Resolved{}, nil, fmt.Errorf("environment %q not found (available: %s)", env, strings.Join(p.EnvironmentNames(), ", "))
		}
	}
	mask := &vars.Mask{}
	c, err := connectionResolver(p, e, local, mask)(ctx, name)
	return c, mask, err
}

// maskEnv adds the values of the environment variables a connection uses to the mask.
func maskEnv(mask *vars.Mask, text string) {
	refs, _ := vars.Parse(text)
	for _, r := range refs {
		if r.Kind == vars.KindEnv {
			mask.Add(os.Getenv(r.Name))
		}
	}
}
