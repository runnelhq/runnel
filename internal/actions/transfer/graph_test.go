package transfer

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/runnelhq/runnel/internal/action"
	"github.com/runnelhq/runnel/internal/paths"
)

// smallGraphParts makes uploads above 1 KiB go through an upload session in parts of
// 640 KiB… scaled down: parts of 1 KiB, so that the tests need no large files.
func smallGraphParts(t *testing.T) {
	t.Helper()
	simple, chunk := graphSimpleUpload, graphChunk
	graphSimpleUpload, graphChunk = 1<<10, 1<<10
	t.Cleanup(func() { graphSimpleUpload, graphChunk = simple, chunk })
}

// Test connection signs in, finds the library by its name and lists its top folder.
func TestGraphCheck(t *testing.T) {
	g := newGraphServer(t)
	writeFile(t, g.root, "a.csv", "1")
	writeFile(t, g.root, "sub/b.csv", "2")
	msg, err := Check(context.Background(), resolved(g.conn()))
	if err != nil || msg != "signed in to contoso.sharepoint.com/sites/finance (Documents) as app-1; folder / has 2 entries" {
		t.Fatalf("%q %v", msg, err)
	}
	// The library by the last part of its address, the default library and a OneDrive.
	for _, fields := range []map[string]any{
		{"library": "shared documents"},
		{"library": nil},
		{"site": "https://contoso.sharepoint.com/sites/finance/Shared%20Documents/Forms/AllItems.aspx", "library": nil},
		{"site": nil, "library": nil, "user": "reports@contoso.com"},
	} {
		if _, err := Check(context.Background(), resolved(change(g.conn(), fields))); err != nil {
			t.Errorf("%v: %v", fields, err)
		}
	}
}

// change returns fields with some changed; nil removes one.
func change(fields, with map[string]any) map[string]any {
	for k, v := range with {
		if v == nil {
			delete(fields, k)
		} else {
			fields[k] = v
		}
	}
	return fields
}

func TestGraphConnectErrors(t *testing.T) {
	g := newGraphServer(t)
	cases := []struct {
		fields map[string]any
		want   string
	}{
		{map[string]any{"clientSecret": "wrong"}, "connection sftp: sign-in at Microsoft Entra failed: token request refused (status 401): invalid_client: AADSTS7000215: Invalid client secret provided."},
		{map[string]any{"library": "Reports"}, `site "contoso.sharepoint.com/sites/finance" has no document library "Reports"; there are: Archive, Documents`},
		{map[string]any{"site": "contoso.sharepoint.com/sites/hr"}, `site "contoso.sharepoint.com/sites/hr" does not exist`},
		{map[string]any{"site": "contoso.sharepoint.com/Shared Documents"}, `site: "contoso.sharepoint.com/Shared Documents" is not a SharePoint site`},
		{map[string]any{"user": "a@contoso.com"}, "set either site or user, not both"},
		{map[string]any{"user": "nobody@contoso.com", "site": nil}, `user "nobody@contoso.com" has no OneDrive or does not exist`},
		{map[string]any{"graphUrl": "http://graph.example.com/v1.0/"}, `graphUrl: "http://graph.example.com/v1.0/" is not an address with https://`},
		{map[string]any{"timeout": "soon"}, `timeout: "soon" is not a duration like 15s`},
	}
	for _, c := range cases {
		_, err := Check(context.Background(), resolved(change(g.conn(), c.fields)))
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%v: %v, want %q", c.fields, err, c.want)
		}
		if err != nil && strings.Contains(err.Error(), graphSecret) {
			t.Errorf("%v: the secret is in the message", c.fields)
		}
	}
	// Without site and user (only for http.request, S94) the test only gets a token; a
	// transfer action fails.
	noLibrary := resolved(change(g.conn(), map[string]any{"site": nil}))
	if msg, err := Check(context.Background(), noLibrary); err != nil || !strings.Contains(msg, "signed in to Microsoft Graph as") || !strings.Contains(msg, "no library was checked") {
		t.Errorf("without site: %q %v", msg, err)
	}
	if _, err := connect(context.Background(), noLibrary); err == nil || !strings.Contains(err.Error(), "set site (a SharePoint site) or user (a OneDrive)") {
		t.Errorf("transfer without site: %v", err)
	}
	bad := resolved(change(g.conn(), map[string]any{"site": nil, "clientSecret": "wrong"}))
	if _, err := Check(context.Background(), bad); err == nil || !strings.Contains(err.Error(), "sign-in at Microsoft Entra failed") || strings.Contains(err.Error(), graphSecret) {
		t.Errorf("token without site: %v", err)
	}
	// A refused sign-in ends transfer.wait at once.
	_, err := Check(context.Background(), resolved(change(g.conn(), map[string]any{"clientSecret": "wrong"})))
	if !refused(err) {
		t.Errorf("not refused: %v", err)
	}
}

