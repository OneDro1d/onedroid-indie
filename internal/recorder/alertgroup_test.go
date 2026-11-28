// SPDX-License-Identifier: Apache-2.0

package recorder

import (
	"strings"
	"testing"
	"time"
)

// prompt sends a prompt in session sid (answer's default session when sid is "").
func prompt(t *testing.T, s Store, sid, text string) {
	t.Helper()
	p := map[string]any{"prompt": text}
	if sid != "" {
		p["session_id"] = sid
	}
	answer(t, s, "UserPromptSubmit", p)
}

func mustGroups(t *testing.T, s Store) []AlertGroup {
	t.Helper()
	gs, err := AlertGroups(s)
	if err != nil {
		t.Fatal(err)
	}
	return gs
}

// The same credential in the same text, seen again in the same session, is one alert with a count
// and its latest event; every occurrence stays in alerts.jsonl.
func TestRepeatedExcerptIsOneAlert(t *testing.T) {
	s := store(t)
	for i := 0; i < 3; i++ {
		prompt(t, s, "", "id "+fakeKey)
	}
	if as := mustAlerts(t, s); len(as) != 3 {
		t.Fatalf("every occurrence is kept: %d alerts", len(as))
	}
	gs := mustGroups(t, s)
	if len(gs) != 1 || gs[0].Count != 3 || len(gs[0].IDs) != 3 || gs[0].Status != "open" {
		t.Fatalf("groups %+v", gs)
	}
	if gs[0].Last.Sequence <= gs[0].Sequence || gs[0].Last.AlertID != gs[0].IDs[2] || gs[0].AlertID != gs[0].IDs[0] {
		t.Fatalf("first %d, last %d (%s), ids %v", gs[0].Sequence, gs[0].Last.Sequence, gs[0].Last.AlertID, gs[0].IDs)
	}
}

// Another session, another rule or other text around the match is another alert.
func TestDifferentSessionOrTextIsAnotherAlert(t *testing.T) {
	s := store(t)
	prompt(t, s, "", "id "+fakeKey)
	prompt(t, s, "22222222-2222-3333-4444-555555555555", "id "+fakeKey)
	prompt(t, s, "", "the key "+fakeKey+" again")
	gs := mustGroups(t, s)
	if len(gs) != 3 {
		t.Fatalf("want 3 groups, got %+v", gs)
	}
	for _, g := range gs {
		if g.Count != 1 {
			t.Fatalf("group %+v", g)
		}
	}
}

// A status set on any occurrence's id covers the whole group, as one new line per occurrence (a
// reader that does not group sees it on each), and the same text seen again after it keeps it.
func TestStatusCoversTheGroupAndLaterRepeats(t *testing.T) {
	s := store(t)
	prompt(t, s, "", "id "+fakeKey)
	prompt(t, s, "", "id "+fakeKey)
	prompt(t, s, "", "other "+fakeKey) // another group, which must stay open
	gs := mustGroups(t, s)
	if len(gs) != 2 {
		t.Fatalf("groups %+v", gs)
	}
	g, err := SetAlertStatus(s, gs[0].IDs[1][:12], "false_positive", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if g.Status != "false_positive" || g.Count != 2 {
		t.Fatalf("returned %+v", g)
	}
	for _, a := range mustAlerts(t, s) {
		want := "open"
		if a.AlertID == gs[0].IDs[0] || a.AlertID == gs[0].IDs[1] {
			want = "false_positive"
		}
		if a.Status != want {
			t.Fatalf("alert %s: status %q, want %q", a.AlertID, a.Status, want)
		}
	}
	prompt(t, s, "", "id "+fakeKey) // seen again after the fp
	gs = mustGroups(t, s)
	if gs[0].Count != 3 || gs[0].Status != "false_positive" || gs[1].Status != "open" {
		t.Fatalf("after a repeat: %+v", gs)
	}
	if _, err := SetAlertStatus(s, gs[0].AlertID, "open", time.Now().Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	if gs = mustGroups(t, s); gs[0].Status != "open" {
		t.Fatalf("reopened: %+v", gs[0])
	}
}

// An id prefix shared by occurrences of two groups is refused; one shared only within a group is not.
func TestStatusPrefixMustNameOneGroup(t *testing.T) {
	s := store(t)
	prompt(t, s, "", "id "+fakeKey)
	prompt(t, s, "", "other "+fakeKey)
	if _, err := SetAlertStatus(s, "", "acknowledged", time.Now()); err == nil {
		t.Fatal("an empty prefix was taken")
	}
	if _, err := SetAlertStatus(s, "zzzz", "acknowledged", time.Now()); err == nil || !strings.Contains(err.Error(), "no alert") {
		t.Fatalf("err %v", err)
	}
	if _, err := SetAlertStatus(s, "", "nonsense", time.Now()); err == nil {
		t.Fatal("an unknown status was taken")
	}
}

// In hash mode an alert keeps no excerpt, so nothing shows two are the same text: each stays its own.
func TestHashModeAlertsAreNotGrouped(t *testing.T) {
	s := store(t)
	var c Config
	if err := c.SetTextMode(ModeHash); err != nil {
		t.Fatal(err)
	}
	if err := SaveConfig(s, c); err != nil {
		t.Fatal(err)
	}
	prompt(t, s, "", "id "+fakeKey)
	prompt(t, s, "", "id "+fakeKey)
	gs := mustGroups(t, s)
	if len(gs) != 2 || gs[0].ExcerptRedacted != "" {
		t.Fatalf("groups %+v", gs)
	}
}

// A group is refused when any occurrence was: the own key refused in a prompt, then seen in a
// tool result that only alerts.
func TestGroupBlockedWhenAnyOccurrenceWas(t *testing.T) {
	as := []Alert{
		{AlertID: "a1", SessionID: "s", RuleID: "r", ExcerptRedacted: "x [REDACTED:r]", Status: "open", Sequence: 1},
		{AlertID: "a2", SessionID: "s", RuleID: "r", ExcerptRedacted: "x [REDACTED:r]", Status: "open", Sequence: 4, Blocked: true},
		{AlertID: "a3", SessionID: "s", RuleID: "r", ExcerptRedacted: "x [REDACTED:r]", Status: "open", Sequence: 9},
	}
	gs := GroupAlerts(as)
	if len(gs) != 1 || !gs[0].Blocked || gs[0].Count != 3 || gs[0].Last.Sequence != 9 {
		t.Fatalf("groups %+v", gs)
	}
}
