// Package conntest tests a connection for the editor (ADR 0022, section 8; S39c1): it
// opens the connection like a run would and does the least that shows it works –
// databases answer a ping and their version, an http API answers the base address with
// the sign-in, a mail server accepts the sign-in, an SFTP, FTPS or FTP server lists the
// folder after the sign-in (with a known host key or a trusted certificate), Microsoft 365
// lists the top folder of the library or OneDrive and counts the mails of the inbox, a local folder is listed. Nothing is written or sent.
package conntest

import (
	"context"
	"fmt"
	"strings"

	"github.com/runnelhq/runnel/internal/actions/mail"
	"github.com/runnelhq/runnel/internal/actions/transfer"
	"github.com/runnelhq/runnel/internal/connection"
	"github.com/runnelhq/runnel/internal/connections"
	"github.com/runnelhq/runnel/internal/httpapi"
	"github.com/runnelhq/runnel/internal/sqldb"
)

// tester tests a resolved connection and returns what it found.
type tester func(ctx context.Context, c connection.Resolved) (string, error)

// testers returns the test of each built-in connection type: the packages that use a kind
// of connection name their types (sqldb.Types, the registry of transfer), so that a new database or
// protocol can be tested without a change here.
func testers() map[string]tester {
	m := map[string]tester{
		connections.TypeHTTP: httpapi.Check,
		connections.TypeSMTP: mail.Check,
		connections.TypeIMAP: mail.CheckIMAP,
	}
	for _, typ := range sqldb.Types() {
		m[typ] = sqldb.Check
	}
	for _, typ := range transfer.Builtin().Types() {
		m[typ] = transfer.Check
	}
	m[connections.TypeM365] = m365
	return m
}

// m365 tests what the connection names: the mailbox (S101c), the library or OneDrive;
// without both only the sign-in.
func m365(ctx context.Context, c connection.Resolved) (string, error) {
	set := func(field string) bool {
		s, _ := c.With[field].(string)
		return strings.TrimSpace(s) != ""
	}
	if !set("mailbox") {
		return transfer.Check(ctx, c)
	}
	found, err := mail.CheckM365(ctx, c)
	if err != nil || !set("site") && !set("user") {
		return found, err
	}
	library, err := transfer.Check(ctx, c)
	if err != nil {
		return "", err
	}
	return found + "; " + library, nil
}

// Run tests a resolved connection and returns what it found, e.g. the version of the
// database. Relative paths (SQLite) refer to the base folder in ctx (paths.WithBase).
func Run(ctx context.Context, c connection.Resolved) (string, error) {
	if test, ok := testers()[c.Type]; ok {
		return test(ctx, c)
	}
	return "", fmt.Errorf("connections of type %s cannot be tested yet", c.Type)
}