// graphRun runs an action against the library and fails the test on an error.
func graphRun(ctx context.Context, t *testing.T, g *graphServer, def action.Definition, with map[string]any) any {
	t.Helper()
	res, _, err := execute(ctx, t, def, g.conn(), with)
	if err != nil {
		t.Fatalf("%s %v: %v", def.Type, with, err)
	}
	return res.Output
}

// Uploads write each file in one step, small ones in one request, larger ones in parts;
// a replaced file is written over (it keeps its versions), nothing is renamed or deleted.
func TestGraphUpload(t *testing.T) {
	smallGraphParts(t)
	g := newGraphServer(t)
	project := t.TempDir()
	ctx := paths.WithBase(context.Background(), project)
	big := strings.Repeat("0123456789", 300) // three parts of 1 KiB
	writeFile(t, project, "out/a.csv", "a")
	writeFile(t, project, "out/big.csv", big)
	writeFile(t, project, "out/empty.csv", "")
	writeFile(t, project, "out/Grüße ö/c.csv", "c")
	old := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	for _, name := range []string{"a.csv", "big.csv"} {
		if err := os.Chtimes(filepath.Join(project, "out", name), old, old); err != nil {
			t.Fatal(err)
		}
	}
	out := graphRun(ctx, t, g, uploadDefinition, map[string]any{"source": "out", "target": "/incoming/2026/"})
	want := []any{"/incoming/2026/out/Grüße ö/c.csv", "/incoming/2026/out/a.csv", "/incoming/2026/out/big.csv", "/incoming/2026/out/empty.csv"}
	if !reflect.DeepEqual(out, want) {
		t.Errorf("output %q", out)
	}
	if read(t, g.root, "incoming/2026/out/big.csv") != big || read(t, g.root, "incoming/2026/out/Grüße ö/c.csv") != "c" {
		t.Error("wrong content")
	}
	for _, name := range []string{"a.csv", "big.csv"} {
		if info, err := os.Stat(filepath.Join(g.root, "incoming", "2026", "out", name)); err != nil || !info.ModTime().Equal(old) {
			t.Errorf("%s: modification time not kept: %v %v", name, info, err)
		}
	}
	if n := len(g.calls(`^PUT .*:/content$`)); n != 3 {
		t.Errorf("%d simple uploads, want 3", n)
	}
	if n := len(g.calls(`createUploadSession$`)); n != 1 {
		t.Errorf("%d upload sessions, want 1", n)
	}
	// Replacing writes over the file.
	writeFile(t, project, "out/a.csv", "new")
	graphRun(ctx, t, g, uploadDefinition, map[string]any{"source": "out/*.csv", "target": "incoming/2026/out", "ifExists": "replace"})
	if read(t, g.root, "incoming/2026/out/a.csv") != "new" || g.replaced["incoming/2026/out/a.csv"] != "replace" || g.replaced["incoming/2026/out/big.csv"] != "replace" {
		t.Errorf("not replaced: %v", g.replaced)
	}
	if calls := g.calls(`^DELETE |\.tmp`); len(calls) != 0 {
		t.Errorf("renamed or deleted: %v", calls)
	}
	if len(g.noAuth) != 0 || len(g.uploads) != 0 {
		t.Errorf("token sent to %v; open sessions %v", g.noAuth, g.uploads)
	}
	// Names SharePoint refuses fail with a clear message, before anything is sent (through
	// Put: Windows does not allow such names for the local file either).
	before := len(g.calls(`.`))
	for _, name := range []string{"what?.csv", "a:b.csv", "dot.", " lead.csv"} {
		err := graphSession(t, g).Put("incoming/"+name, strings.NewReader("x"), 1, time.Time{}, false)
		if err == nil || !strings.Contains(err.Error(), "SharePoint and OneDrive do not allow") {
			t.Errorf("%q: %v", name, err)
		}
	}
	for _, c := range g.calls(`.`)[before:] {
		if strings.Contains(c, "incoming") {
			t.Errorf("sent for a name SharePoint refuses: %s", c)
		}
	}
}

