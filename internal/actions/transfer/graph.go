package transfer

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"path"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/runnelhq/runnel/internal/connections"
	"github.com/runnelhq/runnel/internal/msgraph"
)

// Variables for the tests, which use smaller sizes.
var (
	// graphSimpleUpload is the largest file uploaded in one request; larger ones go through
	// an upload session (Graph accepts up to 250 MB in one request, recommends 4 MB).
	graphSimpleUpload = 4 << 20
	// graphChunk is the size of a part in an upload session: a multiple of 320 KiB, as Graph
	// requires.
	graphChunk = 32 * 320 << 10
)

const (
	// graphPage is the number of entries per page when a folder is listed.
	graphPage = 200
	// graphMaxPages limits the pages of one folder (100,000 entries).
	graphMaxPages = 500
	// graphSelect are the properties of an item that the actions need.
	graphSelect = "id,name,size,file,folder,package,lastModifiedDateTime,fileSystemInfo"
)

// graphFS is a document library in SharePoint Online or a OneDrive through Microsoft Graph
// (connection m365, S92). Paths are relative to the top folder of the library. Each call is
// a request of its own; Close cancels those still running.
type graphFS struct {
	c      *msgraph.Client
	drive  string // ID of the library
	ctx    context.Context
	cancel context.CancelFunc

	mu sync.Mutex
	// folders are the IDs of the folders seen in this session by their clean paths, so that
	// MkdirAll and Rename do not look each level up again for every file. Deleting or moving
	// forgets a path with everything below it.
	folders map[string]string
}

// folder returns the ID of a folder seen in this session.
func (f *graphFS) folder(p string) (string, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	id, ok := f.folders[graphClean(p)]
	return id, ok
}

