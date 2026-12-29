package httpapi

import (
	"bytes"
	"encoding/json"
	"fmt"
	"mime"
	"sort"
	"strings"

	"github.com/runnelhq/runnel/internal/httpx"
	"github.com/runnelhq/runnel/internal/record"
)

// Body is the body of a request, encoded once for all pages and repeats; the zero value
// is none.
type Body struct {
	data        []byte
	contentType string
}

// String returns the body as text, e.g. to compare requests.
func (b Body) String() string { return string(b.data) }

// EncodeBody returns the body to send: a text as text (or JSON when it is), other values
// as JSON.
func EncodeBody(v any) (Body, error) {
	switch v := v.(type) {
	case nil:
		return Body{}, nil
	case string:
		if v == "" {
			return Body{}, nil
		}
		ct := "text/plain; charset=utf-8"
		if t := strings.TrimSpace(v); strings.HasPrefix(t, "{") || strings.HasPrefix(t, "[") {
			if json.Valid([]byte(t)) {
				ct = "application/json"
			}
		}
		return Body{data: []byte(v), contentType: ct}, nil
	}
	data, err := json.Marshal(record.JSONValue(v))
	if err != nil {
		return Body{}, fmt.Errorf("body: cannot write as JSON: %w", err)
	}
	return Body{data: data, contentType: "application/json"}, nil
}

// Value reads an answer in JSON into a value; other answers stay text.
func (a Answer) Value() any {
	media, _, _ := mime.ParseMediaType(a.Header.Get("Content-Type"))
	if media == "application/json" || strings.HasSuffix(media, "+json") {
		dec := json.NewDecoder(bytes.NewReader(a.Data))
		dec.UseNumber()
		var v any
		if err := dec.Decode(&v); err == nil && !dec.More() {
			return httpx.Numbers(v)
		}
	}
	return string(a.Data)
}

// Headers returns the headers of the answer with lowercase names; several values are
// joined with ", ".
func (a Answer) Headers() map[string]any {
	h := a.Header
	keys := make([]string, 0, len(h))
	for k := range h {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	out := make(map[string]any, len(h))
	for _, k := range keys {
		out[strings.ToLower(k)] = strings.Join(h[k], ", ")
	}
	return out
}

// Excerpt returns the beginning of an error answer for the message, with a leading colon;
// empty for an empty answer.
func (a Answer) Excerpt() string {
	s := strings.Join(strings.Fields(string(a.Data)), " ")
	if s == "" {
		return ""
	}
	if r := []rune(s); len(r) > 200 {
		s = string(r[:200]) + "…"
	}
	return ": " + s
}
