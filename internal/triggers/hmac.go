package triggers

import (
	"crypto/hmac"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/base64"
	"encoding/hex"
	"hash"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/runnelhq/runnel/internal/model"
)

// maxSignatures is how many signatures of a list header are compared at most (e.g.
// several v1= while a secret is rotated).
const maxSignatures = 8

// checkSignature checks the HMAC signature of a request over its raw body (auth: {
// hmac: … }, S38d): 401 if the header or the timestamp is missing or wrong, the
// signature does not match or the secret is not available. The messages name the
// headers only, never the secret or the expected signature.
func checkSignature(t *model.Trigger, h *model.HMAC, header http.Header, body []byte, now time.Time) *httpError {
	wrong := errorf(http.StatusUnauthorized, "missing or wrong signature (expected the header %s)", h.Header)
	sigs, stamp := signatureValues(h, header.Get(h.Header))
	if len(sigs) == 0 {
		return wrong
	}
	if ts := h.Timestamp; ts != nil {
		if ts.Header != "" {
			stamp = header.Get(ts.Header)
		}
		if !fresh(stamp, ts.MaxAge, now) {
			return errorf(http.StatusUnauthorized, "the signature timestamp is missing or outside %s", ts.MaxAgeText)
		}
	}
	secret, err := t.HMACSecret()
	if err != nil {
		return wrong
	}
	newHash := sha256.New
	if h.Algorithm == "sha512" {
		newHash = sha512.New
	}
	mac := hmac.New(newHash, []byte(secret))
	writePayload(mac, h.Payload, body, stamp)
	want := mac.Sum(nil)
	ok := false
	for _, sig := range sigs {
		if got, err := decodeSignature(h.Encoding, sig); err == nil && hmac.Equal(got, want) {
			ok = true
		}
	}
	if !ok {
		return wrong
	}
	return nil
}

// signatureValues reads the signatures from the value of the signature header: the
// whole value after the prefix, or with key the values with this key of a list
// k=v,k=v; and the value of the timestamp key in the same list.
func signatureValues(h *model.HMAC, value string) (sigs []string, stamp string) {
	value = strings.TrimSpace(value)
	if value == "" {
		return nil, ""
	}
	if h.Key == "" {
		if sig, ok := cutPrefix(value, h.Prefix); ok {
			return []string{sig}, ""
		}
		return nil, ""
	}
	tsKey := ""
	if h.Timestamp != nil {
		tsKey = h.Timestamp.Key
	}
	for part := range strings.SplitSeq(value, ",") {
		k, v, found := strings.Cut(part, "=")
		k, v = strings.TrimSpace(k), strings.TrimSpace(v)
		switch {
		case !found:
		case k == h.Key && len(sigs) < maxSignatures:
			if sig, ok := cutPrefix(v, h.Prefix); ok {
				sigs = append(sigs, sig)
			}
		case tsKey != "" && k == tsKey && stamp == "":
			stamp = v
		}
	}
	return sigs, stamp
}

// cutPrefix removes the prefix (case does not matter); false if the value has none.
func cutPrefix(v, prefix string) (string, bool) {
	if len(v) < len(prefix) || !strings.EqualFold(v[:len(prefix)], prefix) {
		return "", false
	}
	return strings.TrimSpace(v[len(prefix):]), true
}

// decodeSignature decodes a signature: hex in capitals or small letters, or base64.
func decodeSignature(encoding, sig string) ([]byte, error) {
	if encoding == "base64" {
		return base64.StdEncoding.DecodeString(sig)
	}
	return hex.DecodeString(sig)
}

// fresh reports whether a timestamp in Unix seconds lies within maxAge of now, in the
// past or the future (clocks differ).
func fresh(stamp string, maxAge time.Duration, now time.Time) bool {
	ts, err := strconv.ParseInt(stamp, 10, 64)
	if err != nil {
		return false
	}
	limit := int64(maxAge / time.Second)
	n := now.Unix()
	return ts >= n-limit && ts <= n+limit
}

// writePayload writes what is signed: the payload with {body} and {timestamp} replaced.
func writePayload(w hash.Hash, payload string, body []byte, stamp string) {
	for payload != "" {
		i := strings.IndexByte(payload, '{')
		if i < 0 {
			w.Write([]byte(payload))
			return
		}
		w.Write([]byte(payload[:i]))
		payload = payload[i:]
		switch {
		case strings.HasPrefix(payload, "{body}"):
			w.Write(body)
			payload = payload[len("{body}"):]
		case strings.HasPrefix(payload, "{timestamp}"):
			w.Write([]byte(stamp))
			payload = payload[len("{timestamp}"):]
		default:
			w.Write([]byte("{"))
			payload = payload[1:]
		}
	}
}
