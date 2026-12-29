package model

import (
	"strings"
	"testing"
	"time"
)

const mailSource = `kind: Trigger
apiVersion: runnel/v1
type: mail
workflow: import
params:
  MAIL: "{{ trigger?.mail?.id }}"
with:
  connection: box
  moveTo: Done
`

func TestParseMailTrigger(t *testing.T) {
	tr, err := ParseTrigger("triggers/in.trigger.yaml", []byte(mailSource))
	if err != nil {
		t.Fatal(err)
	}
	r := tr.MailRetry()
	if tr.MailFolder() != "INBOX" || tr.MailAfter() != "move" || tr.PollInterval() != time.Minute || tr.OverlapMode() != OverlapSkip || r.Attempts != 3 || r.Wait(2) != 5*time.Minute {
		t.Errorf("%+v %+v", tr, r)
	}
	if tr.Describe() != "new mails in INBOX (box)" || !tr.Next(time.Now()).IsZero() {
		t.Error(tr.Describe())
	}
	full := strings.Replace(mailSource, "  moveTo: Done\n", "  after: read\n  folder: Invoices\n  interval: 10s\n  retry: { attempts: 1, backoff: 1m, strategy: exponential }\n  failedTo: Failed\n  overlap: allow\n  history: errors\n  from: \"@example.com\"\n  subject: x\n  attachments: \"*.pdf\"\n", 1)
	if tr, err = ParseTrigger("triggers/in.trigger.yaml", []byte(full)); err != nil || tr.MailRetry().Attempts != 1 || tr.PollInterval() != 10*time.Second || tr.MailFolder() != "Invoices" {
		t.Errorf("%+v %v", tr, err)
	}
}

func TestParseMailTriggerErrors(t *testing.T) {
	for _, c := range []struct{ old, new, want string }{
		{"  connection: box\n", "", `missing required field "connection"`},
		{"connection: box", "connection: \"{{ params.X }}\"", ":8:15: expressions {{ … }} are not supported here"},
		{"  moveTo: Done\n", "", `missing required field "moveTo"`},
		{"moveTo: Done", "moveTo: Done\n  after: read", "moveTo is only used with after: move"},
		{"moveTo: Done", "moveTo: Done\n  after: delete", `invalid after "delete" (expected move or read)`},
		{"moveTo: Done", "moveTo: inbox", "moveTo is the watched folder"},
		{"moveTo: Done", "moveTo: Done\n  failedTo: INBOX", "failedTo is the watched folder"},
		{"moveTo: Done", "moveTo: Done\n  failedTo: done", "failedTo is the same folder as moveTo"},
		{"moveTo: Done", "moveTo: ${DONE}", "moveTo: variables and expressions are only supported in connection"},
		{"moveTo: Done", "moveTo: Done\n  interval: 5s", "interval must be at least 10s in a mail trigger"},
		{"moveTo: Done", "moveTo: Done\n  interval: soon", `invalid duration "soon"`},
		{"moveTo: Done", "moveTo: Done\n  retry: { attempts: 0 }", ":10:22: attempts must be a number from 1 to 100"},
		{"moveTo: Done", "moveTo: Done\n  retry: { backoff: x }", "backoff: invalid duration"},
		{"moveTo: Done", "moveTo: Done\n  retry: { strategy: slow }", `invalid strategy "slow"`},
		{"moveTo: Done", "moveTo: Done\n  overlap: queue", "overlap: queue is not supported yet"},
		{"moveTo: Done", "moveTo: Done\n  pattern: \"*.csv\"", "pattern is not used by mail triggers"},
		{"type: mail", "type: file", "connection is not used by file triggers"},
	} {
		_, err := ParseTrigger("triggers/in.trigger.yaml", []byte(strings.Replace(mailSource, c.old, c.new, 1)))
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%q: got %v, want %q", c.new, err, c.want)
		}
	}
}
