package search

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"testing/fstest"
)

func project() fstest.MapFS {
	return fstest.MapFS{
		"project.yaml":                      {Data: []byte("name: shop\n")},
		"workflows/import.workflow.yaml":    {Data: []byte("actions:\n  - id: read\n    with:\n      path: ${INBOX}/orders-*.csv\n      target: ${INBOX}/archive/ ${inbox}\n")},
		"pipelines/export.pipeline.yaml":    {Data: []byte("transforms:\r\n  - id: write\r\n    path: ${INBOX}/out.csv\r\n")},
		"data/orders.csv":                   {Data: []byte("id;name\n1;Inbox\n")},
		"scripts/util.js":                   {Data: []byte("// INBOX helper\n")},
		".git/config":                       {Data: []byte("INBOX\n")},
		"plugins/faker/faker.exe":           {Data: []byte("INBOX")},
		"data/binary.dat":                   {Data: []byte("INBOX\x00\x01")},
		"data/latin.txt":                    {Data: []byte("Gr\xfc\xdfe INBOX\n")},                     // Windows-1252
		"data/utf16.txt":                    {Data: []byte("\xff\xfeI\x00N\x00B\x00O\x00X\x00\n\x00")}, // UTF-16 LE
		"workflows/sub/deep.workflow.yaml":  {Data: []byte("x: INBOXES\n")},
		"environments/dev.environment.yaml": {Data: []byte("variables:\n  INBOX: C:\\in\n")},
	}
}

func pathsOf(r Result) []string {
	var out []string
	for _, f := range r.Files {
		out = append(out, fmt.Sprintf("%s:%d", f.Path, f.Matches))
	}
	return out
}

func TestSearch(t *testing.T) {
	r, err := Search(context.Background(), project(), Options{Query: "${INBOX}"}, DefaultLimits)
	if err != nil {
		t.Fatal(err)
	}
	// ${inbox} matches without case; hidden folders and binary files are left out.
	if got, want := strings.Join(pathsOf(r), " "), "pipelines/export.pipeline.yaml:1 workflows/import.workflow.yaml:3"; got != want {
		t.Errorf("files = %s, want %s", got, want)
	}
	if r.Matches != 4 || r.Truncated {
		t.Errorf("matches = %d, truncated = %v", r.Matches, r.Truncated)
	}
	l := r.Files[1].Lines[1]
	if l.Line != 5 || l.Text != "      target: ${INBOX}/archive/ ${inbox}" || fmt.Sprint(l.Ranges) != "[[14 22] [32 40]]" {
		t.Errorf("line = %+v", l)
	}
	// CRLF: the line has no \r.
	if l := r.Files[0].Lines[0]; l.Line != 3 || l.Text != "    path: ${INBOX}/out.csv" {
		t.Errorf("CRLF line = %+v", l)
	}
}

func TestSearchOptions(t *testing.T) {
	cases := []struct {
		name string
		o    Options
		want string
	}{
		{"case", Options{Query: "${inbox}", CaseSensitive: true}, "workflows/import.workflow.yaml:1"},
		{"word", Options{Query: "INBOX", Word: true, CaseSensitive: true, Files: "data, scripts"}, "data/latin.txt:1 data/utf16.txt:1 scripts/util.js:1"},
		{"regex", Options{Query: `orders-\*\.csv|out\.csv`, Regex: true}, "pipelines/export.pipeline.yaml:1 workflows/import.workflow.yaml:1"},
		{"include", Options{Query: "inbox", Files: "workflows/**"}, "workflows/import.workflow.yaml:3 workflows/sub/deep.workflow.yaml:1"},
		{"exclude", Options{Query: "inbox", Files: "*.yaml, !workflows/"}, "environments/dev.environment.yaml:1 pipelines/export.pipeline.yaml:1"},
		{"name", Options{Query: "inbox", Files: "*.CSV"}, "data/orders.csv:1"},
		{"backslash", Options{Query: "inbox", Files: `workflows\sub\*`}, "workflows/sub/deep.workflow.yaml:1"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r, err := Search(context.Background(), project(), c.o, DefaultLimits)
			if err != nil {
				t.Fatal(err)
			}
			if got := strings.Join(pathsOf(r), " "); got != c.want {
				t.Errorf("files = %s, want %s", got, c.want)
			}
		})
	}
}

