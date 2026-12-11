// SPDX-License-Identifier: Apache-2.0

//go:build !windows

package cli

import (
	"reflect"
	"strings"
	"testing"

	"github.com/OneDro1d/onedroid-indie/internal/claimcheck"
	"github.com/OneDro1d/onedroid-indie/internal/recorder"
)

// The pinned spans this side counts are the plugin's (lister.pinned_questions): a question ending ("…") or (“…”), then
// optional spaces and "?"; each span once, two that differ only in whitespace being one; a blank or mid-line quote no pin.
func TestAuditPinnedSpansCountsThePluginsPins(t *testing.T) {
	got := auditPinnedSpans([]string{
		`What does it say ("We test every build.")?`,
		`No pin here?`,
		`Spaces ( "x" )?`,
		`Twice ("A")?`,
		`Again ("A")`,
		`Mid ("not at the end") of it?`,
		`Curly (“We test every”)?`,
		`Spaced (“We  test   every”) ?`,
		`Blank ("   ")?`,
		`Backticks ("run ` + "`x --y`" + `.") ?`,
	})
	want := []string{"We test every build.", "A", "We test every", "run `x --y`."}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("pins %q, want %q", got, want)
	}
	if n := len(auditPinnedSpans(nil)); n != 0 {
		t.Fatalf("no questions: %d pins", n)
	}
}

// A no-break space before the "?" is not a pin end, on this side as in the plugin (lister._PIN is re.ASCII, RE2's \s is
// ASCII): both count 0 pins for it and 1 for a plain space (talos, PR #162 B3). Only the last bracketed quote pins.
func TestAuditPinnedSpansAgreesWithThePluginOnNoBreakSpaceAndTheLastQuote(t *testing.T) {
	if got := auditPinnedSpans([]string{"Q (\"We test every build.\") ?"}); len(got) != 0 {
		t.Fatalf("no-break space: pins %q, want none", got)
	}
	if got := auditPinnedSpans([]string{`Q ("We test every build.") ?`}); !reflect.DeepEqual(got, []string{"We test every build."}) {
		t.Fatalf("plain space: pins %q", got)
	}
	got := auditPinnedSpans([]string{`Q ("A") and ("B")?`})
	if !reflect.DeepEqual(got, []string{"B"}) {
		t.Fatalf("two quotes: pins %q, want [B]", got)
	}
}

// --max 1 with 3 pins: the plugin checks all 3 (rank.select keeps every pin whatever --max says), so the least cost
// shown before the run is for 3 claims, and the text says the pins are always checked (talos, PR #162 R1).
func TestAuditCostCountsEveryPinWhenPinsPassMax(t *testing.T) {
	e := acStart(t, "3 12", "claude", 0)
	cfg := recorder.LoadConfig(e.store)
	auditReadPrices = func(recorder.Store, recorder.Config) (claimcheck.Prices, bool) {
		return claimcheck.Prices{Judge: 12, JudgeKnown: true}, true
	}
	pins := len(auditPinnedSpans([]string{`A ("one")?`, `B (“two”)?`, `C ("three")?`, `D, no pin?`}))
	if pins != 3 {
		t.Fatalf("pins %d, want 3", pins)
	}
	got := auditMaxCostOf(e.store, cfg, 1, auditDefaultCredits, []string{"file"}, true, pins)
	if got.total != 3*13 || got.most != 3*13 {
		t.Fatalf("total %d most %d, want %d for 3 claims", got.total, got.most, 3*13)
	}
	for _, want := range []string{"3 claim(s) x", "Your 3 pinned spans are always checked, whatever --max says (1), so 3 claims are checked"} {
		if !strings.Contains(got.text, want) {
			t.Fatalf("text lacks %q:\n%s", want, got.text)
		}
	}
	// fewer pins than --max: --max is priced, and the text names the pins
	less := auditMaxCostOf(e.store, cfg, 5, auditDefaultCredits, []string{"file"}, true, 3)
	if less.total != 5*13 || !strings.Contains(less.text, "your 3 pinned spans first") {
		t.Fatalf("pins under max: total %d text %q", less.total, less.text)
	}
	// no pins: the text and the price are as before
	none := auditMaxCostOf(e.store, cfg, 5, auditDefaultCredits, []string{"file"}, true, 0)
	if none.total != 5*13 || strings.Contains(none.text, "pinned") {
		t.Fatalf("no pins: total %d text %q", none.total, none.text)
	}
}
