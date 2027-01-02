package tlscert

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"errors"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A damaged or incomplete pair of files is made anew instead of keeping the listener from
// starting.
func TestSelfSignedDamaged(t *testing.T) {
	now := time.Now()
	for name, damage := range map[string]func(dir string) error{
		"certificate":     func(dir string) error { return os.WriteFile(filepath.Join(dir, CertFile), []byte("damaged"), 0o600) },
		"half of the key": func(dir string) error { return os.Truncate(filepath.Join(dir, KeyFile), 40) },
		"key missing":     func(dir string) error { return os.Remove(filepath.Join(dir, KeyFile)) },
		"key of another": func(dir string) error {
			_, keyPEM, err := generate(dns, ips, now)
			if err != nil {
				return err
			}
			return os.WriteFile(filepath.Join(dir, KeyFile), keyPEM, 0o600)
		},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			first, _, err := SelfSigned(dir, dns, ips, now)
			if err != nil {
				t.Fatal(err)
			}
			if err := damage(dir); err != nil {
				t.Fatal(err)
			}
			second, created, err := SelfSigned(dir, dns, ips, now)
			if err != nil || !created || Fingerprint(second) == Fingerprint(first) {
				t.Fatalf("created %v, %v", created, err)
			}
			third, created, err := SelfSigned(dir, dns, ips, now)
			if err != nil || created || Fingerprint(third) != Fingerprint(second) {
				t.Errorf("not stored: created %v, %v", created, err)
			}
		})
	}
}

// An address the certificate does not cover, e.g. of a new network card, needs a new one.
func TestSelfSignedNewAddress(t *testing.T) {
	dir, now := t.TempDir(), time.Now()
	if _, _, err := SelfSigned(dir, dns, ips, now); err != nil {
		t.Fatal(err)
	}
	c, created, err := SelfSigned(dir, dns, append([]net.IP{net.IPv4(192, 0, 2, 11)}, ips...), now)
	if err != nil || !created || c.Leaf.VerifyHostname("192.0.2.11") != nil {
		t.Errorf("created %v, %v", created, err)
	}
}

// Where the files cannot be written, the error names what failed.
func TestSelfSignedCannotWrite(t *testing.T) {
	now := time.Now()
	file := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := SelfSigned(filepath.Join(file, "tls"), dns, ips, now); err == nil || !strings.Contains(err.Error(), "cannot create the folder for the certificate") {
		t.Errorf("folder: %v", err)
	}
	for name, want := range map[string]string{KeyFile: "cannot write the key of the certificate", CertFile: "cannot write the certificate"} {
		dir := t.TempDir()
		if err := os.Mkdir(filepath.Join(dir, name), 0o700); err != nil { // a folder in place of the file
			t.Fatal(err)
		}
		if _, created, err := SelfSigned(dir, dns, ips, now); err == nil || created || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: created %v, %v", name, created, err)
		}
	}
}

