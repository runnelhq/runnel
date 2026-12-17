package templates

import (
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/goccy/go-yaml"
)

// Template is a template with the content of its files, as GET /templates/{id} returns it.
type Template struct {
	Summary
	// Recipe is recipe.md: what the template is for and what to set up afterwards.
	Recipe string `json:"recipe"`
	// Files are the files it creates, with paths relative to the project that contain {name}.
	Files []Content `json:"files"`
	// Variables are the variables it needs in project.yaml.
	Variables []Variable `json:"variables"`
	// Main is the file the editor opens after creating: the first workflow, else the
	// first pipeline; empty if there is neither.
	Main string `json:"main,omitempty"`
}

// Content is a file of a template.
type Content struct {
	Path    string `json:"path"`
	Content string `json:"content"`
}

// Variable is a variable a template needs in project.yaml.
type Variable struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Default     string `json:"default,omitempty"`
}

// templateYAML is template.yaml; fields added later in the catalog are ignored (ADR 0029).
type templateYAML struct {
	ID    string `yaml:"id"`
	Files []struct {
		Path string `yaml:"path"`
	} `yaml:"files"`
	Variables []struct {
		Name        string `yaml:"name"`
		Description string `yaml:"description"`
		Default     any    `yaml:"default"`
	} `yaml:"variables"`
}

var variablePattern = regexp.MustCompile(`^[A-Z][A-Z0-9_]*$`)

// build makes the template of an entry from its files (path in the folder → content),
// checked against template.yaml.
func build(e *Entry, files map[string][]byte) (*Template, error) {
	var ty templateYAML
	if err := yaml.Unmarshal(files[templateFile], &ty); err != nil {
		return nil, fmt.Errorf("template.yaml: %s", yaml.FormatError(err, false, false))
	}
	if ty.ID != e.ID {
		return nil, fmt.Errorf("template.yaml has id %q, index.json %q", ty.ID, e.ID)
	}
	t := &Template{Summary: e.summary(), Recipe: string(files[recipeFile])}
	listed := map[string]bool{}
	for _, f := range ty.Files {
		if !strings.Contains(f.Path, "{name}") {
			return nil, fmt.Errorf("path %q has no {name}", f.Path)
		}
		data, ok := files[filesDir+f.Path]
		if err := checkPath(f.Path); err != nil || !ok || listed[f.Path] {
			return nil, fmt.Errorf("template.yaml lists %q, which is invalid, twice or not in index.json", f.Path)
		}
		listed[f.Path] = true
		t.Files = append(t.Files, Content{Path: f.Path, Content: string(data)})
	}
	for p := range files {
		if strings.HasPrefix(p, filesDir) && !listed[strings.TrimPrefix(p, filesDir)] {
			return nil, fmt.Errorf("index.json lists %q, which template.yaml does not", p)
		}
	}
	if len(t.Files) == 0 {
		return nil, errors.New("template.yaml lists no files")
	}
	if err := checkTriggers(t.Files); err != nil {
		return nil, err
	}
	vars, err := variables(ty)
	if err != nil {
		return nil, err
	}
	t.Variables = vars
	t.Main = mainFile(t.Files)
	return t, nil
}

func variables(ty templateYAML) ([]Variable, error) {
	vars := []Variable{}
	seen := map[string]bool{}
	for _, v := range ty.Variables {
		if !variablePattern.MatchString(v.Name) || seen[v.Name] {
			return nil, fmt.Errorf("invalid or repeated variable %q", v.Name)
		}
		seen[v.Name] = true
		def := ""
		switch d := v.Default.(type) {
		case nil:
		case string:
			def = d
		case map[string]any, []any:
			return nil, fmt.Errorf("variable %s has a default that is not a text", v.Name)
		default:
			def = fmt.Sprint(d)
		}
		vars = append(vars, Variable{Name: v.Name, Description: v.Description, Default: def})
	}
	return vars, nil
}

// mainFile returns the first workflow, else the first pipeline (ADR 0030, Nachtrag "Lösungen").
func mainFile(files []Content) string {
	for _, ending := range []string{".workflow.yaml", ".pipeline.yaml"} {
		for _, f := range files {
			if strings.HasSuffix(f.Path, ending) {
				return f.Path
			}
		}
	}
	return ""
}
