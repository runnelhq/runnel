package transfer

import (
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/runnelhq/runnel/internal/connections"
)

// s3Server is a bucket "data" in memory with the requests of S3 that the actions use
// (path style): listing with prefix, delimiter and pages, objects, copies and uploads in
// parts. It checks no signature, only that there is one.
type s3Server struct {
	t       testing.TB
	srv     *httptest.Server
	mu      sync.Mutex
	objects map[string][]byte
	uploads map[string]map[int][]byte // upload ID → parts
	aborted []string                  // keys of aborted uploads
	calls   []string                  // "METHOD key?query" of each request
	page    int                       // most keys per page, 0: as asked
	cut     bool                      // downloads end after the first bytes
	// fail answers a request with an error when it returns a status.
	fail func(r *http.Request, key string) (status int, code string)
}

const s3Bucket = "data"

var s3Time = time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC)

func newS3Server(t testing.TB) *s3Server {
	t.Helper()
	s := &s3Server{t: t, objects: map[string][]byte{}, uploads: map[string]map[int][]byte{}}
	s.srv = httptest.NewServer(http.HandlerFunc(s.serve))
	t.Cleanup(s.srv.Close)
	return s
}

// conn returns the fields of a connection to the bucket.
func (s *s3Server) conn() map[string]any {
	return map[string]any{"type": connections.TypeS3, "endpoint": s.srv.URL, "bucket": s3Bucket, "accessKey": "AKIATEST",
		"secretKey": "secret-key-text", "pathStyle": true, "timeout": "5s"}
}

// keys returns the keys of the bucket with a prefix, sorted.
func (s *s3Server) keys(prefix string) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var keys []string
	for k := range s.objects {
		if strings.HasPrefix(k, prefix) {
			keys = append(keys, k)
		}
	}
	slices.Sort(keys)
	return keys
}

func (s *s3Server) put(key, content string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.objects[key] = []byte(content)
}

func (s *s3Server) setFail(fail func(r *http.Request, key string) (int, string)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.fail = fail
}

func (s *s3Server) get(key string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return string(s.objects[key])
}

func (s *s3Server) has(key string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, ok := s.objects[key]
	return ok
}

// pending returns the number of uploads in parts not completed and the keys of the aborted ones.
func (s *s3Server) pending() (int, []string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.uploads), slices.Clone(s.aborted)
}

func (s *s3Server) count(prefix string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	for _, c := range s.calls {
		if strings.HasPrefix(c, prefix) {
			n++
		}
	}
	return n
}

func s3XML(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/xml")
	w.WriteHeader(status)
	_, _ = io.WriteString(w, xml.Header)
	_ = xml.NewEncoder(w).Encode(v)
}

func s3Fail(w http.ResponseWriter, r *http.Request, status int, code string) {
	if r.Method == http.MethodHead {
		w.WriteHeader(status)
		return
	}
	w.Header().Set("Content-Type", "application/xml")
	w.WriteHeader(status)
	_, _ = fmt.Fprintf(w, `<?xml version="1.0" encoding="UTF-8"?><Error><Code>%s</Code><Message>message of %s</Message></Error>`, code, code)
}

