package prepare

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/runnelhq/runnel/internal/model"
)

// The cache of checked files: a changed file or project is read again; files with
// errors are not kept.
func TestCache(t *testing.T) {
	data := []byte("kind: Workflow\napiVersion: runnel/v1\nactions:\n  - { id: start, type: core.start }\n")
	w1, _, err := parseWorkflow("c.workflow.yaml", data)
	w2, _, _ := parseWorkflow("c.workflow.yaml", data)
	if err != nil || w1 != w2 {
		t.Errorf("not cached: %v", err)
	}
	w3, _, _ := parseWorkflow("c.workflow.yaml", append(data, "description: changed\n"...))
	if w3 == w1 || w3.Description != "changed" {
		t.Error("changed content not read again")
	}
	broken := []byte("kind: Workflow\napiVersion: runnel/v1\nactions:\n  - { id: a, type: core.log }\nlinks:\n  - { from: a, to: x }\n")
	if _, diags, err := parseWorkflow("b.workflow.yaml", broken); err != nil || !diags.HasErrors() {
		t.Errorf("broken: %v %v", diags, err)
	}
	workflowCache.mu.Lock()
	_, kept := workflowCache.m[contentKey("b.workflow.yaml", broken)]
	workflowCache.mu.Unlock()
	if kept {
		t.Error("a file with errors was cached")
	}

	dir := project(t, map[string]string{"environments/dev.environment.yaml": "kind: Environment\napiVersion: runnel/v1\nvariables: { A: one }\n"})
	p1, err := loadProject(dir, nil)
	p2, _ := loadProject(dir, nil)
	if err != nil || p1 != p2 {
		t.Fatalf("project not cached: %v", err)
	}
	env := filepath.Join(dir, model.EnvironmentsDir, "dev.environment.yaml")
	if err := os.WriteFile(env, []byte("kind: Environment\napiVersion: runnel/v1\nvariables: { A: two }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	later := time.Now().Add(time.Minute)
	_ = os.Chtimes(env, later, later)
	p3, _ := loadProject(dir, nil)
	if p3 == p1 || fmt.Sprint(p3.Environments["dev"].Variables["A"]) != "two" {
		t.Errorf("changed environment not read again: %v", p3.Environments["dev"].Variables)
	}
}
