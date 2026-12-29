package transfer

import (
	"bytes"
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/runnelhq/runnel/internal/action"
	"github.com/runnelhq/runnel/internal/connections"
	"github.com/runnelhq/runnel/internal/paths"
)

// localFolder returns a context with a project folder and the fields of a local connection
// to data/partner in it, which does not exist yet.
func localFolder(t *testing.T) (ctx context.Context, project string, conn map[string]any) {
	t.Helper()
	project = t.TempDir()
	return paths.WithBase(context.Background(), project), project, map[string]any{"type": connections.TypeLocal, "path": "data/partner"}
}

// symlink creates a link or skips the test where the user may not (Windows).
func symlink(t *testing.T, target, link string) {
	t.Helper()
	if err := os.Symlink(target, link); err != nil {
		if runtime.GOOS == "windows" {
			t.Skipf("links need a privilege: %v", err)
		}
		t.Fatal(err)
	}
}

// The same round trip as against the real servers.
func TestLocalRoundTrip(t *testing.T) {
	roundTrip(t, map[string]any{"type": connections.TypeLocal, "path": t.TempDir()}, "/exchange", true)
}

// Upload, list, move, wait, exists and delete with a folder that the first action creates.
func TestLocalActions(t *testing.T) {
	ctx, project, conn := localFolder(t)
	server := filepath.Join(project, "data", "partner")
	writeFile(t, project, "outbox/a.csv", "a")
	writeFile(t, project, "outbox/b.csv", "b")
	run := func(def action.Definition, with map[string]any) (any, []string) {
		t.Helper()
		res, logs, err := execute(ctx, t, def, conn, with)
		if err != nil {
			t.Fatalf("%s: %v", def.Type, err)
		}
		return res.Output, logs
	}
	out, logs := run(uploadDefinition, map[string]any{"source": "outbox/*.csv", "target": "/in/"})
	if !reflect.DeepEqual(out, []any{"/in/a.csv", "/in/b.csv"}) || read(t, server, "in/a.csv") != "a" {
		t.Errorf("upload: %v", out)
	}
	if last := logs[len(logs)-1]; last != "uploaded 2 files to /in/ on local folder data/partner" {
		t.Errorf("log: %q", last)
	}
	// "in" and "/in" are the same folder.
	if out, _ := run(listDefinition, map[string]any{"folder": "in", "pattern": "a*"}); len(out.([]any)) != 1 {
		t.Errorf("list: %v", out)
	}
	run(moveDefinition, map[string]any{"source": "/in/*.csv", "target": "/done/"})
	if out, _ := run(waitDefinition, map[string]any{"path": "/done/*.csv", "interval": "1s"}); !reflect.DeepEqual(out, []any{"/done/a.csv", "/done/b.csv"}) {
		t.Errorf("wait: %v", out)
	}
	// ifExists and the replacement in one step.
	writeFile(t, project, "outbox/a.csv", "new")
	if _, _, err := execute(ctx, t, uploadDefinition, conn, map[string]any{"source": "outbox/a.csv", "target": "/done/"}); err == nil || !strings.Contains(err.Error(), `"/done/a.csv" already exists on the server`) {
		t.Errorf("ifExists fail: %v", err)
	}
	run(uploadDefinition, map[string]any{"source": "outbox/a.csv", "target": "/done/", "ifExists": "replace"})
	if read(t, server, "done/a.csv") != "new" {
		t.Error("not replaced")
	}
	run(deleteDefinition, map[string]any{"path": "/done", "recursive": true})
	if _, _, err := execute(ctx, t, existsDefinition, conn, map[string]any{"path": "/done"}); err == nil || !strings.Contains(err.Error(), `no file or folder matches "/done"`) {
		t.Errorf("exists after delete: %v", err)
	}
	if got := tempFiles(t, project); len(got) != 0 {
		t.Errorf("temporary files: %v", got)
	}
}

