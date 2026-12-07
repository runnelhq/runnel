package transfer

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/runnelhq/runnel/internal/connections"
)

// graphServer imitates Microsoft Graph and the sign-in of Microsoft Entra for the tests of
// m365 connections: one site with one document library, whose files are those of root.
// Item IDs are the paths below root. Downloads and upload sessions are on paths of their
// own, which must be called without the token.
type graphServer struct {
	t    testing.TB
	srv  *httptest.Server
	root string
	page int // entries per page of a listing

	mu       sync.Mutex
	tokens   int               // tokens handed out
	requests []string          // method and path of the requests to Graph
	uploads  map[string]*part  // upload sessions by number
	throttle int               // so many next requests to Graph get 429
	expire   bool              // the next request to Graph gets 401 (token expired)
	noAuth   map[string]bool   // paths that got a token although they must not
	replaced map[string]string // conflictBehavior of the last write by path
}

// part is an upload session.
type part struct {
	path, conflict string
	mod            time.Time
	data           []byte
}

const graphSecret = "graph-secret"

func newGraphServer(t testing.TB) *graphServer {
	t.Helper()
	g := &graphServer{t: t, root: t.TempDir(), page: 200, uploads: map[string]*part{}, noAuth: map[string]bool{}, replaced: map[string]string{}}
	g.srv = httptest.NewServer(http.HandlerFunc(g.serve))
	t.Cleanup(g.srv.Close)
	return g
}

// conn returns the fields of a connection to the library.
func (g *graphServer) conn() map[string]any {
	return map[string]any{
		"type": connections.TypeM365, "tenant": "contoso.onmicrosoft.com", "clientId": "app-1", "clientSecret": graphSecret,
		"site": "contoso.sharepoint.com/sites/finance", "library": "Documents",
		"graphUrl": g.srv.URL + "/v1.0/", "loginUrl": g.srv.URL + "/login/",
	}
}

// calls returns the requests to Graph that match a pattern, e.g. "^PATCH ".
func (g *graphServer) calls(pattern string) []string {
	g.mu.Lock()
	defer g.mu.Unlock()
	var out []string
	re := regexp.MustCompile(pattern)
	for _, r := range g.requests {
		if re.MatchString(r) {
			out = append(out, r)
		}
	}
	return out
}

func (g *graphServer) serve(w http.ResponseWriter, r *http.Request) {
	switch {
	case r.URL.Path == "/login/contoso.onmicrosoft.com/oauth2/v2.0/token":
		g.token(w, r)
	case strings.HasPrefix(r.URL.Path, "/download/"), strings.HasPrefix(r.URL.Path, "/upload/"):
		if r.Header.Get("Authorization") != "" {
			g.mu.Lock()
			g.noAuth[r.URL.Path] = true
			g.mu.Unlock()
		}
		if rel, ok := strings.CutPrefix(r.URL.Path, "/download/"); ok {
			http.ServeFile(w, r, filepath.Join(g.root, filepath.FromSlash(rel)))
			return
		}
		g.upload(w, r, strings.TrimPrefix(r.URL.Path, "/upload/"))
	case strings.HasPrefix(r.URL.Path, "/v1.0/"):
		g.graph(w, r)
	default:
		http.NotFound(w, r)
	}
}

