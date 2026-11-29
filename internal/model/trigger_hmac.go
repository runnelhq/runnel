package model

import (
	"maps"
	"regexp"
	"slices"
	"strings"
	"time"
)

// Defaults and limits of auth: { hmac: … } (S38d).
const (
	DefaultHMACPayload = "{body}"
	DefaultHMACMaxAge  = 5 * time.Minute
	MaxHMACMaxAge      = time.Hour
)

// HMAC is the check of a signature over the raw body of an http trigger (auth: { hmac:
// … }, S38d): named after the procedure, not after the services that use it.
type HMAC struct {
	// Header holds the signature.
	Header string
	// Algorithm is sha256 or sha512.
	Algorithm string
	// Encoding of the signature: hex or base64.
	Encoding string
	// Prefix is the text before the signature, e.g. sha256=; empty for none.
	Prefix string
	// Key makes the header a list k=v,k=v; the signatures are the values with this key.
	Key string
	// Payload is what is signed, with {body} and {timestamp}.
	Payload string
	// Timestamp is the time of the signature; nil without.
	Timestamp *HMACTimestamp

	secret string
}

// HMACTimestamp is the time of a signature in Unix seconds, in its own header or in the
// list of the signature header.
type HMACTimestamp struct {
	Header string
	Key    string
	// MaxAge is how far the time may lie in the past or the future.
	MaxAge time.Duration
	// MaxAgeText is MaxAge as written, for messages.
	MaxAgeText string
}

// HMAC returns the signature check of an http trigger; nil without auth: { hmac: … }.
func (t *Trigger) HMAC() *HMAC {
	return t.hmac
}

var (
	hmacFields      = []string{"secret", "header", "algorithm", "encoding", "prefix", "key", "payload", "timestamp"}
	timestampFields = []string{"header", "key", "maxAge"}
	headerPattern   = regexp.MustCompile("^[A-Za-z0-9!#$%&'*+.^_`|~-]+$")
	listKeyPattern  = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)
	placeholderExpr = regexp.MustCompile(`\{[^{}]*\}`)
)

// checkHMAC checks auth: { hmac: … } and keeps it for HMAC.
func (t *Trigger) checkHMAC(v any) Errors {
	s := t.src
	const at = "$.with.auth.hmac"
	m, ok := v.(map[string]any)
	if !ok {
		return Errors{s.errorf(at, "hmac must be a map with secret and header, e.g. { secret: ${secret:NAME}, header: X-Signature }")}
	}
	var errs Errors
	text := func(name string) string {
		val, given := m[name]
		str, ok := val.(string)
		if given && !ok {
			errs = append(errs, s.errorf(at+"."+name, "%s must be a text", name))
		}
		return str
	}
	for _, k := range slices.Sorted(maps.Keys(m)) {
		if !slices.Contains(hmacFields, k) {
			errs = append(errs, s.errorf(keyPath(at, k), "unknown field %q in hmac (fields: %s)", k, strings.Join(hmacFields, ", ")))
		}
	}
	h := &HMAC{
		secret: text("secret"), Header: text("header"), Algorithm: text("algorithm"), Encoding: text("encoding"),
		Prefix: text("prefix"), Key: text("key"), Payload: text("payload"),
	}
	switch _, given := m["secret"]; {
	case !given:
		errs = append(errs, s.errorf(at, `missing required field "secret" (secret: ${secret:NAME} or ${env:NAME})`))
	default:
		if _, ok := tokenRef(h.secret); !ok {
			errs = append(errs, s.errorf(at+".secret", "the secret must not be written into the file; write secret: ${secret:NAME} (secret store) or secret: ${env:NAME} (environment variable)"))
		}
	}
	switch _, given := m["header"]; {
	case !given:
		errs = append(errs, s.errorf(at, `missing required field "header" (the header with the signature, e.g. X-Hub-Signature-256)`))
	case !headerPattern.MatchString(h.Header):
		errs = append(errs, s.errorf(at+".header", "invalid header name %q", h.Header))
	}
	switch h.Algorithm {
	case "":
		h.Algorithm = "sha256"
	case "sha256", "sha512":
	default:
		errs = append(errs, s.errorf(at+".algorithm", "invalid algorithm %q (expected sha256 or sha512)", h.Algorithm))
	}
	switch h.Encoding {
	case "":
		h.Encoding = "hex"
	case "hex", "base64":
	default:
		errs = append(errs, s.errorf(at+".encoding", "invalid encoding %q (expected hex or base64)", h.Encoding))
	}
	if _, given := m["key"]; given && !listKeyPattern.MatchString(h.Key) {
		errs = append(errs, s.errorf(at+".key", "invalid key %q (letters, digits, . _ -; the key of the signature in a header like t=…,v1=…)", h.Key))
	}
	if _, given := m["payload"]; !given {
		h.Payload = DefaultHMACPayload
	}
	bodies, stamps := 0, 0
	for _, p := range placeholderExpr.FindAllString(h.Payload, -1) {
		switch p {
		case "{body}":
			bodies++
		case "{timestamp}":
			stamps++
		default:
			errs = append(errs, s.errorf(at+".payload", "unknown placeholder %s in payload (expected {body} and {timestamp})", p))
		}
	}
	if bodies != 1 {
		errs = append(errs, s.errorf(at+".payload", "payload must contain {body} exactly once, e.g. {body} or {timestamp}.{body}"))
	}
	ts, given := m["timestamp"]
	switch {
	case given:
		h.Timestamp = t.checkTimestamp(ts, h, &errs)
		if stamps == 0 {
			errs = append(errs, s.errorf(at+".timestamp", "timestamp is set but payload has no {timestamp}; the time must be signed, e.g. payload: \"{timestamp}.{body}\""))
		}
	case stamps > 0:
		errs = append(errs, s.errorf(at+".payload", "payload has {timestamp}, but hmac has no timestamp (e.g. timestamp: { header: X-Request-Timestamp })"))
	}
	if len(errs) == 0 {
		t.hmac = h
	}
	return errs
}

