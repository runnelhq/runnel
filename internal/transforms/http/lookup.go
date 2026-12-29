package http

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/runnelhq/runnel/internal/action"
	"github.com/runnelhq/runnel/internal/format"
	"github.com/runnelhq/runnel/internal/httpapi"
	"github.com/runnelhq/runnel/internal/jsonrecord"
	"github.com/runnelhq/runnel/internal/model"
	"github.com/runnelhq/runnel/internal/record"
	"github.com/runnelhq/runnel/internal/transform"
)

// http.lookup adds values of an API to each record, like db.lookup those of a table: one
// request per record, several at the same time, with the records in their order (S108b).
// The requests are built in lookuprequest.go and sent in lookuprun.go.
var lookupDefinition = transform.Definition{
	Type:         "http.lookup",
	RecordErrors: true,
	Category:     transform.CategoryCombine,
	Reach:        action.Outside,
	Label:        "HTTP Lookup",
	Description:  "Adds values from a REST API to each record, with one request per record",
	Example:      "connection: crm\nurl: \"customers/{{ record.customer }}\"\nreturn:\n  - { from: name, as: customerName }\n  - { from: address.city, as: city, default: \"\" }\n",
	Config:       lookup{},
	New:          newLookup,
	Reference: action.Reference{
		Outputs: []action.OutputField{{Name: "<return[].as>", Type: "any", Description: "The value at from with its type, or the default when nothing is found or the answer has no value there"}},
		Records: "Passes every record on with the returned fields, in the order they came in; with notFound: drop, records without a match are dropped.",
		Errors:  "A record goes to the error link when the API gives no answer or answers with status 400 or above (404 counts as not found), when the answer is no JSON, has nothing at records or a value does not fit its type, when a value in url is \".\" or \"..\", and with notFound: error or multiple: error; without an error link, the pipeline stops. Status 401 or 403 stops the pipeline in any case, as does a failed sign-in, and 20 requests in a row without an answer or with status 429 or 5xx.",
		Limits: []string{
			"maxConcurrentRequests requests are sent at the same time (default 4, at most 64); at most ten times as many records are on their way, waiting for older ones.",
			"maxRequestsPerSecond limits the requests with their repeats (default 10; 0: no limit). 1,000 different requests take about 2 minutes, 100,000 about 3 hours; for large amounts read the list with http.input and join it with core.stream-lookup.",
			"cache keeps the results of the last requests (default 1000); the same request is sent only once, also at the same time. Errors are not kept.",
			"Without an answer or after 429, 502, 503 and 504, a request is repeated as retry says (default 3 attempts, 1s apart); with POST only if retry is set. After 429 or 503 with Retry-After, all requests wait as long as the API asks, at most retryAfter.maxWait (default 1m) and retryAfter.maxRetries times (default 3).",
			"timeout limits each request (default 30s), maxSize each answer (default 10MB).",
		},
	},
}

type lookup struct {
	Method     string            `json:"method" doc:"HTTP method; POST for APIs that take a search in the body, never to change data" schema:"enum=GET|POST,default=GET"`
	Connection string            `json:"connection" doc:"Connection of the API (the name of a file <name>.connection.yaml) with base address and sign-in: http, or m365 for Microsoft Graph; empty: url is a full address" schema:"connection=http|m365,example=crm"`
	URL        string            `json:"url" doc:"Address of the request, e.g. customers/{{ record.customer }}; with connection relative to its baseUrl. The results of {{ … }} are encoded, so that they stay one part of the address; if one is empty, nothing is requested and the record counts as not found" schema:"required,example=https://api.example.com/customers/{{ record.customer }},expressions"`
	Query      map[string]string `json:"query" doc:"Query parameters, added to the address with encoding; {{ … }} is evaluated per record. An empty value is sent as it is" schema:"expressions"`
	Headers    map[string]string `json:"headers" doc:"Headers of the request, e.g. Accept; {{ … }} is evaluated per record; tokens belong into a connection, never into the file" schema:"expressions"`
	Body       any               `json:"body" doc:"Body with POST: a text is sent as text, other values (maps, lists, numbers) as JSON; {{ … }} is evaluated per record. In a map the values are encoded, in a text they are not" schema:"expressions,only=method:POST"`
	Records    string            `json:"records" doc:"Path to the match inside the answer, with dots, e.g. data; for a list see multiple; empty: the answer itself" schema:"example=data"`
	Return     []lookupReturn    `json:"return" doc:"Values of the match added to the record" schema:"required"`
	NotFound   string            `json:"notFound" doc:"Records without a match (status 404, an empty list or answer, an empty value in url): keep them with the defaults, drop them, or treat them as errors (error link)" schema:"enum=keep|drop|error,default=keep"`
	Multiple   string            `json:"multiple" doc:"Several matches: take the first in the answer, or treat the record as an error" schema:"enum=first|error,default=first"`
	Cache      *int              `json:"cache" doc:"Results kept in memory, by request; 0: ask the API for every record" schema:"default=1000"`

	MaxConcurrentRequests *int                `json:"maxConcurrentRequests" doc:"Most requests at the same time, 1 to 64; the records keep their order" schema:"default=4"`
	MaxRequestsPerSecond  *int                `json:"maxRequestsPerSecond" doc:"Most requests per second; 0: no limit" schema:"default=10"`
	Retry                 *lookupRetry        `json:"retry" doc:"Repeating a request without an answer or with status 429, 502, 503 or 504; on by default, with POST only if set"`
	RetryAfter            *httpapi.RetryAfter `json:"retryAfter" doc:"Asking again when the API answers 429 or 503 with Retry-After (wait in seconds or a date), after a wait for all requests; on by default"`
	Timeout               string              `json:"timeout" doc:"Longest time for one request and its answer, e.g. 10s" schema:"format=runnel-duration,default=30s"`
	MaxSize               string              `json:"maxSize" doc:"Largest answer to read, e.g. 10MB or 500KB" schema:"default=10MB"`

	request requestTemplate
	fields  jsonrecord.Fields
	// attempts of a request and the waits between them.
	attempts int
	retry    model.Retry
}

