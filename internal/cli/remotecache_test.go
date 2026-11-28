// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"strings"
	"testing"
)

// A CANNOT_WITNESS for a passing reason (the models timed out, were unavailable, disagreed, or gave no verified quote) is
// not a finding about the claim: the same claim with the same evidence is checked again later, not served from the
// cache. A CANNOT_WITNESS the same bytes always give (possible-injection, unreadable, too-large, evidence-untrusted)
// is cached like a finding.
func TestRemoteCachesOnlyAnswersThatWouldNotChange(t *testing.T) {
	for _, c := range []struct {
		reason string
		cached bool
	}{
		{"timeout", false}, {"model-unavailable", false}, {"judges-disagree", false}, {"undecided", false},
		{"possible-injection", true}, {"unreadable", true}, {"too-large", true}, {"evidence-untrusted", true},
	} {
		t.Run(c.reason, func(t *testing.T) {
			first := true
			f := &rcFake{reply: func(call rcCall) rcReply {
				if first {
					first = false
					return rcAnswer("CANNOT_WITNESS", "", c.reason, call.Statement, 0, 0)
				}
				return rcSupported(call)
			}}
			dir, tp, _ := rcStart(t, f, nil, "show")
			stopWith(t, dir, tp, block(rcRow1))
			cliHook(t, "UserPromptSubmit", map[string]any{"prompt": "next turn"})
			a := stopWith(t, dir, tp, block(rcRow1))
			n := len(f.claimCalls())
			switch {
			case c.cached && n != 1:
				t.Fatalf("%s: sent %d times, want 1 (served from the cache)", c.reason, n)
			case !c.cached && n != 2:
				t.Fatalf("%s: sent %d times, want 2 (checked again)", c.reason, n)
			case !c.cached && !strings.Contains(a["systemMessage"], "witness: SUPPORTED"):
				t.Fatalf("%s: the second check's answer is not shown: %v", c.reason, a)
			}
		})
	}
}
