package sqldb

import (
	"cmp"
	"context"
	"crypto/tls"
	"crypto/x509"
	"database/sql"
	"errors"
	"fmt"
	"net"
	"slices"
	"strings"
	"time"

	"github.com/go-sql-driver/mysql" // the driver "mysql" (pure Go, MPL-2.0; ADR 0004)

	"github.com/runnelhq/runnel/internal/connection"
	"github.com/runnelhq/runnel/internal/connections"
)

// verifyCA is the name of the TLS settings for sslMode verify-ca.
const verifyCA = "runnel-verify-ca"

func init() {
	// The driver would write lost connections to stderr; their errors come back anyway.
	_ = mysql.SetLogger(&mysql.NopLogger{})
	err := mysql.RegisterTLSConfig(verifyCA, &tls.Config{
		InsecureSkipVerify: true, //nolint:gosec // see VerifyConnection
		VerifyConnection:   func(s tls.ConnectionState) error { return verifyChain(s.PeerCertificates, nil) },
	})
	if err != nil {
		panic(err)
	}
}

// verifyChain checks that a certificate comes from a trusted authority (roots; nil: those
// of the system), whatever name it is for.
func verifyChain(certs []*x509.Certificate, roots *x509.CertPool) error {
	if len(certs) == 0 {
		return errors.New("the server sent no certificate")
	}
	between := x509.NewCertPool()
	for _, c := range certs[1:] {
		between.AddCert(c)
	}
	_, err := certs[0].Verify(x509.VerifyOptions{Roots: roots, Intermediates: between})
	return err
}

// mysqlSource returns the data source name for MySQL and MariaDB. What the driver leaves
// off by default stays off (ADR 0022): files of this computer for the server (LOAD DATA
// LOCAL INFILE), passwords in plain text, several statements in one call, values written
// into the statement and going on without TLS.
func mysqlSource(_ context.Context, reg *connection.Registry, c connection.Resolved) (string, error) {
	var cfg connections.MySQL
	if err := reg.Decode(c, &cfg); err != nil {
		return "", err
	}
	timeout, err := seconds(cfg.Timeout)
	if err != nil {
		return "", fmt.Errorf("connection %s: timeout: %w", c.Name, err)
	}
	port := cmp.Or(cfg.Port, "3306")
	if err := checkPort(port); err != nil {
		return "", fmt.Errorf("connection %s: %w", c.Name, err)
	}
	if strings.Contains(cfg.User, ":") {
		return "", fmt.Errorf("connection %s: user must not contain a colon", c.Name)
	}
	m := mysql.NewConfig()
	m.User, m.Passwd, m.DBName = cfg.User, cfg.Password, cfg.Database
	m.Net, m.Addr = "tcp", net.JoinHostPort(cfg.Host, port)
	m.Timeout, _ = time.ParseDuration(timeout + "s")
	switch cfg.SSLMode {
	case "disable":
		m.TLSConfig = "false"
	case "require":
		m.TLSConfig = "skip-verify"
	case "verify-ca":
		m.TLSConfig = verifyCA
	default:
		m.TLSConfig = "true"
	}
	// UPDATE counts the rows found, not only those with new values: an upsert must not
	// take an unchanged row for a missing one.
	m.ClientFoundRows = true
	// TIMESTAMP is read and written in the time zone of the session.
	m.Params = map[string]string{"time_zone": "'+00:00'"}
	m.ConnectionAttributes = "program_name:Runnel"
	return m.FormatDSN(), nil
}

// Error numbers of the server.
const (
	mysqlDuplicate = 1062
	mysqlDeadlock  = 1213
)

func isMySQL(number uint16) func(error) bool {
	return func(err error) bool {
		var e *mysql.MySQLError
		return errors.As(err, &e) && e.Number == number
	}
}

// mysqlUnique returns the columns of each unique index of a table. SHOW INDEX finds the
// table as the statements do and needs no rights beyond those on the table; its name is
// checked (CheckTable) and quoted.
func mysqlUnique(ctx context.Context, db *sql.DB, quoted string) ([][]string, error) {
	sqlRows, err := db.QueryContext(ctx, fmt.Sprintf("SHOW INDEX FROM %s", quoted))
	if err != nil {
		return nil, err
	}
	rows := &Rows{rows: sqlRows}
	defer rows.Close()
	if err := rows.columns(); err != nil {
		return nil, err
	}
	at := func(name string) int {
		return slices.IndexFunc(rows.names, func(n string) bool { return strings.EqualFold(n, name) })
	}
	notUnique, key, column := at("Non_unique"), at("Key_name"), at("Column_name")
	if notUnique < 0 || key < 0 || column < 0 {
		return nil, errors.New("SHOW INDEX has not the expected columns")
	}
	var names []string
	var out [][]string
	for rows.Next() {
		v, err := rows.Values()
		if err != nil {
			return nil, err
		}
		if fmt.Sprint(v[notUnique]) != "0" {
			continue
		}
		i := slices.Index(names, fmt.Sprint(v[key]))
		if i < 0 {
			i = len(names)
			names, out = append(names, fmt.Sprint(v[key])), append(out, nil)
		}
		c, _ := v[column].(string) // NULL for an expression: "" is never one of the keys
		out[i] = append(out[i], c)
	}
	return out, rows.Err()
}
