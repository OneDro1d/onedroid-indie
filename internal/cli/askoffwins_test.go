// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"os"
	"strings"
	"testing"

	"github.com/OneDro1d/onedroid-indie/internal/recorder"
)

// The ask turned off by the person (`claims ask off`, `init --no-claims-ask`) means what it says at every turn end, also
// one that made a release, a pull request, a deploy or a document (B12's ask), unless the claim witness will check that
// turn: then the person agreed to it, and it needs claims. A home that never chose is asked, as B12 says.

func askOff(t *testing.T) {
	t.Helper()
	if code, out, errs := initRun(t, "claims", "ask", "off"); code != 0 || !strings.Contains(out, "Claims ask: off") {
		t.Fatalf("claims ask off: %d %s %s", code, out, errs)
	}
	c := recorder.LoadConfig(recorder.Store{Dir: recorder.Home()})
	if c.ClaimsAsk || !c.ClaimsAskSet {
		t.Fatalf("setup: the off is not a recorded choice: %+v", c)
	}
}

// rcMust runs a claims remote command that has to work.
func rcMust(t *testing.T, args ...string) {
	t.Helper()
	if code, out, errs := rcRun(t, "", args...); code != 0 {
		t.Fatalf("claims remote %v: %d %s %s", args, code, out, errs)
	}
}

func rcDropKey(t *testing.T) {
	t.Helper()
	if err := os.Remove(remoteKeyPath(recorder.Store{Dir: recorder.Home()})); err != nil {
		t.Fatal(err)
	}
}

func TestAskOffIsNotAskedAtAWitnessedKindOfTurn(t *testing.T) {
	for _, tc := range []struct {
		name  string
		setup func(t *testing.T) (dir, tp string)
		make  func(t *testing.T, dir, tp string)
		asked bool
	}{
		{"never chosen, no consent, document: asked", func(t *testing.T) (string, string) {
			dir, tp, _ := rcStart(t, &rcFake{reply: rcSupported}, nil, "")
			return dir, tp
		}, b14Doc, true},
		{"off, no consent, document: not asked", func(t *testing.T) (string, string) {
			dir, tp, _ := rcStart(t, &rcFake{reply: rcSupported}, nil, "")
			askOff(t)
			return dir, tp
		}, b14Doc, false},
		{"off, no consent, release: not asked", func(t *testing.T) (string, string) {
			dir, tp, _ := rcStart(t, &rcFake{reply: rcSupported}, nil, "")
			askOff(t)
			return dir, tp
		}, wtRelease, false},
		{"off, witness turned off again, release: not asked", func(t *testing.T) (string, string) {
			dir, tp := b14Start(t, &rcFake{reply: rcSupported})
			askOff(t)
			return dir, tp
		}, wtRelease, false},
		{"off, consent for these turns, release: asked", func(t *testing.T) (string, string) {
			dir, tp, _ := rcStart(t, &rcFake{reply: rcSupported}, nil, "releases")
			askOff(t)
			return dir, tp
		}, wtRelease, true},
		{"off, consent for every turn, document: asked", func(t *testing.T) (string, string) {
			dir, tp, _ := rcStart(t, &rcFake{reply: rcSupported}, nil, "show")
			askOff(t)
			return dir, tp
		}, b14Doc, true},
		{"off, consent for this session, document: asked", func(t *testing.T) (string, string) {
			dir, tp := b14Start(t, &rcFake{reply: rcSupported})
			askOff(t)
			rcMust(t, "releases", "--only", "document", "--session", b14Session, "--yes")
			return dir, tp
		}, b14Doc, true},
		{"off, consent for this session's documents, release: not asked", func(t *testing.T) (string, string) {
			dir, tp := b14Start(t, &rcFake{reply: rcSupported})
			askOff(t)
			rcMust(t, "releases", "--only", "document", "--session", b14Session, "--yes")
			return dir, tp
		}, wtRelease, false},
		{"off, consent for another session, document: not asked", func(t *testing.T) (string, string) {
			dir, tp := b14Start(t, &rcFake{reply: rcSupported})
			askOff(t)
			rcMust(t, "releases", "--session", b14Other, "--yes")
			return dir, tp
		}, b14Doc, false},
		{"off, home's consent, off for this session, document: not asked", func(t *testing.T) (string, string) {
			dir, tp, _ := rcStart(t, &rcFake{reply: rcSupported}, nil, "releases")
			askOff(t)
			rcMust(t, "off", "--session", b14Session)
			return dir, tp
		}, b14Doc, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir, tp := tc.setup(t)
			tc.make(t, dir, tp)
			a := wtStop(t, dir, tp, nil)
			if got := a["decision"] == "block"; got != tc.asked {
				t.Fatalf("asked %v, want %v: %v", got, tc.asked, a)
			}
		})
	}
}

// A consent whose key is gone sends nothing, so an off ask stays off.
func TestAskOffIsNotAskedWhenTheWitnessKeyIsGone(t *testing.T) {
	dir, tp, _ := rcStart(t, &rcFake{reply: rcSupported}, nil, "releases")
	askOff(t)
	rcDropKey(t)
	b14Doc(t, dir, tp)
	if a := wtStop(t, dir, tp, nil); a["decision"] != "" {
		t.Fatalf("no key, nothing is witnessed, the ask is off: %v", a)
	}
}

// A block the agent hands over anyway is still kept and checked with the ask off.
func TestAskOffStillChecksAHandedOverBlock(t *testing.T) {
	dir, tp, _ := rcStart(t, &rcFake{reply: rcSupported}, nil, "")
	askOff(t)
	b14Doc(t, dir, tp)
	a := wtStop(t, dir, tp, map[string]any{"last_assistant_message": block(rcRow1)})
	if a["decision"] != "" || !strings.Contains(a["systemMessage"], "🟢 C-001") {
		t.Fatalf("the block must be checked: %v", a)
	}
}