func TestSearchDecodes(t *testing.T) {
	r, err := Search(context.Background(), project(), Options{Query: "GRÜßE", Files: "latin.txt"}, DefaultLimits)
	if err != nil || r.Matches != 1 || r.Files[0].Lines[0].Text != "Grüße INBOX" {
		t.Fatalf("result = %+v, %v", r, err)
	}
}

func TestSearchLimits(t *testing.T) {
	fsys := fstest.MapFS{}
	for i := range 5 {
		fsys[fmt.Sprintf("f%d.txt", i)] = &fstest.MapFile{Data: []byte(strings.Repeat("a a\n", 3))}
	}
	fsys["big.txt"] = &fstest.MapFile{Data: []byte(strings.Repeat("a", 2000))}
	lim := Limits{FileSize: 1000, Matches: 7, Files: 10, LineLength: 50}
	r, err := Search(context.Background(), fsys, Options{Query: "a"}, lim)
	if err != nil {
		t.Fatal(err)
	}
	if r.Matches != 7 || !r.Truncated || len(r.Files) != 2 || r.Files[1].Matches != 1 {
		t.Errorf("matches limit: %+v", r)
	}
	lim.Matches, lim.Files = 100, 2
	r, _ = Search(context.Background(), fsys, Options{Query: "a"}, lim)
	if len(r.Files) != 2 || !r.Truncated {
		t.Errorf("files limit: %+v", pathsOf(r))
	}
	// The file over FileSize is skipped.
	r, _ = Search(context.Background(), fsys, Options{Query: "a", Files: "big.txt"}, DefaultLimits)
	if r.Matches != 2000 && r.Matches != DefaultLimits.Matches {
		t.Errorf("big file with default limits: %d", r.Matches)
	}
	r, _ = Search(context.Background(), fsys, Options{Query: "a", Files: "big.txt"}, Limits{FileSize: 1000, Matches: 10, Files: 10, LineLength: 50})
	if r.Searched != 0 || r.Matches != 0 {
		t.Errorf("big file searched: %+v", r)
	}
	// A cancelled context stops at once.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	r, _ = Search(ctx, fsys, Options{Query: "a"}, DefaultLimits)
	if !r.Truncated || r.Searched != 0 {
		t.Errorf("cancelled: %+v", r)
	}
}

func TestLongLine(t *testing.T) {
	line := strings.Repeat("x", 500) + "ÄNDERUNG" + strings.Repeat("y", 500) + "änderung"
	r, err := Search(context.Background(), fstest.MapFS{"a.txt": {Data: []byte(line)}}, Options{Query: "änderung"}, Limits{FileSize: 1 << 20, Matches: 10, Files: 10, LineLength: 60})
	if err != nil {
		t.Fatal(err)
	}
	l := r.Files[0].Lines[0]
	if r.Matches != 2 || l.Offset != 490 || len([]rune(l.Text)) != 60 || fmt.Sprint(l.Ranges) != "[[10 18]]" || l.Text[10:10+len("ÄNDERUNG")] != "ÄNDERUNG" {
		t.Errorf("line = %+v", l)
	}
}

func TestUTF16Positions(t *testing.T) {
	r, _ := Search(context.Background(), fstest.MapFS{"a.txt": {Data: []byte("😀 abc")}}, Options{Query: "abc"}, DefaultLimits)
	if got := fmt.Sprint(r.Files[0].Lines[0].Ranges); got != "[[3 6]]" {
		t.Errorf("ranges = %s, want [[3 6]] (the emoji counts 2)", got)
	}
}

func TestEmptyMatchesIgnored(t *testing.T) {
	r, err := Search(context.Background(), fstest.MapFS{"a.txt": {Data: []byte("bbb\nab\n")}}, Options{Query: "a*", Regex: true}, DefaultLimits)
	if err != nil || r.Matches != 1 || r.Files[0].Lines[0].Line != 2 {
		t.Errorf("result = %+v, %v", r, err)
	}
}

