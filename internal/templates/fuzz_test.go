package templates

import (
	"os"
	"path/filepath"
	"testing"
)

// FuzzParseIndex reads index.json and template.yaml from the network: neither may panic,
// and an offered template keeps to the limits.
func FuzzParseIndex(f *testing.F) {
	if data, err := os.ReadFile(filepath.Join("testdata", "index.json")); err == nil {
		f.Add(data, []byte(solutionYAML))
	}
	f.Add([]byte(`{"format":1,"templates":[{"id":"a","name":"A","kind":"solution","minVersion":"v1.0.0","files":[]}]}`), []byte("id: a\n"))
	f.Add([]byte(`{"format":2}`), []byte("files: [{path: x}]"))
	f.Fuzz(func(t *testing.T, index, tpl []byte) {
		idx, err := parseIndex(index)
		if err != nil {
			return
		}
		for i := range idx.Templates {
			e := &idx.Templates[i]
			if e.check() != nil {
				continue
			}
			supports("v1.1.0", e.MinVersion)
			var total int64
			files := map[string][]byte{}
			for _, file := range e.Files {
				if file.Size > MaxFile || checkPath(file.Path) != nil {
					t.Fatalf("offered file %+v", file)
				}
				total += file.Size
				files[file.Path] = []byte("kind: Workflow\n")
			}
			if total > MaxTemplate || len(e.Files) > MaxFiles {
				t.Fatalf("offered template over the limits: %d bytes, %d files", total, len(e.Files))
			}
			files[templateFile] = tpl
			if got, err := build(e, files); err == nil {
				for _, c := range got.Files {
					if checkPath(c.Path) != nil {
						t.Fatalf("built path %q", c.Path)
					}
				}
			}
		}
	})
}
