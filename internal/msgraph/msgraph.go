// Package msgraph calls Microsoft Graph for connections of type m365 (S92): sign-in as an
// application with the OAuth 2.0 client credentials grant (package oauth), requests with
// retries when Graph asks to slow down, errors with the reason Graph names, and finding the
// document library of a SharePoint site or the OneDrive of a user.
//
// The token goes only to the host of Graph. Addresses Graph hands out for downloads and
// upload sessions carry their own authorization; they are called without the token, and
// only with https (or http to this computer, for tests).
package msgraph

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/runnelhq/runnel/internal/httpx"
	"github.com/runnelhq/runnel/internal/oauth"
)

const (
	// DefaultGraphURL is the address of Microsoft Graph in the global cloud.
	DefaultGraphURL = "https://graph.microsoft.com/v1.0/"
	// DefaultLoginURL is the address of the sign-in in the global cloud.
	DefaultLoginURL = "https://login.microsoftonline.com/"

	// maxJSON limits an answer of Graph that is read as JSON.
	maxJSON = 4 << 20
	// maxRetries is how often a request is repeated when Graph asks to slow down (429) or is
	// not available (503, 504).
	maxRetries = 3
	// maxRetryAfter limits the wait Graph asks for before a request is repeated.
	maxRetryAfter = time.Minute
)

// Client calls Graph as one registered application.
type Client struct {
	base  *url.URL
	creds oauth.ClientCredentials
	http  *http.Client
	// wait pauses before a request is repeated; tests replace it.
	wait func(ctx context.Context, d time.Duration) error
}

// Config names the application and the clouds it signs in to; empty addresses are those
// of the global cloud.
type Config struct {
	Tenant, ClientID, ClientSecret string
	GraphURL, LoginURL             string
}

