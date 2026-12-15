package testrun

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/runnelhq/runnel/internal/model"
	"github.com/runnelhq/runnel/internal/transform"
)

// Check checks a test against its project without running it (runnel validate, ADR 0033
// section 5): its target exists and, for a pipeline, the transforms it names exist and
// fit what it does with them, and the files of its test data are in the project folder.
// For a workflow, the steps in mocks, allowExternal, ran and skipped and the outputs in
// expect exist. Problems of the pipeline or workflow itself are reported with it.
func Check(t *model.Test, blocks *model.Blocks, reg *transform.Registry) model.Errors {
	if blocks == nil {
		return nil // the project folder cannot be walked: reported with the project
	}
	kind, name := t.Target()
	b, err := blocks.Resolve(kind, name)
	if err != nil {
		return model.Errors{t.ErrorAt(t.TargetField(), "%v", err)}
	}
	errs := checkFiles(t, blocks.Dir)
	if kind == model.KindWorkflow {
		w, err := model.LoadWorkflow(filepath.FromSlash(blocks.File(b.Path)))
		if err != nil {
			return errs // reported with the workflow
		}
		errs = append(errs, (&workflowPlan{test: t}).checkIDs(w)...)
		errs.Sort()
		return errs
	}
	pl, err := model.LoadPipeline(filepath.FromSlash(blocks.File(b.Path)))
	if err != nil {
		return errs // reported with the pipeline
	}
	p := &plan{test: t}
	errs = append(errs, p.checkIDs(pl, reg)...)
	errs.Sort()
	return errs
}

// checkFiles checks that the files of the test data exist in the project folder, also
// through links (os.Root).
func checkFiles(t *model.Test, projectDir string) model.Errors {
	root, err := os.OpenRoot(projectDir)
	if err != nil {
		return nil // reported with the project
	}
	defer func() { _ = root.Close() }()
	var errs model.Errors
	exists := func(path, file string) {
		info, err := root.Stat(filepath.FromSlash(file))
		switch {
		case err == nil && info.IsDir():
			errs = append(errs, t.ErrorAt(path, "%s is a folder, not a file", file))
		case err != nil:
			if pe, ok := errors.AsType[*os.PathError](err); ok {
				err = pe.Err // without the absolute path
			}
			errs = append(errs, t.ErrorAt(path, "%s: %v", file, err))
		}
	}
	for _, part := range []struct {
		name string
		data map[string]model.TestData
	}{{"inputs", t.Inputs}, {"expect", t.ExpectRecords}} {
		for _, id := range sortedKeys(part.data) {
			d := part.data[id]
			if d.File != "" {
				exists(fmt.Sprintf("$.%s.%s.file", part.name, id), d.File)
			}
			if d.Path != "" {
				exists(fmt.Sprintf("$.%s.%s.path", part.name, id), d.Path)
			}
		}
	}
	return errs
}