type lookupReturn struct {
	From    string `json:"from" doc:"Where the value is in the match, with dots for nested objects, e.g. address.city" schema:"required,example=address.city"`
	As      string `json:"as" doc:"Field for the value; empty: the last part of from, e.g. city" schema:"format=runnel-new-field"`
	Type    string `json:"type" doc:"Type of the value; empty: as in the answer (numbers, text, true/false, lists and objects)" schema:"example=date,enum=string|int|decimal|float|bool|date|datetime|json"`
	Format  string `json:"format" doc:"For values given as text: number pattern like #.##0,00 or date pattern like dd.MM.yyyy" schema:"example=dd.MM.yyyy"`
	Default any    `json:"default" doc:"Value when nothing is found or the match has no value there; missing: an empty value"`
}

// lookupRetry is retry of a workflow action (model.Retry) with its own defaults.
type lookupRetry struct {
	Attempts *int   `json:"attempts" doc:"Most attempts, including the first one; 1: no repeats" schema:"default=3"`
	Backoff  string `json:"backoff" doc:"Wait before the second attempt, e.g. 1s" schema:"format=runnel-duration,default=1s"`
	Strategy string `json:"strategy" doc:"Waits after that: fixed (always backoff) or exponential (doubles each time)" schema:"enum=fixed|exponential,default=fixed"`
}

const (
	lookupTimeout     = 30 * time.Second
	lookupCache       = 1000
	lookupConcurrent  = 4
	lookupPerSecond   = 10
	lookupMaxFailures = 20 // requests in a row without a usable answer
)

func newLookup(with map[string]any) (transform.Transform, error) {
	t := &lookup{}
	if err := transform.DecodeConfig(with, t); err != nil {
		return nil, err
	}
	if m := methodOf(t.Method); m != http.MethodGet && m != http.MethodPost {
		return nil, fmt.Errorf("invalid method %q (expected GET or POST)", t.Method)
	}
	if t.Body != nil && methodOf(t.Method) == http.MethodGet {
		return nil, errors.New("body needs method: POST")
	}
	if err := t.checkURL(); err != nil {
		return nil, &transform.FieldError{Field: "url", Err: err}
	}
	var err error
	if t.request, err = newRequestTemplate(t); err != nil {
		return nil, err
	}
	if err := t.checkReturn(); err != nil {
		return nil, err
	}
	switch t.NotFound {
	case "", "keep", "drop", "error":
	default:
		return nil, fmt.Errorf("invalid notFound %q (expected keep, drop or error)", t.NotFound)
	}
	switch t.Multiple {
	case "", "first", "error":
	default:
		return nil, fmt.Errorf("invalid multiple %q (expected first or error)", t.Multiple)
	}
	if err := t.checkLimits(with); err != nil {
		return nil, err
	}
	return t, nil
}

// checkURL checks the fixed part of the address. Without a connection it must hold the
// host, so that a value of a record never decides where a request goes.
func (t *lookup) checkURL() error {
	raw := strings.TrimSpace(t.URL)
	if raw == "" {
		return errors.New("url is empty")
	}
	fixed, _, dynamic := strings.Cut(raw, "{{")
	if t.Connection != "" || later(fixed) {
		return nil
	}
	if !dynamic {
		_, err := httpapi.ParseURL(raw)
		return err
	}
	_, rest, ok := strings.Cut(fixed, "://")
	if !ok || !strings.ContainsAny(rest, "/?") {
		return errors.New("url: without a connection the address must begin with http:// or https:// and the host; {{ … }} is only possible after it, e.g. https://api.example.com/customers/{{ record.id }}")
	}
	_, err := httpapi.ParseURL(fixed)
	return err
}

