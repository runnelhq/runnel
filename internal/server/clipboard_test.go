package server

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/runnelhq/runnel/internal/server/editing"
	"github.com/runnelhq/runnel/internal/server/project"
	"github.com/runnelhq/runnel/internal/yamledit"
)

// TestCopyAndPaste: copied actions pasted into the same workflow get new ids (E16).
func TestCopyAndPaste(t *testing.T) {
	_, s := newProject(t)
	rec := do(t, s, "POST", "/api/v1/copy", mustJSON(t, map[string]any{
		"path": "workflows/import.workflow.yaml", "content": workflowYAML, "ids": []string{"start", "greet"}}))
	var clip yamledit.Clip
	if err := json.Unmarshal(rec.Body.Bytes(), &clip); err != nil || rec.Code != http.StatusOK {
		t.Fatalf("copy: status %d: %s", rec.Code, rec.Body)
	}
	if clip.Steps != 2 || clip.Links != 1 || !strings.Contains(clip.Text, "  - { id: greet, type: core.log") {
		t.Errorf("copy: %+v", clip)
	}

	rec = do(t, s, "POST", "/api/v1/workflows/edit", mustJSON(t, map[string]any{
		"path": "workflows/import.workflow.yaml", "content": workflowYAML, "paste": map[string]any{"text": clip.Text}}))
	var res editing.EditResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil || rec.Code != http.StatusOK {
		t.Fatalf("paste: status %d: %s", rec.Code, rec.Body)
	}
	if !strings.Contains(res.Content, "  - { id: greet-2, type: core.log") || !strings.Contains(res.Content, "  - { from: start-2, to: greet-2 }") {
		t.Errorf("paste:\n%s", res.Content)
	}
	if res.Pasted == nil || strings.Join(res.Pasted.IDs, ",") != "start-2,greet-2" || res.Pasted.Links != 1 {
		t.Errorf("pasted = %+v", res.Pasted)
	}
}

// TestCopyPasteActionAPI: actions of a composite action are copied and pasted into it and
// into a workflow.
func TestCopyPasteActionAPI(t *testing.T) {
	_, s := newProject(t)
	const action = "kind: Action\napiVersion: runnel/v1\nlabel: Greet\nactions:\n  - id: start\n    type: core.start\n" +
		"  - id: say\n    type: core.log\n    with:\n      message: hi\nlinks:\n  - { from: start, to: say }\n"
	rec := do(t, s, "POST", "/api/v1/copy", mustJSON(t, map[string]any{
		"path": "actions/greet.action.yaml", "content": action, "ids": []string{"say"}}))
	var clip yamledit.Clip
	if err := json.Unmarshal(rec.Body.Bytes(), &clip); err != nil || rec.Code != http.StatusOK || clip.Steps != 1 || clip.Omitted != 1 {
		t.Fatalf("copy: status %d: %s", rec.Code, rec.Body)
	}
	for _, c := range []struct{ url, path, content, want string }{
		{"/api/v1/actions/edit", "actions/greet.action.yaml", action, "  - id: say-2\n    type: core.log\n"},
		{"/api/v1/workflows/edit", "workflows/import.workflow.yaml", workflowYAML, "  - id: say\n    type: core.log\n"},
	} {
		rec := do(t, s, "POST", c.url, mustJSON(t, map[string]any{"path": c.path, "content": c.content, "paste": map[string]any{"text": clip.Text}}))
		var res editing.EditResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil || rec.Code != http.StatusOK || res.Pasted == nil || !strings.Contains(res.Content, c.want) {
			t.Errorf("%s: status %d: %s, want %q", c.url, rec.Code, rec.Body, c.want)
		}
	}
	expect(t, do(t, s, "POST", "/api/v1/copy", mustJSON(t, map[string]any{
		"path": "actions/greet.action.yaml", "content": "kind: [\n", "ids": []string{"say"}})),
		http.StatusUnprocessableEntity, "prevent copying")
}