func (s *s3Server) serve(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Authorization") == "" {
		s.t.Error("request without signature")
	}
	rest, ok := strings.CutPrefix(r.URL.Path, "/"+s3Bucket)
	if !ok {
		s3Fail(w, r, http.StatusNotFound, "NoSuchBucket")
		return
	}
	key := strings.TrimPrefix(rest, "/")
	q := r.URL.Query()
	s.mu.Lock()
	s.calls = append(s.calls, r.Method+" "+key+"?"+r.URL.RawQuery)
	fail := s.fail
	s.mu.Unlock()
	if fail != nil {
		if status, code := fail(r, key); status != 0 {
			s3Fail(w, r, status, code)
			return
		}
	}
	body, err := io.ReadAll(r.Body)
	if err != nil {
		s.t.Errorf("body: %v", err)
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	switch {
	case key == "" && r.Method == http.MethodGet:
		s.list(w, q)
	case r.Method == http.MethodHead:
		data, ok := s.objects[key]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Length", strconv.Itoa(len(data)))
		w.Header().Set("Last-Modified", s3Time.Format(http.TimeFormat))
		w.WriteHeader(http.StatusOK)
	case r.Method == http.MethodGet:
		data, ok := s.objects[key]
		if !ok {
			s3Fail(w, r, http.StatusNotFound, "NoSuchKey")
			return
		}
		if s.cut { // half of the content, then the connection ends
			w.Header().Set("Content-Length", strconv.Itoa(2*len(data)))
			_, _ = w.Write(data)
			w.(http.Flusher).Flush()
			panic(http.ErrAbortHandler)
		}
		w.Header().Set("Content-Length", strconv.Itoa(len(data)))
		_, _ = w.Write(data)
	case r.Method == http.MethodPut:
		s.write(w, r, key, body)
	case r.Method == http.MethodPost && q.Has("uploads"):
		id := fmt.Sprintf("upload-%d", len(s.uploads)+1)
		s.uploads[id] = map[int][]byte{}
		s3XML(w, http.StatusOK, struct {
			XMLName  xml.Name `xml:"InitiateMultipartUploadResult"`
			Bucket   string
			Key      string
			UploadID string `xml:"UploadId"`
		}{Bucket: s3Bucket, Key: key, UploadID: id})
	case r.Method == http.MethodPost && q.Has("uploadId"):
		s.complete(w, q.Get("uploadId"), key, body)
	case r.Method == http.MethodDelete && q.Has("uploadId"):
		delete(s.uploads, q.Get("uploadId"))
		s.aborted = append(s.aborted, key)
		w.WriteHeader(http.StatusNoContent)
	case r.Method == http.MethodDelete:
		delete(s.objects, key)
		w.WriteHeader(http.StatusNoContent)
	default:
		s.t.Errorf("unexpected request %s %s", r.Method, r.URL)
		w.WriteHeader(http.StatusNotImplemented)
	}
}

// write handles PUT: an object, a part, or a copy of an object or of a part of one.
func (s *s3Server) write(w http.ResponseWriter, r *http.Request, key string, body []byte) {
	q := r.URL.Query()
	if src := r.Header.Get("X-Amz-Copy-Source"); src != "" {
		src, _ = url.PathUnescape(src)
		data, ok := s.objects[strings.TrimPrefix(strings.TrimPrefix(src, "/"), s3Bucket+"/")]
		if !ok {
			s3Fail(w, r, http.StatusNotFound, "NoSuchKey")
			return
		}
		if !q.Has("uploadId") {
			s.objects[key] = slices.Clone(data)
			s3XML(w, http.StatusOK, struct {
				XMLName      xml.Name `xml:"CopyObjectResult"`
				ETag         string
				LastModified time.Time
			}{ETag: `"copy"`, LastModified: s3Time})
			return
		}
		var from, to int
		if _, err := fmt.Sscanf(r.Header.Get("X-Amz-Copy-Source-Range"), "bytes=%d-%d", &from, &to); err != nil {
			s.t.Errorf("copy range %q: %v", r.Header.Get("X-Amz-Copy-Source-Range"), err)
		}
		body = data[from : to+1]
	}
	if q.Has("uploadId") {
		parts, ok := s.uploads[q.Get("uploadId")]
		if !ok {
			s3Fail(w, r, http.StatusNotFound, "NoSuchUpload")
			return
		}
		n, _ := strconv.Atoi(q.Get("partNumber"))
		parts[n] = slices.Clone(body)
		etag := fmt.Sprintf(`"part-%d"`, n)
		if r.Header.Get("X-Amz-Copy-Source") != "" {
			s3XML(w, http.StatusOK, struct {
				XMLName      xml.Name `xml:"CopyPartResult"`
				ETag         string
				LastModified time.Time
			}{ETag: etag, LastModified: s3Time})
			return
		}
		w.Header().Set("ETag", etag)
		w.WriteHeader(http.StatusOK)
		return
	}
	s.objects[key] = slices.Clone(body)
	w.Header().Set("ETag", `"object"`)
	w.WriteHeader(http.StatusOK)
}