func (t *lookup) checkReturn() error {
	if len(t.Return) == 0 {
		return errors.New("return: name at least one value to add")
	}
	fields := make([]jsonrecord.Field, len(t.Return))
	seen := map[string]bool{}
	for i := range t.Return {
		r := &t.Return[i]
		if r.From == "" {
			return fmt.Errorf("return[%d]: from is empty", i)
		}
		if r.As == "" {
			r.As = r.From[strings.LastIndex(r.From, ".")+1:]
		}
		if seen[r.As] {
			return fmt.Errorf("return: the field %q is set twice; give one of them another name with as", r.As)
		}
		seen[r.As] = true
		fields[i] = jsonrecord.Field{Name: r.As, From: r.From, Type: r.Type, Format: r.Format}
	}
	var err error
	if t.fields, err = jsonrecord.NewFields(fields); err != nil {
		return fmt.Errorf("return: %w", err)
	}
	for i := range t.Return {
		r := &t.Return[i]
		if s, ok := r.Default.(string); ok && later(s) {
			continue
		}
		v, err := record.Normalize(r.Default)
		if err == nil {
			v, err = t.fields.Convert(i, v)
		}
		if err != nil {
			return fmt.Errorf("return[%d] (%s): default: %w", i, r.From, err)
		}
		r.Default = v
	}
	return nil
}

// checkLimits checks the numbers and times; those given as ${…} when the pipeline runs.
func (t *lookup) checkLimits(with map[string]any) error {
	number := func(in map[string]any, name string, v *int, least, most int) error {
		if s, ok := in[name].(string); v == nil || ok && later(s) || (*v >= least && (most == 0 || *v <= most)) {
			return nil
		}
		if most > 0 {
			return fmt.Errorf("%s must be between %d and %d", name, least, most)
		}
		return fmt.Errorf("%s must be at least %d", name, least)
	}
	retry, _ := with["retry"].(map[string]any)
	if t.Retry == nil {
		t.Retry = &lookupRetry{}
		if methodOf(t.Method) == http.MethodPost {
			one := 1
			t.Retry.Attempts = &one
		}
	}
	if err := errors.Join(
		number(with, "cache", t.Cache, 0, 0),
		number(with, "maxConcurrentRequests", t.MaxConcurrentRequests, 1, httpapi.MaxConcurrent),
		number(with, "maxRequestsPerSecond", t.MaxRequestsPerSecond, 0, 0),
		number(retry, "attempts", t.Retry.Attempts, 1, 0),
	); err != nil {
		return err
	}
	t.attempts = or(t.Retry.Attempts, 3)
	t.retry = model.Retry{Backoff: "1s", Strategy: model.RetryStrategy(t.Retry.Strategy)}
	if t.Retry.Backoff != "" {
		t.retry.Backoff = model.Duration(t.Retry.Backoff)
	}
	switch t.retry.Strategy {
	case "", model.RetryFixed, model.RetryExponential:
	default:
		return fmt.Errorf("retry: invalid strategy %q (expected fixed or exponential)", t.Retry.Strategy)
	}
	if _, err := t.retry.Backoff.Value(); err != nil && !later(t.Retry.Backoff) {
		return fmt.Errorf("retry: backoff: %w", err)
	}
	if t.RetryAfter != nil && !later(t.RetryAfter.MaxWait) {
		if err := t.RetryAfter.Check(); err != nil {
			return err
		}
	}
	if _, err := parseTimeout(t.Timeout, lookupTimeout); err != nil && !later(t.Timeout) {
		return err
	}
	if _, err := format.ParseSize("maxSize", t.MaxSize, httpapi.DefaultMaxSize); err != nil && !later(t.MaxSize) {
		return err
	}
	return nil
}

func or(v *int, standard int) int {
	if v == nil {
		return standard
	}
	return *v
}

// Init checks the fields the request uses and adds the returned ones.
func (t *lookup) Init(ic *transform.InitContext) (record.Schema, error) {
	t.request.use(ic.Use)
	s := ic.In
	for _, f := range t.fields.Schema().Fields {
		s = s.With(f.Name, f.Type)
	}
	return s, nil
}

// address is the address in messages about all records: as configured, without the query,
// which may hold keys.
func (t *lookup) address() string {
	u, _, _ := strings.Cut(strings.TrimSpace(t.URL), "?")
	return methodOf(t.Method) + " " + u
}
