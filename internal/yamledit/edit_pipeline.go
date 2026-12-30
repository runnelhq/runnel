package yamledit

import (
	"fmt"

	"github.com/runnelhq/runnel/internal/model"
)

// PipelineEdit describes changes made on the editor's canvas of a pipeline (roadmap
// S25a), like WorkflowEdit.
type PipelineEdit struct {
	Move        map[string]model.Point `json:"move,omitempty"`
	Delete      []string               `json:"delete,omitempty"`
	Add         []NewAction            `json:"add,omitempty"`
	Rename      map[string]string      `json:"rename,omitempty"`
	AddLinks    []model.PipelineLink   `json:"addLinks,omitempty"`
	DeleteLinks []int                  `json:"deleteLinks,omitempty"`
	UpdateLinks []PipelineLinkUpdate   `json:"updateLinks,omitempty"`
	// Set changes fields of transforms: copies, distribution, maxErrors or with.<name>.
	Set []SetField `json:"set,omitempty"`
	// SetPipeline changes a field of the pipeline: name, description or settings.*.
	SetPipeline []WorkflowField `json:"setPipeline,omitempty"`
	// Entries changes a parameter (E7c); at most one.
	Entries []EntryEdit `json:"entries,omitempty"`
	// Notes changes the notes on the canvas (E41).
	Notes []NoteEdit `json:"notes,omitempty"`
	// Targets returns the fields of a transform type that name other transforms (format
	// runnel-target, e.g. [else] and [cases * to] of core.switch): Rename changes them
	// too. Set by the server from the registry; nil: none.
	Targets func(typ string) [][]string `json:"-"`
}

// PipelineLinkUpdate changes the type of a link: data or error.
type PipelineLinkUpdate struct {
	Index int             `json:"index"`
	Type  *model.LinkType `json:"type,omitempty"`
}

var (
	transformFields = map[string]bool{"copies": true, "distribution": true, "maxErrors": true}
	pipelineFields  = map[string]bool{"description": true, "settings.batchSize": true,
		"settings.bufferSize": true, "settings.strict": true, "settings.onError": true, "settings.maxErrors": true}
)

// EditPipeline applies an edit to the text of a pipeline file and returns the new text,
// changing only the lines concerned (see EditWorkflow).
func EditPipeline(name string, data []byte, edit PipelineEdit) ([]byte, error) {
	return editText(name, data, func(text []byte) (*graphDoc, *graphEdit, error) {
		d, p, err := pipelineDoc(name, text)
		if d == nil {
			return nil, nil, err
		}
		g := &graphEdit{Move: edit.Move, Delete: edit.Delete, Add: edit.Add, Rename: edit.Rename,
			DeleteLinks: edit.DeleteLinks, Set: edit.Set, SetDoc: edit.SetPipeline, Entries: edit.Entries, Notes: edit.Notes, Targets: edit.Targets}
		for _, l := range edit.AddLinks {
			if err := checkLinkType(l.Type); err != nil {
				return nil, nil, fmt.Errorf("cannot add link from %q to %q: %w", l.From, l.To, err)
			}
			g.AddLinks = append(g.AddLinks, pipelineLinkItem(l))
		}
		if len(edit.UpdateLinks) > 0 {
			g.UpdateLinks = map[int]linkItem{}
		}
		for _, u := range edit.UpdateLinks {
			if u.Index < 0 || u.Index >= len(p.Links) {
				return nil, nil, fmt.Errorf("cannot change link #%d: it does not exist", u.Index+1)
			}
			l := p.Links[u.Index]
			if u.Type != nil {
				if err := checkLinkType(*u.Type); err != nil {
					return nil, nil, fmt.Errorf("cannot change link #%d: %w", u.Index+1, err)
				}
				l.Type = *u.Type
			}
			g.UpdateLinks[u.Index] = pipelineLinkItem(l)
		}
		return d, g, nil
	})
}

// pipelineDoc reads a pipeline for the line editor.
func pipelineDoc(name string, text []byte) (*graphDoc, *model.Pipeline, error) {
	if err := checkLineEnds(string(text)); err != nil {
		return nil, nil, err
	}
	p, err := model.ReadPipeline(name, text)
	if p == nil {
		return nil, nil, err
	}
	d := &graphDoc{noun: "transform", docNoun: "pipeline", stepsKey: "transforms", body: p.Body(),
		stepFields: transformFields, docFields: pipelineFields,
		lists: map[string]int{"parameters": len(p.Parameters)}, params: p.Parameters, notes: p.Notes}
	for _, t := range p.Transforms {
		d.steps = append(d.steps, t.ID)
	}
	for _, l := range p.Links {
		d.links = append(d.links, linkRef{l.From, l.To})
	}
	return d, p, nil
}

func checkLinkType(t model.LinkType) error {
	switch t {
	case "", model.DataLink, model.ErrorLink, model.InfoLink:
		return nil
	}
	return fmt.Errorf("link type %q is not supported here (data, error or info)", t)
}

// pipelineLinkItem writes a pipeline link; "data" is the default and left out.
func pipelineLinkItem(l model.PipelineLink) linkItem {
	item := linkItem{From: l.From, To: l.To}
	if l.Type != "" && l.Type != model.DataLink {
		item.Fields = append(item.Fields, [2]string{"type", string(l.Type)})
	}
	return item
}
