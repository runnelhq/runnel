package tlscert

import (
	"bytes"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"fmt"
	"net"
	"slices"
	"strings"
	"unicode"
)

// Refused is a certificate of a server that a connection does not accept.
type Refused struct{ msg string }

func (e *Refused) Error() string { return e.msg }

// ClientConfig returns the TLS configuration for the server at addr of a connection with
// the fields serverName and fingerprint (ftps, imap). The certificate is always checked:
// against the pinned fingerprints, or without them against roots (nil: those of the
// system). A refused certificate is a *Refused that names its fingerprint.
func ClientConfig(addr, serverName, fingerprint string, roots *x509.CertPool) (*tls.Config, error) {
	pins, err := parsePins(fingerprint)
	if err != nil {
		return nil, err
	}
	name := strings.TrimSpace(serverName)
	if name == "" {
		name, _, _ = net.SplitHostPort(addr)
	}
	return &tls.Config{
		ServerName: name,
		MinVersion: tls.VersionTLS12,
		// Checked in VerifyConnection, so that the message can name the fingerprint; never
		// skipped.
		InsecureSkipVerify: true, //nolint:gosec // see VerifyConnection
		VerifyConnection:   verify(addr, name, pins, roots),
	}, nil
}

// parsePins reads fingerprint: SHA256 fingerprints of certificates as hex digits, with or
// without colons, separated by spaces or commas.
func parsePins(text string) ([][]byte, error) {
	var out [][]byte
	for _, f := range strings.FieldsFunc(text, func(r rune) bool { return r == ',' || unicode.IsSpace(r) }) {
		raw, err := hex.DecodeString(strings.ReplaceAll(strings.TrimPrefix(strings.ToUpper(f), "SHA256:"), ":", ""))
		if err != nil || len(raw) != sha256.Size {
			return nil, fmt.Errorf("fingerprint: %q is not the SHA256 fingerprint of a certificate like AB:CD:…:EF (64 hex digits)", f)
		}
		out = append(out, raw)
	}
	return out, nil
}

// verify accepts the certificate of the server if its fingerprint is pinned, or without
// pins if roots trusts it for name. The messages name the fingerprint to check, as for
// hostKey of sftp.
func verify(addr, name string, pins [][]byte, roots *x509.CertPool) func(tls.ConnectionState) error {
	return func(cs tls.ConnectionState) error {
		if len(cs.PeerCertificates) == 0 {
			return &Refused{fmt.Sprintf("%s sent no certificate", addr)}
		}
		leaf := cs.PeerCertificates[0]
		sum := sha256.Sum256(leaf.Raw)
		hexes := make([]string, len(sum))
		for i, b := range sum {
			hexes[i] = fmt.Sprintf("%02X", b)
		}
		got := strings.Join(hexes, ":")
		if len(pins) > 0 {
			if slices.ContainsFunc(pins, func(p []byte) bool { return bytes.Equal(p, sum[:]) }) {
				return nil
			}
			return &Refused{fmt.Sprintf("the certificate of %s (SHA256 %s) does not match fingerprint of the connection; the server may have been replaced or someone is in between: check the fingerprint with the administrator of the server before changing fingerprint", addr, got)}
		}
		opts := x509.VerifyOptions{DNSName: name, Roots: roots, Intermediates: x509.NewCertPool()}
		for _, c := range cs.PeerCertificates[1:] {
			opts.Intermediates.AddCert(c)
		}
		if _, err := leaf.Verify(opts); err != nil {
			return &Refused{fmt.Sprintf("the certificate of %s is not trusted (%s); if the server has a certificate of its own, make sure with the administrator of the server that its SHA256 fingerprint is %s, then set it as fingerprint of the connection", addr, strings.TrimPrefix(err.Error(), "x509: "), got)}
		}
		return nil
	}
}
