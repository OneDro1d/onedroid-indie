// SPDX-License-Identifier: Apache-2.0

package recorder

// Cases held back from PR #17's independent checks and run only by the author, now kept as regression
// tests: a same-size rewrite, alerts across sessions, status lines per occurrence, own-key labels.

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/OneDro1d/onedroid-indie/record"
)

// A file rewritten in place to the same size (same inode, new bytes) is read again.
func TestHoldout17_SameSizeRewrite(t *testing.T) {
	s := store(t)
	dir := s.sessions()
	os.MkdirAll(dir, 0o700)
	p := filepath.Join(dir, "hhhh.jsonl")
	a := entryLine(t, "hhhh", 1, record.KindPrompt, "prompt: AAAA")
	b := entryLine(t, "hhhh", 1, record.KindPrompt, "prompt: BBBB")
	if len(a) != len(b) {
		t.Fatal("test setup: lines differ in length")
	}
	os.WriteFile(p, a, 0o600)
	var c SessionCache
	cacheMatches(t, &c, s, "first")
	time.Sleep(20 * time.Millisecond) // a new mtime
	f, _ := os.OpenFile(p, os.O_WRONLY, 0)
	f.WriteAt(b, 0)
	f.Close()
	cacheMatches(t, &c, s, "same size rewritten")
	got, _ := c.Sessions(s)
	if len(got) != 1 || got[0].LastPrompt != "BBBB" {
		t.Fatalf("got %+v", got)
	}
}

// The same text in two sessions is two alerts; closing one leaves the other open.
func TestHoldout17_OtherSessionStaysOpen(t *testing.T) {
	s := store(t)
	prompt(t, s, "", "id "+fakeKey)
	prompt(t, s, "99999999-2222-3333-4444-555555555555", "id "+fakeKey)
	gs := mustGroups(t, s)
	if len(gs) != 2 {
		t.Fatalf("groups %+v", gs)
	}
	if _, err := SetAlertStatus(s, gs[0].AlertID, "false_positive", time.Now()); err != nil {
		t.Fatal(err)
	}
	gs = mustGroups(t, s)
	if gs[0].Status != "false_positive" || gs[1].Status != "open" {
		t.Fatalf("after fp: %+v", gs)
	}
}

// A status change writes one line per occurrence and never edits the earlier lines.
func TestHoldout17_OneStatusLinePerOccurrence(t *testing.T) {
	s := store(t)
	for i := 0; i < 4; i++ {
		prompt(t, s, "", "id "+fakeKey)
	}
	before, _ := os.ReadFile(alertsPath(s))
	gs := mustGroups(t, s)
	if _, err := SetAlertStatus(s, gs[0].IDs[3], "acknowledged", time.Now()); err != nil {
		t.Fatal(err)
	}
	after, _ := os.ReadFile(alertsPath(s))
	if !bytes.HasPrefix(after, before) {
		t.Fatal("earlier lines edited")
	}
	added := strings.Count(string(after[len(before):]), "\n")
	if added != 4 || strings.Count(string(after[len(before):]), `"changed_at"`) != 4 {
		t.Fatalf("%d status lines added, want 4", added)
	}
}

// Two own keys with the same hidden excerpt are two alerts: the label is part of what an alert is.
func TestHoldout17_OwnKeyLabelsSplit(t *testing.T) {
	as := []Alert{
		{AlertID: "x1", SessionID: "s", RuleID: OwnKeyRule, FingerprintName: "work", ExcerptRedacted: "use [REDACTED:own-key]", Status: "open"},
		{AlertID: "x2", SessionID: "s", RuleID: OwnKeyRule, FingerprintName: "home", ExcerptRedacted: "use [REDACTED:own-key]", Status: "open"},
	}
	if gs := GroupAlerts(as); len(gs) != 2 {
		t.Fatalf("groups %+v", gs)
	}
}