func (g *graphServer) token(w http.ResponseWriter, r *http.Request) {
	if r.FormValue("client_id") != "app-1" || r.FormValue("client_secret") != graphSecret || r.FormValue("scope") != g.srv.URL+"/.default" {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"error":"invalid_client","error_description":"AADSTS7000215: Invalid client secret provided.\r\nTrace ID: 1"}`)
		return
	}
	g.mu.Lock()
	g.tokens++
	n := g.tokens
	g.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]any{"access_token": fmt.Sprintf("tok-%d", n), "expires_in": 3600})
}

// graphError answers like Graph does.
func graphError(w http.ResponseWriter, status int, code, msg string) {
	writeJSON(w, status, map[string]any{"error": map[string]any{"code": code, "message": msg}})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func (g *graphServer) graph(w http.ResponseWriter, r *http.Request) {
	g.mu.Lock()
	g.requests = append(g.requests, r.Method+" "+strings.TrimPrefix(r.URL.Path, "/v1.0/"))
	throttle, expire := g.throttle > 0, g.expire
	if throttle {
		g.throttle--
	}
	g.expire = false
	tokens := g.tokens
	g.mu.Unlock()
	switch {
	case !strings.HasPrefix(r.Header.Get("Authorization"), "Bearer tok-") || expire || r.Header.Get("Authorization") != fmt.Sprintf("Bearer tok-%d", tokens):
		graphError(w, http.StatusUnauthorized, "InvalidAuthenticationToken", "Access token has expired or is not yet valid.")
		return
	case throttle:
		w.Header().Set("Retry-After", "0")
		graphError(w, http.StatusTooManyRequests, "activityLimitReached", "Too many requests")
		return
	}
	p := strings.TrimPrefix(r.URL.Path, "/v1.0/")
	switch p {
	case "sites/contoso.sharepoint.com:/sites/finance:":
		writeJSON(w, http.StatusOK, map[string]any{"id": "contoso.sharepoint.com,s1,w1"})
		return
	case "sites/contoso.sharepoint.com,s1,w1/drives":
		writeJSON(w, http.StatusOK, map[string]any{"value": []any{
			map[string]any{"id": "drv", "name": "Documents", "webUrl": "https://contoso.sharepoint.com/sites/finance/Shared%20Documents"},
			map[string]any{"id": "other", "name": "Archive", "webUrl": "https://contoso.sharepoint.com/sites/finance/Archive"},
		}})
		return
	case "sites/contoso.sharepoint.com,s1,w1/drive", "users/reports@contoso.com/drive":
		writeJSON(w, http.StatusOK, map[string]any{"id": "drv", "name": "Documents"})
		return
	}
	rel, suffix, ok := g.item(p)
	if !ok {
		graphError(w, http.StatusNotFound, "itemNotFound", "The resource could not be found.")
		return
	}
	g.handleItem(w, r, rel, suffix)
}

// item returns the path below root and the rest of a request path of an item.
func (g *graphServer) item(p string) (rel, suffix string, ok bool) {
	switch {
	case strings.HasPrefix(p, "drives/drv/root:/"):
		rest := strings.TrimPrefix(p, "drives/drv/root:/")
		i := strings.Index(rest, ":")
		if i < 0 {
			return "", "", false
		}
		return rest[:i], rest[i+1:], true
	case strings.HasPrefix(p, "drives/drv/root"):
		return "", strings.TrimPrefix(p, "drives/drv/root"), true
	case strings.HasPrefix(p, "drives/drv/items/"):
		id := strings.TrimPrefix(p, "drives/drv/items/")
		if id == "root" {
			id = ""
		}
		return id, "", true
	}
	return "", "", false
}

func (g *graphServer) local(rel string) string {
	return filepath.Join(g.root, filepath.FromSlash(rel))
}

// describe returns an item as Graph describes it.
func (g *graphServer) describe(rel string) (map[string]any, bool) {
	info, err := os.Stat(g.local(rel))
	if err != nil {
		return nil, false
	}
	id := rel
	if id == "" {
		id = "root"
	}
	it := map[string]any{
		"id": id, "name": path.Base("/" + rel), "size": info.Size(),
		"lastModifiedDateTime": info.ModTime().Add(time.Hour).UTC().Format(time.RFC3339),
		"fileSystemInfo":       map[string]any{"lastModifiedDateTime": info.ModTime().UTC().Format(time.RFC3339)},
	}
	if info.IsDir() {
		entries, _ := os.ReadDir(g.local(rel))
		it["folder"] = map[string]any{"childCount": len(entries)}
	} else {
		it["file"] = map[string]any{}
	}
	return it, true
}

func (g *graphServer) handleItem(w http.ResponseWriter, r *http.Request, rel, suffix string) {
	it, exists := g.describe(rel)
	switch {
	case r.Method == http.MethodGet && suffix == "":
		if !exists {
			graphError(w, http.StatusNotFound, "itemNotFound", "The resource could not be found.")
			return
		}
		writeJSON(w, http.StatusOK, it)
	case r.Method == http.MethodGet && suffix == "/children":
		g.children(w, r, rel)
	case r.Method == http.MethodGet && suffix == "/content":
		if !exists {
			graphError(w, http.StatusNotFound, "itemNotFound", "The resource could not be found.")
			return
		}
		http.Redirect(w, r, g.srv.URL+"/download/"+url.PathEscape(rel), http.StatusFound)
	case r.Method == http.MethodPost && suffix == "/children":
		g.mkdir(w, r, rel)
	case r.Method == http.MethodPut && suffix == "/content":
		data, _ := io.ReadAll(r.Body)
		g.write(w, rel, r.URL.Query().Get("@microsoft.graph.conflictBehavior"), data, time.Time{})
	case r.Method == http.MethodPost && suffix == "/createUploadSession":
		g.startUpload(w, r, rel)
	case r.Method == http.MethodPatch:
		g.patch(w, r, rel, exists)
	case r.Method == http.MethodDelete:
		if !exists {
			graphError(w, http.StatusNotFound, "itemNotFound", "The resource could not be found.")
			return
		}
		_ = os.RemoveAll(g.local(rel))
		w.WriteHeader(http.StatusNoContent)
	default:
		graphError(w, http.StatusBadRequest, "invalidRequest", "not imitated: "+r.Method+" "+suffix)
	}
}

func (g *graphServer) children(w http.ResponseWriter, r *http.Request, rel string) {
	entries, err := os.ReadDir(g.local(rel))
	if err != nil {
		graphError(w, http.StatusNotFound, "itemNotFound", "The resource could not be found.")
		return
	}
	skip, _ := strconv.Atoi(r.URL.Query().Get("$skiptoken"))
	top, _ := strconv.Atoi(r.URL.Query().Get("$top"))
	n := min(g.page, max(top, 1))
	var value []any
	for i := skip; i < len(entries) && i < skip+n; i++ {
		it, _ := g.describe(path.Join(rel, entries[i].Name()))
		value = append(value, it)
	}
	answer := map[string]any{"value": value}
	if skip+n < len(entries) {
		q := r.URL.Query()
		q.Set("$skiptoken", strconv.Itoa(skip+n))
		answer["@odata.nextLink"] = g.srv.URL + r.URL.Path + "?" + q.Encode()
	}
	writeJSON(w, http.StatusOK, answer)
}

func (g *graphServer) mkdir(w http.ResponseWriter, r *http.Request, parent string) {
	var body map[string]any
	_ = json.NewDecoder(r.Body).Decode(&body)
	name, _ := body["name"].(string)
	p := path.Join(parent, name)
	if _, exists := g.describe(p); exists {
		graphError(w, http.StatusConflict, "nameAlreadyExists", "An item with the same name already exists.")
		return
	}
	if err := os.Mkdir(g.local(p), 0o755); err != nil {
		graphError(w, http.StatusNotFound, "itemNotFound", "The parent folder does not exist.")
		return
	}
	it, _ := g.describe(p)
	writeJSON(w, http.StatusCreated, it)
}

// write writes a complete file as a simple upload or the last part of a session does.
func (g *graphServer) write(w http.ResponseWriter, rel, conflict string, data []byte, mod time.Time) {
	if old, exists := g.describe(rel); exists && (conflict != "replace" || old["folder"] != nil) {
		graphError(w, http.StatusConflict, "nameAlreadyExists", "The specified item name already exists.")
		return
	}
	if _, exists := g.describe(path.Dir("/" + rel)[1:]); !exists && strings.Contains(rel, "/") {
		graphError(w, http.StatusNotFound, "itemNotFound", "The parent folder does not exist.")
		return
	}
	if err := os.WriteFile(g.local(rel), data, 0o600); err != nil {
		graphError(w, http.StatusInternalServerError, "generalException", err.Error())
		return
	}
	if !mod.IsZero() {
		_ = os.Chtimes(g.local(rel), mod, mod)
	}
	g.mu.Lock()
	g.replaced[rel] = conflict
	g.mu.Unlock()
	it, _ := g.describe(rel)
	writeJSON(w, http.StatusCreated, it)
}

func (g *graphServer) startUpload(w http.ResponseWriter, r *http.Request, rel string) {
	var body struct {
		Item struct {
			Conflict string `json:"@microsoft.graph.conflictBehavior"`
			FS       struct {
				Mod time.Time `json:"lastModifiedDateTime"`
			} `json:"fileSystemInfo"`
		} `json:"item"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	g.mu.Lock()
	n := strconv.Itoa(len(g.uploads) + 1)
	g.uploads[n] = &part{path: rel, conflict: body.Item.Conflict, mod: body.Item.FS.Mod}
	g.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]any{"uploadUrl": g.srv.URL + "/upload/" + n})
}

