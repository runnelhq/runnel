package transfer

import (
	"context"
	"fmt"
	"strings"

	"github.com/runnelhq/runnel/internal/connection"
	"github.com/runnelhq/runnel/internal/connections"
	"github.com/runnelhq/runnel/internal/msgraph"
)

// checkToken only gets a token for an m365 connection without site and user, which is used
// for requests of http.request (S94); ok is false with a library to check.
func checkToken(ctx context.Context, c connection.Resolved) (string, bool, error) {
	var cfg connections.M365
	if err := connections.Builtin().Decode(c, &cfg); err != nil {
		return "", true, err
	}
	if strings.TrimSpace(cfg.Site) != "" || strings.TrimSpace(cfg.User) != "" {
		return "", false, nil
	}
	timeout, err := connectTimeout(cfg.Timeout)
	if err != nil {
		return "", true, err
	}
	g, err := msgraph.New(msgraph.Config{Tenant: cfg.Tenant, ClientID: cfg.ClientID, ClientSecret: cfg.ClientSecret, GraphURL: cfg.GraphURL, LoginURL: cfg.LoginURL})
	if err != nil {
		return "", true, fmt.Errorf("connection %s: %w", c.Name, err)
	}
	tctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	if err := g.SignIn(tctx); err != nil {
		if timedOut(ctx, tctx, err) {
			return "", true, fmt.Errorf("connection %s: Microsoft Entra did not answer within %s", c.Name, timeout)
		}
		return "", true, fmt.Errorf("connection %s: %w", c.Name, err)
	}
	return fmt.Sprintf("signed in to Microsoft Graph as %s; no site or user is set, so no library was checked", strings.TrimSpace(cfg.ClientID)), true, nil
}

// Check signs in to the server of an sftp, ftps, ftp, m365, smb, s3 or webdav connection and lists the
// folder after the sign-in (m365: the top folder of the library; without site and user only
// the token; s3: at most one object of the bucket, as when connecting; local: the folder), without writing
// anything (Test connection in the editor, ADR 0022 section 8). An unknown host key or certificate fails with the fingerprint to check.
func Check(ctx context.Context, c connection.Resolved) (string, error) {
	if c.Type == connections.TypeM365 {
		if msg, ok, err := checkToken(ctx, c); ok {
			return msg, err
		}
	}
	if c.Type == connections.TypeLocal {
		return checkLocal(ctx, c)
	}
	s, err := connect(ctx, c)
	if err != nil {
		return "", err
	}
	defer s.close()
	if c.Type == connections.TypeS3 {
		return fmt.Sprintf("signed in to %s as %s; the bucket can be listed", s.addr, s.user), nil
	}
	dir, err := s.fs.Getwd()
	if err != nil {
		dir = "."
	}
	entries, err := s.fs.ReadDir(".")
	if err != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		return "", fmt.Errorf("connection %s: signed in, but cannot read the folder %s: %w", c.Name, dir, plain(err))
	}
	return fmt.Sprintf("signed in to %s as %s; folder %s has %s", s.addr, s.user, dir, countEntries(len(entries))), nil
}

// countEntries is the number of entries of a folder for a message, e.g. "2 entries".
func countEntries(n int) string {
	if n == 1 {
		return "1 entry"
	}
	return fmt.Sprintf("%d entries", n)
}
