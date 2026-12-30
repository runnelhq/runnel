package sqldb

import (
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http/httptest"
	"testing"

	"github.com/go-sql-driver/mysql"
	"github.com/shopspring/decimal"

	"github.com/runnelhq/runnel/internal/connections"
)

// What a server could abuse stays off, whatever the connection says (ADR 0022).
func TestMySQLSafeSettings(t *testing.T) {
	for _, mode := range []string{"", "verify-full", "verify-ca", "require", "disable"} {
		with := map[string]any{"host": "h", "database": "d?allowAllFiles=true", "user": "u", "password": "p)/x?multiStatements=true"}
		if mode != "" {
			with["sslMode"] = mode
		}
		dsn, err := mysqlSource(t.Context(), connections.Builtin(), conn(connections.TypeMySQL, with))
		if err != nil {
			t.Fatal(err)
		}
		c, err := mysql.ParseDSN(dsn)
		if err != nil {
			t.Fatalf("%s: %v", mode, err)
		}
		if c.DBName != "d?allowAllFiles=true" || c.Passwd != "p)/x?multiStatements=true" || c.Addr != "h:3306" {
			t.Errorf("%s: %q %q %q", mode, c.DBName, c.Passwd, c.Addr)
		}
		if c.AllowAllFiles || c.AllowCleartextPasswords || c.AllowOldPasswords || c.AllowFallbackToPlaintext || c.MultiStatements || c.InterpolateParams {
			t.Errorf("%s: unsafe settings: %+v", mode, c)
		}
		if (c.TLS == nil) != (mode == "disable") {
			t.Errorf("%s: TLS %v", mode, c.TLS)
		}
		if c.TLS != nil && c.TLS.InsecureSkipVerify != (mode == "require" || mode == "verify-ca") {
			t.Errorf("%s: checks the certificate: %v", mode, !c.TLS.InsecureSkipVerify)
		}
		if (mode == "verify-ca") != (c.TLS != nil && c.TLS.VerifyConnection != nil) {
			t.Errorf("%s: check of the authority", mode)
		}
	}
}

// verify-ca takes a certificate of a trusted authority for any name, but no other.
func TestVerifyChain(t *testing.T) {
	srv := httptest.NewUnstartedServer(nil)
	srv.Config.ErrorLog = log.New(io.Discard, "", 0)
	srv.StartTLS()
	defer srv.Close()
	cert := srv.Certificate()
	trusted := x509.NewCertPool()
	trusted.AddCert(cert)
	if err := verifyChain([]*x509.Certificate{cert}, trusted); err != nil {
		t.Error(err)
	}
	if err := verifyChain([]*x509.Certificate{cert}, x509.NewCertPool()); err == nil {
		t.Error("unknown authority accepted")
	}
	if err := verifyChain(nil, trusted); err == nil {
		t.Error("no certificate accepted")
	}
	// The registered settings refuse the test certificate, which the system does not trust.
	c, err := mysql.ParseDSN("u@tcp(h:1)/d?tls=" + verifyCA)
	if err != nil {
		t.Fatal(err)
	}
	if conn, err := tls.Dial("tcp", srv.Listener.Addr().String(), c.TLS); err == nil {
		_ = conn.Close()
		t.Error("handshake with an unknown authority")
	}
}

func TestMySQLErrors(t *testing.T) {
	deadlock := fmt.Errorf("t: %w", &mysql.MySQLError{Number: 1213})
	if !isMySQL(mysqlDeadlock)(deadlock) || isMySQL(mysqlDuplicate)(deadlock) || isMySQL(mysqlDeadlock)(errors.New("1213")) {
		t.Error("error numbers")
	}
}

// Values as the driver of MySQL returns them.
func TestValueMySQL(t *testing.T) {
	for _, tt := range []struct {
		v        any
		declared string
		want     any
	}{
		{[]byte{1}, "BIT", int64(1)},
		{[]byte{1, 0}, "BIT", int64(256)},
		{int64(1), "TINYINT", int64(1)},
		{int64(7), "UNSIGNED BIGINT", int64(7)},
		{float32(3.14), "FLOAT", 3.14},
		{[]byte("08:30:00"), "TIME", "08:30:00"},
		{[]byte(`{"a": 1}`), "JSON", `{"a": 1}`},
		{[]byte("a,b"), "SET", "a,b"},
		{[]byte("0000-00-00"), "DATE", nil},
		{[]byte("0000-00-00 00:00:00.000000"), "DATETIME", nil},
		{[]byte("2024-00-00"), "DATE", "2024-00-00"},
	} {
		if got := valueOf(tt.v, tt.declared); got != tt.want {
			t.Errorf("%v (%s) = %#v, want %#v", tt.v, tt.declared, got, tt.want)
		}
	}
	for _, v := range []any{valueOf([]byte("18446744073709551615"), "UNSIGNED BIGINT"), valueOf([]byte("\xff\xff\xff\xff\xff\xff\xff\xff"), "BIT")} {
		if d, ok := v.(decimal.Decimal); !ok || d.String() != "18446744073709551615" {
			t.Errorf("%#v", v)
		}
	}
}

func TestKeysArg(t *testing.T) {
	k := &Keys{columns: []string{"nr", "code"}, numeric: []bool{true, false}}
	for _, tt := range []struct {
		i       int
		v, want any
	}{
		{0, int64(5), int64(5)}, {0, " 5 ", " 5 "}, {0, nil, nil},
		{1, int64(5), "5"}, {1, 1.5, "1.5"}, {1, true, "1"}, {1, "05", "05"}, {1, nil, nil},
	} {
		if got, err := k.Arg(tt.i, tt.v); err != nil || got != tt.want {
			t.Errorf("%d %#v = %#v, %v", tt.i, tt.v, got, err)
		}
	}
	if _, err := k.Arg(0, "12-A"); err == nil || err.Error() != `"12-A" is not a number, but the column nr is one` {
		t.Errorf("text for a number: %v", err)
	}
	if got, err := (&Keys{}).Arg(3, int64(5)); err != nil || got != int64(5) {
		t.Errorf("other databases: %v, %v", got, err)
	}
	if got, err := (*Keys)(nil).Arg(3, int64(5)); err != nil || got != int64(5) {
		t.Errorf("without Prepare: %v, %v", got, err)
	}
}
