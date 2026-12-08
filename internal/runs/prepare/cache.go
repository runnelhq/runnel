package prepare

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sync"

	"github.com/runnelhq/runnel/internal/model"
)

// The cache of prepared files (roadmap S38b2): the same workflows and pipelines are
// started again and again, e.g. for each request to an http trigger. Parsing and
// checking them is a pure function of their content, so the results are kept by the
// hash of the content; a changed file has another hash and is checked anew. The
// project is kept by the state (size, time) of its files. Only results without errors
// are kept; the cached values are shared and must not be changed.

// maxCached is the number of entries kept per kind; the cache is cleared when full.
const maxCached = 256

type cache[T any] struct {
	mu sync.Mutex
	m  map[string]T
}

func (c *cache[T]) get(key string, load func() (T, error)) (T, error) {
	c.mu.Lock()
	v, ok := c.m[key]
	c.mu.Unlock()
	if ok {
		return v, nil
	}
	v, err := load()
	if err != nil {
		return v, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.m == nil || len(c.m) >= maxCached {
		c.m = map[string]T{}
	}
	c.m[key] = v
	return v, nil
}

// checked is a parsed file without errors and its warnings.
type checked[T any] struct {
	v     T
	diags model.Errors // warnings only
}

var (
	workflowCache cache[checked[*model.Workflow]]
	pipelineCache cache[checked[*model.Pipeline]]
	projectCache  cache[*model.Project]
)

func contentKey(name string, data []byte) string {
	return fmt.Sprintf("%s\x00%x", name, sha256.Sum256(data))
}

// errorsOnly marks results that are not cached: files with errors.
type errorsOnly struct{ diags model.Errors }

func (e errorsOnly) Error() string { return e.diags.Error() }

// parseWorkflow parses and validates a workflow file. err is the error of parsing, or
// the problems found (with warnings) if there are errors; warnings without errors are
// returned with the workflow.
func parseWorkflow(name string, data []byte) (*model.Workflow, model.Errors, error) {
	return parseChecked(&workflowCache, name, data, model.ParseWorkflow)
}

// parsePipeline is parseWorkflow for pipelines.
func parsePipeline(name string, data []byte) (*model.Pipeline, model.Errors, error) {
	return parseChecked(&pipelineCache, name, data, model.ParsePipeline)
}

// parseChecked parses and validates a file with parse, kept in c by its content while it
// has no errors; the results are those of parseWorkflow.
func parseChecked[T interface{ Validate() model.Errors }](c *cache[checked[T]], name string, data []byte, parse func(string, []byte) (T, error)) (T, model.Errors, error) {
	r, err := c.get(contentKey(name, data), func() (checked[T], error) {
		v, err := parse(name, data)
		if err != nil {
			return checked[T]{v: v}, err
		}
		diags := v.Validate()
		if diags.HasErrors() {
			return checked[T]{v: v}, errorsOnly{diags}
		}
		return checked[T]{v: v, diags: diags}, nil
	})
	if e, ok := errors.AsType[errorsOnly](err); ok {
		return r.v, e.diags, nil
	}
	return r.v, slices.Clone(r.diags), err
}

// loadProject loads the project, kept while its files are unchanged: project.yaml, the
// environments, connections and plugin files, and the paths of the other building
// blocks (whose names must be unique, ADR 0032). blocks are those of the project folder
// if known; nil: it is walked.
func loadProject(dir string, blocks *model.Blocks) (*model.Project, error) {
	if blocks == nil || blocks.Dir != dir {
		var err error
		if blocks, err = model.ScanProject(dir); err != nil {
			return model.LoadProject(dir) // the error of the project, e.g. a missing project.yaml
		}
	}
	return projectCache.get(projectStamp(blocks), blocks.LoadProject)
}

// projectStamp describes the state of the files of a project: a hash of the files
// whose content the project holds (with size and time) and of the paths of the others.
func projectStamp(blocks *model.Blocks) string {
	h := sha256.New()
	_, _ = fmt.Fprintf(h, "%s\x00", blocks.Dir)
	stat := func(f string) {
		if info, err := os.Stat(f); err == nil {
			_, _ = fmt.Fprintf(h, "%s %d %d\x00", f, info.Size(), info.ModTime().UnixNano())
		}
	}
	stat(filepath.Join(blocks.Dir, model.ProjectFile))
	for _, kind := range model.BlockKinds() {
		for _, f := range blocks.Files(kind) {
			switch kind {
			case model.KindEnvironment, model.KindConnection, model.KindPlugin:
				stat(f)
			default:
				_, _ = fmt.Fprintf(h, "%s\x00", f)
			}
		}
	}
	return fmt.Sprintf("%x", h.Sum(nil))
}

// ErrHasErrors is returned by ReadParameters for a file that cannot be read as a
// workflow or pipeline; "runnel validate" shows why.
var ErrHasErrors = errors.New("the file has errors")

// ReadParameters reads the workflow or pipeline x of the project in dir and returns its
// parameters and a description for messages, e.g. "workflow import". Errors:
// fs.ErrNotExist, ErrHasErrors or a read error.
func ReadParameters(dir string, x model.Block) ([]model.Parameter, string, error) {
	file := filepath.Join(dir, filepath.FromSlash(x.Path))
	data, err := os.ReadFile(file)
	what := model.KindWord(x.Kind) + " " + x.Name
	if err != nil {
		return nil, what, err
	}
	if x.Kind == model.KindPipeline {
		pl, _, err := parsePipeline(file, data)
		if err != nil {
			return nil, what, ErrHasErrors
		}
		return pl.Parameters, what, nil
	}
	w, _, err := parseWorkflow(file, data)
	if err != nil {
		return nil, what, ErrHasErrors
	}
	return w.Parameters, what, nil
}
