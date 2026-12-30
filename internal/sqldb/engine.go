package sqldb

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"

	"github.com/runnelhq/runnel/internal/connection"
	"github.com/runnelhq/runnel/internal/connections"
	"github.com/runnelhq/runnel/internal/paths"
)

// engine is what Runnel knows about one kind of database: how to open it, how its SQL
// differs and how to test it. A new database (Oracle) is a function for its data
// source name and an entry in engines; the db actions and transforms, Test connection and
// the check of the connection fields follow from Types.
type engine struct {
	// driver is the name of the database/sql driver.
	driver string
	// source returns the data source name of a connection.
	source  func(ctx context.Context, reg *connection.Registry, c connection.Resolved) (string, error)
	dialect Dialect
	// positional: the driver has no named arguments; @name becomes the placeholders of
	// the dialect, the same name the same number.
	positional bool
	// unnumbered: the placeholders are all the same (?), so a name used twice is passed
	// twice.
	unnumbered bool
	// param converts a value of params for a positional driver; nil: as it is.
	param func(v any) any
	// noIdle keeps no idle connections, so that a database file is free after each
	// statement and can be moved or deleted while the server runs (Windows locks open
	// files).
	noIdle bool
	// version reads the version of the database for Test connection.
	version string
	// missing returns a message instead of opening the database when that would create
	// it (a test creates nothing); nil: always open.
	missing func(ctx context.Context, c connection.Resolved) (string, bool, error)
}

// engines are the databases by connection type.
var engines = map[string]engine{
	connections.TypeSQLite: {
		driver: "sqlite", source: sqliteSource, dialect: ansi, noIdle: true,
		version: "SELECT 'SQLite ' || sqlite_version()",
		missing: sqliteMissing,
	},
	connections.TypeSQLServer: {
		driver: "sqlserver", source: sqlServerSource,
		dialect: Dialect{open: "[", close: "]", mark: numbered("@p"), splitUpsert: true, lock: "WITH (UPDLOCK, SERIALIZABLE)"},
		version: "SELECT 'SQL Server ' + CAST(SERVERPROPERTY('ProductVersion') AS nvarchar(128))",
	},
	connections.TypePostgres: {
		driver: "pgx", source: postgresSource,
		dialect:    Dialect{open: `"`, close: `"`, mark: numbered("$")},
		positional: true, param: numbersAsText("true", "false"),
		version: "SELECT 'PostgreSQL ' || current_setting('server_version')",
	},
	connections.TypeMySQL: {
		driver: "mysql", source: mysqlSource,
		dialect: Dialect{
			open: "`", close: "`", mark: func(int) string { return "?" }, splitUpsert: true,
			isolation: sql.LevelReadCommitted, duplicate: isMySQL(mysqlDuplicate), deadlock: isMySQL(mysqlDeadlock),
			unique: mysqlUnique, looseKeys: true,
		},
		positional: true, unnumbered: true, param: numbersAsText("1", "0"),
		version: "SELECT CONCAT(IF(VERSION() LIKE '%MariaDB%', 'MariaDB ', 'MySQL '), SUBSTRING_INDEX(VERSION(), '-', 1))",
	},
}

// ansi is the dialect of standard SQL: names in double quotes, parameters as ?.
var ansi = Dialect{open: `"`, close: `"`, mark: func(int) string { return "?" }}

// numbered returns placeholders made of a prefix and the number, e.g. $1.
func numbered(prefix string) func(n int) string {
	return func(n int) string { return prefix + strconv.Itoa(n) }
}

// Types returns the connection types of databases, sorted.
func Types() []string {
	return slices.Sorted(maps.Keys(engines))
}

// Check tests the database of a connection for the editor: it answers a ping and its
// version. Nothing is written; a database that a run would create is not created.
func Check(ctx context.Context, c connection.Resolved) (string, error) {
	e, ok := engines[c.Type]
	if !ok {
		return "", fmt.Errorf("connection %s: type %s is not a database", c.Name, c.Type)
	}
	if e.missing != nil {
		msg, missing, err := e.missing(ctx, c)
		if err != nil || missing {
			return msg, err
		}
	}
	db, err := Open(ctx, connections.Builtin(), c)
	if err != nil {
		return "", err
	}
	if err := db.PingContext(ctx); err != nil {
		return "", fmt.Errorf("connection %s: %w", c.Name, err)
	}
	var version sql.NullString
	if err := db.QueryRowContext(ctx, e.version).Scan(&version); err != nil {
		return "", fmt.Errorf("connection %s: %w", c.Name, err)
	}
	return version.String, nil
}

// sqliteMissing reports a database file that does not exist yet: a run creates it on first
// use.
func sqliteMissing(ctx context.Context, c connection.Resolved) (string, bool, error) {
	var cfg connections.SQLite
	if err := connections.Builtin().Decode(c, &cfg); err != nil {
		return "", false, err
	}
	if _, err := os.Stat(paths.Resolve(ctx, cfg.Path)); errors.Is(err, os.ErrNotExist) {
		return fmt.Sprintf("the database file %s does not exist yet; a run creates it", filepath.ToSlash(cfg.Path)), true, nil
	}
	return "", false, nil
}