var contentRange = regexp.MustCompile(`^bytes (\d+)-(\d+)/(\d+)$`)

func (g *graphServer) upload(w http.ResponseWriter, r *http.Request, n string) {
	g.mu.Lock()
	u := g.uploads[n]
	if r.Method == http.MethodDelete {
		delete(g.uploads, n)
	}
	g.mu.Unlock()
	switch {
	case u == nil:
		graphError(w, http.StatusNotFound, "itemNotFound", "The upload session was not found.")
		return
	case r.Method == http.MethodDelete:
		w.WriteHeader(http.StatusNoContent)
		return
	}
	m := contentRange.FindStringSubmatch(r.Header.Get("Content-Range"))
	data, _ := io.ReadAll(r.Body)
	if m == nil || m[1] != strconv.Itoa(len(u.data)) || r.ContentLength != int64(len(data)) {
		graphError(w, http.StatusRequestedRangeNotSatisfiable, "invalidRange", "The range does not follow the last part.")
		return
	}
	end, _ := strconv.Atoi(m[2])
	total, _ := strconv.Atoi(m[3])
	if end+1 != len(u.data)+len(data) {
		graphError(w, http.StatusBadRequest, "invalidRange", "The range does not match the content.")
		return
	}
	u.data = append(u.data, data...)
	if len(u.data) < total {
		writeJSON(w, http.StatusAccepted, map[string]any{"nextExpectedRanges": []string{strconv.Itoa(len(u.data)) + "-"}})
		return
	}
	g.mu.Lock()
	delete(g.uploads, n)
	g.mu.Unlock()
	g.write(w, u.path, u.conflict, u.data, u.mod)
}

