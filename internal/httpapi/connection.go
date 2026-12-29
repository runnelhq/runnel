package httpapi

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/runnelhq/runnel/internal/connection"
	"github.com/runnelhq/runnel/internal/connections"
	"github.com/runnelhq/runnel/internal/httpx"
	"github.com/runnelhq/runnel/internal/msgraph"
	"github.com/runnelhq/runnel/internal/oauth"
)

// API is a resolved connection: base address, headers and sign-in; nil stands for
// requests without one. The
// type http (S63a) has its own sign-in; m365 (S94) signs in to Microsoft Graph.
type API struct {
	name string
	base *url.URL
	// headers of every request; the headers of the block follow and win.
	headers map[string]string
	// sign is the sign-in; nil without one.
	sign signer
	// relative allows only addresses relative to base (m365).
	relative bool
}

// signer sets the sign-in of a connection on a request (S94: a table instead of a switch,
// since a sign-in can come from another connection type).
type signer interface {
	// signIn sets the sign-in; it wins over headers of the connection and the block.
	signIn(ctx context.Context, req *http.Request) error
	// refused drops a token the API refused (401) and reports whether the request should
	// be sent once more with a new one.
	refused(status int) bool
}

// fixed is a sign-in without a token to renew: bearer, basic, apiKey.
type fixed func(req *http.Request)

func (f fixed) signIn(_ context.Context, req *http.Request) error { f(req); return nil }
func (fixed) refused(int) bool                                    { return false }

// token is a sign-in with an OAuth 2.0 token of the client credentials grant.
type token struct {
	creds oauth.ClientCredentials
	// name of the connection, for messages.
	name string
}

func (t token) signIn(ctx context.Context, req *http.Request) error {
	tok, err := oauth.Token(ctx, t.creds)
	if err != nil {
		return fmt.Errorf("connection %s: %w", t.name, err)
	}
	req.Header.Set("Authorization", "Bearer "+tok)
	return nil
}

func (t token) refused(status int) bool {
	if status != http.StatusUnauthorized {
		return false
	}
	oauth.Forget(t.creds)
	return true
}

// signIns are the sign-ins of a connection of type http by its field auth; each checks its
// fields. "" and none have no sign-in.
var signIns = map[string]func(name string, c connections.HTTP) (signer, error){
	"bearer": func(_ string, c connections.HTTP) (signer, error) {
		if c.Token == "" {
			return nil, missing(c.Auth, "token")
		}
		return fixed(func(req *http.Request) { req.Header.Set("Authorization", "Bearer "+c.Token) }), nil
	},
	"basic": func(_ string, c connections.HTTP) (signer, error) {
		if c.User == "" {
			return nil, missing(c.Auth, "user")
		}
		return fixed(func(req *http.Request) { req.SetBasicAuth(c.User, c.Password) }), nil
	},
	"apiKey": func(_ string, c connections.HTTP) (signer, error) {
		if c.APIKey == "" {
			return nil, missing(c.Auth, "apiKey")
		}
		name := c.APIKeyName
		if name == "" {
			name = "X-API-Key"
		}
		if c.APIKeyIn == "query" {
			return fixed(func(req *http.Request) {
				q := req.URL.Query()
				q.Set(name, c.APIKey)
				req.URL.RawQuery = q.Encode()
			}), nil
		}
		return fixed(func(req *http.Request) { req.Header.Set(name, c.APIKey) }), nil
	},
	"oauth2": func(name string, c connections.HTTP) (signer, error) {
		switch {
		case c.TokenURL == "":
			return nil, missing(c.Auth, "tokenUrl")
		case c.ClientID == "":
			return nil, missing(c.Auth, "clientId")
		case c.ClientSecret == "":
			return nil, missing(c.Auth, "clientSecret")
		}
		if err := oauth.CheckURL(c.TokenURL); err != nil {
			return nil, err
		}
		return token{name: name, creds: oauth.ClientCredentials{TokenURL: c.TokenURL, ClientID: c.ClientID, ClientSecret: c.ClientSecret, Scope: c.Scope}}, nil
	},
}

func missing(auth, field string) error { return fmt.Errorf("auth %s needs %s", auth, field) }

// Connect resolves the connection of a block with the function of its run (nil without a
// project); without a name the API is nil.
func Connect(ctx context.Context, resolve func(ctx context.Context, name string) (connection.Resolved, error), name string) (*API, error) {
	if name == "" {
		return nil, nil
	}
	if resolve == nil {
		return nil, connection.ErrNotAvailable
	}
	conn, err := resolve(ctx, name)
	if err != nil {
		return nil, err
	}
	return Open(conn)
}

// Open reads a resolved connection of type http or m365.
func Open(conn connection.Resolved) (*API, error) {
	var (
		p   *API
		err error
	)
	switch conn.Type {
	case connections.TypeHTTP:
		p, err = openHTTP(conn)
	case connections.TypeM365:
		p, err = openGraph(conn)
	default:
		return nil, fmt.Errorf("connection %s has type %s, not http or m365", conn.Name, conn.Type)
	}
	if err != nil {
		return nil, fmt.Errorf("connection %s: %w", conn.Name, err)
	}
	return p, nil
}

