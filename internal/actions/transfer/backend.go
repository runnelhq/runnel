package transfer

import (
	"context"
	"errors"
	"maps"
	"path"
	"slices"
	"strings"

	"github.com/runnelhq/runnel/internal/connection"
	"github.com/runnelhq/runnel/internal/connections"
)

// Backend is a protocol of the transfer actions: how to connect for a connection type and
// what its servers can. A new protocol (S3, SMB, WebDAV) is a file with its remoteFS and
// an entry in Builtin; the actions, Test connection and the catalog follow from Types.
// dial is not exported yet: backends from outside the package (plugins, #523) follow once
// the interface of the file system is (#739).
type Backend interface {
	// Type is the connection type, e.g. sftp.
	Type() string
	// Caps is what its servers can or do differently from SFTP.
	Caps() Caps
	dial(ctx context.Context, c connection.Resolved) (*session, error)
}

// Caps are what the servers of a backend can or do differently from SFTP.
type Caps struct {
	// FoldCase: names that differ only in case are the same file (SharePoint, OneDrive);
	// wildcards then match ignoring case.
	FoldCase bool
}

// protocol is a built-in backend.
type protocol struct {
	typ    string
	caps   Caps
	dialFn func(ctx context.Context, c connection.Resolved) (*session, error)
}

func (p protocol) Type() string { return p.typ }
func (p protocol) Caps() Caps   { return p.caps }
func (p protocol) dial(ctx context.Context, c connection.Resolved) (*session, error) {
	return p.dialFn(ctx, c)
}

// Registry holds the backends by connection type. It is a value passed where it is needed,
// not state of the package.
type Registry struct {
	byType map[string]Backend
}

// NewRegistry returns a registry of backends; a later one replaces an earlier one of the
// same type.
func NewRegistry(b ...Backend) *Registry {
	r := &Registry{byType: make(map[string]Backend, len(b))}
	for _, x := range b {
		r.byType[x.Type()] = x
	}
	return r
}

// Builtin returns a new registry of the built-in backends: sftp, ftps, ftp and m365.
func Builtin() *Registry {
	return NewRegistry(
		protocol{typ: connections.TypeSFTP, dialFn: dialSFTPConn},
		protocol{typ: connections.TypeFTPS, dialFn: dialFTPConn},
		protocol{typ: connections.TypeFTP, dialFn: dialFTPConn},
		protocol{typ: connections.TypeM365, dialFn: dialGraphConn, caps: Caps{FoldCase: true}},
	)
}

// With returns a copy of the registry with more backends, e.g. for one project; the
// registry itself does not change.
func (r *Registry) With(extra ...Backend) *Registry {
	all := slices.Collect(maps.Values(r.byType))
	return NewRegistry(append(all, extra...)...)
}

// Lookup returns the backend of a connection type.
func (r *Registry) Lookup(typ string) (Backend, bool) {
	b, ok := r.byType[typ]
	return b, ok
}

// Types returns the connection types the transfer actions can use with this registry,
// sorted.
func (r *Registry) Types() []string {
	return slices.Sorted(maps.Keys(r.byType))
}

// typeList names the types for messages: "ftp, ftps, m365 or sftp" in a fixed order.
func (r *Registry) typeList() string {
	t := r.Types()
	if len(t) == 1 {
		return t[0]
	}
	return strings.Join(t[:len(t)-1], ", ") + " or " + t[len(t)-1]
}

func dialSFTPConn(ctx context.Context, c connection.Resolved) (*session, error) {
	var cfg connections.SFTP
	if err := connections.Builtin().Decode(c, &cfg); err != nil {
		return nil, err
	}
	return dial(ctx, cfg)
}

func dialFTPConn(ctx context.Context, c connection.Resolved) (*session, error) {
	cfg, err := ftpConfigOf(c)
	if err != nil {
		return nil, err
	}
	return dialFTP(ctx, cfg)
}

func dialGraphConn(ctx context.Context, c connection.Resolved) (*session, error) {
	var cfg connections.M365
	if err := connections.Builtin().Decode(c, &cfg); err != nil {
		return nil, err
	}
	return dialGraph(ctx, cfg)
}

// refusal is an error after which trying again does not help and may lock the account: a
// refused host key, certificate or sign-in.
type refusal interface{ refusedByServer() }

func (*hostKeyError) refusedByServer() {}
func (*signInError) refusedByServer()  {}
func (*certError) refusedByServer()    {}

// refused reports whether the server refused Runnel (host key, certificate, sign-in).
func refused(err error) bool {
	var r refusal
	return errors.As(err, &r)
}

// matchName reports whether a name matches a wildcard pattern (path.Match), ignoring case on
// servers that do (foldCase).
func (s *session) matchName(pattern, name string) bool {
	if s.caps.FoldCase {
		pattern, name = strings.ToLower(pattern), strings.ToLower(name)
	}
	ok, _ := path.Match(pattern, name)
	return ok
}
