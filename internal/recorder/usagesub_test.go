// SPDX-License-Identifier: Apache-2.0

package recorder

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// subSession writes a small main transcript and a sub-agent transcript several times larger than usageReadCap, and
// returns both paths.
func subSession(t *testing.T) (main, sub string) {
	t.Helper()
	dir := t.TempDir()
	main = filepath.Join(dir, hbSession+".jsonl")
	appendLines(t, main, uLine("main1", "claude-opus-5-5", dir, 10, 20, 0, 0), uLine("main2", "claude-opus-5-5", dir, 10, 20, 0, 0))
	sub = filepath.Join(dir, hbSession, "subagents", "agent-1.jsonl")
	var lines []string
	for i := 0; i < 120; i++ {
		lines = append(lines, uLine("sub"+strconv.Itoa(i), "claude-opus-5-5", dir, 10, 20, 0, 0))
	}
	appendLines(t, sub, lines...)
	return main, sub
}

// A sub-agent transcript that was part counted by a capped Stop and is then deleted leaves messages that were never
// counted: SessionEnd must not close the deferral, and must say which file.
func TestDeletedSubAgentTranscriptAtSessionEndIsNotClosed(t *testing.T) {
	capUsage(t, 4096)
	s := store(t)
	main, sub := subSession(t)
	fire(t, s, "Stop", map[string]any{"transcript_path": main})
	if deferrals(entries(t, s, hbSession)) != 1 {
		t.Fatalf("setup: want one deferral: %q", gapsOf(entries(t, s, hbSession)))
	}
	if err := os.Remove(sub); err != nil {
		t.Fatal(err)
	}
	usageReadCap = 64 << 20
	fire(t, s, "SessionEnd", map[string]any{"reason": "exit", "transcript_path": main})
	es := entries(t, s, hbSession)
	if closings(es) != 0 {
		t.Errorf("closed although a sub-agent transcript that was part counted is gone: %q", gapsOf(es))
	}
	if ss, _ := Find(s, hbSession); ss.Gaps == 0 {
		t.Errorf("a vanished sub-agent transcript must stay a gap: %q", gapsOf(es))
	}
	named := false
	for _, g := range usageGaps(es) {
		if strings.Contains(g, "agent-1.jsonl") && !strings.Contains(g, "deferred at Stop") {
			named = true
		}
	}
	if !named {
		t.Errorf("an ordinary gap must name the file: %q", usageGaps(es))
	}
}

// A sub-agent transcript cut shorter than its saved offset is the same: not proven.
func TestShrunkSubAgentTranscriptAtSessionEndIsNotClosed(t *testing.T) {
	capUsage(t, 4096)
	s := store(t)
	main, sub := subSession(t)
	fire(t, s, "Stop", map[string]any{"transcript_path": main})
	if err := os.Truncate(sub, 100); err != nil {
		t.Fatal(err)
	}
	usageReadCap = 64 << 20
	fire(t, s, "SessionEnd", map[string]any{"reason": "exit", "transcript_path": main})
	es := entries(t, s, hbSession)
	if closings(es) != 0 {
		t.Errorf("closed over a shrunk sub-agent transcript: %q", gapsOf(es))
	}
	if ss, _ := Find(s, hbSession); ss.Gaps == 0 {
		t.Errorf("must stay a gap: %q", gapsOf(es))
	}
}

// Honest: every sub-agent transcript is still there, so the deferral closes.
func TestIntactSubAgentTranscriptClosesAtSessionEnd(t *testing.T) {
	capUsage(t, 4096)
	s := store(t)
	main, _ := subSession(t)
	fire(t, s, "Stop", map[string]any{"transcript_path": main})
	usageReadCap = 64 << 20
	fire(t, s, "SessionEnd", map[string]any{"reason": "exit", "transcript_path": main})
	es := entries(t, s, hbSession)
	if closings(es) != 1 {
		t.Errorf("the honest case must close: %q", gapsOf(es))
	}
	if ss, _ := Find(s, hbSession); ss.Gaps != 0 {
		t.Errorf("Gaps = %d, want 0: %q", ss.Gaps, gapsOf(es))
	}
}