// openHTTP reads the base address and the sign-in of a connection of type http.
func openHTTP(conn connection.Resolved) (*API, error) {
	var cfg connections.HTTP
	if err := connections.Builtin().Decode(conn, &cfg); err != nil {
		return nil, err
	}
	base, err := url.Parse(strings.TrimSpace(cfg.BaseURL))
	if err != nil || (base.Scheme != "http" && base.Scheme != "https") || base.Host == "" {
		return nil, fmt.Errorf("baseUrl: %q is not an address with http:// or https://", cfg.BaseURL)
	}
	if !strings.HasSuffix(base.Path, "/") {
		base.Path += "/"
	}
	p := &API{name: conn.Name, base: base, headers: cfg.Headers}
	switch cfg.Auth {
	case "", "none":
		return p, nil
	}
	newSigner, ok := signIns[cfg.Auth]
	if !ok {
		return nil, fmt.Errorf("auth: unknown sign-in %q", cfg.Auth)
	}
	if p.sign, err = newSigner(conn.Name, cfg); err != nil {
		return nil, err
	}
	// Credentials never travel unencrypted, except to the own computer.
	if base.Scheme == "http" && !httpx.IsLoopback(base.Host) {
		return nil, errors.New("the sign-in would be sent unencrypted; use an https:// baseUrl")
	}
	return p, nil
}

// openGraph reads a connection of type m365: requests go to graphUrl with a token of the
// application (S94). site, library and user do not limit them.
func openGraph(conn connection.Resolved) (*API, error) {
	var cfg connections.M365
	if err := connections.Builtin().Decode(conn, &cfg); err != nil {
		return nil, err
	}
	c, err := msgraph.New(msgraph.Config{Tenant: cfg.Tenant, ClientID: cfg.ClientID, ClientSecret: cfg.ClientSecret, GraphURL: cfg.GraphURL, LoginURL: cfg.LoginURL})
	if err != nil {
		return nil, err
	}
	return &API{name: conn.Name, base: c.Base(), sign: token{name: conn.Name, creds: c.Credentials()}, relative: true}, nil
}

// ParseURL reads a full address with http:// or https://.
func ParseURL(s string) (*url.URL, error) {
	u, err := url.Parse(strings.TrimSpace(s))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, fmt.Errorf("url: %q is not an address with http:// or https://", s)
	}
	return u, nil
}

// Address returns the address of a request with its query parameters: a full address
// without a connection, else see resolve.
func (p *API) Address(raw string, query map[string]string) (*url.URL, error) {
	var (
		u   *url.URL
		err error
	)
	if p != nil {
		u, err = p.resolve(raw)
	} else {
		u, err = ParseURL(raw)
	}
	if err != nil {
		return nil, err
	}
	if len(query) > 0 {
		q := u.Query()
		for k, v := range query {
			q.Set(k, v)
		}
		u.RawQuery = q.Encode()
	}
	return u, nil
}

// resolve returns the address of a request: url relative to the base address (also
// with a leading /), or an absolute address on the same host. Another host is an error,
// so that the sign-in of the connection never goes elsewhere; with m365 every absolute
// address is.
func (p *API) resolve(raw string) (*url.URL, error) {
	ref, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return nil, fmt.Errorf("url: %q is not an address", raw)
	}
	if ref.IsAbs() || ref.Host != "" {
		if p.relative {
			return nil, fmt.Errorf("url: with connection %s (m365) give a path relative to Microsoft Graph (%s), e.g. sites/contoso.sharepoint.com:/sites/finance:/drives, not a full address", p.name, p.base)
		}
		if !strings.EqualFold(ref.Scheme, p.base.Scheme) || !strings.EqualFold(ref.Host, p.base.Host) {
			return nil, fmt.Errorf("url: %s://%s is not the host of connection %s (%s://%s); its sign-in is only sent there", ref.Scheme, ref.Host, p.name, p.base.Scheme, p.base.Host)
		}
		return ref, nil
	}
	// RawPath is only set for a path with an encoded /, e.g. projects/group%2Fname, which
	// is a part of a name and must stay encoded.
	ref.Path = strings.TrimPrefix(ref.Path, "/")
	ref.RawPath = strings.TrimPrefix(ref.RawPath, "/")
	return p.base.ResolveReference(ref), nil
}

// setHeaders sets the headers of the connection; those of the block follow and win.
func (p *API) setHeaders(req *http.Request) {
	for k, v := range p.headers {
		req.Header.Set(k, v)
	}
}

// signIn sets the sign-in of the connection on a request; it wins over headers of the
// block. The address is on the host of the connection (resolve, pagination).
func (p *API) signIn(ctx context.Context, req *http.Request) error {
	if p.sign == nil {
		return nil
	}
	return p.sign.signIn(ctx, req)
}

// refused drops a token the API refused (401) and reports whether the request should be
// sent once more with a new token.
func (p *API) refused(status int) bool {
	return p != nil && p.sign != nil && p.sign.refused(status)
}
