// SPDX-License-Identifier: Apache-2.0

package ui

import (
	"os"
	"strings"
	"testing"

	"github.com/OneDro1d/onedroid-indie/internal/recorder"
	"github.com/OneDro1d/onedroid-indie/internal/verdict"
)

// The sessions page reads a saved verdict again when the file changes (a new Stop replaces it), and
// says when it is gone or unreadable.
func TestVerdictCellFollowsTheFile(t *testing.T) {
	s := newStore(t)
	session(t, s)
	sv := server(t, s)
	sv.roots = func() []string { return nil }
	save := func(cs ...verdict.Claim) {
		t.Helper()
		if err := recorder.SaveVerdict(s, verdict.Verdict{SessionID: sid, Claims: cs}); err != nil {
			t.Fatal(err)
		}
	}
	cell := func() string {
		text, n := sv.verdictSummary(sid)
		return text + "|" + string(rune('0'+n))
	}
	save(verdict.Claim{Text: "a", Status: verdict.Supported})
	if got := cell(); got != "1 prose claim(s), 0 contradicted|0" {
		t.Fatalf("first: %q", got)
	}
	if got := cell(); got != "1 prose claim(s), 0 contradicted|0" {
		t.Fatalf("again: %q", got)
	}
	save(verdict.Claim{Text: "a", Status: verdict.Supported}, verdict.Claim{Text: "b", Status: verdict.Contradicted})
	if got := cell(); got != "2 prose claim(s), 1 contradicted|1" {
		t.Fatalf("after a new Stop: %q", got)
	}
	if body := get(t, sv, "/"); !strings.Contains(body, "2 prose claim(s), 1 contradicted") {
		t.Errorf("the page does not show the new verdict")
	}
	if err := os.WriteFile(recorder.VerdictFile(s, sid), []byte("{broken"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := cell(); got != "unreadable|0" {
		t.Fatalf("broken: %q", got)
	}
	os.Remove(recorder.VerdictFile(s, sid))
	if got := cell(); got != "none saved|0" {
		t.Fatalf("removed: %q", got)
	}
}
