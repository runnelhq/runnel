package model

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

func TestKindAndNameOf(t *testing.T) {
	for file, want := range map[string][2]string{
		"workflows/import-orders.workflow.yaml": {KindWorkflow, "import-orders"},
		`C:\proj\crm\erp.connection.yaml`:       {KindConnection, "erp"},
		"x.pipeline.yaml":                       {KindPipeline, "x"},
		"dev.environment.yaml":                  {KindEnvironment, "dev"},
		"nightly.trigger.yaml":                  {KindTrigger, "nightly"},
		"tests/large-orders.test.yaml":          {KindTest, "large-orders"},
		"plugins/iban/iban.plugin.yaml":         {KindPlugin, "iban"},
		"project.yaml":                          {"", "project"},
		"notes.yaml":                            {"", "notes"},
		"old.yml":                               {"", "old"},
		".workflow.yaml":                        {"", ".workflow"},
		"x.Workflow.yaml":                       {"", "x.Workflow"},
		"readme.txt":                            {"", "readme.txt"},
	} {
		if kind, name := KindOf(file), NameOf(file); kind != want[0] || name != want[1] {
			t.Errorf("%s: kind %q, name %q, want %q, %q", file, kind, name, want[0], want[1])
		}
	}
	for _, k := range blockKinds {
		kind := k.kind
		if got := KindOf(FileName(kind, "a")); got != kind {
			t.Errorf("%s: FileName %s gives kind %q", kind, FileName(kind, "a"), got)
		}
	}
	for name, want := range map[string]bool{"erp": true, "a1-b": true, "1a": false, "Erp": false, "a_b": false, "": false, "a.b": false} {
		if ValidName(name) != want {
			t.Errorf("ValidName(%q) = %v", name, !want)
		}
	}
}

