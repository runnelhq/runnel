package connections

import "github.com/runnelhq/runnel/internal/connection"

// TypeMySQL is the connection type of a MySQL or MariaDB database.
const TypeMySQL = "mysql"

var mysqlDefinition = connection.Definition{
	Type:        TypeMySQL,
	Label:       "MySQL",
	Category:    connection.CategoryDatabase,
	Icon:        "database",
	Group:       connection.GroupDatabases,
	Note:        "also MariaDB",
	Description: "A MySQL (8.0 or later) or MariaDB (10.11 or later) database",
	Config:      MySQL{},
	Example: example("web-db", "Database of the web shop", TypeMySQL,
		"  host: db01.example.local\n  database: shop\n  user: runnel\n  password: ${secret:web-db-password}\n"),
	Errors: "Fails when the server does not answer within timeout, user or password are refused, the database does not " +
		"exist, or the server offers no TLS while sslMode is not disable. With verify-full (the default) and verify-ca " +
		"the certificate of the server must be trusted; verify-full also checks that it names host. Parameters @name " +
		"arrive as text, which MySQL does not turn into every type: write 1 and 0 for true and false, and times without " +
		"T and Z, e.g. 2026-01-31 08:30:00. Times are in UTC, also those of NOW().",
	Test: "Connects and signs in like a run, then pings the server and reads its version. Nothing is written.",
	Warn: sslModeWarnings,
}

// MySQL are the fields of a connection of type mysql.
type MySQL struct {
	Host     string `json:"host" doc:"Name or address of the server" schema:"required,example=db01.example.local,group=Server"`
	Port     string `json:"port" doc:"TCP port; empty: 3306" schema:"example=3306,group=Server"`
	Database string `json:"database" doc:"Name of the database" schema:"required,example=shop,group=Server"`
	User     string `json:"user" doc:"User name" schema:"required,example=runnel,group=Sign-in"`
	Password string `json:"password" doc:"Password of the user; use ${secret:NAME}" schema:"format=runnel-secret,group=Sign-in"`
	SSLMode  string `json:"sslMode" doc:"TLS: verify-full (encrypted, certificate and name checked), verify-ca, require (encrypted, not checked) or disable" schema:"enum=verify-full|verify-ca|require|disable,default=verify-full,group=Security"`
	Timeout  string `json:"timeout" doc:"Longest time to connect; queries and statements have their own timeout in the action or transform" schema:"format=runnel-duration,default=30s,group=More"`
}

// sslModeWarnings warns about an sslMode that does not protect the connection (postgres
// and mysql).
func sslModeWarnings(with map[string]any) map[string]string {
	switch v, _ := with["sslMode"].(string); v {
	case "disable":
		return map[string]string{"sslMode": "the connection is not encrypted; use it only in a trusted network"}
	case "require":
		return map[string]string{"sslMode": "the certificate of the server is not checked; anyone between Runnel and the server could read and change the data"}
	}
	return nil
}
