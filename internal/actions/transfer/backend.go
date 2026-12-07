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

// backend is a protocol of the transfer actions: how to connect for a connection type and
// what its servers can. A new protocol (S3, SMB, WebDAV) is a file with its remoteFS and
// an entry here; the actions, Test connection and the catalog follow from Types.
type backend struct {
	dial func(ctx context.Context, c connection.Resolved) (*session, error)
	caps caps
}

// caps are what the servers of a backend can or do differently from SFTP.
type caps struct {
	// foldCase: names that differ only in case are the same file (SharePoint, OneDrive);
	// wildcards then match ignoring case.
	foldCase bool
}

// backends are the protocols by connection type.
var backends = map[string]backend{
	connections.TypeSFTP: {dial: dialSFTPConn},
	connections.TypeFTPS: {dial: dialFTPConn},
	connections.TypeFTP:  {dial: dialFTPConn},
	connections.TypeM365: {dial: dialGraphConn, caps: caps{foldCase: true}},
}

// Types returns the connection types the transfer actions can use, sorted.
func Types() []string {
	return slices.Sorted(maps.Keys(backends))
}

// Supports reports whether the transfer actions can use connections of a type.
func Supports(typ string) bool {
	_, ok := backends[typ]
	return ok
}

// typeList names the types for messages: "sftp, ftps, ftp or m365" in a fixed order.
func typeList() string {
	t := Types()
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
	if s.caps.foldCase {
		pattern, name = strings.ToLower(pattern), strings.ToLower(name)
	}
	ok, _ := path.Match(pattern, name)
	return ok
}