// New checks the configuration and returns a client. No request is made yet.
func New(c Config) (*Client, error) {
	switch {
	case strings.TrimSpace(c.Tenant) == "":
		return nil, errors.New("tenant is empty")
	case strings.TrimSpace(c.ClientID) == "":
		return nil, errors.New("clientId is empty")
	case c.ClientSecret == "":
		return nil, errors.New("clientSecret is empty")
	}
	base, err := baseURL("graphUrl", c.GraphURL, DefaultGraphURL)
	if err != nil {
		return nil, err
	}
	login, err := baseURL("loginUrl", c.LoginURL, DefaultLoginURL)
	if err != nil {
		return nil, err
	}
	return &Client{
		base: base,
		creds: oauth.ClientCredentials{
			TokenURL:     login.JoinPath(strings.TrimSpace(c.Tenant), "oauth2", "v2.0", "token").String(),
			ClientID:     strings.TrimSpace(c.ClientID),
			ClientSecret: c.ClientSecret,
			Scope:        base.Scheme + "://" + base.Host + "/.default",
		},
		// Redirects are followed by the caller (downloads), never with the token.
		http: &http.Client{
			Transport:     http.DefaultTransport,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
		wait: sleep,
	}, nil
}

// baseURL checks an address of a field; it ends with a slash.
func baseURL(field, raw, fallback string) (*url.URL, error) {
	if strings.TrimSpace(raw) == "" {
		raw = fallback
	}
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || !safeURL(u) || u.RawQuery != "" || u.Fragment != "" {
		return nil, fmt.Errorf("%s: %q is not an address with https://", field, raw)
	}
	if !strings.HasSuffix(u.Path, "/") {
		u.Path += "/"
	}
	return u, nil
}

// safeURL accepts https, and http to this computer (test servers).
func safeURL(u *url.URL) bool {
	return u.Host != "" && (u.Scheme == "https" || u.Scheme == "http" && httpx.IsLoopback(u.Host))
}

func sleep(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Request is one call of Graph.
type Request struct {
	Method string
	// Path is relative to the address of Graph, with its parts escaped, e.g.
	// "drives/b!x/root:/a%20b.csv:"; URL is a complete address instead (a next page, an
	// upload session, a download).
	Path, URL string
	Query     url.Values
	Header    http.Header
	// Body is sent as is; JSON sends it as application/json unless Header says otherwise.
	Body []byte
	// NoAuth sends no token: for addresses Graph hands out (downloads, upload sessions).
	NoAuth bool
	// Once marks a request that must not take effect twice, e.g. sending a mail (S93): it
	// is repeated only when Graph certainly did not take it (429, 503), not after a
	// timeout of its gateway (504).
	Once bool
	// MaxAnswer limits the answer read as JSON, for lists of many items; 0: 4 MiB.
	MaxAnswer int64
}

// Error is an answer of Graph with an error status.
type Error struct {
	Status  int
	Code    string
	Message string
}

func (e *Error) Error() string {
	msg := fmt.Sprintf("Microsoft Graph answered with status %d", e.Status)
	if e.Code != "" {
		msg += " (" + e.Code + ")"
	}
	if e.Message != "" {
		msg += ": " + e.Message
	}
	return msg
}

// Is makes a missing item fs.ErrNotExist and a refused one fs.ErrPermission.
func (e *Error) Is(target error) bool {
	switch target {
	case fs.ErrNotExist:
		return e.Status == http.StatusNotFound
	case fs.ErrPermission:
		return e.Status == http.StatusUnauthorized || e.Status == http.StatusForbidden
	}
	return false
}

// NetError is a request that did not reach Graph or got no answer.
type NetError struct{ Err error }

func (e *NetError) Error() string { return "cannot reach Microsoft Graph: " + e.Err.Error() }
func (e *NetError) Unwrap() error { return e.Err }

// SignInError is a refused token request.
type SignInError struct{ Err error }

func (e *SignInError) Error() string { return "sign-in at Microsoft Entra failed: " + e.Err.Error() }
func (e *SignInError) Unwrap() error { return e.Err }

// Do sends a request and returns the answer with a status below 400; the caller closes its
// body. A status of 400 or more is an *Error. Graph asking to slow down (429) or not being
// available (503, 504) repeats the request up to three times, after the wait Graph names
// (at most a minute; with Once not after 504); a refused token (401) is renewed once.
func (c *Client) Do(ctx context.Context, r Request) (*http.Response, error) {
	renewed := false
	for try := 0; ; try++ {
		resp, err := c.send(ctx, r)
		if err != nil {
			return nil, err
		}
		if resp.StatusCode < 400 {
			return resp, nil
		}
		gerr := readError(resp)
		switch {
		case resp.StatusCode == http.StatusUnauthorized && !r.NoAuth && !renewed:
			oauth.Forget(c.creds)
			renewed = true
			continue
		case retryable(resp.StatusCode) && (!r.Once || resp.StatusCode != http.StatusGatewayTimeout) && try < maxRetries:
			if err := c.wait(ctx, retryAfter(resp.Header.Get("Retry-After"), try)); err != nil {
				return nil, err
			}
			continue
		}
		return nil, gerr
	}
}

// JSON sends a request and reads the answer as JSON into out (nil: the answer is
// discarded).
func (c *Client) JSON(ctx context.Context, r Request, out any) error {
	if r.Body != nil {
		if r.Header == nil {
			r.Header = http.Header{}
		}
		if r.Header.Get("Content-Type") == "" {
			r.Header.Set("Content-Type", "application/json")
		}
	}
	resp, err := c.Do(ctx, r)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if out == nil {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, maxJSON))
		return nil
	}
	limit := cmp.Or(r.MaxAnswer, maxJSON)
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return &NetError{err}
	}
	if int64(len(data)) > limit {
		return fmt.Errorf("the answer of Microsoft Graph is larger than %d MiB", limit>>20)
	}
	if err := json.Unmarshal(data, out); err != nil {
		return fmt.Errorf("the answer of Microsoft Graph is no valid JSON (status %d)", resp.StatusCode)
	}
	return nil
}

