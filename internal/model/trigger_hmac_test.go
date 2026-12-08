package model

import (
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

const hmacSource = `kind: Trigger
apiVersion: runnel/v1
type: http
target: workflows/hook.workflow.yaml
with:
  method: POST
  path: /hooks/stripe
  auth:
    hmac:
      secret: ${secret:stripe-webhook}
      header: Stripe-Signature
      key: v1
      payload: "{timestamp}.{body}"
      timestamp:
        key: t
        maxAge: 10m
`

func TestParseHMACTrigger(t *testing.T) {
	tr, err := ParseTrigger("triggers/stripe.trigger.yaml", []byte(hmacSource))
	if err != nil {
		t.Fatal(err)
	}
	h := tr.HMAC()
	if h == nil || tr.AuthNone() || tr.HasToken() || h.Header != "Stripe-Signature" || h.Algorithm != "sha256" || h.Encoding != "hex" ||
		h.Key != "v1" || h.Payload != "{timestamp}.{body}" || h.Timestamp == nil || h.Timestamp.Key != "t" || h.Timestamp.MaxAge != 10*time.Minute {
		t.Fatalf("hmac %+v", h)
	}
	tr.UseSecrets(func(_, name string) (string, error) { return "whsec-" + name, nil })
	if v, err := tr.HMACSecret(); err != nil || v != "whsec-stripe-webhook" {
		t.Errorf("secret %q, %v", v, err)
	}

	// Defaults; the secret from an environment variable, which plugins do not get.
	src := "kind: Trigger\napiVersion: runnel/v1\ntype: http\ntarget: workflows/hook.workflow.yaml\nwith:\n  method: POST\n  path: /gh\n" +
		"  auth: { hmac: { secret: \"${env:RUNNEL_TEST_HMAC}\", header: X-Hub-Signature-256, prefix: \"sha256=\" } }\n"
	tr, err = ParseTrigger("triggers/gh.trigger.yaml", []byte(src))
	if err != nil {
		t.Fatal(err)
	}
	if h := tr.HMAC(); h.Payload != "{body}" || h.Timestamp != nil || h.Prefix != "sha256=" || tr.SecretVariable() != "RUNNEL_TEST_HMAC" {
		t.Errorf("defaults %+v", h)
	}
	t.Setenv("RUNNEL_TEST_HMAC", "")
	if _, err := tr.HMACSecret(); err == nil || !strings.Contains(err.Error(), "environment variable RUNNEL_TEST_HMAC with the HMAC secret is not set") {
		t.Errorf("missing secret: %v", err)
	}
	tr, _ = ParseTrigger("triggers/stripe.trigger.yaml", []byte(hmacSource))
	if _, err := tr.HMACSecret(); err == nil || !strings.Contains(err.Error(), "secrets are not available") {
		t.Errorf("no secrets: %v", err)
	}
	if tr, err := ParseTrigger("x.yaml", []byte(strings.Replace(hmacSource, "        maxAge: 10m\n", "", 1))); err != nil || tr.HMAC().Timestamp.MaxAge != DefaultHMACMaxAge {
		t.Errorf("default maxAge: %v", err)
	}

	for _, c := range []struct{ old, new, want string }{
		{"      secret: ${secret:stripe-webhook}\n", "", `10:7: missing required field "secret"`},
		{"${secret:stripe-webhook}", "whsec_123", "10:15: the secret must not be written into the file"},
		{"${secret:stripe-webhook}", "${secret:a}-${secret:b}", "the secret must not be written into the file"},
		{"      header: Stripe-Signature\n", "", `missing required field "header"`},
		{"header: Stripe-Signature", "header: Stripe Signature", `11:15: invalid header name "Stripe Signature"`},
		{"      key: v1\n", "      key: v1\n      algorithm: md5\n", `invalid algorithm "md5" (expected sha256 or sha512)`},
		{"      key: v1\n", "      key: v1\n      encoding: base32\n", `invalid encoding "base32" (expected hex or base64)`},
		{"      key: v1\n", "      key: v1\n      preset: stripe\n", `unknown field "preset" in hmac (fields: secret, header, algorithm, encoding, prefix, key, payload, timestamp)`},
		{"      key: v1\n", "      key: v1\n      prefix: 1\n", "prefix must be a text"},
		{"key: v1", "key: \"v 1\"", `invalid key "v 1"`},
		{`"{timestamp}.{body}"`, `"{timestamp}"`, "payload must contain {body} exactly once"},
		{`"{timestamp}.{body}"`, `"{body}{body}{timestamp}"`, "payload must contain {body} exactly once"},
		{`"{timestamp}.{body}"`, `"{ts}.{timestamp}.{body}"`, "13:16: unknown placeholder {ts} in payload"},
		{`"{timestamp}.{body}"`, `"{body}"`, "timestamp is set but payload has no {timestamp}"},
		{"      timestamp:\n        key: t\n        maxAge: 10m\n", "", "payload has {timestamp}, but hmac has no timestamp"},
		{"        key: t\n", "        key: t\n        header: X-Time\n", "timestamp needs exactly one of header"},
		{"        key: t\n", "", "timestamp needs exactly one of header"},
		{"        key: t\n", "        key: v1\n", "timestamp.key must differ from the key of the signature (v1)"},
		{"      key: v1\n", "", "timestamp.key needs hmac.key"},
		{"        key: t\n", "        key: t\n        when: now\n", `unknown field "when" in timestamp`},
		{"maxAge: 10m", "maxAge: 2h", "maxAge must be more than 0 and at most 1h"},
		{"maxAge: 10m", "maxAge: 0s", "maxAge must be more than 0 and at most 1h"},
		{"maxAge: 10m", "maxAge: soon", `maxAge: invalid duration "soon"`},
		{"maxAge: 10m", "maxAge: 300", "maxAge must be a text"},
		{"    hmac:\n", "    hmac: yes\n    x:\n", "invalid auth"},
		{"    hmac:\n      secret:", "    hmac: on\n    x:\n      secret:", "invalid auth"},
	} {
		src := strings.Replace(hmacSource, c.old, c.new, 1)
		if src == hmacSource {
			t.Fatalf("%q not in the source", c.old)
		}
		if _, err := ParseTrigger("triggers/t.trigger.yaml", []byte(src)); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%q → %q: got %v, want %q", c.old, c.new, err, c.want)
		}
	}
	// hmac that is not a map
	if _, err := ParseTrigger("t.yaml", []byte("kind: Trigger\napiVersion: runnel/v1\ntype: http\ntarget: w.workflow.yaml\nwith:\n  method: POST\n  path: /x\n  auth: { hmac: text }\n")); err == nil ||
		!strings.Contains(err.Error(), "hmac must be a map with secret and header") {
		t.Errorf("hmac text: %v", err)
	}
	// ${secret:…} is allowed in hmac.secret only.
	src = strings.Replace(hmacSource, "header: Stripe-Signature", "header: ${secret:x}", 1)
	if _, err := ParseTrigger("t.yaml", []byte(src)); err == nil || !strings.Contains(err.Error(), "${secret:x} is not allowed here") {
		t.Errorf("secret in header: %v", err)
	}
}

