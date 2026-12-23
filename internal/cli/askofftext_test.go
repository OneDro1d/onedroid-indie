// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"strings"
	"testing"
)

// The ask names only commands that stop it. `claims ask off` does not stop an ask the claim witness causes, so an ask
// with the witness on names the witness's off too, and an ask with the ask already off names only that one.
func TestTheAskNamesTheCommandsThatStopIt(t *testing.T) {
	const askOffCmd, remoteOffCmd = "Off: onedroid claims ask off", "`onedroid claims remote off`"
	never := func(*testing.T) {}
	releases := []string{"releases"}
	for _, tc := range []struct {
		name            string
		remote          []string // the claims remote command given first; none: no witness
		setup           func(t *testing.T)
		make            func(t *testing.T, dir, tp string)
		names, namesNot string
	}{
		{"never chosen, no witness", []string{""}, never, wtRelease, askOffCmd, remoteOffCmd},
		{"ask on, no witness", []string{""}, askOn, wtRelease, askOffCmd, remoteOffCmd},
		{"ask on, the witness checks other kinds only", []string{"releases", "--only", "document"}, askOn, wtRelease, askOffCmd, remoteOffCmd},
		{"ask on, witness on, ordinary work", releases, askOn, mainGo, askOffCmd, remoteOffCmd},
		{"never chosen, witness on: the ask's off", releases, never, wtRelease, askOffCmd, "although the claims ask is off"},
		{"never chosen, witness on: and the witness's", releases, never, wtRelease, remoteOffCmd, "although the claims ask is off"},
		{"ask on, witness on: the ask's off", releases, askOn, wtRelease, askOffCmd, "although the claims ask is off"},
		{"ask on, witness on: and the witness's", releases, askOn, wtRelease, remoteOffCmd, "although the claims ask is off"},
		{"ask off, witness on: only the witness's", releases, askOff, wtRelease, remoteOffCmd, "onedroid claims ask off"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir, tp, _ := rcStart(t, &rcFake{reply: rcSupported}, nil, tc.remote[0], tc.remote[1:]...)
			tc.setup(t)
			tc.make(t, dir, tp)
			a := wtStop(t, dir, tp, nil)
			if a["decision"] != "block" {
				t.Fatalf("setup: not asked: %v", a)
			}
			if !strings.Contains(a["reason"], tc.names) {
				t.Errorf("the ask does not name %q: %s", tc.names, a["reason"])
			}
			if strings.Contains(a["reason"], tc.namesNot) {
				t.Errorf("the ask says %q: %s", tc.namesNot, a["reason"])
			}
		})
	}
}

// With the ask off a release turn without claims still ends with B12's line for the person, and nothing goes to the
// agent. `claims ask off` says so beforehand, for the home and for one session; `ask on` does not.
func TestAskOffSaysTheNotWitnessedLineStays(t *testing.T) {
	dir, tp, _ := rcStart(t, &rcFake{reply: rcSupported}, nil, "")
	t.Setenv(sessionEnv, b14Session)
	for _, args := range [][]string{{"claims", "ask", "off"}, {"claims", "ask", "off", "--session"}} {
		if _, out, _ := initRun(t, args...); !strings.Contains(out, "`"+witnessNoClaims+"`") || !strings.Contains(out, "not the ask coming back") {
			t.Errorf("%v does not say the line can still appear: %q", args, out)
		}
	}
	wtRelease(t, dir, tp)
	a := wtStop(t, dir, tp, nil)
	if a["decision"] != "" || a["reason"] != "" || !strings.Contains(a["systemMessage"], witnessNoClaims) {
		t.Errorf("ask off, release turn without claims: %v", a)
	}
	for _, args := range [][]string{{"claims", "ask", "on"}, {"claims", "ask", "on", "--session"}} {
		if _, out, _ := initRun(t, args...); strings.Contains(out, witnessNoClaims) {
			t.Errorf("%v: %q", args, out)
		}
	}
}