// Base returns the address of Graph the client calls; it ends with a slash.
func (c *Client) Base() *url.URL {
	u := *c.base
	return &u
}

// Credentials returns the sign-in of the application: its token is valid only for the host
// of Base.
func (c *Client) Credentials() oauth.ClientCredentials { return c.creds }

// SignIn gets a token, e.g. to test a connection that names no library (S94).
func (c *Client) SignIn(ctx context.Context) error {
	if _, err := oauth.Token(ctx, c.creds); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return &SignInError{err}
	}
	return nil
}

// send makes one request.
func (c *Client) send(ctx context.Context, r Request) (*http.Response, error) {
	u, auth, err := c.target(r)
	if err != nil {
		return nil, err
	}
	var body io.Reader
	if r.Body != nil {
		body = bytes.NewReader(r.Body)
	}
	req, err := http.NewRequestWithContext(ctx, r.Method, u.String(), body)
	if err != nil {
		return nil, err
	}
	maps.Copy(req.Header, r.Header)
	if r.Body != nil {
		req.ContentLength = int64(len(r.Body))
	}
	if auth {
		token, err := oauth.Token(ctx, c.creds)
		if err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			return nil, &SignInError{err}
		}
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, &NetError{plainURL(err)}
	}
	return resp, nil
}

// target returns the address of a request and whether it gets the token: only requests to
// the host of Graph do.
func (c *Client) target(r Request) (*url.URL, bool, error) {
	var u *url.URL
	if r.URL != "" {
		parsed, err := url.Parse(r.URL)
		if err != nil || !safeURL(parsed) {
			return nil, false, errors.New("microsoft Graph handed out an address without https://")
		}
		u = parsed
	} else {
		parsed, err := url.Parse(r.Path)
		if err != nil || parsed.IsAbs() || parsed.Host != "" || strings.HasPrefix(r.Path, "/") {
			return nil, false, fmt.Errorf("invalid path of a request: %q", r.Path)
		}
		u = c.base.ResolveReference(parsed)
	}
	if len(r.Query) > 0 {
		q := u.Query()
		maps.Copy(q, r.Query)
		u.RawQuery = strings.ReplaceAll(q.Encode(), "+", "%20")
	}
	same := u.Scheme == c.base.Scheme && strings.EqualFold(u.Host, c.base.Host)
	if !r.NoAuth && !same {
		return nil, false, errors.New("microsoft Graph handed out an address on another host")
	}
	return u, !r.NoAuth && same, nil
}

// plainURL returns the reason of an error of the HTTP client without the address.
func plainURL(err error) error {
	if ue, ok := errors.AsType[*url.Error](err); ok {
		return ue.Err
	}
	return err
}

// retryable reports the statuses with which Graph asks to try again later.
func retryable(status int) bool {
	return status == http.StatusTooManyRequests || status == http.StatusServiceUnavailable || status == http.StatusGatewayTimeout
}

// retryAfter reads the header Retry-After in seconds; without it the wait doubles from one
// second. It is at most maxRetryAfter.
func retryAfter(header string, try int) time.Duration {
	d := time.Second << try
	if n, err := strconv.Atoi(strings.TrimSpace(header)); err == nil && n >= 0 {
		d = time.Duration(n) * time.Second
	}
	return min(d, maxRetryAfter)
}

// readError reads the error of an answer and closes its body.
func readError(resp *http.Response) *Error {
	defer func() { _ = resp.Body.Close() }()
	e := &Error{Status: resp.StatusCode}
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	var answer struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if json.Unmarshal(data, &answer) == nil {
		e.Code = answer.Error.Code
		e.Message = firstLine(answer.Error.Message)
	}
	return e
}

// firstLine keeps the first line of a message, at most 300 characters.
func firstLine(s string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(s), "\n")
	line = strings.TrimSpace(line)
	if r := []rune(line); len(r) > 300 {
		line = string(r[:300]) + "…"
	}
	return line
}