// No path leads out of the folder: neither .. nor a link, also as a folder on the way.
func TestLocalPaths(t *testing.T) {
	ctx, project, conn := localFolder(t)
	server := filepath.Join(project, "data", "partner")
	writeFile(t, server, "in/a.csv", "a")
	writeFile(t, project, "data/secret.csv", "s")
	writeFile(t, project, "x.csv", "x")

	for _, p := range []string{"../secret.csv", "/../secret.csv", "in/../../secret.csv", "../*.csv"} {
		if _, _, err := execute(ctx, t, downloadDefinition, conn, map[string]any{"source": p, "target": "inbox/"}); err == nil || !strings.Contains(err.Error(), "leads out of the folder") {
			t.Errorf("download %s: %v", p, err)
		}
	}
	if _, _, err := execute(ctx, t, uploadDefinition, conn, map[string]any{"source": "x.csv", "target": "/../up/"}); err == nil || !strings.Contains(err.Error(), "leads out of the folder") {
		t.Errorf("upload: %v", err)
	}
	// An absolute path starts at the folder, not at the computer.
	if _, _, err := execute(ctx, t, downloadDefinition, conn, map[string]any{"source": "/in/../in/a.csv", "target": "inbox/"}); err != nil {
		t.Errorf("inside: %v", err)
	}
	if _, _, err := execute(ctx, t, downloadDefinition, conn, map[string]any{"source": filepath.ToSlash(filepath.Join(project, "x.csv")), "target": "inbox/"}); err == nil {
		t.Error("an absolute path of the computer was read")
	}

	symlink(t, filepath.Join("..", ".."), filepath.Join(server, "out"))
	symlink(t, filepath.Join("..", "secret.csv"), filepath.Join(server, "secret.csv"))
	symlink(t, project, filepath.Join(server, "abs"))
	symlink(t, "in", filepath.Join(server, "inner"))
	for _, p := range []string{"/out/x.csv", "/secret.csv", "/abs/x.csv", "/out/*.csv"} {
		if _, _, err := execute(ctx, t, downloadDefinition, conn, map[string]any{"source": p, "target": "inbox/", "ifExists": "replace"}); err == nil || !strings.Contains(err.Error(), "leads out of the folder") {
			t.Errorf("download %s: %v", p, err)
		}
	}
	for def, with := range map[*action.Definition]map[string]any{
		&uploadDefinition: {"source": "x.csv", "target": "/out/up/"},
		&mkdirDefinition:  {"path": "/out/up"},
		&deleteDefinition: {"path": "/out/x.csv"},
		&moveDefinition:   {"source": "/in/a.csv", "target": "/out/a.csv"},
	} {
		if _, _, err := execute(ctx, t, *def, conn, with); err == nil || !strings.Contains(err.Error(), "leads out of the folder") {
			t.Errorf("%s: %v", def.Type, err)
		}
	}
	// A link inside works; deleting a link that leads out deletes the link, not its target.
	if _, _, err := execute(ctx, t, downloadDefinition, conn, map[string]any{"source": "/inner/a.csv", "target": "inbox/", "ifExists": "replace"}); err != nil {
		t.Errorf("link inside: %v", err)
	}
	if _, _, err := execute(ctx, t, deleteDefinition, conn, map[string]any{"path": "/out"}); err != nil {
		t.Errorf("delete the link: %v", err)
	}
	if read(t, project, "x.csv") != "x" || read(t, project, "data/secret.csv") != "s" || read(t, server, "in/a.csv") != "a" {
		t.Error("something outside changed")
	}
}

// Two names of one file are not moved onto each other.
func TestLocalSameFile(t *testing.T) {
	ctx, project, conn := localFolder(t)
	server := filepath.Join(project, "data", "partner")
	writeFile(t, server, "a.csv", "a")
	symlink(t, "a.csv", filepath.Join(server, "b.csv"))
	_, _, err := execute(ctx, t, moveDefinition, conn, map[string]any{"source": "/b.csv", "target": "/a.csv", "ifExists": "replace"})
	if err == nil || !strings.Contains(err.Error(), "are the same") || read(t, server, "a.csv") != "a" {
		t.Errorf("%v", err)
	}
}