func (t *Trigger) checkTimestamp(v any, h *HMAC, errs *Errors) *HMACTimestamp {
	s := t.src
	const at = "$.with.auth.hmac.timestamp"
	m, ok := v.(map[string]any)
	if !ok {
		*errs = append(*errs, s.errorf(at, "timestamp must be a map with header or key, e.g. { header: X-Request-Timestamp }"))
		return nil
	}
	for _, k := range slices.Sorted(maps.Keys(m)) {
		if !slices.Contains(timestampFields, k) {
			*errs = append(*errs, s.errorf(keyPath(at, k), "unknown field %q in timestamp (fields: %s)", k, strings.Join(timestampFields, ", ")))
		}
	}
	text := func(name string) string {
		val, given := m[name]
		str, ok := val.(string)
		if given && !ok {
			*errs = append(*errs, s.errorf(at+"."+name, "%s must be a text", name))
		}
		return str
	}
	ts := &HMACTimestamp{Header: text("header"), Key: text("key"), MaxAgeText: text("maxAge")}
	_, hasHeader := m["header"]
	_, hasKey := m["key"]
	switch {
	case hasHeader == hasKey:
		*errs = append(*errs, s.errorf(at, "timestamp needs exactly one of header (its own header) and key (in the list of the signature header)"))
	case hasHeader && !headerPattern.MatchString(ts.Header):
		*errs = append(*errs, s.errorf(at+".header", "invalid header name %q", ts.Header))
	case hasKey && h.Key == "":
		*errs = append(*errs, s.errorf(at+".key", "timestamp.key needs hmac.key: the header of the signature is then a list like t=…,v1=…"))
	case hasKey && !listKeyPattern.MatchString(ts.Key):
		*errs = append(*errs, s.errorf(at+".key", "invalid key %q (letters, digits, . _ -)", ts.Key))
	case hasKey && ts.Key == h.Key:
		*errs = append(*errs, s.errorf(at+".key", "timestamp.key must differ from the key of the signature (%s)", h.Key))
	}
	switch v, given := m["maxAge"]; {
	case !given:
		ts.MaxAge, ts.MaxAgeText = DefaultHMACMaxAge, "5m"
		return ts
	case !isText(v):
		return ts // reported by text
	}
	d, err := Duration(ts.MaxAgeText).Value()
	switch {
	case err != nil:
		*errs = append(*errs, s.errorf(at+".maxAge", "maxAge: %v", err))
	case d <= 0 || d > MaxHMACMaxAge:
		*errs = append(*errs, s.errorf(at+".maxAge", "maxAge must be more than 0 and at most 1h"))
	}
	ts.MaxAge = d
	return ts
}

func isText(v any) bool {
	_, ok := v.(string)
	return ok
}