// A sub-agent transcript a Stop listed but did not reach before its time budget ran out sits in the saved state at
// offset 0. If it is deleted before SessionEnd, none of it was counted: the deferral must not close.
func TestUnreachedSubAgentTranscriptAtSessionEndIsNotClosed(t *testing.T) {
	old := usageBudget
	usageBudget = time.Nanosecond
	t.Cleanup(func() { usageBudget = old })
	s := store(t)
	main, sub := subSession(t)
	fire(t, s, "Stop", map[string]any{"transcript_path": main})
	usageBudget = old
	if deferrals(entries(t, s, hbSession)) != 1 {
		t.Fatalf("setup: want one deferral: %q", gapsOf(entries(t, s, hbSession)))
	}
	b, err := os.ReadFile(filepath.Join(UsageDir(s), fileKey(hbSession)) + ".state.json")
	if err != nil || !strings.Contains(string(b), "agent-1.jsonl") {
		t.Fatalf("setup: the saved state must list the sub-agent file: %v %s", err, b)
	}
	if err := os.Remove(sub); err != nil {
		t.Fatal(err)
	}
	fire(t, s, "SessionEnd", map[string]any{"reason": "exit", "transcript_path": main})
	es := entries(t, s, hbSession)
	if closings(es) != 0 {
		t.Errorf("closed although a listed sub-agent transcript that was never counted is gone: %q", gapsOf(es))
	}
	if ss, _ := Find(s, hbSession); ss.Gaps == 0 {
		t.Errorf("must stay a gap: %q", gapsOf(es))
	}
}

// The same unreached sub-agent transcript cut to nothing instead of deleted: the saved state holds the size the
// Stop saw, so a file now smaller than that was cut or replaced. The deferral must not close.
func TestUnreachedSubAgentTranscriptTruncatedAtSessionEndIsNotClosed(t *testing.T) {
	old := usageBudget
	usageBudget = time.Nanosecond
	t.Cleanup(func() { usageBudget = old })
	s := store(t)
	main, sub := subSession(t)
	fire(t, s, "Stop", map[string]any{"transcript_path": main})
	usageBudget = old
	if deferrals(entries(t, s, hbSession)) != 1 {
		t.Fatalf("setup: want one deferral: %q", gapsOf(entries(t, s, hbSession)))
	}
	if err := os.Truncate(sub, 0); err != nil {
		t.Fatal(err)
	}
	fire(t, s, "SessionEnd", map[string]any{"reason": "exit", "transcript_path": main})
	es := entries(t, s, hbSession)
	if closings(es) != 0 {
		t.Errorf("closed although a listed sub-agent transcript was cut before it was counted: %q", gapsOf(es))
	}
	if ss, _ := Find(s, hbSession); ss.Gaps == 0 {
		t.Errorf("must stay a gap: %q", gapsOf(es))
	}
}

// Honest: a sub-agent file no hook ever read (no saved offset) that is gone by SessionEnd cannot have been part
// counted, so it does not block the closing of a deferral on the main transcript.
func TestSubAgentNeverReadDoesNotBlockClosing(t *testing.T) {
	capUsage(t, 4096)
	s := store(t)
	tp := bigTranscript(t)
	fire(t, s, "Stop", map[string]any{"transcript_path": tp})
	sub := filepath.Join(strings.TrimSuffix(tp, ".jsonl"), "subagents", "agent-9.jsonl")
	appendLines(t, sub, uLine("late", "claude-opus-5-5", t.TempDir(), 10, 20, 0, 0))
	if err := os.Remove(sub); err != nil {
		t.Fatal(err)
	}
	usageReadCap = 64 << 20
	fire(t, s, "SessionEnd", map[string]any{"reason": "exit", "transcript_path": tp})
	es := entries(t, s, hbSession)
	if closings(es) != 1 {
		t.Errorf("a sub-agent file that never got an offset must not block: %q", gapsOf(es))
	}
}
