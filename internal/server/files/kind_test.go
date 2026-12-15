package files

import "testing"

// TestKind: building blocks by the ending of the file name; tests open as text until the
// editor knows them (ADR 0033).
func TestKind(t *testing.T) {
	for file, want := range map[string]string{
		"workflows/import.workflow.yaml": "workflow",
		"actions/day.action.yaml":        "action",
		"tests/orders.test.yaml":         "other",
		"project.yaml":                   "project",
		"README.md":                      "document",
		"notes.yaml":                     "other",
	} {
		if got := Kind(file); got != want {
			t.Errorf("Kind(%q) = %q, want %q", file, got, want)
		}
	}
}
