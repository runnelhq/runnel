package http

import (
	"bytes"
	"context"
	"crypto/sha256"
	stdjson "encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/runnelhq/runnel/internal/action"
	"github.com/runnelhq/runnel/internal/connection"
	"github.com/runnelhq/runnel/internal/format"
	"github.com/runnelhq/runnel/internal/httpapi"
	"github.com/runnelhq/runnel/internal/jsonrecord"
	"github.com/runnelhq/runnel/internal/model"
	"github.com/runnelhq/runnel/internal/pagination"
	"github.com/runnelhq/runnel/internal/record"
	"github.com/runnelhq/runnel/internal/transform"
)

// http.input reads the records of a REST API (S108a): one answer, or all pages of a paged
// API one after another, so that only one page is in memory. The request is that of the
// action http.request (internal/httpapi), records and fields are those of json.input
// (internal/jsonrecord).
var inputDefinition = transform.Definition{
	Type:         "http.input",
	RecordErrors: true,
	Category:     transform.CategoryInput,
	Reach:        action.Outside,
	Label:        "HTTP Input",
	Description:  "Reads the objects of a REST API as records, also page by page",
	Example:      "connection: shop-api\nurl: orders\nquery:\n  status: open\nrecords: data\npaginate:\n  style: cursor\n  next: meta.next_cursor\nfields:\n  - { name: id, type: int }\n  - { name: customer, from: customer.id }\n",
	Config:       input{},
	New:          newInput,
	DetectFields: detectFields,
	Reference: action.Reference{
		Outputs: []action.OutputField{{Name: "<fields[].name>", Type: "any", Description: "The value at from with the type of the field; without fields, every key with its value (whole numbers int, others decimal, objects and lists json)"}},
		Records: "Creates one record per object and passes it to all data links, page after page in the order of the API; it has no incoming links.",
		Errors:  "A value that does not fit its type goes to the error link with its record; without one, the pipeline stops. Stops the pipeline when the API answers with status 400 or above, does not answer within timeout, asks to wait longer than retryAfter.maxWait or sends no JSON, when an answer is larger than maxSize or has no list at records, and when paginate exceeds maxPages, leads to another host or gets the same page twice in a row. Records of earlier pages have been passed on by then; write them with db.upsert, so that a repeated run does no harm.",
		Limits: []string{
			"timeout limits each request (default 60s), maxSize each answer (default 10MB); with paginate per page.",
			"After 429 or 503 with Retry-After, the request is repeated at most retryAfter.maxRetries times (default 3), waiting at most retryAfter.maxWait (default 1m).",
			"paginate reads at most maxPages pages (default 10,000), all on the host of the first page; one page is held in memory.",
		},
	},
}

type input struct {
	Method     string              `json:"method" doc:"HTTP method; POST for APIs that take a search in the body" schema:"enum=GET|POST,default=GET"`
	Connection string              `json:"connection" doc:"Connection of the API (the name of a file <name>.connection.yaml) with base address and sign-in: http, or m365 for Microsoft Graph; empty: url is a full address" schema:"connection=http|m365,example=shop-api"`
	URL        string              `json:"url" doc:"Address with http:// or https://, e.g. https://api.example.com/orders; with connection relative to its baseUrl, e.g. orders; with an m365 connection only relative to Microsoft Graph" schema:"example=https://api.example.com/orders"`
	Query      map[string]string   `json:"query" doc:"Query parameters, added to the address with encoding, e.g. status: open; may use ${…}"`
	Headers    map[string]string   `json:"headers" doc:"Headers of the request, e.g. Accept; tokens belong into a connection, never into the file"`
	Body       any                 `json:"body" doc:"Body with POST: a text is sent as text, other values (maps, lists, numbers) as JSON; the same for every page" schema:"only=method:POST"`
	Records    string              `json:"records" doc:"Path to the list of records inside the answer, with dots, e.g. data.items; empty: the answer itself" schema:"example=data.items"`
	Fields     []jsonrecord.Field  `json:"fields" doc:"Fields to read, with path and type; empty: all keys of the objects as they are"`
	Paginate   *paginate           `json:"paginate" doc:"Reading all pages of a paged API; without it, only one answer is read"`
	Timeout    string              `json:"timeout" doc:"Longest time for one request and its answer (with paginate: per page), e.g. 30s or 5m" schema:"format=runnel-duration,default=60s"`
	MaxSize    string              `json:"maxSize" doc:"Largest answer to read, e.g. 10MB or 500KB; with paginate per page" schema:"default=10MB"`
	RetryAfter *httpapi.RetryAfter `json:"retryAfter" doc:"Asking again when the API answers 429 or 503 with Retry-After (wait in seconds or a date); on by default"`

	fields jsonrecord.Fields
}

