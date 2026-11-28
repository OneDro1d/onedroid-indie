// SPDX-License-Identifier: Apache-2.0

package recorder

import (
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/OneDro1d/onedroid-indie/record"
)

// bigTranscript writes a transcript several times larger than usageReadCap, so each Stop hook reads
// only a slice of it.
func bigTranscript(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	tp := filepath.Join(dir, hbSession+".jsonl")
	var lines []string
	for i := 0; i < 120; i++ {
		lines = append(lines, uLine("m"+strconv.Itoa(i), "claude-opus-5-5", dir, 10, 20, 0, 0))
	}
	appendLines(t, tp, lines...)
	return tp
}

func usageGaps(es []record.Entry) []string {
	var out []string
	for _, g := range gapsOf(es) {
		if strings.Contains(g, "usage") {
			out = append(out, g)
		}
	}
	return out
}

// A Stop hook that only reads part of the transcript (its cap) says so once per session, however many
// capped Stops follow, and says the count was deferred, not lost.
func TestStopCapRecordsOneDeferredGapPerSession(t *testing.T) {
	old := usageReadCap
	usageReadCap = 4096
	defer func() { usageReadCap = old }()
	s := store(t)
	tp := bigTranscript(t)
	for i := 0; i < 4; i++ {
		fire(t, s, "Stop", map[string]any{"transcript_path": tp})
	}
	gs := usageGaps(entries(t, s, hbSession))
	if len(gs) != 1 {
		t.Fatalf("want exactly one usage gap for four capped Stops, got %d: %q", len(gs), gs)
	}
	if !strings.Contains(gs[0], "deferred") {
		t.Errorf("the gap must say the count was deferred: %q", gs[0])
	}
}

// When SessionEnd later counts the usage in full, the session is not reported incomplete because of
// the Stop deferral: not by the session list, the bundle's record count, nor doctor.
func TestFullCountAtSessionEndClearsTheDeferral(t *testing.T) {
	old := usageReadCap
	usageReadCap = 4096
	s := store(t)
	tp := bigTranscript(t)
	fire(t, s, "SessionStart", map[string]any{"source": "startup"})
	fire(t, s, "Stop", map[string]any{"transcript_path": tp})
	fire(t, s, "Stop", map[string]any{"transcript_path": tp})
	if ss, _ := Find(s, hbSession); ss.Gaps == 0 {
		t.Fatalf("while the count is only deferred the session must still say so")
	}
	usageReadCap = 64 << 20
	defer func() { usageReadCap = old }()
	fire(t, s, "SessionEnd", map[string]any{"reason": "exit", "transcript_path": tp})
	if got := len(usageRows(t, s)); got != 120 {
		t.Fatalf("SessionEnd counted %d of 120 messages", got)
	}
	ss, err := Find(s, hbSession)
	if err != nil {
		t.Fatal(err)
	}
	if ss.Gaps != 0 {
		t.Errorf("Session.Gaps = %d after the usage was counted in full: %q", ss.Gaps, gapsOf(entries(t, s, hbSession)))
	}
	es := entries(t, s, hbSession)
	_, gaps, err := RecordUpTo(ss, es[len(es)-1].Sequence)
	if err != nil || gaps != 0 {
		t.Errorf("RecordUpTo gaps = %d, err %v", gaps, err)
	}
	for _, f := range Inspect(s, "", "", time.Now()).Findings {
		if f.Session == hbSession && strings.Contains(f.Text, "gap(s)") {
			t.Errorf("doctor still reports the session's gaps: %s", f.Text)
		}
	}
}

// A usage count that fails at SessionEnd stays a gap.
func TestUsageFailureAtSessionEndStaysAGap(t *testing.T) {
	old := usageReadCap
	usageReadCap = 4096
	defer func() { usageReadCap = old }()
	s := store(t)
	tp := bigTranscript(t)
	fire(t, s, "Stop", map[string]any{"transcript_path": tp})
	fire(t, s, "SessionEnd", map[string]any{"reason": "exit", "transcript_path": tp}) // still capped
	if ss, _ := Find(s, hbSession); ss.Gaps == 0 {
		t.Fatalf("a session whose usage was not counted in full must stay incomplete: %q", gapsOf(entries(t, s, hbSession)))
	}
}
