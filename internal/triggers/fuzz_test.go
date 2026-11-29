package triggers

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/runnelhq/runnel/internal/model"
)

// FuzzRequest checks that arbitrary requests from the network never make the parts of
// the HTTP triggers that read them panic: the path (routing), the query and the body
// (JSON object or list, form).
func FuzzRequest(f *testing.F) {
	f.Add("/api/customers/4711", "x=1&y=2", "application/json", `{"id": 4711, "tags": ["a"], "n": 1.5}`, true)
	f.Add("/greet/Moin", "", "application/x-www-form-urlencoded", "GREETING=Hi&x=%ZZ", false)
	f.Add("//a/../b/", "a=%", "text/plain; charset=x", "[1, {}]", true)
	segments := []model.Segment{{Text: "api"}, {Text: "customers"}, {Text: "id", Placeholder: true}}
	f.Fuzz(func(_ *testing.T, path, query, contentType, body string, list bool) {
		u, err := url.Parse("http://127.0.0.1:7301" + path + "?" + query)
		if err != nil {
			return
		}
		r := &http.Request{Method: http.MethodPost, URL: u, Header: http.Header{"Content-Type": {contentType}}, Host: u.Host}
		_, _, _ = requestValues(r, []byte(body), list)
		_, _ = match(segments, strings.Split(strings.Trim(u.Path, "/"), "/"))
		_ = requestOf(r, nil, "127.0.0.1")
	})
}

// FuzzSignature checks that arbitrary signature headers never make the check of HMAC
// signatures panic (S38d): the list k=v,k=v, the prefix, the timestamp and decoding.
func FuzzSignature(f *testing.F) {
	f.Add("t=1764400000,v1=5257a869e7ecebeda32affa62cdca3fa51cad7e77a0e56ff536d0ce8e108d8bd,v0=x", "1764400000", "{}", true)
	f.Add("sha256=ABCDEF0123", "", `{"a": 1}`, false)
	f.Add("v1=,=,,t=,v1==", "-1", "", true)
	f.Add("SHA256=bm90IGhleA==", "9223372036854775807", "x", false)
	list := &model.HMAC{Header: "Stripe-Signature", Algorithm: "sha256", Encoding: "hex", Key: "v1", Payload: "{timestamp}.{body}",
		Timestamp: &model.HMACTimestamp{Key: "t", MaxAge: model.DefaultHMACMaxAge, MaxAgeText: "5m"}}
	plain := &model.HMAC{Header: "X-Signature", Algorithm: "sha512", Encoding: "base64", Prefix: "sha256=", Payload: "v0:{timestamp}:{body}",
		Timestamp: &model.HMACTimestamp{Header: "X-Timestamp", MaxAge: time.Hour, MaxAgeText: "1h"}}
	tr := &model.Trigger{}
	now := time.Unix(1764400000, 0)
	f.Fuzz(func(_ *testing.T, value, stamp, body string, useList bool) {
		h := plain
		if useList {
			h = list
		}
		sigs, _ := signatureValues(h, value)
		for _, s := range sigs {
			_, _ = decodeSignature("hex", s)
			_, _ = decodeSignature("base64", s)
		}
		header := http.Header{h.Header: {value}, "X-Timestamp": {stamp}}
		if checkSignature(tr, h, header, []byte(body), now) == nil {
			panic("accepted without a secret")
		}
	})
}