// A failed upload in parts cancels its session; no part of the file remains.
func TestGraphUploadFails(t *testing.T) {
	smallGraphParts(t)
	g := newGraphServer(t)
	project := t.TempDir()
	ctx := paths.WithBase(context.Background(), project)
	writeFile(t, project, "big.csv", strings.Repeat("x", 3000))
	writeFile(t, g.root, "incoming/big.csv", "old")
	// ifExists: fail is checked before; a file created in the meantime fails at the end.
	_, _, err := execute(ctx, t, uploadDefinition, g.conn(), map[string]any{"source": "big.csv", "target": "incoming/"})
	if err == nil || !strings.Contains(err.Error(), `"incoming/big.csv" already exists on the server`) {
		t.Errorf("%v", err)
	}
	f := graphSession(t, g)
	in, err := os.Open(filepath.Join(project, "big.csv"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = in.Close() }()
	err = f.Put("incoming/big.csv", in, 3000, time.Time{}, false)
	if err == nil || !strings.Contains(err.Error(), "status 409 (nameAlreadyExists)") {
		t.Errorf("%v", err)
	}
	if read(t, g.root, "incoming/big.csv") != "old" || len(g.uploads) != 0 {
		t.Errorf("file %q, open sessions %v", read(t, g.root, "incoming/big.csv"), g.uploads)
	}
	// A file that is shorter than it was when the upload started.
	err = f.Put("incoming/new.csv", strings.NewReader("short"), 3000, time.Time{}, false)
	if err == nil || !strings.Contains(err.Error(), "the file changed while it was uploaded") || len(g.uploads) != 0 {
		t.Errorf("%v %v", err, g.uploads)
	}
}

// graphSession connects to the library and returns its graphFS.
func graphSession(t *testing.T, g *graphServer) *graphFS {
	t.Helper()
	s, err := connect(context.Background(), resolved(g.conn()))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.close)
	return s.fs.(*graphFS)
}

// Downloads follow the address Graph names, without the token; listings follow the next
// pages.
func TestGraphDownloadAndList(t *testing.T) {
	g := newGraphServer(t)
	g.page = 2
	project := t.TempDir()
	ctx := paths.WithBase(context.Background(), project)
	for _, name := range []string{"a.csv", "b.csv", "c.zip", "d.zip", "e.zip", "sub/f.zip"} {
		writeFile(t, g.root, "export/"+name, "content of "+name)
	}
	old := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	if err := os.Chtimes(filepath.Join(g.root, "export", "c.zip"), old, old); err != nil {
		t.Fatal(err)
	}
	out := graphRun(ctx, t, g, listDefinition, map[string]any{"folder": "/export", "pattern": "*.zip", "recursive": true})
	var got []string
	for _, e := range out.([]any) {
		got = append(got, e.(map[string]any)["path"].(string))
	}
	if want := []string{"/export/c.zip", "/export/d.zip", "/export/e.zip", "/export/sub/f.zip"}; !reflect.DeepEqual(got, want) {
		t.Errorf("list %q", got)
	}
	if e := out.([]any)[0].(map[string]any); !e["modified"].(time.Time).Equal(old) || e["size"] != int64(len("content of c.zip")) {
		t.Errorf("%v", e)
	}
	if n := len(g.calls(`^GET drives/drv/root:/export:/children$`)); n != 3 {
		t.Errorf("%d pages, want 3", n)
	}
	out = graphRun(ctx, t, g, downloadDefinition, map[string]any{"source": "/export/*.zip", "target": "inbox/"})
	if len(out.([]any)) != 3 || read(t, project, "inbox/c.zip") != "content of c.zip" {
		t.Errorf("download %v", out)
	}
	if info, err := os.Stat(filepath.Join(project, "inbox", "c.zip")); err != nil || !info.ModTime().Equal(old) {
		t.Errorf("modification time not kept: %v %v", info, err)
	}
	if len(g.noAuth) != 0 {
		t.Errorf("token sent to %v", g.noAuth)
	}
	_, _, err := execute(ctx, t, downloadDefinition, g.conn(), map[string]any{"source": "/export/a.csv", "target": "in/", "maxSize": "4B"})
	if err == nil || !strings.Contains(err.Error(), "larger than maxSize") {
		t.Errorf("%v", err)
	}
}

