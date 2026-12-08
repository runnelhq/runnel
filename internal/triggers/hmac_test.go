package triggers

import (
	"crypto/hmac"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"hash"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/runnelhq/runnel/internal/model"
)

const hmacSecret = "whsec-0123456789"

func sign(newHash func() hash.Hash, payload string) []byte {
	m := hmac.New(newHash, []byte(hmacSecret))
	m.Write([]byte(payload))
	return m.Sum(nil)
}

// hmacSetup loads triggers in the formats of GitHub, Shopify, Stripe and Slack (as
// examples of the procedures, S38d); the clock stands at the returned time.
func hmacSetup(t testing.TB) (*fake, *Scheduler, time.Time) {
	t.Helper()
	t.Setenv("RUNNEL_TEST_HMAC", hmacSecret)
	auth := func(s string) string { return "  auth:\n    hmac:\n      secret: ${env:RUNNEL_TEST_HMAC}\n" + s }
	dir, f, s, now := setup(t, map[string]string{
		"github.trigger.yaml":  httpTrigger("github", "POST", "/github", "") + auth("      header: X-Hub-Signature-256\n      prefix: \"sha256=\"\n") + "  maxConcurrentRuns: 0\n",
		"shopify.trigger.yaml": httpTrigger("shopify", "POST", "/shopify", "") + auth("      header: X-Shopify-Hmac-Sha256\n      encoding: base64\n"),
		"stripe.trigger.yaml": httpTrigger("stripe", "POST", "/stripe", "") + auth("      header: Stripe-Signature\n      key: v1\n      payload: \"{timestamp}.{body}\"\n"+
			"      timestamp: { key: t }\n"),
		"slack.trigger.yaml": httpTrigger("slack", "POST", "/slack", "") + auth("      header: X-Slack-Signature\n      prefix: \"v0=\"\n      algorithm: sha512\n"+
			"      payload: \"v0:{timestamp}:{body}\"\n      timestamp: { header: X-Slack-Request-Timestamp, maxAge: 1m }\n"),
	})
	write(t, dir, "workflows/api.workflow.yaml", apiTarget)
	s.Reload()
	if p := s.Problems(); len(p) != 0 {
		t.Fatal(p)
	}
	return f, s, *now
}

