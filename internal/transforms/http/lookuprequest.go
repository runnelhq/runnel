package http

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/url"
	"slices"
	"strings"

	"github.com/runnelhq/runnel/internal/expr"
	"github.com/runnelhq/runnel/internal/httpapi"
	"github.com/runnelhq/runnel/internal/record"
	"github.com/runnelhq/runnel/internal/transform"
)

// requestTemplate is the request of http.lookup with its expressions, compiled. Like
// transform.Expression it belongs to one goroutine.
type requestTemplate struct {
	url     textValue
	query   map[string]textValue
	headers map[string]textValue
	body    any // as configured, with the texts that hold an expression as *transform.Expression
	// used are the fields of the records it reads, each with where.
	used []usedField
}

type usedField struct{ field, path string }

// textValue is a text of the configuration, with or without expressions (nil).
type textValue struct {
	fixed string
	x     *transform.Expression
}

func newRequestTemplate(t *lookup) (requestTemplate, error) {
	q := requestTemplate{query: map[string]textValue{}, headers: map[string]textValue{}}
	var err error
	if q.url, err = q.compile("url", strings.TrimSpace(t.URL)); err != nil {
		return q, err
	}
	for _, name := range slices.Sorted(maps.Keys(t.Query)) {
		if q.query[name], err = q.compile("query."+name, t.Query[name]); err != nil {
			return q, err
		}
	}
	q.body, err = q.compileBody(t.Body)
	if err != nil {
		return q, err
	}
	for _, name := range slices.Sorted(maps.Keys(t.Headers)) {
		if name == "" || strings.ContainsFunc(name, func(r rune) bool { return r <= ' ' || r > '~' || strings.ContainsRune(`"(),/:;<=>?@[\]{}`, r) }) {
			return q, fmt.Errorf("headers: %q is not a valid name of a header", name)
		}
		if q.headers[name], err = q.compile("headers."+name, t.Headers[name]); err != nil {
			return q, err
		}
	}
	return q, nil
}

func (q *requestTemplate) compile(path, s string) (textValue, error) {
	if !expr.Contains(s) {
		return textValue{fixed: s}, nil
	}
	x, err := transform.CompileExpression(s)
	if err != nil {
		return textValue{}, &transform.FieldError{Field: path, Err: err}
	}
	for _, f := range x.Fields() {
		q.used = append(q.used, usedField{f, path})
	}
	return textValue{x: x}, nil
}

func (q *requestTemplate) compileBody(v any) (any, error) {
	switch v := v.(type) {
	case string:
		t, err := q.compile("body", v)
		if err != nil || t.x == nil {
			return v, err
		}
		return t.x, nil
	case map[string]any:
		out := make(map[string]any, len(v))
		for _, k := range slices.Sorted(maps.Keys(v)) {
			e, err := q.compileBody(v[k])
			if err != nil {
				return nil, err
			}
			out[k] = e
		}
		return out, nil
	case []any:
		out := make([]any, len(v))
		for i, e := range v {
			var err error
			if out[i], err = q.compileBody(e); err != nil {
				return nil, err
			}
		}
		return out, nil
	}
	return v, nil
}

// use reports the fields the request reads.
func (q *requestTemplate) use(use func(field, path string)) {
	for _, u := range q.used {
		use(u.field, u.path)
	}
}

// field is the first field of the record the request reads, for the error link.
func (q *requestTemplate) field() string {
	if len(q.used) == 0 {
		return ""
	}
	return q.used[0].field
}

// request is a request for one record.
type request struct {
	url     *url.URL
	headers map[string]string
	body    httpapi.Body
}

// errEmptyValue reports an empty value in the address: nothing is requested, as
// customers/ would give the list of all customers and its first entry a wrong match.
var errEmptyValue = errors.New("the value is empty")

// build returns the request for a record.
func (q *requestTemplate) build(ctx context.Context, api *httpapi.API, out *transform.Output, r record.Record) (*request, error) {
	raw := q.url.fixed
	if q.url.x != nil {
		var err error
		if raw, err = q.url.x.Join(ctx, out, r, addressPart); err != nil {
			return nil, fmt.Errorf("url: %w", err)
		}
	}
	query, err := q.texts(ctx, out, r, q.query, "query")
	if err != nil {
		return nil, err
	}
	req := &request{}
	if req.url, err = api.Address(raw, query); err != nil {
		return nil, err
	}
	if req.headers, err = q.texts(ctx, out, r, q.headers, "headers"); err != nil {
		return nil, err
	}
	for name, v := range req.headers {
		if strings.ContainsFunc(v, func(r rune) bool { return r < ' ' && r != '\t' || r == 0x7f }) {
			return nil, fmt.Errorf("headers.%s: the value contains a line break or another control character", name)
		}
	}
	body, err := evalBody(ctx, out, r, q.body)
	if err != nil {
		return nil, fmt.Errorf("body: %w", err)
	}
	req.body, err = httpapi.EncodeBody(body)
	return req, err
}

// addressPart encodes the result of an expression in url, so that it stays one part of
// the address: "../admin?x=1" becomes ..%2Fadmin%3Fx%3D1.
func addressPart(before string, v any) (string, error) {
	s := expr.Format(v)
	if strings.TrimSpace(s) == "" {
		return "", errEmptyValue
	}
	if part := before[strings.LastIndex(before, "/")+1:] + s; !strings.Contains(before, "?") && (dots(s) || dots(part)) {
		return "", fmt.Errorf("the value %q would lead to another address", s)
	}
	return strings.ReplaceAll(url.QueryEscape(s), "+", "%20"), nil
}

// dots reports whether a part of an address means this folder or the one above.
func dots(s string) bool { return s == "." || s == ".." }

func (*requestTemplate) texts(ctx context.Context, out *transform.Output, r record.Record, from map[string]textValue, path string) (map[string]string, error) {
	if len(from) == 0 {
		return nil, nil
	}
	to := make(map[string]string, len(from))
	for name, t := range from {
		to[name] = t.fixed
		if t.x == nil {
			continue
		}
		v, err := t.x.Value(ctx, out, r)
		if err != nil {
			return nil, fmt.Errorf("%s.%s: %w", path, name, err)
		}
		to[name] = expr.Format(v)
	}
	return to, nil
}

func evalBody(ctx context.Context, out *transform.Output, r record.Record, v any) (any, error) {
	switch v := v.(type) {
	case *transform.Expression:
		return v.Value(ctx, out, r)
	case map[string]any:
		m := make(map[string]any, len(v))
		for k, e := range v {
			x, err := evalBody(ctx, out, r, e)
			if err != nil {
				return nil, err
			}
			m[k] = x
		}
		return m, nil
	case []any:
		l := make([]any, len(v))
		for i, e := range v {
			x, err := evalBody(ctx, out, r, e)
			if err != nil {
				return nil, err
			}
			l[i] = x
		}
		return l, nil
	}
	return v, nil
}

// key identifies the request in the cache; a hash, so that a large body is not kept.
func (r *request) key() string {
	h := sha256.New()
	add := func(s string) { _, _ = fmt.Fprintf(h, "%d:", len(s)); _, _ = io.WriteString(h, s) }
	add(r.url.String())
	add(r.body.String())
	for _, name := range slices.Sorted(maps.Keys(r.headers)) {
		add(name)
		add(r.headers[name])
	}
	return string(h.Sum(nil))
}
