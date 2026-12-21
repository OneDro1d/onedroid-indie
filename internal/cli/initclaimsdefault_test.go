// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"strings"
	"testing"

	"github.com/OneDro1d/onedroid-indie/internal/recorder"
)

// B3 flipped by B12: the claims ask is on by default after `init --claude`; a choice made before is kept.
func TestInitClaudeTurnsTheClaimsAskOnByDefault(t *testing.T) {
	home, _ := gateEnv(t)
	s := recorder.Store{Dir: home}
	code, out, errs := initRun(t, "init", "--claude")
	if code != 0 || !strings.Contains(out, "Claims ask: on, for every session") {
		t.Fatalf("init: %d %s\n%s", code, errs, out)
	}
	if !recorder.LoadConfig(s).ClaimsAsk {
		t.Fatal("a home that never chose must get the ask on")
	}
	// a plain init again keeps it
	if initRun(t, "init", "--claude"); !recorder.LoadConfig(s).ClaimsAsk {
		t.Fatal("a later plain init turned the ask off")
	}
}

func TestInitNoClaimsAskAndClaimsAskOffStayOff(t *testing.T) {
	for name, off := range map[string][]string{"init --no-claims-ask": {"init", "--claude", "--no-claims-ask"}, "claims ask off": {"claims", "ask", "off"}} {
		home, _ := gateEnv(t)
		s := recorder.Store{Dir: home}
		if code, _, errs := initRun(t, "init", "--claude"); code != 0 {
			t.Fatalf("%s: init %s", name, errs)
		}
		if code, _, errs := initRun(t, off...); code != 0 {
			t.Fatalf("%s: %d %s", name, code, errs)
		}
		if recorder.LoadConfig(s).ClaimsAsk {
			t.Fatalf("%s left the ask on", name)
		}
		code, out, _ := initRun(t, "init", "--claude")
		if code != 0 || recorder.LoadConfig(s).ClaimsAsk || !strings.Contains(out, "Claims ask: kept as you set it") {
			t.Fatalf("%s: a later plain init changed the choice: ask=%v\n%s", name, recorder.LoadConfig(s).ClaimsAsk, out)
		}
		if _, out, _ := initRun(t, "claims", "ask"); !strings.Contains(out, "Claims ask: off") {
			t.Errorf("%s: status %q", name, out)
		}
	}
}