// paginate is pagination.Config without the path of the items (records) and their number,
// which a stream does not limit.
type paginate struct {
	Style     string `json:"style" doc:"How the next page is found: link (header Link rel=next), url (address in the body), cursor (value in the body as query parameter), page (page number) or offset (records read so far)" schema:"required,enum=link|url|cursor|page|offset"`
	Next      string `json:"next" doc:"Path in the body to the address of the next page (url) or to the cursor (cursor), e.g. @odata.nextLink or meta.next_cursor" schema:"example=meta.next_cursor,only=style:url|cursor"`
	Param     string `json:"param" doc:"Query parameter for the cursor, page number or offset; empty: cursor, page or offset" schema:"example=starting_after,only=style:cursor|page|offset"`
	Start     *int   `json:"start" doc:"First page number (page) or offset (offset); empty: 1 for page, 0 for offset" schema:"only=style:page|offset"`
	Size      int    `json:"size" doc:"Records per page; with page and offset, a shorter page is the last one; with sizeParam it is also sent" schema:"example=100"`
	SizeParam string `json:"sizeParam" doc:"Query parameter for the page size, e.g. per_page or limit" schema:"example=per_page"`
	MaxPages  int    `json:"maxPages" doc:"Most pages to read; more stop the pipeline" schema:"default=10000"`
}

const defaultMaxPages = 10000

func (p *paginate) config() pagination.Config {
	c := pagination.Config{Style: p.Style, Next: p.Next, Param: p.Param, Start: p.Start, Size: p.Size, SizeParam: p.SizeParam, MaxPages: p.MaxPages}
	if c.MaxPages == 0 {
		c.MaxPages = defaultMaxPages
	}
	return c
}

func newInput(with map[string]any) (transform.Transform, error) {
	t := &input{}
	if err := transform.DecodeConfig(with, t); err != nil {
		return nil, err
	}
	if m := t.method(); m != http.MethodGet && m != http.MethodPost {
		return nil, fmt.Errorf("invalid method %q (expected GET or POST)", t.Method)
	}
	switch {
	case t.Connection == "" && strings.TrimSpace(t.URL) == "":
		return nil, errors.New(`missing required field "url" (or a connection with its baseUrl)`)
	case t.Connection == "" && !later(t.URL):
		if _, err := httpapi.ParseURL(t.URL); err != nil {
			return nil, err
		}
	}
	if t.Body != nil && t.method() == http.MethodGet {
		return nil, errors.New("body needs method: POST")
	}
	for _, name := range []string{"url", "query", "headers", "body"} {
		if hasExpression(with[name]) {
			return nil, fmt.Errorf("%s: expressions {{ … }} are not available here; use a parameter or variable with ${…}", name)
		}
	}
	if _, err := parseTimeout(t.Timeout, httpapi.DefaultTimeout); err != nil && !later(t.Timeout) {
		return nil, err
	}
	if _, err := format.ParseSize("maxSize", t.MaxSize, httpapi.DefaultMaxSize); err != nil && !later(t.MaxSize) {
		return nil, err
	}
	if t.RetryAfter != nil && !later(t.RetryAfter.MaxWait) {
		if err := t.RetryAfter.Check(); err != nil {
			return nil, err
		}
	}
	if err := t.checkPaginate(with); err != nil {
		return nil, err
	}
	var err error
	t.fields, err = jsonrecord.NewFields(t.Fields)
	return t, err
}

func (t *input) checkPaginate(with map[string]any) error {
	if t.Paginate == nil {
		return nil
	}
	c := t.Paginate.config()
	if err := c.Check(); err != nil {
		// A size given as ${…} is checked when the pipeline runs.
		p, _ := with["paginate"].(map[string]any)
		size, _ := p["size"].(string)
		if !errors.Is(err, pagination.ErrNeedsSize) || !later(size) {
			return err
		}
	}
	if t.Records == "" && c.Next != "" && (c.Style == "url" || c.Style == "cursor") {
		// Else the list would be the whole answer, without a place for the next page.
		return fmt.Errorf("paginate: style %s needs records (the path to the list next to %s)", c.Style, c.Next)
	}
	return nil
}

// later reports whether a value is only known when the pipeline runs.
func later(s string) bool { return strings.Contains(s, "${") }

// hasExpression reports {{ in the texts of a value.
func hasExpression(v any) bool {
	switch v := v.(type) {
	case string:
		return strings.Contains(v, "{{")
	case map[string]any:
		for _, e := range v {
			if hasExpression(e) {
				return true
			}
		}
	case []any:
		return slices.ContainsFunc(v, hasExpression)
	}
	return false
}