// writeTree writes files (relative paths with "/") into a new folder.
func writeTree(t testing.TB, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, content := range files {
		file := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func blockPaths(bs []Block) string {
	var out []string
	for _, b := range bs {
		out = append(out, b.Kind+":"+b.Name+"="+b.Path)
	}
	return strings.Join(out, " ")
}

func TestScanProject(t *testing.T) {
	dir := writeTree(t, map[string]string{
		"project.yaml":                       "",
		"workflows/import.workflow.yaml":     "",
		"crm/erp.connection.yaml":            "",
		"crm/deep/er/erp.pipeline.yaml":      "", // same name, other kind: fine
		"dev.environment.yaml":               "",
		"crm/nightly.trigger.yaml":           "",
		"notes.yaml":                         "",
		"data/orders.csv":                    "",
		".git/x.workflow.yaml":               "", // hidden folder
		"crm/.draft.workflow.yaml":           "", // hidden file
		"plugins/iban/iban.plugin.yaml":      "",
		"plugins/iban/lib/x.workflow.yaml":   "", // inside a plugin folder: not a block of the project
		"plugins/iban/x.connection.yaml":     "",
		"tools/a.workflow.yaml":              "", // duplicate
		"workflows/sub/a.workflow.yaml":      "", // duplicate
		"workflows/Bad_Name.workflow.yaml":   "", // invalid name
		"workflows/9lives.pipeline.yaml":     "", // invalid name
		"stray.plugin.yaml":                  "", // plugin without a folder
		"plugins/two/a.plugin.yaml":          "",
		"plugins/two/b.plugin.yaml":          "",
		"plugins/two/c.workflow.yaml":        "",
		"plugins/other/nested/n.plugin.yaml": "",
	})
	b, err := ScanProject(dir)
	if err != nil {
		t.Fatal(err)
	}
	want := "Pipeline:erp=crm/deep/er/erp.pipeline.yaml Connection:erp=crm/erp.connection.yaml Trigger:nightly=crm/nightly.trigger.yaml " +
		"Environment:dev=dev.environment.yaml Plugin:iban=plugins/iban/iban.plugin.yaml Plugin:n=plugins/other/nested/n.plugin.yaml " +
		"Workflow:import=workflows/import.workflow.yaml"
	if got := blockPaths(b.All()); got != want {
		t.Errorf("blocks\n got %s\nwant %s", got, want)
	}
	if got := strings.Join(b.Names(KindWorkflow), " "); got != "import" {
		t.Errorf("workflow names %s", got)
	}
	if blk, ok := b.Find(KindConnection, "erp"); !ok || blk.Path != "crm/erp.connection.yaml" {
		t.Errorf("Find erp: %v %v", blk, ok)
	}
	if _, ok := b.Find(KindWorkflow, "a"); ok {
		t.Error("a duplicate name is not found")
	}
	if got := b.File("crm/erp.connection.yaml"); got != filepath.ToSlash(filepath.Join(dir, "crm", "erp.connection.yaml")) {
		t.Errorf("File %s", got)
	}
	// Files lists the files with problems too, for reading.
	files := b.Files(KindWorkflow)
	for i, f := range files {
		files[i] = filepath.ToSlash(strings.TrimPrefix(f, dir+string(filepath.Separator)))
	}
	if got := strings.Join(files, " "); got != "tools/a.workflow.yaml workflows/Bad_Name.workflow.yaml workflows/import.workflow.yaml workflows/sub/a.workflow.yaml" {
		t.Errorf("workflow files %s", got)
	}
	if got := b.Others(KindWorkflow, "a", "tools/a.workflow.yaml"); !slices.Equal(got, []string{"workflows/sub/a.workflow.yaml"}) {
		t.Errorf("Others %v", got)
	}

	all := b.AllErrors().Error()
	for _, want := range []string{
		filepath.ToSlash(filepath.Join(dir, "tools", "a.workflow.yaml")) + `: workflow name "a" is also used by workflows/sub/a.workflow.yaml; names must be unique per kind in the project`,
		filepath.ToSlash(filepath.Join(dir, "workflows", "sub", "a.workflow.yaml")) + `: workflow name "a" is also used by tools/a.workflow.yaml`,
		`Bad_Name.workflow.yaml: invalid workflow name "Bad_Name" in the file name (lowercase letters, digits and -, starting with a letter)`,
		`9lives.pipeline.yaml: invalid pipeline name "9lives" in the file name`,
		"stray.plugin.yaml: a plugin needs a folder of its own, named like the plugin: stray/stray.plugin.yaml",
		"a.plugin.yaml: the folder plugins/two has more than one plugin file (a.plugin.yaml, b.plugin.yaml)",
	} {
		if !strings.Contains(all, want) {
			t.Errorf("problems\n%s\nwant %s", all, want)
		}
	}
	if b.Errors(KindConnection) != nil || len(b.Errors(KindWorkflow)) != 3 || len(b.Errors(KindPipeline)) != 1 {
		t.Errorf("errors by kind: %v", b.AllErrors())
	}
	for _, hidden := range []string{".git", ".draft", "lib/x", "plugins/iban/x.connection", "c.workflow"} {
		if strings.Contains(all+blockPaths(b.All()), hidden) {
			t.Errorf("%s is read", hidden)
		}
	}
}

func TestScanProjectSymlink(t *testing.T) {
	outside := writeTree(t, map[string]string{"x.workflow.yaml": "", "sub/y.workflow.yaml": ""})
	dir := writeTree(t, map[string]string{"a.workflow.yaml": ""})
	if err := os.Symlink(filepath.Join(outside, "x.workflow.yaml"), filepath.Join(dir, "link.workflow.yaml")); err != nil {
		if runtime.GOOS == "windows" {
			t.Skip("symbolic links need a privilege on Windows:", err)
		}
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(outside, "sub"), filepath.Join(dir, "sub")); err != nil {
		t.Fatal(err)
	}
	b, err := ScanProject(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got := blockPaths(b.All()); got != "Workflow:a=a.workflow.yaml" {
		t.Errorf("blocks %s", got)
	}
}

func TestScanProjectLimit(t *testing.T) {
	files := map[string]string{"project.yaml": "kind: Project\napiVersion: runnel/v1\nname: p\n"}
	for i := range 12 {
		files[fmt.Sprintf("d%d/w%d.workflow.yaml", i%3, i)] = ""
	}
	dir := writeTree(t, files)
	defer func(n int) { MaxProjectEntries = n }(MaxProjectEntries)
	MaxProjectEntries = 16 // project.yaml, 3 folders, 12 files
	if _, err := ScanProject(dir); err != nil {
		t.Fatalf("at the limit: %v", err)
	}
	MaxProjectEntries = 10
	_, err := ScanProject(dir)
	if !errors.Is(err, ErrTooManyEntries) || !strings.Contains(err.Error(), "more than 10 (") ||
		!strings.Contains(err.Error(), "move large data folders out of the project folder") {
		t.Errorf("over the limit: %v", err)
	}
	if _, err := LoadProject(dir); !errors.Is(err, ErrTooManyEntries) {
		t.Errorf("LoadProject: %v", err)
	}
	if _, err := ScanProject(filepath.Join(dir, "missing")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("missing folder: %v", err)
	}
}

// The warning comes from half of the limit on and names the largest folder with all its subfolders.
func TestFolderSizeWarning(t *testing.T) {
	files := map[string]string{"project.yaml": "", "workflows/a.workflow.yaml": "", "workflows/b.workflow.yaml": ""}
	for i := range 6 {
		files[fmt.Sprintf("archive/2026/%d/x.csv", i)] = ""
	}
	dir := writeTree(t, files)
	b, err := ScanProject(dir)
	if err != nil {
		t.Fatal(err)
	}
	want := FolderSize{Entries: 18, Largest: "archive", InLargest: 13} // 2026, 6 folders, 6 files
	if b.Size() != want {
		t.Fatalf("size %+v, want %+v", b.Size(), want)
	}
	defer func(n int) { MaxProjectEntries = n }(MaxProjectEntries)
	MaxProjectEntries = 36
	if msg := b.Size().Warning(); msg != "" {
		t.Errorf("at half of the limit: %q", msg)
	}
	MaxProjectEntries = 34
	if msg := b.Size().Warning(); msg != "18 files and folders in the project folder, 13 of them in archive/; no run starts beyond 34: move large data folders out of the project folder" {
		t.Errorf("warning %q", msg)
	}
	if msg := (FolderSize{Entries: 18}).Warning(); !strings.HasPrefix(msg, "18 files and folders in the project folder; ") {
		t.Errorf("without folders: %q", msg)
	}
	var none *Blocks
	if none.Size().Warning() != "" {
		t.Error("nil has a warning")
	}
}

func TestBlocksNil(t *testing.T) {
	var b *Blocks
	if b.All() != nil || b.Of(KindWorkflow) != nil || b.Files(KindTrigger) != nil || b.Names(KindConnection) != nil ||
		b.Errors(KindWorkflow) != nil || b.AllErrors() != nil {
		t.Error("nil blocks")
	}
	if _, ok := b.Find(KindWorkflow, "a"); ok {
		t.Error("nil Find")
	}
}

// The name of a building block comes from its file; the kind must match the ending.
func TestBlockNameFromFile(t *testing.T) {
	const wf = "kind: Workflow\napiVersion: runnel/v1\nactions:\n  - { id: start, type: core.start }\n"
	for file, want := range map[string]string{
		"w/import.workflow.yaml":   "",
		"w/import.yaml":            "", // no ending: name from the base name, not checked
		"w/Import.workflow.yaml":   `w/Import.workflow.yaml: invalid workflow name "Import" in the file name`,
		"w/import.pipeline.yaml":   `w/import.pipeline.yaml:1:7: the file name ends with .pipeline.yaml (a pipeline), but the file is a workflow; rename it to import.workflow.yaml`,
		"w/dev.environment.yaml":   `(an environment), but the file is a workflow`,
		"w/import.connection.yaml": "rename it to import.workflow.yaml",
	} {
		w, err := ReadWorkflow(file, []byte(wf))
		switch {
		case want == "":
			if err != nil || w.Name != NameOf(file) {
				t.Errorf("%s: %v, name %q", file, err, w.Name)
			}
		case err == nil || !containsAny(err.Error(), strings.Split(want, "|")):
			t.Errorf("%s: got %v, want %s", file, err, want)
		}
	}
	_, err := ReadWorkflow("w/erp.workflow.yaml", []byte(wf+"name: other\n"))
	if want := `w/erp.workflow.yaml:5:1: unknown field "name" (the name comes from the file name: erp)`; err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("name field: %v, want %s", err, want)
	}
	// Only the field at the top: name in a parameter is fine.
	if _, err := ReadWorkflow("w/erp.workflow.yaml", []byte(wf+"parameters:\n  - name: A\n")); err != nil {
		t.Errorf("parameter name: %v", err)
	}
}

func containsAny(s string, subs []string) bool {
	return slices.ContainsFunc(subs, func(sub string) bool { return strings.Contains(s, sub) })
}

// BenchmarkScanProject walks a project with a few thousand files in nested folders.
//
//	go test ./internal/model -run XXX -bench ScanProject -benchmem
func BenchmarkScanProject(b *testing.B) {
	files := map[string]string{"project.yaml": ""}
	for d := range 40 {
		for f := range 25 {
			files[fmt.Sprintf("area%d/w%d-%d.workflow.yaml", d, d, f)] = ""
			files[fmt.Sprintf("area%d/data/sub/file%d.csv", d, f)] = ""
			files[fmt.Sprintf("area%d/p%d-%d.pipeline.yaml", d, d, f)] = ""
		}
		files[fmt.Sprintf("area%d/c%d.connection.yaml", d, d)] = ""
		files[fmt.Sprintf("area%d/t%d.trigger.yaml", d, d)] = ""
	}
	dir := writeTree(b, files)
	b.ReportAllocs()
	for b.Loop() {
		blocks, err := ScanProject(dir)
		if err != nil || len(blocks.All()) != 2080 {
			b.Fatal(err, len(blocks.All()))
		}
	}
}

// TestBlocksWithNew: a file about to be created is a block of the copy only, once.
func TestBlocksWithNew(t *testing.T) {
	dir := t.TempDir()
	write := func(rel, content string) {
		p := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("project.yaml", "kind: Project\napiVersion: runnel/v1\nname: p\n")
	write("actions/old.action.yaml", "kind: Action\napiVersion: runnel/v1\nlabel: Old\nactions:\n  - { id: start, type: core.start }\n")
	b, err := ScanProject(dir)
	if err != nil {
		t.Fatal(err)
	}
	text := "kind: Action\napiVersion: runnel/v1\nlabel: New\nactions:\n  - { id: start, type: core.start }\n"
	c, ok := b.WithNew("actions/new.action.yaml", []byte(text))
	if !ok {
		t.Fatal("WithNew refused a new name")
	}
	if _, found := c.Find(KindAction, "new"); !found || len(c.Of(KindAction)) != 2 {
		t.Errorf("the copy has %v", c.Of(KindAction))
	}
	if _, found := b.Find(KindAction, "new"); found || len(b.All()) != 1 {
		t.Errorf("the original changed: %v", b.All())
	}
	cs, errs, err := c.LoadCompositeActions()
	if err != nil || len(errs) > 0 || len(cs) != 2 {
		t.Errorf("load: %d actions, %v, %v", len(cs), errs, err)
	}
	for _, rel := range []string{"other/old.action.yaml", "actions/new.txt", "actions/Bad.action.yaml"} {
		if _, ok := b.WithNew(rel, []byte(text)); ok {
			t.Errorf("WithNew(%s) accepted", rel)
		}
	}
}