// remember notes an item that is a folder.
func (f *graphFS) remember(p string, it graphItem) {
	if it.Folder == nil || it.Package != nil || it.ID == "" {
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.folders == nil {
		f.folders = map[string]string{}
	}
	f.folders[graphClean(p)] = it.ID
}

// forget drops a path and everything below it.
func (f *graphFS) forget(p string) {
	p = graphClean(p)
	f.mu.Lock()
	defer f.mu.Unlock()
	for k := range f.folders {
		if k == p || p == "" || strings.HasPrefix(k, p+"/") {
			delete(f.folders, k)
		}
	}
}

// dialGraph signs in and finds the library of the connection within timeout.
func dialGraph(ctx context.Context, cfg connections.M365) (*session, error) {
	timeout, err := connectTimeout(cfg.Timeout)
	if err != nil {
		return nil, err
	}
	c, err := msgraph.New(msgraph.Config{Tenant: cfg.Tenant, ClientID: cfg.ClientID, ClientSecret: cfg.ClientSecret, GraphURL: cfg.GraphURL, LoginURL: cfg.LoginURL})
	if err != nil {
		return nil, err
	}
	dctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	d, err := c.Drive(dctx, cfg.Site, cfg.Library, cfg.User)
	if err != nil {
		if ctx.Err() == nil && dctx.Err() != nil {
			return nil, fmt.Errorf("microsoft Graph did not answer within %s", timeout)
		}
		if se, ok := errors.AsType[*msgraph.SignInError](err); ok {
			return nil, &signInError{se.Error()}
		}
		return nil, err
	}
	addr := strings.TrimSpace(cfg.Site)
	if addr == "" {
		addr = "OneDrive of " + strings.TrimSpace(cfg.User)
	}
	if d.Name != "" && cfg.Site != "" {
		addr += " (" + d.Name + ")"
	}
	f := &graphFS{c: c, drive: d.ID}
	f.ctx, f.cancel = context.WithCancel(context.WithoutCancel(ctx))
	return &session{addr: addr, user: strings.TrimSpace(cfg.ClientID), fs: f}, nil
}

// graphItem is a file or folder as Graph describes it.
type graphItem struct {
	ID           string    `json:"id"`
	Name         string    `json:"name"`
	Size         int64     `json:"size"`
	LastModified time.Time `json:"lastModifiedDateTime"`
	File         *struct{} `json:"file"`
	Folder       *struct {
		ChildCount int `json:"childCount"`
	} `json:"folder"`
	Package    *struct{} `json:"package"` // e.g. a OneNote notebook: neither file nor folder
	FileSystem *struct {
		LastModified time.Time `json:"lastModifiedDateTime"`
	} `json:"fileSystemInfo"`
}

// graphInfo is an item as fs.FileInfo.
type graphInfo struct{ item graphItem }

func (i graphInfo) Name() string { return i.item.Name }
func (i graphInfo) Size() int64  { return i.item.Size }
func (i graphInfo) IsDir() bool  { return i.item.Folder != nil && i.item.Package == nil }
func (i graphInfo) Sys() any     { return nil }
func (i graphInfo) Mode() fs.FileMode {
	switch {
	case i.IsDir():
		return fs.ModeDir | 0o755
	case i.item.File != nil:
		return 0o644
	}
	return fs.ModeIrregular | 0o644
}

// ModTime is the time the file was changed where it was written (fileSystemInfo, which an
// upload sets), else when it changed in the library.
func (i graphInfo) ModTime() time.Time {
	if i.item.FileSystem != nil && !i.item.FileSystem.LastModified.IsZero() {
		return i.item.FileSystem.LastModified
	}
	return i.item.LastModified
}

// clean returns a path relative to the top folder of the library, without leading or
// trailing slashes; "" is the top folder.
func graphClean(p string) string {
	return strings.Trim(path.Clean("/"+p), "/")
}

// itemPath returns the request path of an item by its path, with a suffix such as
// "/children" or "/content".
func (f *graphFS) itemPath(p, suffix string) string {
	base := "drives/" + url.PathEscape(f.drive) + "/root"
	p = graphClean(p)
	if p == "" {
		return base + suffix
	}
	var b strings.Builder
	b.WriteString(base + ":")
	for part := range strings.SplitSeq(p, "/") {
		b.WriteString("/" + url.PathEscape(part))
	}
	b.WriteString(":" + suffix)
	return b.String()
}

// byID returns the request path of an item by its ID.
func (f *graphFS) byID(id string) string {
	return "drives/" + url.PathEscape(f.drive) + "/items/" + url.PathEscape(id)
}

// get reads an item. A name that cannot exist in a library is an error of its own.
func (f *graphFS) get(p string) (graphItem, error) {
	var it graphItem
	if p = graphClean(p); p != "" {
		for part := range strings.SplitSeq(p, "/") {
			if err := graphName(part); err != nil {
				return it, err
			}
		}
	}
	err := f.c.JSON(f.ctx, msgraph.Request{Method: http.MethodGet, Path: f.itemPath(p, ""), Query: url.Values{"$select": {graphSelect}}}, &it)
	if err == nil {
		f.remember(p, it)
	}
	return it, err
}

func (f *graphFS) Stat(p string) (fs.FileInfo, error) {
	it, err := f.get(p)
	if err != nil {
		return nil, err
	}
	return graphInfo{it}, nil
}

// Lstat is Stat: a library has no links.
func (f *graphFS) Lstat(p string) (fs.FileInfo, error) { return f.Stat(p) }

func (f *graphFS) ReadDir(dir string) ([]fs.FileInfo, error) {
	req := msgraph.Request{Method: http.MethodGet, Path: f.itemPath(dir, "/children"), Query: url.Values{"$select": {graphSelect}, "$top": {strconv.Itoa(graphPage)}}}
	var out []fs.FileInfo
	for range graphMaxPages {
		var page struct {
			Value []graphItem `json:"value"`
			Next  string      `json:"@odata.nextLink"`
		}
		if err := f.c.JSON(f.ctx, req, &page); err != nil {
			return nil, err
		}
		for _, it := range page.Value {
			out = append(out, graphInfo{it})
		}
		if page.Next == "" {
			return out, nil
		}
		req = msgraph.Request{Method: http.MethodGet, URL: page.Next}
	}
	return nil, fmt.Errorf("the folder has more than %d entries", graphPage*graphMaxPages)
}

// MkdirAll creates a folder with the folders above it; existing ones are fine.
func (f *graphFS) MkdirAll(dir string) error {
	dir = graphClean(dir)
	if dir == "" {
		return nil
	}
	for part := range strings.SplitSeq(dir, "/") {
		if err := graphName(part); err != nil {
			return err
		}
	}
	parent := ""
	for part := range strings.SplitSeq(dir, "/") {
		p := path.Join(parent, part)
		if _, ok := f.folder(p); ok {
			parent = p
			continue
		}
		it, err := f.get(p)
		switch {
		case err == nil && it.Folder == nil:
			return fmt.Errorf("%q is a file", p)
		case err == nil:
		case !errors.Is(err, fs.ErrNotExist):
			return err
		default:
			if err := f.mkdir(parent, part); err != nil {
				return err
			}
		}
		parent = p
	}
	return nil
}

// mkdir creates one folder; one created in the meantime is fine.
func (f *graphFS) mkdir(parent, name string) error {
	if err := graphName(name); err != nil {
		return err
	}
	body, _ := json.Marshal(map[string]any{"name": name, "folder": map[string]any{}, "@microsoft.graph.conflictBehavior": "fail"})
	var it graphItem
	err := f.c.JSON(f.ctx, msgraph.Request{Method: http.MethodPost, Path: f.itemPath(parent, "/children"), Body: body}, &it)
	if err == nil {
		f.remember(path.Join(parent, name), it)
	}
	if ge, ok := errors.AsType[*msgraph.Error](err); ok && ge.Status == http.StatusConflict {
		if it, serr := f.get(path.Join(parent, name)); serr == nil && it.Folder != nil {
			return nil
		}
	}
	return err
}

// graphName checks a name that SharePoint and OneDrive refuse, with a clear message.
func graphName(name string) error {
	switch {
	case strings.ContainsAny(name, `"*:<>?/\|`):
		return fmt.Errorf("the name %q contains a character SharePoint and OneDrive do not allow (\" * : < > ? / \\ |)", name)
	case strings.HasSuffix(name, ".") || strings.HasSuffix(name, " ") || strings.HasPrefix(name, " "):
		return fmt.Errorf("the name %q starts with a space or ends with a space or period, which SharePoint and OneDrive do not allow", name)
	}
	return nil
}

// Create uploads a new file; an existing one is an error.
func (f *graphFS) Create(p string, r io.Reader) error {
	return f.Put(p, r, -1, time.Time{}, false)
}

// Put uploads a file in one step: the file is complete or not there at all, and a replaced
// file keeps its version history in SharePoint (directFS). Files up to 4 MiB go in one
// request, larger ones in parts through an upload session. size is that of the local file
// (-1: unknown, read into memory up to 4 MiB); mod, if set, becomes its modification time.
func (f *graphFS) Put(p string, r io.Reader, size int64, mod time.Time, replace bool) error {
	if err := graphName(path.Base(graphClean(p))); err != nil {
		return err
	}
	conflict := "fail"
	if replace {
		conflict = "replace"
	}
	if size < 0 || size <= int64(graphSimpleUpload) {
		data, err := io.ReadAll(io.LimitReader(r, int64(graphSimpleUpload)+1))
		if err != nil {
			return err
		}
		if len(data) <= graphSimpleUpload {
			return f.putSmall(p, data, mod, conflict)
		}
		if size < 0 {
			return fmt.Errorf("the file is larger than %d MiB", graphSimpleUpload>>20)
		}
		r = io.MultiReader(bytes.NewReader(data), r) // it grew while uploading
	}
	return f.putLarge(p, r, size, mod, conflict)
}

// putSmall uploads a file in one request and sets its modification time.
func (f *graphFS) putSmall(p string, data []byte, mod time.Time, conflict string) error {
	if data == nil {
		data = []byte{}
	}
	var it graphItem
	err := f.c.JSON(f.ctx, msgraph.Request{
		Method: http.MethodPut, Path: f.itemPath(p, "/content"), Body: data,
		Query:  url.Values{"@microsoft.graph.conflictBehavior": {conflict}},
		Header: http.Header{"Content-Type": {"application/octet-stream"}},
	}, &it)
	if err != nil {
		return err
	}
	if !mod.IsZero() && it.ID != "" {
		f.setTime(f.byID(it.ID), mod)
	}
	return nil
}

// putLarge uploads a file in parts through an upload session; the file appears when the
// last part arrived. A failed upload cancels the session.
func (f *graphFS) putLarge(p string, r io.Reader, size int64, mod time.Time, conflict string) error {
	item := map[string]any{"@microsoft.graph.conflictBehavior": conflict}
	if !mod.IsZero() {
		item["fileSystemInfo"] = map[string]any{"lastModifiedDateTime": mod.UTC().Format(time.RFC3339)}
	}
	body, _ := json.Marshal(map[string]any{"item": item})
	var upload struct {
		URL string `json:"uploadUrl"`
	}
	if err := f.c.JSON(f.ctx, msgraph.Request{Method: http.MethodPost, Path: f.itemPath(p, "/createUploadSession"), Body: body}, &upload); err != nil {
		return err
	}
	if upload.URL == "" {
		return errors.New("microsoft Graph started no upload session")
	}
	err := f.sendParts(upload.URL, r, size)
	if err != nil {
		// Cancel the session, also when the run was cancelled, so that no part stays.
		cctx, cancel := context.WithTimeout(context.WithoutCancel(f.ctx), cleanupTimeout)
		_ = f.c.JSON(cctx, msgraph.Request{Method: http.MethodDelete, URL: upload.URL, NoAuth: true}, nil)
		cancel()
	}
	return err
}

// sendParts sends the content in parts of graphChunk to an upload session.
func (f *graphFS) sendParts(uploadURL string, r io.Reader, size int64) error {
	buf := make([]byte, min(int64(graphChunk), max(size, 1)))
	for start := int64(0); start < size; {
		n, err := io.ReadFull(r, buf[:min(int64(len(buf)), size-start)])
		if err != nil {
			return fmt.Errorf("the file changed while it was uploaded: %w", err)
		}
		end := start + int64(n)
		err = f.c.JSON(f.ctx, msgraph.Request{
			Method: http.MethodPut, URL: uploadURL, NoAuth: true, Body: buf[:n],
			Header: http.Header{"Content-Range": {fmt.Sprintf("bytes %d-%d/%d", start, end-1, size)}, "Content-Type": {"application/octet-stream"}},
		}, nil)
		if err != nil {
			return err
		}
		start = end
	}
	if n, _ := r.Read(make([]byte, 1)); n > 0 {
		return errors.New("the file changed while it was uploaded")
	}
	return nil
}

// Retrieve downloads a file. Graph answers with the address of the content, which is
// fetched without the token.
func (f *graphFS) Retrieve(p string, w io.Writer) error {
	resp, err := f.c.Do(f.ctx, msgraph.Request{Method: http.MethodGet, Path: f.itemPath(p, "/content")})
	if err != nil {
		return err
	}
	if loc := resp.Header.Get("Location"); resp.StatusCode/100 == 3 && loc != "" {
		_ = resp.Body.Close()
		if resp, err = f.c.Do(f.ctx, msgraph.Request{Method: http.MethodGet, URL: loc, NoAuth: true}); err != nil {
			return err
		}
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("microsoft Graph answered with status %d instead of the content", resp.StatusCode)
	}
	if _, err := io.Copy(w, resp.Body); err != nil {
		if errors.Is(err, errTooLarge) || f.ctx.Err() != nil {
			return err
		}
		return &msgraph.NetError{Err: err}
	}
	return nil
}

// Chtimes sets the modification time where the file was written (fileSystemInfo).
func (f *graphFS) Chtimes(p string, t time.Time) { f.setTime(f.itemPath(p, ""), t) }

func (f *graphFS) setTime(item string, t time.Time) {
	body, _ := json.Marshal(map[string]any{"fileSystemInfo": map[string]any{"lastModifiedDateTime": t.UTC().Format(time.RFC3339)}})
	_ = f.c.JSON(f.ctx, msgraph.Request{Method: http.MethodPatch, Path: item, Body: body}, nil)
}

// Rename moves an item to another folder of the library and gives it the name of to.
// replace replaces an existing file there.
func (f *graphFS) Rename(from, to string, replace bool) error {
	if err := graphName(path.Base(graphClean(to))); err != nil {
		return err
	}
	src, err := f.get(from)
	if err != nil {
		return err
	}
	parentID, ok := f.folder(path.Dir(graphClean(to)))
	if !ok {
		parent, err := f.get(path.Dir(graphClean(to)))
		if err != nil {
			return err
		}
		parentID = parent.ID
	}
	f.forget(from)
	body, _ := json.Marshal(map[string]any{"name": path.Base(graphClean(to)), "parentReference": map[string]any{"id": parentID}})
	req := msgraph.Request{Method: http.MethodPatch, Path: f.byID(src.ID), Body: body}
	if replace {
		req.Query = url.Values{"@microsoft.graph.conflictBehavior": {"replace"}}
	}
	err = f.c.JSON(f.ctx, req, nil)
	if ge, ok := errors.AsType[*msgraph.Error](err); ok && ge.Status == http.StatusConflict && replace {
		// Not every library replaces when moving: delete the file in the way and try again.
		if rerr := f.Remove(to); rerr != nil && !errors.Is(rerr, fs.ErrNotExist) {
			return rerr
		}
		err = f.c.JSON(f.ctx, req, nil)
	}
	return err
}

// Remove deletes a file; it goes to the recycle bin of the site or OneDrive.
func (f *graphFS) Remove(p string) error {
	if graphClean(p) == "" {
		return errors.New("cannot delete the top folder of the library")
	}
	f.forget(p)
	return f.c.JSON(f.ctx, msgraph.Request{Method: http.MethodDelete, Path: f.itemPath(p, "")}, nil)
}

// RemoveDir deletes an empty folder.
func (f *graphFS) RemoveDir(p string) error {
	it, err := f.get(p)
	if err != nil {
		return err
	}
	if it.Folder != nil && it.Folder.ChildCount > 0 {
		return errors.New("the folder is not empty")
	}
	return f.Remove(p)
}

func (f *graphFS) Getwd() (string, error) { return "/", nil }

// Lost reports errors after which a new session may help: no answer, or Graph not
// available.
func (f *graphFS) Lost(err error) bool {
	if _, ok := errors.AsType[*msgraph.NetError](err); ok {
		return true
	}
	ge, ok := errors.AsType[*msgraph.Error](err)
	return ok && ge.Status >= 500
}

func (f *graphFS) Close() { f.cancel() }
