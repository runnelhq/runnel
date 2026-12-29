// Package connections assembles the connection types built into Runnel (ADR 0022):
// one file per type with its configuration struct. Everything that checks or opens
// connections – CLI, server, runs – uses Builtin.
package connections

import "github.com/runnelhq/runnel/internal/connection"

// Builtin returns a new registry with all built-in connection types.
func Builtin() *connection.Registry {
	r := connection.NewRegistry()
	r.Register(sqliteDefinition)
	r.Register(sqlServerDefinition)
	r.Register(postgresDefinition)
	r.Register(mysqlDefinition)
	r.Register(httpDefinition)
	r.Register(smtpDefinition)
	r.Register(imapDefinition)
	r.Register(sftpDefinition)
	r.Register(ftpsDefinition)
	r.Register(ftpDefinition)
	r.Register(m365Definition)
	r.Register(smbDefinition)
	r.Register(s3Definition)
	r.Register(webdavDefinition)
	r.Register(localDefinition)
	return r
}

// example returns a connection file of a type for the catalog (Definition.Example), named
// <name>.connection.yaml (the name is the file name, ADR 0032); with are the fields
// under with:, each line indented by two spaces.
func example(name, description, typ, with string) string {
	return "# " + name + ".connection.yaml\nkind: Connection\napiVersion: runnel/v1\ndescription: " + description +
		"\ntype: " + typ + "\nwith:\n" + with
}
