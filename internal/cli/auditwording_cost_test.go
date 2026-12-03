// SPDX-License-Identifier: Apache-2.0

//go:build !windows

package cli

import (
	"strings"
	"testing"
)

// What the person is told before a check starts, and when it cannot start, says "check" where it names the run, never
// "audit" as a noun, and never "certified", "certificate" or "notarised". (The command name `onedroid audit` stays.)

func TestAuditConsentCostAndRefusalsSayCheckNotAudit(t *testing.T) {
	e := acStart(t, "3 12", "claude", 0)
	withTTY(t)
	var all strings.Builder
	_, out, errs := audit(t, "n\n", "https://example.com/", "--run", "w1", "--max", "3")
	all.WriteString(out + errs)
	if !strings.Contains(out, "Go ahead? The most this check can cost is 41 credits. [y/N] ") ||
		!strings.Contains(out, "The most this check can cost, before it starts: ") {
		t.Errorf("the consent question and the cost text do not say \"check\":\n%s", out)
	}
	e.consent(t)
	for _, args := range [][]string{
		{"http://example.com/", "--run", "w2"},              // not https
		{"https://example.com/", "--run", "w3 bad"},         // a bad run id
		{"https://example.com/", "--max", "0"},              // a bad flag
		{"resume", "no-such-run"},                           // a run that is not there
		{"https://example.com/", "--run", "w4", "--public"}, // --public asks again
	} {
		_, out, errs = audit(t, "n\n", args...)
		all.WriteString(out + errs)
	}
	_, out, errs = audit(t, "", "https://example.com/", "--run", "w5") // consent on record: the cost text alone
	all.WriteString(out + errs)
	low := strings.ToLower(all.String())
	for _, bad := range []string{"this audit", "audit can cost", "can be audited", "audit was started", "start the audit", "claims audit"} {
		if strings.Contains(low, bad) {
			t.Errorf("a message says %q:\n%s", bad, all.String())
		}
	}
	wordingScan(t, "the audit command's messages", all.String())
}

func TestHelpDescribesTheCommandAsACheck(t *testing.T) {
	var o, er strings.Builder
	if code := run([]string{"help"}, strings.NewReader(""), &o, &er); code != 0 {
		t.Fatal(code)
	}
	for _, bad := range []string{"audit the claims", "Claims audit"} {
		if strings.Contains(o.String(), bad) {
			t.Errorf("the help says %q", bad)
		}
	}
	if !strings.Contains(o.String(), "check the claims a page or a file makes") {
		t.Errorf("the help does not describe onedroid audit as a check:\n%s", o.String())
	}
	// the denials stay as they are
	if !strings.Contains(o.String(), "smoke test, not a certificate") {
		t.Errorf("the help lost its denial")
	}
}