func signedCall(s *Scheduler, path, body string, headers map[string]string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	r.Host = "127.0.0.1:7301"
	r.Header.Set("Content-Type", "application/json")
	for k, v := range headers {
		r.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	s.ServeHTTP(w, r)
	return w
}

func TestHTTPTriggerHMAC(t *testing.T) {
	f, s, now := hmacSetup(t)
	body := `{"ID": 7, "NAME": "push"}`
	ts := fmt.Sprint(now.Unix())
	old := fmt.Sprint(now.Add(-2 * time.Minute).Unix())
	future := fmt.Sprint(now.Add(2 * time.Minute).Unix())
	gh := "sha256=" + hex.EncodeToString(sign(sha256.New, body))
	shop := base64.StdEncoding.EncodeToString(sign(sha256.New, body))
	stripe := hex.EncodeToString(sign(sha256.New, ts+"."+body))
	slack := func(ts string) string { return "v0=" + hex.EncodeToString(sign(sha512.New, "v0:"+ts+":"+body)) }
	for _, c := range []struct {
		name, path string
		headers    map[string]string
	}{
		{"github", "/github", map[string]string{"X-Hub-Signature-256": gh}},
		{"github in capitals", "/github", map[string]string{"X-Hub-Signature-256": "SHA256=" + strings.ToUpper(gh[7:])}},
		{"shopify", "/shopify", map[string]string{"X-Shopify-Hmac-Sha256": shop}},
		{"stripe", "/stripe", map[string]string{"Stripe-Signature": "t=" + ts + ",v1=" + stripe}},
		{"stripe with two v1", "/stripe", map[string]string{"Stripe-Signature": "t=" + ts + ", v1=" + strings.Repeat("ab", 32) + ", v0=x, v1=" + stripe}},
		{"slack", "/slack", map[string]string{"X-Slack-Signature": slack(ts), "X-Slack-Request-Timestamp": ts}},
		{"slack 50s late", "/slack", map[string]string{"X-Slack-Signature": slack(fmt.Sprint(now.Unix() - 50)), "X-Slack-Request-Timestamp": fmt.Sprint(now.Unix() - 50)}},
	} {
		w := signedCall(s, c.path, body, c.headers)
		if w.Code != http.StatusAccepted {
			t.Errorf("%s: %d %s", c.name, w.Code, w.Body)
		}
	}
	if f.count() != 7 || f.params[0]["NAME"] != "push" || f.params[0]["ID"] != "7" {
		t.Errorf("runs %v", f.params)
	}

	ghWrong := "missing or wrong signature (expected the header X-Hub-Signature-256)"
	for _, c := range []struct {
		name, path, body string
		headers          map[string]string
		want             string
	}{
		{"no header", "/github", body, nil, ghWrong},
		{"bearer token", "/github", body, map[string]string{"Authorization": "Bearer " + hmacSecret}, ghWrong},
		{"wrong signature", "/github", body, map[string]string{"X-Hub-Signature-256": "sha256=" + strings.Repeat("0", 64)}, ghWrong},
		{"without prefix", "/github", body, map[string]string{"X-Hub-Signature-256": gh[7:]}, ghWrong},
		{"changed body", "/github", body + " ", map[string]string{"X-Hub-Signature-256": gh}, ghWrong},
		{"not hex", "/github", body, map[string]string{"X-Hub-Signature-256": "sha256=zz" + gh[9:]}, ghWrong},
		{"hex instead of base64", "/shopify", body, map[string]string{"X-Shopify-Hmac-Sha256": gh[7:]}, "expected the header X-Shopify-Hmac-Sha256"},
		{"base64 cut", "/shopify", body, map[string]string{"X-Shopify-Hmac-Sha256": shop[:20]}, "missing or wrong signature"},
		{"stripe without v1", "/stripe", body, map[string]string{"Stripe-Signature": "t=" + ts + ",v0=" + stripe}, "expected the header Stripe-Signature"},
		{"stripe without t", "/stripe", body, map[string]string{"Stripe-Signature": "v1=" + stripe}, "the signature timestamp is missing or outside 5m"},
		{"stripe other t", "/stripe", body, map[string]string{"Stripe-Signature": "t=" + fmt.Sprint(now.Unix()-1) + ",v1=" + stripe}, "missing or wrong signature"},
		{"slack without timestamp", "/slack", body, map[string]string{"X-Slack-Signature": slack(ts)}, "the signature timestamp is missing or outside 1m"},
		{"slack bad timestamp", "/slack", body, map[string]string{"X-Slack-Signature": slack(ts), "X-Slack-Request-Timestamp": "noon"}, "outside 1m"},
		{"slack too old", "/slack", body, map[string]string{"X-Slack-Signature": slack(old), "X-Slack-Request-Timestamp": old}, "outside 1m"},
		{"slack in the future", "/slack", body, map[string]string{"X-Slack-Signature": slack(future), "X-Slack-Request-Timestamp": future}, "outside 1m"},
		{"slack replayed with new time", "/slack", body, map[string]string{"X-Slack-Signature": slack(old), "X-Slack-Request-Timestamp": ts}, "expected the header X-Slack-Signature"},
	} {
		w := signedCall(s, c.path, c.body, c.headers)
		if w.Code != http.StatusUnauthorized || !strings.Contains(w.Body.String(), c.want) || w.Header().Get("WWW-Authenticate") != "" {
			t.Errorf("%s: %d %s %v, want 401 %q", c.name, w.Code, w.Body, w.Header(), c.want)
		}
		if strings.Contains(w.Body.String(), hmacSecret) || strings.Contains(w.Body.String(), gh[7:]) {
			t.Errorf("%s: the answer shows the secret or the signature: %s", c.name, w.Body)
		}
	}

	// The body is read before the signature is checked: too large is 413.
	w := signedCall(s, "/github", `{"NAME": "`+strings.Repeat("x", MaxBody)+`"}`, map[string]string{"X-Hub-Signature-256": gh})
	if w.Code != http.StatusRequestEntityTooLarge {
		t.Errorf("large body: %d %s", w.Code, w.Body)
	}
	// Without the secret no request is accepted.
	t.Setenv("RUNNEL_TEST_HMAC", "")
	if w := signedCall(s, "/github", body, map[string]string{"X-Hub-Signature-256": gh}); w.Code != http.StatusUnauthorized || !strings.Contains(w.Body.String(), ghWrong) {
		t.Errorf("no secret: %d %s", w.Code, w.Body)
	}
	if f.count() != 7 {
		t.Errorf("runs started: %d", f.count())
	}
}

// The secret of an hmac trigger is checked when the project is loaded.
func TestHMACSecretChecked(t *testing.T) {
	_, _, s, _ := setup(t, map[string]string{
		"gh.trigger.yaml": "kind: Trigger\napiVersion: runnel/v1\ntype: http\ntarget: workflows/job.workflow.yaml\nwith:\n  method: POST\n  path: /gh\n" +
			"  auth: { hmac: { secret: \"${env:RUNNEL_TEST_NO_HMAC}\", header: X-Hub-Signature-256 } }\n",
	})
	if p := s.Problems(); len(p) != 1 || !strings.Contains(p[0].Error(), "environment variable RUNNEL_TEST_NO_HMAC with the HMAC secret is not set") {
		t.Errorf("problems %v", p)
	}
}

// BenchmarkHTTPTriggerHMAC is a request to an http trigger with a signature in the
// format of GitHub: routing, reading the body, the check and the parameters.
func BenchmarkHTTPTriggerHMAC(b *testing.B) {
	_, s, _ := hmacSetup(b)
	body := `{"ID": 7, "NAME": "push", "commits": [` + strings.Repeat(`{"id": "0123456789abcdef"},`, 100) + `{}]}`
	headers := map[string]string{"X-Hub-Signature-256": "sha256=" + hex.EncodeToString(sign(sha256.New, body))}
	b.ReportAllocs()
	b.SetBytes(int64(len(body)))
	for b.Loop() {
		if w := signedCall(s, "/github", body, headers); w.Code != http.StatusAccepted {
			b.Fatal(w.Code, w.Body)
		}
	}
}

// BenchmarkCheckSignature is the check alone.
func BenchmarkCheckSignature(b *testing.B) {
	b.Setenv("RUNNEL_TEST_HMAC", hmacSecret)
	tr, err := model.ParseTrigger("triggers/gh.trigger.yaml", []byte(httpTrigger("github", "POST", "/github", "")+
		"  auth: { hmac: { secret: \"${env:RUNNEL_TEST_HMAC}\", header: X-Hub-Signature-256, prefix: \"sha256=\" } }\n"))
	if err != nil {
		b.Fatal(err)
	}
	body := []byte(`{"ID": 7, "commits": [` + strings.Repeat(`{"id": "0123456789abcdef"},`, 100) + `{}]}`)
	header := http.Header{"X-Hub-Signature-256": {"sha256=" + hex.EncodeToString(sign(sha256.New, string(body)))}}
	now := time.Now()
	b.ReportAllocs()
	b.SetBytes(int64(len(body)))
	for b.Loop() {
		if herr := checkSignature(tr, tr.HMAC(), header, body, now); herr != nil {
			b.Fatal(herr)
		}
	}
}
