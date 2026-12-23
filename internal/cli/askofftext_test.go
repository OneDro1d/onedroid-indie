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

// `init --claude` in a home whose ask is off says the same as `claims ask off`: the claim witness still has its turns
// asked, and what stops that. With the witness off, or the ask on, it does not.
func TestInitWithTheAskOffSaysTheWitnessStillAsks(t *testing.T) {
	const still = "Still asked"
	for _, tc := range []struct {
		name   string
		remote []string
		flags  []string
		want   bool
	}{
		{"--no-claims-ask, witness on", []string{"releases", "--only", "document"}, []string{"--no-claims-ask"}, true},
		{"--no-claims-ask, no witness", []string{""}, []string{"--no-claims-ask"}, false},
		{"--claims-ask, witness on", []string{"releases", "--only", "document"}, []string{"--claims-ask"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rcStart(t, &rcFake{reply: rcSupported}, nil, tc.remote[0], tc.remote[1:]...)
			t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir()) // never the real Claude Code settings
			code, out, errs := initRun(t, append([]string{"init", "--claude"}, tc.flags...)...)
			if code != 0 {
				t.Fatalf("init: %d %s", code, errs)
			}
			_, again, _ := initRun(t, "init", "--claude") // a later plain init keeps the choice, and says the same
			for which, o := range map[string]string{"init": out, "a later plain init": again} {
				if strings.Contains(o, still) != tc.want {
					t.Errorf("%s: says %q: %v, want %v:\n%s", which, still, !tc.want, tc.want, o)
				}
				if tc.want && (!strings.Contains(o, "a turn that made a document, ") || !strings.Contains(o, "onedroid claims remote off")) {
					t.Errorf("%s does not name the kinds and the command that stops it:\n%s", which, o)
				}
			}
		})
	}
}

// The sentence names the kinds the witness checks, each with its article.
func TestStillAskedNamesTheKinds(t *testing.T) {
	for want, only := range map[string][]string{
		"a turn that made a release, a pull request, a deploy or a document, ": nil,
		"a turn that made a release or a document, ":                           {"--only", "release,document"},
	} {
		rcStart(t, &rcFake{reply: rcSupported}, nil, "releases", only...)
		if _, out, _ := initRun(t, "claims", "ask", "off"); !strings.Contains(out, "Still asked: "+want) {
			t.Errorf("want %q in %q", want, out)
		}
	}
}

// Every line of the help for `claims ask` fits like its neighbours: it wraps.
func TestClaimsAskHelpWraps(t *testing.T) {
	_, _, help := call()
	i, j := strings.Index(help, "onedroid claims ask [on|off]"), strings.Index(help, "onedroid claims submit")
	if i < 0 || j < i {
		t.Fatal("no claims ask in the help")
	}
	for _, l := range strings.Split(help[i:j], "\n") {
		if len(l) > 125 {
			t.Errorf("%d characters: %s", len(l), l)
		}
	}
}