// TestPastePipelineAPI: transforms are pasted through the edit API of pipelines.
func TestPastePipelineAPI(t *testing.T) {
	s := pipelineServer(t)
	rec := do(t, s, "POST", "/api/v1/copy", mustJSON(t, map[string]any{
		"path": "pipelines/customers.pipeline.yaml", "content": pipelineYAML, "ids": []string{"active"}}))
	var clip yamledit.Clip
	if err := json.Unmarshal(rec.Body.Bytes(), &clip); err != nil || rec.Code != http.StatusOK {
		t.Fatalf("copy: status %d: %s", rec.Code, rec.Body)
	}
	if clip.Omitted != 1 {
		t.Errorf("omitted = %d, want 1", clip.Omitted)
	}
	rec = do(t, s, "POST", "/api/v1/pipelines/edit", mustJSON(t, map[string]any{
		"path": "pipelines/customers.pipeline.yaml", "content": pipelineYAML,
		"paste": map[string]any{"text": clip.Text, "at": map[string]any{"x": 100, "y": 200}}}))
	var res editing.EditResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil || rec.Code != http.StatusOK {
		t.Fatalf("paste: status %d: %s", rec.Code, rec.Body)
	}
	if !strings.Contains(res.Content, "  - id: active-2\n    type: core.filter\n") {
		t.Errorf("paste:\n%s", res.Content)
	}
	// The target fields of pasted transforms follow renamed ids (from the schema: else).
	text := "transforms:\n  - { id: check, type: core.filter, with: { condition: \"{{ true }}\", else: active } }\n  - { id: active, type: core.dummy }\n"
	rec = do(t, s, "POST", "/api/v1/pipelines/edit", mustJSON(t, map[string]any{
		"path": "pipelines/customers.pipeline.yaml", "content": pipelineYAML, "paste": map[string]any{"text": text}}))
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil || rec.Code != http.StatusOK {
		t.Fatalf("paste: status %d: %s", rec.Code, rec.Body)
	}
	if !strings.Contains(res.Content, "else: active-2 }") {
		t.Errorf("paste with else:\n%s", res.Content)
	}
}

// TestCopyPasteRejected: unknown ids, other files, the wrong kind and oversized text.
func TestCopyPasteRejected(t *testing.T) {
	_, s := newProject(t)
	expect(t, do(t, s, "POST", "/api/v1/copy", mustJSON(t, map[string]any{
		"path": "workflows/import.workflow.yaml", "content": workflowYAML, "ids": []string{"nope"}})),
		http.StatusBadRequest, `cannot copy action \"nope\"`)
	expect(t, do(t, s, "POST", "/api/v1/copy", mustJSON(t, map[string]any{
		"path": "project.yaml", "content": "kind: Project\n", "ids": []string{"a"}})),
		http.StatusBadRequest, "only actions of workflows and composite actions and transforms of pipelines")
	expect(t, do(t, s, "POST", "/api/v1/copy", mustJSON(t, map[string]any{
		"path": "../x.workflow.yaml", "content": workflowYAML, "ids": []string{"start"}})),
		http.StatusBadRequest, "")
	expect(t, do(t, s, "POST", "/api/v1/workflows/edit", mustJSON(t, map[string]any{
		"path": "workflows/import.workflow.yaml", "content": workflowYAML,
		"paste": map[string]any{"text": "transforms:\n  - id: x\n    type: core.dummy\n"}})),
		http.StatusBadRequest, "Transforms can't be pasted into a workflow")
	expect(t, do(t, s, "POST", "/api/v1/workflows/edit", mustJSON(t, map[string]any{
		"path": "workflows/import.workflow.yaml", "content": workflowYAML,
		"paste": map[string]any{"text": strings.Repeat("x", yamledit.MaxPasteSize+1)}})),
		http.StatusBadRequest, "too large")
	big := strings.Repeat("x", project.MaxFileSize+yamledit.MaxPasteSize+64*1024)
	rec := do(t, s, "POST", "/api/v1/workflows/edit", mustJSON(t, map[string]any{
		"path": "workflows/import.workflow.yaml", "content": big, "paste": map[string]any{"text": "x"}}))
	if rec.Code < 400 {
		t.Errorf("oversized request: status %d", rec.Code)
	}
}