// writePair writes a certificate for name as own.crt and own.key.
func writePair(t *testing.T, dir, name string) (cert, key string) {
	t.Helper()
	certPEM, keyPEM, err := generate([]string{"localhost", name}, []net.IP{net.IPv4(127, 0, 0, 1)}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	cert, key = filepath.Join(dir, "own.crt"), filepath.Join(dir, "own.key")
	if err := errors.Join(os.WriteFile(cert, certPEM, 0o600), os.WriteFile(key, keyPEM, 0o600)); err != nil {
		t.Fatal(err)
	}
	return cert, key
}

// Files that are no pair of certificate and key are refused at the start.
func TestLoadFilesRejects(t *testing.T) {
	cert, key := writePair(t, t.TempDir(), "a")
	_, other := writePair(t, t.TempDir(), "b")
	junk := filepath.Join(t.TempDir(), "junk")
	if err := os.WriteFile(junk, []byte("no PEM"), 0o600); err != nil {
		t.Fatal(err)
	}
	for name, files := range map[string][2]string{"no PEM": {junk, key}, "key of another": {cert, other}, "swapped": {key, cert}} {
		if _, err := LoadFiles(files[0], files[1]); err == nil || !strings.Contains(err.Error(), "cannot load the certificate") || !strings.Contains(err.Error(), "PEM files expected") {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// Connections get the previous certificate while its files are missing or damaged, and
// the new one once they are complete again; no restart is needed.
func TestFilesServe(t *testing.T) {
	old := CheckEvery
	CheckEvery = 0
	t.Cleanup(func() { CheckEvery = old })
	dir := t.TempDir()
	cert, key := writePair(t, dir, "first")
	f, err := LoadFiles(cert, key)
	if err != nil {
		t.Fatal(err)
	}
	var errs []error
	f.OnReload = func(_ tls.Certificate, err error) { errs = append(errs, err) }
	served := func() string {
		t.Helper()
		client, server := net.Pipe()
		done := make(chan error, 1)
		go func() {
			done <- tls.Server(server, f.Config()).Handshake()
			_ = server.Close()
		}()
		c := tls.Client(client, &tls.Config{InsecureSkipVerify: true}) //nolint:gosec // the test looks at the certificate
		err := c.Handshake()
		name := ""
		if err == nil {
			name = c.ConnectionState().PeerCertificates[0].Subject.CommonName
		}
		_ = client.Close()
		if err := errors.Join(err, <-done); err != nil {
			t.Fatal(err)
		}
		return name
	}
	if got := served(); got != "first" || len(errs) != 0 {
		t.Errorf("start: %s, %v", got, errs)
	}
	if err := os.Remove(key); err != nil {
		t.Fatal(err)
	}
	if got := served(); got != "first" || len(errs) != 1 || errs[0] == nil || !strings.Contains(errs[0].Error(), "certificate or key not found") {
		t.Errorf("key missing: %s, %v", got, errs)
	}
	// The same state is reported once, not with every connection.
	if got := served(); got != "first" || len(errs) != 1 {
		t.Errorf("still missing: %s, %v", got, errs)
	}
	writePair(t, dir, "second")
	if got := served(); got != "second" || len(errs) != 2 || errs[1] != nil {
		t.Errorf("complete again: %s, %v", got, errs)
	}
}

// Without a certificate there is nothing to describe.
func TestNoCertificate(t *testing.T) {
	if Fingerprint(tls.Certificate{}) != "" || Describe(tls.Certificate{}) != "" {
		t.Error("text for no certificate")
	}
}

// issue makes a certificate for name, signed by parent (nil: by itself).
func issue(t *testing.T, name string, notAfter time.Time, ca bool, parent *x509.Certificate, parentKey *ecdsa.PrivateKey) (*x509.Certificate, *ecdsa.PrivateKey) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(time.Now().UnixNano()), Subject: pkix.Name{CommonName: name}, DNSNames: []string{name},
		NotBefore: time.Now().Add(-48 * time.Hour), NotAfter: notAfter, BasicConstraintsValid: true, IsCA: ca,
		KeyUsage: x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	if parent == nil {
		parent, parentKey = tmpl, key
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, parent, &key.PublicKey, parentKey)
	if err != nil {
		t.Fatal(err)
	}
	c, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	return c, key
}

// The certificate of a server without a pinned fingerprint: its chain, name and dates
// must be right; each refusal names the fingerprint to compare.
func TestVerifyServer(t *testing.T) {
	later := time.Now().Add(48 * time.Hour)
	root, rootKey := issue(t, "root", later, true, nil, nil)
	between, betweenKey := issue(t, "between", later, true, root, rootKey)
	leaf, _ := issue(t, "mail.example.com", later, false, between, betweenKey)
	expired, _ := issue(t, "mail.example.com", time.Now().Add(-time.Hour), false, between, betweenKey)
	roots := x509.NewCertPool()
	roots.AddCert(root)
	fp := func(c *x509.Certificate) string { return Fingerprint(tls.Certificate{Certificate: [][]byte{c.Raw}}) }

	for name, tt := range map[string]struct {
		certs []*x509.Certificate
		host  string
		pins  string
		want  string // in the refusal; empty: accepted
	}{
		"chain":                   {[]*x509.Certificate{leaf, between}, "mail.example.com", "", ""},
		"intermediate missing":    {[]*x509.Certificate{leaf}, "mail.example.com", "", "unknown authority"},
		"other name":              {[]*x509.Certificate{leaf, between}, "other.example.com", "", "not other.example.com"},
		"expired":                 {[]*x509.Certificate{expired, between}, "mail.example.com", "", "expired"},
		"none sent":               {nil, "mail.example.com", "", "sent no certificate"},
		"none sent, pinned":       {nil, "mail.example.com", fp(leaf), "sent no certificate"},
		"pinned":                  {[]*x509.Certificate{leaf}, "other.example.com", fp(leaf), ""},
		"second of two pins":      {[]*x509.Certificate{leaf}, "mail.example.com", fp(root) + ", " + fp(leaf), ""},
		"trusted, but not pinned": {[]*x509.Certificate{leaf, between}, "mail.example.com", fp(expired), "does not match fingerprint"},
	} {
		pins, err := parsePins(tt.pins)
		if err != nil {
			t.Fatal(err)
		}
		err = verify("mail.example.com:993", tt.host, pins, roots)(tls.ConnectionState{PeerCertificates: tt.certs})
		if tt.want == "" {
			if err != nil {
				t.Errorf("%s: %v", name, err)
			}
			continue
		}
		var refused *Refused
		if !errors.As(err, &refused) || !strings.Contains(err.Error(), tt.want) || !strings.Contains(err.Error(), "mail.example.com:993") {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if len(tt.certs) > 0 && !strings.Contains(err.Error(), fp(tt.certs[0])) {
			t.Errorf("%s: no fingerprint in %v", name, err)
		}
	}
}