// Folders are created level by level, moved with PATCH and deleted (into the recycle bin).
func TestGraphFolders(t *testing.T) {
	g := newGraphServer(t)
	ctx := context.Background()
	writeFile(t, g.root, "in/a.csv", "a")
	writeFile(t, g.root, "in/b.csv", "b")
	writeFile(t, g.root, "archive/b.csv", "old")

	if out := graphRun(ctx, t, g, mkdirDefinition, map[string]any{"path": "/archive/2026/12"}); !reflect.DeepEqual(out, "/archive/2026/12") {
		t.Errorf("mkdir %v", out)
	}
	if info, err := os.Stat(filepath.Join(g.root, "archive", "2026", "12")); err != nil || !info.IsDir() {
		t.Errorf("not created: %v", err)
	}
	if out := graphRun(ctx, t, g, existsDefinition, map[string]any{"path": "in/*.csv"}); !reflect.DeepEqual(out, []any{"in/a.csv", "in/b.csv"}) {
		t.Errorf("exists %v", out)
	}
	_, _, err := execute(ctx, t, moveDefinition, g.conn(), map[string]any{"source": "in/*.csv", "target": "archive/"})
	if err == nil || !strings.Contains(err.Error(), `"archive/b.csv" already exists on the server`) {
		t.Errorf("%v", err)
	}
	out := graphRun(ctx, t, g, moveDefinition, map[string]any{"source": "in/*.csv", "target": "archive/", "ifExists": "replace"})
	if !reflect.DeepEqual(out, []any{"archive/a.csv", "archive/b.csv"}) || read(t, g.root, "archive/b.csv") != "b" || read(t, g.root, "in/a.csv") != "" {
		t.Errorf("move %v", out)
	}
	graphRun(ctx, t, g, moveDefinition, map[string]any{"source": "archive/a.csv", "target": "/a-renamed.csv"})
	if read(t, g.root, "a-renamed.csv") != "a" {
		t.Error("not renamed into the top folder")
	}
	out = graphRun(ctx, t, g, deleteDefinition, map[string]any{"path": "archive", "recursive": true})
	if !reflect.DeepEqual(out, []any{"archive"}) {
		t.Errorf("delete %v", out)
	}
	if _, err := os.Stat(filepath.Join(g.root, "archive")); !os.IsNotExist(err) {
		t.Errorf("not deleted: %v", err)
	}
	_, _, err = execute(ctx, t, mkdirDefinition, g.conn(), map[string]any{"path": "a-renamed.csv/sub"})
	if err == nil || !strings.Contains(err.Error(), `"a-renamed.csv" is a file`) {
		t.Errorf("%v", err)
	}
	_, _, err = execute(ctx, t, mkdirDefinition, g.conn(), map[string]any{"path": "new/bad:name"})
	if err == nil || !strings.Contains(err.Error(), `the name "bad:name" contains a character`) {
		t.Errorf("%v", err)
	}
}

// Graph asking to slow down (429) repeats the request; an expired token is renewed once.
func TestGraphRetry(t *testing.T) {
	g := newGraphServer(t)
	writeFile(t, g.root, "a.csv", "a")
	f := graphSession(t, g)
	g.throttle = 2
	if _, err := f.Stat("a.csv"); err != nil {
		t.Errorf("throttled: %v", err)
	}
	g.throttle = 10
	if _, err := f.Stat("a.csv"); err == nil || !strings.Contains(err.Error(), "status 429 (activityLimitReached)") {
		t.Errorf("throttled too often: %v", err)
	}
	g.throttle = 0
	g.expire = true
	if _, err := f.Stat("a.csv"); err != nil || g.tokens != 2 {
		t.Errorf("expired token: %v, %d tokens", err, g.tokens)
	}
	// Close ends the session: requests fail from then on.
	f.Close()
	if _, err := f.Stat("a.csv"); err == nil {
		t.Error("request after Close")
	}
}

// transfer.wait waits for a file in the library.
func TestGraphWait(t *testing.T) {
	g := newGraphServer(t)
	go func() {
		time.Sleep(300 * time.Millisecond)
		writeFile(t, g.root, "in/ready.csv", "x")
	}()
	out := graphRun(context.Background(), t, g, waitDefinition, map[string]any{"path": "in/*.csv", "interval": "100ms", "maxWait": "10s"})
	if !reflect.DeepEqual(out, []any{"in/ready.csv"}) {
		t.Errorf("wait %v", out)
	}
}
