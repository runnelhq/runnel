package transfer

import (
	"context"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/runnelhq/runnel/internal/action"
	"github.com/runnelhq/runnel/internal/connection"
	"github.com/runnelhq/runnel/internal/paths"
)

// Every action names exactly the connection types of backends in its field connection, so
// that the editor and validate offer what connect accepts.
func TestBackendTypesInActions(t *testing.T) {
	r := action.NewRegistry()
	Register(r)
	for _, typ := range r.Types() {
		def, _ := r.Lookup(typ)
		field, ok := reflect.TypeOf(def.Config).FieldByName("Connection")
		if !ok {
			t.Errorf("%s has no field Connection", typ)
			continue
		}
		var got []string
		for opt := range strings.SplitSeq(field.Tag.Get("schema"), ",") {
			if v, ok := strings.CutPrefix(opt, "connection="); ok {
				got = strings.Split(v, "|")
			}
		}
		slices.Sort(got)
		if !slices.Equal(got, Builtin().Types()) {
			t.Errorf("%s: connection=%v, backends have %v", typ, got, Builtin().Types())
		}
		if !strings.Contains(def.Description, "SMB, S3, WebDAV, SharePoint or OneDrive") {
			t.Errorf("%s: description %q does not name all protocols", typ, def.Description)
		}
	}
	_, err := connect(context.Background(), connection.Resolved{Name: "x", Type: "ftpes"})
	if err == nil || err.Error() != "connection x has type ftpes, not ftp, ftps, local, m365, s3, sftp, smb or webdav" {
		t.Errorf("%v", err)
	}
}

// Wildcards ignore case where the server does (m365), and only there.
func TestFoldCase(t *testing.T) {
	g := newGraphServer(t)
	writeFile(t, g.root, "export/A.ZIP", "a")
	writeFile(t, g.root, "export/b.zip", "b")
	writeFile(t, g.root, "export/c.csv", "c")
	ctx := paths.WithBase(context.Background(), t.TempDir())
	out := graphRun(ctx, t, g, existsDefinition, map[string]any{"path": "export/*.zip"})
	if !reflect.DeepEqual(out, []any{"export/A.ZIP", "export/b.zip"}) {
		t.Errorf("exists %v", out)
	}
	out = graphRun(ctx, t, g, listDefinition, map[string]any{"folder": "export", "pattern": "*.Zip"})
	if len(out.([]any)) != 2 {
		t.Errorf("list %v", out)
	}
	srv := newTestServer(t)
	writeFile(t, srv.root, "export/A.ZIP", "a")
	_, _, err := execute(ctx, t, existsDefinition, srv.conn(), map[string]any{"path": "export/*.zip"})
	if err == nil || !strings.Contains(err.Error(), `no file or folder matches "export/*.zip"`) {
		t.Errorf("sftp: %v", err)
	}
}

// Graph looks each folder up once per session, also when many files go into it; deleting
// forgets it.
func TestGraphFolderCache(t *testing.T) {
	g := newGraphServer(t)
	project := t.TempDir()
	ctx := paths.WithBase(context.Background(), project)
	for _, name := range []string{"a.csv", "b.csv", "c.csv", "d.csv"} {
		writeFile(t, project, "out/"+name, name)
	}
	graphRun(ctx, t, g, uploadDefinition, map[string]any{"source": "out/*.csv", "target": "in/2026/12/"})
	// At most twice: before the first file (does the target exist?) and when creating it,
	// not once more for each of the four files.
	for _, level := range []string{"in", "in/2026", "in/2026/12"} {
		if n := len(g.calls(`^GET drives/drv/root:/` + level + `:$`)); n > 2 {
			t.Errorf("%s looked up %d times", level, n)
		}
	}
	if read(t, g.root, "in/2026/12/d.csv") != "d.csv" {
		t.Error("not uploaded")
	}
	f := graphSession(t, g)
	if err := f.MkdirAll("x/y"); err != nil {
		t.Fatal(err)
	}
	if err := f.Remove("x"); err != nil {
		t.Fatal(err)
	}
	if err := f.MkdirAll("x/y"); err != nil {
		t.Fatal(err)
	}
	if info, err := f.Stat("x/y"); err != nil || !info.IsDir() {
		t.Errorf("not created again after delete: %v", err)
	}
}

// A registry is a value: With returns a copy, and connect uses only its own backends.
func TestRegistry(t *testing.T) {
	dialed := ""
	fake := protocol{typ: "fake", caps: Caps{FoldCase: true}, dialFn: func(_ context.Context, c connection.Resolved) (*session, error) {
		dialed = c.Name
		return &session{addr: "fake:1"}, nil
	}}
	base := NewRegistry(protocol{typ: "sftp"})
	more := base.With(fake)
	if got := base.Types(); !slices.Equal(got, []string{"sftp"}) {
		t.Errorf("base changed: %v", got)
	}
	if got := more.Types(); !slices.Equal(got, []string{"fake", "sftp"}) {
		t.Errorf("with: %v", got)
	}
	if b, ok := more.Lookup("fake"); !ok || !b.Caps().FoldCase {
		t.Errorf("lookup: %v %v", b, ok)
	}
	if _, err := base.connect(context.Background(), connection.Resolved{Name: "x", Type: "fake"}); err == nil || err.Error() != "connection x has type fake, not sftp" {
		t.Errorf("unknown type: %v", err)
	}
	s, err := more.connect(context.Background(), connection.Resolved{Name: "x", Type: "fake"})
	if err != nil || dialed != "x" || !s.Caps.FoldCase || s.backend.Type() != "fake" {
		t.Fatalf("connect: %v %q %+v", err, dialed, s)
	}
	s.stop()
	if got := Builtin().Types(); !slices.Equal(got, []string{"ftp", "ftps", "local", "m365", "s3", "sftp", "smb", "webdav"}) {
		t.Errorf("builtin: %v", got)
	}
}