// complete puts the parts of an upload together in the order the request names them.
func (s *s3Server) complete(w http.ResponseWriter, id, key string, body []byte) {
	parts, ok := s.uploads[id]
	if !ok {
		s3Fail(w, &http.Request{Method: http.MethodPost}, http.StatusNotFound, "NoSuchUpload")
		return
	}
	var req struct {
		Parts []struct {
			PartNumber int
			ETag       string
		} `xml:"Part"`
	}
	if err := xml.Unmarshal(body, &req); err != nil {
		s.t.Errorf("complete: %v", err)
	}
	var data []byte
	for i, p := range req.Parts {
		if p.PartNumber != i+1 || p.ETag != fmt.Sprintf(`"part-%d"`, i+1) {
			s.t.Errorf("part %d: %+v", i+1, p)
		}
		data = append(data, parts[p.PartNumber]...)
	}
	s.objects[key] = data
	delete(s.uploads, id)
	s3XML(w, http.StatusOK, struct {
		XMLName xml.Name `xml:"CompleteMultipartUploadResult"`
		Bucket  string
		Key     string
		ETag    string
	}{Bucket: s3Bucket, Key: key, ETag: `"complete"`})
}

type s3ListObject struct {
	Key          string
	LastModified time.Time
	Size         int
	ETag         string
}

type s3ListPrefix struct {
	Prefix string
}

// list answers ListObjectsV2 with prefix, delimiter and pages; the continuation token is
// the number of entries already returned.
func (s *s3Server) list(w http.ResponseWriter, q url.Values) {
	prefix, delim := q.Get("prefix"), q.Get("delimiter")
	type item struct {
		name string
		dir  bool
	}
	seen := map[string]bool{}
	var items []item
	for k := range s.objects {
		rest, ok := strings.CutPrefix(k, prefix)
		if !ok {
			continue
		}
		if i := strings.Index(rest, delim); delim != "" && i >= 0 {
			if p := prefix + rest[:i+len(delim)]; !seen[p] {
				seen[p] = true
				items = append(items, item{p, true})
			}
			continue
		}
		items = append(items, item{k, false})
	}
	slices.SortFunc(items, func(a, b item) int { return strings.Compare(a.name, b.name) })
	start, _ := strconv.Atoi(q.Get("continuation-token"))
	n := 1000
	if m, err := strconv.Atoi(q.Get("max-keys")); err == nil && m > 0 {
		n = m
	}
	if s.page > 0 {
		n = min(n, s.page)
	}
	end := min(start+n, len(items))
	res := struct {
		XMLName               xml.Name `xml:"ListBucketResult"`
		Name                  string
		Prefix                string
		KeyCount              int
		IsTruncated           bool
		NextContinuationToken string         `xml:",omitempty"`
		Contents              []s3ListObject `xml:"Contents"`
		CommonPrefixes        []s3ListPrefix `xml:"CommonPrefixes"`
	}{Name: s3Bucket, Prefix: prefix, KeyCount: end - start, IsTruncated: end < len(items)}
	if res.IsTruncated {
		res.NextContinuationToken = strconv.Itoa(end)
	}
	for _, it := range items[start:end] {
		if it.dir {
			res.CommonPrefixes = append(res.CommonPrefixes, s3ListPrefix{it.name})
		} else {
			res.Contents = append(res.Contents, s3ListObject{Key: it.name, LastModified: s3Time, Size: len(s.objects[it.name]), ETag: `"x"`})
		}
	}
	s3XML(w, http.StatusOK, res)
}