func TestQueryErrors(t *testing.T) {
	for _, o := range []Options{
		{Query: ""},
		{Query: strings.Repeat("a", MaxQuery+1)},
		{Query: "a\nb"},
		{Query: "(", Regex: true},
		{Query: "a", Files: "[x"},
		{Query: "a", Files: strings.Repeat("a,", MaxPatterns+1)},
	} {
		_, err := Search(context.Background(), project(), o, DefaultLimits)
		if _, ok := errors.AsType[*ErrQuery](err); !ok {
			t.Errorf("%q / %q: err = %v, want ErrQuery", o.Query, o.Files, err)
		}
	}
	_, err := Compile(Options{Query: "(", Regex: true})
	if err == nil || err.Error() != "invalid regular expression: missing closing )" {
		t.Errorf("message = %v", err)
	}
}

func TestFilter(t *testing.T) {
	cases := []struct {
		filter, path string
		want         bool
	}{
		{"", "a/b.yaml", true},
		{"*.yaml", "a/b.yaml", true},
		{"*.yaml", "a/b.csv", false},
		{"data", "data/x/y.csv", true},
		{"data", "x/data", true},
		{"data", "database/x", false},
		{"workflows/**", "workflows/a.yaml", true},
		{"workflows/**", "workflows/sub/a.yaml", true},
		{"workflows/**", "pipelines/a.yaml", false},
		{"**/*.csv", "a/b/c.csv", true},
		{"**/*.csv", "c.csv", true},
		{"a/**/c/*.txt", "a/c/x.txt", true},
		{"a/**/c/*.txt", "a/b/b/c/x.txt", true},
		{"a/**/c/*.txt", "a/b/b/c/d/x.txt", false},
		{"!data", "data/x.csv", false},
		{"!data", "x.csv", true},
		{"*.yaml, !environments/", "environments/dev.environment.yaml", false},
		{"Workflows/*.YAML", "workflows/a.yaml", true},
		{"./scripts/", "scripts/u.js", true},
	}
	for _, c := range cases {
		f, err := ParseFilter(c.filter)
		if err != nil {
			t.Fatalf("%q: %v", c.filter, err)
		}
		if got := f.Match(c.path); got != c.want {
			t.Errorf("%q on %s = %v, want %v", c.filter, c.path, got, c.want)
		}
	}
}

func FuzzFilter(f *testing.F) {
	for _, s := range []string{"", "*.yaml", "!data, workflows/**", "a/**/b/**/c", "[a-", `\x\`, "**/**/**"} {
		f.Add(s, "a/b/c.yaml")
	}
	f.Fuzz(func(t *testing.T, filter, p string) {
		flt, err := ParseFilter(filter)
		if err != nil {
			if _, ok := errors.AsType[*ErrQuery](err); !ok {
				t.Fatalf("not an ErrQuery: %v", err)
			}
			return
		}
		_ = flt.Match(p)
	})
}

func FuzzSearch(f *testing.F) {
	for _, s := range []string{"a", "(?i)x", `\b`, "a*", "ä", ".*"} {
		f.Add(s, true, "abc\nä😀a\r\nxyz", 20)
	}
	f.Fuzz(func(t *testing.T, q string, regex bool, text string, lineLen int) {
		if lineLen < 1 || lineLen > 1000 {
			return
		}
		lim := Limits{FileSize: 1 << 20, Matches: 50, Files: 5, LineLength: lineLen}
		r, err := Search(context.Background(), fstest.MapFS{"a.txt": {Data: []byte(text)}}, Options{Query: q, Regex: regex}, lim)
		if err != nil {
			return
		}
		for _, file := range r.Files {
			for _, l := range file.Lines {
				n := utf16Len(l.Text)
				for _, rg := range l.Ranges {
					if rg[0] < 0 || rg[1] > n || rg[0] >= rg[1] {
						t.Fatalf("range %v outside %q", rg, l.Text)
					}
				}
			}
		}
	})
}

func BenchmarkSearch(b *testing.B) {
	fsys := fstest.MapFS{}
	line := "      path: ${INBOX}/orders-${MONTH}.csv # a comment with some more words\n"
	for i := range 300 {
		fsys[fmt.Sprintf("workflows/w%03d.workflow.yaml", i)] = &fstest.MapFile{Data: []byte(strings.Repeat(line, 200))}
	}
	for _, o := range []Options{{Query: "${MONTH}"}, {Query: "inbox", Word: true}, {Query: `orders-\$\{\w+\}`, Regex: true}} {
		b.Run(o.Query, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				if _, err := Search(context.Background(), fsys, o, DefaultLimits); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