// Each message of hmac carries the path of its field, also a missing one; the position of
// a missing field is that of hmac (E24a: the form shows the message at the field).
func TestHMACMessagePaths(t *testing.T) {
	for _, c := range []struct {
		old, new, path string
		line, col      int
	}{
		{"      secret: ${secret:stripe-webhook}\n", "", "$.with.auth.hmac.secret", 10, 7},
		{"      header: Stripe-Signature\n", "", "$.with.auth.hmac.header", 10, 7},
		{"header: Stripe-Signature", "header: Stripe Signature", "$.with.auth.hmac.header", 11, 15},
		{`"{timestamp}.{body}"`, `"{timestamp}"`, "$.with.auth.hmac.payload", 13, 16},
		{"        key: t\n", "", "$.with.auth.hmac.timestamp", 15, 9},
		{"maxAge: 10m", "maxAge: 2h", "$.with.auth.hmac.timestamp.maxAge", 16, 17},
		{"      key: v1\n", "", "$.with.auth.hmac.timestamp.key", 14, 14},
	} {
		_, err := ParseTrigger("triggers/t.trigger.yaml", []byte(strings.Replace(hmacSource, c.old, c.new, 1)))
		var errs Errors
		if !errors.As(err, &errs) || len(errs) != 1 {
			t.Fatalf("%q: %v", c.new, err)
		}
		if e := errs[0]; e.Path != c.path || e.Pos.Line != c.line || e.Pos.Column != c.col {
			t.Errorf("%q → %q: %s at %d:%d, want %s at %d:%d", c.old, c.new, e.Path, e.Pos.Line, e.Pos.Column, c.path, c.line, c.col)
		}
	}
}

// The schema of hmac (HMACFields) names the fields that checkHMAC knows, in their order.
func TestHMACFieldsMatchChecks(t *testing.T) {
	names := func(v any) []string {
		var out []string
		for f := range reflect.TypeOf(v).Fields() {
			out = append(out, f.Tag.Get("yaml"))
		}
		return out
	}
	if got := names(HMACFields{}); !slices.Equal(got, hmacFields) {
		t.Errorf("HMACFields %v, checks %v", got, hmacFields)
	}
	if got := names(HMACTimestampFields{}); !slices.Equal(got, timestampFields) {
		t.Errorf("HMACTimestampFields %v, checks %v", got, timestampFields)
	}
}