func (t *input) method() string { return methodOf(t.Method) }

func methodOf(s string) string {
	if s == "" {
		return http.MethodGet
	}
	return strings.ToUpper(s)
}

// parseTimeout reads the option timeout; empty: standard.
func parseTimeout(text string, standard time.Duration) (time.Duration, error) {
	if text == "" {
		return standard, nil
	}
	d, err := model.Duration(text).Value()
	if err != nil {
		return 0, fmt.Errorf("timeout: %w", err)
	}
	return d, nil
}

// Init reports the schema of the fields; the API is not asked.
func (t *input) Init(*transform.InitContext) (record.Schema, error) {
	return t.fields.Schema(), nil
}

func (t *input) Process(ctx context.Context, _ <-chan transform.Batch, out *transform.Output) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s, err := t.open(ctx, out.Connection, out.Logf)
	if err != nil {
		return err
	}
	var count transform.ReadCount
	for s.next != nil {
		err := s.page(ctx, func(r record.Record) error {
			n := count.Next()
			selected, badField, err := t.fields.Select(r)
			if err != nil {
				return count.Fail(out, r, badField, fmt.Errorf("%s: %srecord %d, field %q: %w", s.where, s.place(), n, badField, err))
			}
			return out.Emit(selected)
		})
		if err != nil {
			return err
		}
	}
	from := s.where
	if s.pager != nil {
		from = fmt.Sprintf("%s (%d %s)", s.where, s.pages, transform.Plural(int64(s.pages), "page"))
	}
	count.Log(out, "record", from)
	return nil
}

// stream reads the pages of an API one after another; without paginate there is one.
type stream struct {
	t     *input
	call  httpapi.Call
	where string // method and address of the first page, without query
	pager *pagination.Pager
	next  *url.URL // nil at the end
	pages int      // pages read
	last  pageSum  // the page before, to find an API that repeats itself
}

// pageSum identifies the list of records of a page without keeping it.
type pageSum struct {
	sum     [sha256.Size]byte
	records int
}

// open prepares the requests; nothing is sent yet.
func (t *input) open(ctx context.Context, resolve connection.Resolver, logf func(slog.Level, string, ...any)) (*stream, error) {
	api, err := httpapi.Connect(ctx, resolve, t.Connection)
	if err != nil {
		return nil, err
	}
	u, err := api.Address(t.URL, t.Query)
	if err != nil {
		return nil, err
	}
	body, err := httpapi.EncodeBody(t.Body)
	if err != nil {
		return nil, err
	}
	timeout, err := parseTimeout(t.Timeout, httpapi.DefaultTimeout)
	if err != nil {
		return nil, err
	}
	maxSize, err := format.ParseSize("maxSize", t.MaxSize, httpapi.DefaultMaxSize)
	if err != nil {
		return nil, err
	}
	s := &stream{t: t, next: u, call: httpapi.Call{API: api, Method: t.method(), Headers: t.Headers, Body: body,
		Timeout: timeout, MaxSize: maxSize, MaxSizeText: t.MaxSize, RetryAfter: t.RetryAfter, Logf: logf}}
	s.where = s.call.Where(u)
	if t.Paginate != nil {
		s.pager, s.next = pagination.New(t.Paginate.config(), u)
	}
	return s, nil
}

// place names the current page in messages; empty without paginate.
func (s *stream) place() string {
	if s.pager == nil {
		return ""
	}
	return fmt.Sprintf("page %d, ", s.pages)
}