func (g *graphServer) patch(w http.ResponseWriter, r *http.Request, rel string, exists bool) {
	if !exists {
		graphError(w, http.StatusNotFound, "itemNotFound", "The resource could not be found.")
		return
	}
	var body struct {
		Name   string `json:"name"`
		Parent *struct {
			ID string `json:"id"`
		} `json:"parentReference"`
		FS *struct {
			Mod time.Time `json:"lastModifiedDateTime"`
		} `json:"fileSystemInfo"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	if body.FS != nil {
		_ = os.Chtimes(g.local(rel), body.FS.Mod, body.FS.Mod)
	}
	if body.Parent != nil {
		parent := body.Parent.ID
		if parent == "root" {
			parent = ""
		}
		to := path.Join(parent, body.Name)
		if old, there := g.describe(to); there && (r.URL.Query().Get("@microsoft.graph.conflictBehavior") != "replace" || old["folder"] != nil) {
			graphError(w, http.StatusConflict, "nameAlreadyExists", "The specified item name already exists.")
			return
		}
		if err := os.Rename(g.local(rel), g.local(to)); err != nil {
			graphError(w, http.StatusBadRequest, "invalidRequest", "cannot move")
			return
		}
		rel = to
	}
	it, _ := g.describe(rel)
	writeJSON(w, http.StatusOK, it)
}
