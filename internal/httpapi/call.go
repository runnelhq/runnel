package httpapi

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/runnelhq/runnel/internal/model"
)

// Defaults of the limits of one request.
const (
	DefaultTimeout = 60 * time.Second
	DefaultMaxSize = 10 << 20
)

// client sends the requests of all blocks; proxies come from the environment
// (HTTPS_PROXY), like in other programs.
var client = &http.Client{Transport: transport()}

// MaxConcurrent is the most requests a block sends to an API at the same time.
const MaxConcurrent = 64

// transport is the default one, but keeps a connection for each of the concurrent
// requests instead of two; else most of them would sign in to TLS again.
func transport() *http.Transport {
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.MaxIdleConnsPerHost = MaxConcurrent
	return t
}

// RetryAfter is the option retryAfter of a block (S63b): an API that answers
// 429 (too many requests) or 503 (unavailable) with Retry-After is asked again after the
// wait it names.
type RetryAfter struct {
	MaxRetries *int   `json:"maxRetries" doc:"Most repeats of one request after 429 or 503 with Retry-After; 0: none" schema:"default=3"`
	MaxWait    string `json:"maxWait" doc:"Longest wait the API may ask for; a longer one is an error" schema:"format=runnel-duration,default=1m"`
}

const (
	defaultMaxRetries = 3
	defaultMaxWait    = time.Minute
)

// Check reports values that are not valid.
func (c *RetryAfter) Check() error {
	_, _, err := c.limits()
	return err
}

func (c *RetryAfter) limits() (int, time.Duration, error) {
	retries, wait := defaultMaxRetries, defaultMaxWait
	if c == nil {
		return retries, wait, nil
	}
	if c.MaxRetries != nil {
		if *c.MaxRetries < 0 {
			return 0, 0, fmt.Errorf("retryAfter: maxRetries must not be negative")
		}
		retries = *c.MaxRetries
	}
	if c.MaxWait != "" {
		d, err := model.Duration(c.MaxWait).Value()
		if err != nil {
			return 0, 0, fmt.Errorf("retryAfter: maxWait: %w", err)
		}
		wait = d
	}
	return retries, wait, nil
}

// Answer is a read answer of the API.
type Answer struct {
	Status   int
	Text     string // e.g. "200 OK"
	Header   http.Header
	Data     []byte
	Duration time.Duration
	// Saved reports that the body went to Call.Save instead of Data.
	Saved bool
}

// Call sends requests with everything that stays the same between them, e.g. between the
// pages of a paged API.
type Call struct {
	// API is the connection; nil without one.
	API    *API
	Method string
	// Headers of the block; they win over those of the connection, but not over its sign-in.
	Headers map[string]string
	Body    Body
	// Timeout limits each attempt with its answer.
	Timeout time.Duration
	// MaxSize is the largest answer read into memory; MaxSizeText is the option as given,
	// for messages (empty: the default).
	MaxSize     int64
	MaxSizeText string
	RetryAfter  *RetryAfter
	// Pace spreads the requests of several calls over time; nil: each goes out at once.
	Pace *Pace
	// Logf writes to the log of the run; nil: no log.
	Logf func(level slog.Level, format string, args ...any)
	// Save takes the body of a successful answer (status 2xx) instead of reading it into
	// memory, e.g. to write a file; it limits the size itself. Its error fails the request.
	Save func(body io.Reader) error
}

// Where names a request in messages: only scheme, host and path, as the query may hold
// keys.
func (c *Call) Where(u *url.URL) string {
	return c.Method + " " + u.Scheme + "://" + u.Host + u.Path
}

// Fetch sends a request and reads its answer, each attempt within the timeout. It asks
// again once with a new token after 401 (oauth2) and after 429 or 503 with Retry-After
// as long as retryAfter allows.
func (c *Call) Fetch(ctx context.Context, u *url.URL) (Answer, error) {
	maxRetries, maxWait, err := c.RetryAfter.limits()
	if err != nil {
		return Answer{}, err
	}
	where := c.Where(u)
	newToken := c.API != nil
	for retries := 0; ; {
		if err := c.Pace.wait(ctx); err != nil {
			return Answer{}, err
		}
		ans, err := c.once(ctx, u, where)
		if err != nil {
			return Answer{}, err
		}
		if newToken && c.API.refused(ans.Status) {
			// The token may have been revoked or expired early: once more with a new one.
			newToken = false
			c.logf(slog.LevelDebug, "%s: 401 with the token of connection %s, getting a new one", where, c.API.name)
			continue
		}
		if ans.Status != http.StatusTooManyRequests && ans.Status != http.StatusServiceUnavailable {
			return ans, nil
		}
		wait, ok := retryAfter(ans.Header.Get("Retry-After"), time.Now())
		if !ok || retries >= maxRetries {
			return ans, nil
		}
		if wait > maxWait {
			return ans, fmt.Errorf("%s answered with status %s and asks to wait %s, longer than retryAfter.maxWait (%s)", where, ans.Text, wait, maxWait)
		}
		retries++
		c.logf(slog.LevelInfo, "%s: %s, waiting %s (repeat %d of %d)", where, ans.Text, wait, retries, maxRetries)
		if c.Pace != nil {
			c.Pace.pause(wait) // for all calls: the API means the client, not this request
			continue
		}
		if err := sleep(ctx, wait); err != nil {
			return Answer{}, err
		}
	}
}