// page reads the next page, passes its records to each and finds the page after it. An
// error of each is returned as it is.
func (s *stream) page(ctx context.Context, each func(record.Record) error) error {
	current := s.next
	s.pages++
	fail := func(err error) error {
		if s.pages > 1 && ctx.Err() == nil {
			return fmt.Errorf("page %d: %w", s.pages, err)
		}
		return err
	}
	if s.pager != nil {
		if err := s.pager.StartPage(); err != nil {
			return err
		}
	}
	ans, err := s.call.Fetch(ctx, current)
	if err != nil {
		return fail(err)
	}
	where := s.call.Where(current)
	if ans.Status >= 400 {
		return fail(fmt.Errorf("%s answered with status %s%s", where, ans.Text, ans.Excerpt()))
	}
	body, list, err := recordsIn(ans.Data, s.t.Records, s.pager != nil)
	if err != nil {
		return fail(fmt.Errorf("%s: %s", where, answerMessage(ans, err)))
	}
	// Compared before the first record goes on: none of a repeated page is passed twice.
	sum := pageSum{sum: sha256.Sum256(list)}
	if s.last.records > 0 && sum.sum == s.last.sum {
		return fmt.Errorf("%s: pages %d and %d hold the same records; the API seems not to know the parameter for the page (see paginate)", where, s.pages-1, s.pages)
	}
	var stopped error
	err = readList(list, func(r record.Record) error {
		sum.records++
		stopped = each(r)
		return stopped
	})
	if stopped != nil {
		return stopped
	}
	if err != nil {
		return fail(fmt.Errorf("%s: %s", where, answerMessage(ans, err)))
	}
	s.last, s.next = sum, nil
	s.call.Logf(slog.LevelDebug, "%s: %s, %s%d %s (%d bytes in %s)", where, ans.Text, s.place(), sum.records,
		transform.Plural(int64(sum.records), "record"), len(ans.Data), ans.Duration.Round(time.Millisecond))
	if s.pager != nil {
		s.next, err = s.pager.Next(current, ans.Header, body, sum.records)
	}
	return err
}

// recordsIn returns the text of the records in an answer at the path records (empty for
// none) and the object around it, for the address of the next page; with onlyList a
// single object is an error.
func recordsIn(data []byte, records string, onlyList bool) (body any, list []byte, err error) {
	if !utf8.Valid(data) {
		return nil, nil, jsonrecord.StopError{Err: errors.New("the answer is not encoded in UTF-8")}
	}
	data = bytes.TrimSpace(bytes.TrimPrefix(data, []byte("\xEF\xBB\xBF")))
	list = data
	if records != "" && len(data) > 0 {
		var top map[string]stdjson.RawMessage
		if err := stdjson.Unmarshal(data, &top); err != nil {
			if _, other := errors.AsType[*stdjson.UnmarshalTypeError](err); !other {
				return nil, nil, err
			}
		}
		v, ok := pagination.Lookup(top, records)
		if !ok {
			return nil, nil, jsonrecord.StopError{Err: fmt.Errorf("records: the answer has no %q", records)}
		}
		raw, _ := v.(stdjson.RawMessage)
		body, list = top, raw
	}
	if string(list) == "null" {
		list = nil
	}
	if onlyList && len(list) > 0 && list[0] != '[' {
		what := "the answer"
		if records != "" {
			what = fmt.Sprintf("%q", records)
		}
		return nil, nil, jsonrecord.StopError{Err: fmt.Errorf("records: %s is not a list", what)}
	}
	return body, list, nil
}

// readList passes the records of a list, or of one or more objects after another.
func readList(list []byte, each func(record.Record) error) error {
	dec := stdjson.NewDecoder(bytes.NewReader(list))
	dec.UseNumber()
	for {
		tok, err := dec.Token()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err == nil {
			err = jsonrecord.ReadValue(dec, tok, each)
		}
		if err != nil {
			return err
		}
	}
}

// answerMessage explains an answer that cannot be read, without its content.
func answerMessage(ans httpapi.Answer, err error) string {
	if stop, ok := errors.AsType[jsonrecord.StopError](err); ok {
		return stop.Error()
	}
	typ := ans.Header.Get("Content-Type")
	if typ == "" {
		typ = "no Content-Type"
	}
	return fmt.Sprintf("the answer is not valid JSON (%s): %s", typ, jsonrecord.SyntaxMessage(err, "answer"))
}

// errEnough ends the reading of detectFields.
var errEnough = errors.New("enough records")

// detectFields proposes the fields from the records of the first page.
func detectFields(ctx context.Context, with map[string]any, limit int) (*transform.Detection, error) {
	n, err := newInput(with)
	if err != nil {
		return nil, err
	}
	t := n.(*input)
	s, err := t.open(ctx, connection.ResolverFrom(ctx), func(slog.Level, string, ...any) {})
	if err != nil {
		return nil, err
	}
	d := &transform.Detection{Source: []transform.Fact{{Name: "Request", Value: s.where}}}
	if t.Records != "" {
		d.Source = append(d.Source, transform.Fact{Name: "Records", Value: t.Records})
	}
	var det jsonrecord.Detector
	err = s.page(ctx, func(r record.Record) error {
		if d.Rows == limit {
			return errEnough
		}
		d.Rows++
		det.Add(r, 0)
		return nil
	})
	if err != nil && !errors.Is(err, errEnough) {
		return nil, err
	}
	d.Complete = err == nil && s.next == nil
	d.Fields = det.Fields()
	return d, transform.MergeFields(d, with["fields"])
}