// The names of devices and streams of files are refused under Windows.
func TestLocalWindowsNames(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("only Windows reserves names")
	}
	ctx, project, conn := localFolder(t)
	writeFile(t, project, "x.csv", "x")
	for _, name := range []string{"NUL", "con.txt", "in/COM1", "a.csv:stream", `in\a.csv`, `..\a.csv`} {
		if _, _, err := execute(ctx, t, uploadDefinition, conn, map[string]any{"source": "x.csv", "target": "/" + name}); err == nil || !strings.Contains(err.Error(), "is not allowed as a file name on Windows") {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// A missing folder is created inside the project folder by a run, never by the test of the
// connection; outside it is an error.
func TestLocalMissingFolder(t *testing.T) {
	ctx, project, conn := localFolder(t)
	outside := t.TempDir()
	if msg, err := Check(ctx, resolved(conn)); err != nil || msg != "the folder data/partner does not exist yet; a run creates it" {
		t.Errorf("%q %v", msg, err)
	}
	if _, err := os.Stat(filepath.Join(project, "data")); !errors.Is(err, fs.ErrNotExist) {
		t.Error("the test of the connection created the folder")
	}
	if _, _, err := execute(ctx, t, listDefinition, conn, map[string]any{"folder": "/"}); err != nil {
		t.Errorf("list: %v", err)
	}
	if msg, err := Check(ctx, resolved(conn)); err != nil || msg != "the folder data/partner can be read; it has 0 entries" {
		t.Errorf("%q %v", msg, err)
	}
	writeFile(t, project, "file", "f")
	missing := filepath.Join(outside, "gone")
	for p, want := range map[string]string{
		missing:       "Runnel creates it only inside the project folder",
		"../nowhere1": "Runnel creates it only inside the project folder",
		"file":        `cannot open the folder "file"`,
		" ":           "path is empty",
	} {
		c := map[string]any{"type": connections.TypeLocal, "path": p}
		_, cerr := Check(ctx, resolved(c))
		_, _, err := execute(ctx, t, listDefinition, c, map[string]any{"folder": "/"})
		for _, e := range []error{cerr, err} {
			if e == nil || !strings.Contains(e.Error(), want) {
				t.Errorf("%s: %v", p, e)
			}
		}
	}
	// Without a project folder nothing is created.
	if _, err := Check(context.Background(), resolved(map[string]any{"type": connections.TypeLocal, "path": missing})); err == nil {
		t.Error("no error without a project")
	}

	// The folder itself may be a link; one that leads out of the project creates nothing there.
	symlink(t, outside, filepath.Join(project, "share"))
	c := map[string]any{"type": connections.TypeLocal, "path": "share/gone"}
	_, cerr := Check(ctx, resolved(c))
	_, _, err := execute(ctx, t, listDefinition, c, map[string]any{"folder": "/"})
	for _, e := range []error{cerr, err} {
		if e == nil || !strings.Contains(e.Error(), "only inside the project folder") {
			t.Errorf("behind a link: %v", e)
		}
	}
	if _, err := os.Stat(missing); !errors.Is(err, fs.ErrNotExist) {
		t.Error("a folder was created outside")
	}
	c["path"] = "share"
	if _, _, err := execute(ctx, t, listDefinition, c, map[string]any{"folder": "/"}); err != nil {
		t.Errorf("the folder is a link: %v", err)
	}
}

// A folder is not transferred into itself, which would find its own copies without end.
func TestLocalIntoItself(t *testing.T) {
	ctx, project, conn := localFolder(t)
	writeFile(t, project, "data/partner/in/a.csv", "a")
	for def, with := range map[*action.Definition]map[string]any{
		&uploadDefinition:   {"source": "data", "target": "/copy"},
		&downloadDefinition: {"source": "/", "target": "data/partner/in/copy"},
	} {
		if _, _, err := execute(ctx, t, *def, conn, with); err == nil || !strings.Contains(err.Error(), "into itself") {
			t.Errorf("%s: %v", def.Type, err)
		}
	}
	// Next to each other is fine.
	if _, _, err := execute(ctx, t, uploadDefinition, conn, map[string]any{"source": "data/partner/in", "target": "/copy"}); err != nil {
		t.Errorf("beside: %v", err)
	}
}

// Closing the connection ends a transfer that is running (timeout, cancelled run), and the
// temporary file is removed over a new connection.
func TestLocalClosed(t *testing.T) {
	ctx, project, conn := localFolder(t)
	s, err := connect(ctx, resolved(conn))
	if err != nil {
		t.Fatal(err)
	}
	defer s.close()
	reads := 0
	endless := readerFunc(func(p []byte) (int, error) {
		if reads++; reads == 3 {
			s.closeConn()
		}
		return copy(p, "x"), nil
	})
	if err := s.fs.Create("/a.tmp", endless); !errors.Is(err, fs.ErrClosed) || reads != 3 {
		t.Errorf("%d reads: %v", reads, err)
	}
	if err := s.fs.Retrieve("/a.tmp", io.Discard); err == nil {
		t.Error("read after closing")
	}
	if err := s.removeTemp(ctx, "/a.tmp"); err != nil {
		t.Errorf("removeTemp: %v", err)
	}
	if got := files(t, filepath.Join(project, "data")); len(got) != 0 {
		t.Errorf("left: %v", got)
	}
}

type readerFunc func(p []byte) (int, error)

func (f readerFunc) Read(p []byte) (int, error) { return f(p) }

// Lost tells transfer.wait to connect again when the folder disappears, e.g. a share.
func TestLocalLost(t *testing.T) {
	outside := t.TempDir()
	dir, away := filepath.Join(outside, "share"), filepath.Join(outside, "away")
	writeFile(t, dir, "in/x", "")
	s, err := connect(context.Background(), resolved(map[string]any{"type": connections.TypeLocal, "path": dir}))
	if err != nil {
		t.Fatal(err)
	}
	if s.fs.Lost(errors.New("x")) {
		t.Error("lost while the folder is there")
	}
	s.close()
	if err := os.Rename(dir, away); err != nil {
		t.Fatal(err)
	}
	if !s.fs.Lost(errors.New("x")) {
		t.Error("not lost without the folder")
	}
}

// Rename without replace keeps an existing file.
func TestLocalRename(t *testing.T) {
	ctx, project, conn := localFolder(t)
	server := filepath.Join(project, "data", "partner")
	writeFile(t, server, "a", "a")
	writeFile(t, server, "b", "b")
	s, err := connect(ctx, resolved(conn))
	if err != nil {
		t.Fatal(err)
	}
	defer s.close()
	if err := s.fs.Rename("a", "b", false); !errors.Is(err, fs.ErrExist) || read(t, server, "b") != "b" {
		t.Errorf("%v", err)
	}
	if err := s.fs.Rename("gone", "c", false); !errors.Is(err, fs.ErrNotExist) || strings.Contains(err.Error(), "rename") {
		t.Errorf("%v", err)
	}
	if err := s.fs.Rename("a", "b", true); err != nil || read(t, server, "b") != "a" {
		t.Errorf("%v", err)
	}
	var buf bytes.Buffer
	if err := s.fs.Retrieve("/b", &buf); err != nil || buf.String() != "a" {
		t.Errorf("%q %v", buf.String(), err)
	}
	s.fs.Chtimes("/b", time.Unix(1000, 0))
	if info, err := s.fs.Stat("/b"); err != nil || info.ModTime().Unix() != 1000 {
		t.Errorf("time: %v", err)
	}
}