// once sends one request within the timeout and reads the answer up to maxSize.
func (c *Call) once(ctx context.Context, u *url.URL, where string) (Answer, error) {
	ctx, cancel := context.WithTimeout(ctx, c.Timeout)
	defer cancel()
	start := time.Now()
	resp, err := c.send(ctx, u)
	if err != nil {
		return Answer{}, requestError(ctx, where, c.Timeout, err)
	}
	defer func() { _ = resp.Body.Close() }()
	ans := Answer{Status: resp.StatusCode, Text: resp.Status, Header: resp.Header}
	if c.Save != nil && resp.StatusCode >= 200 && resp.StatusCode < 300 {
		if err := c.Save(resp.Body); err != nil {
			return Answer{}, requestError(ctx, where, c.Timeout, err)
		}
		ans.Saved, ans.Duration = true, time.Since(start)
		return ans, nil
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, c.MaxSize+1))
	if err != nil {
		return Answer{}, requestError(ctx, where, c.Timeout, err)
	}
	if int64(len(data)) > c.MaxSize {
		return Answer{}, fmt.Errorf("%s: the answer is larger than %s; set maxSize if this is intended", where, sizeText(c.MaxSizeText))
	}
	ans.Data, ans.Duration = data, time.Since(start)
	return ans, nil
}

// send sends one request: headers of the connection, of the block, then the sign-in.
func (c *Call) send(ctx context.Context, u *url.URL) (*http.Response, error) {
	var body io.Reader
	if len(c.Body.data) > 0 {
		body = bytes.NewReader(c.Body.data)
	}
	req, err := http.NewRequestWithContext(ctx, c.Method, u.String(), body)
	if err != nil {
		return nil, fmt.Errorf("cannot send the request: %w", err)
	}
	if c.Body.contentType != "" {
		req.Header.Set("Content-Type", c.Body.contentType)
	}
	req.Header.Set("User-Agent", "Runnel")
	if c.API != nil {
		c.API.setHeaders(req)
	}
	for k, v := range c.Headers {
		req.Header.Set(k, v)
	}
	if c.API != nil {
		if err := c.API.signIn(ctx, req); err != nil {
			return nil, &SignInError{Err: err}
		}
	}
	return client.Do(req)
}

func (c *Call) logf(level slog.Level, format string, args ...any) {
	if c.Logf != nil {
		c.Logf(level, format, args...)
	}
}

func sizeText(s string) string {
	if strings.TrimSpace(s) == "" {
		return "10MB"
	}
	return s
}

// NoAnswerError reports that the API gave no answer: it cannot be reached, the connection
// broke or the timeout passed.
type NoAnswerError struct{ Err error }

func (e *NoAnswerError) Error() string { return e.Err.Error() }

func (e *NoAnswerError) Unwrap() error { return e.Err }

// SignInError reports that the connection got no token, so that no request can be sent.
type SignInError struct{ Err error }

func (e *SignInError) Error() string { return e.Err.Error() }

func (e *SignInError) Unwrap() error { return e.Err }

// requestError explains a failed request without the details of Go's network errors.
func requestError(ctx context.Context, where string, timeout time.Duration, err error) error {
	switch {
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		return &NoAnswerError{fmt.Errorf("%s: no answer within %s (timeout)", where, timeout)}
	case ctx.Err() != nil:
		return ctx.Err()
	}
	if _, ok := errors.AsType[*SignInError](err); ok {
		return fmt.Errorf("%s: %w", where, err)
	}
	if ue, ok := errors.AsType[*url.Error](err); ok {
		err = ue.Err
	}
	return &NoAnswerError{fmt.Errorf("%s: %w", where, err)}
}

// retryAfter reads the header Retry-After: seconds or an HTTP date (RFC 9110, 10.2.3).
func retryAfter(value string, now time.Time) (time.Duration, bool) {
	value = strings.TrimSpace(value)
	if value == "" {
		return 0, false
	}
	if s, err := strconv.Atoi(value); err == nil {
		if s < 0 {
			return 0, false
		}
		return time.Duration(s) * time.Second, true
	}
	t, err := http.ParseTime(value)
	if err != nil {
		return 0, false
	}
	return max(t.Sub(now), 0).Round(time.Second), true
}
