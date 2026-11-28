// SPDX-License-Identifier: Apache-2.0

package recorder

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/OneDro1d/onedroid-indie/record"
)

func capUsage(t *testing.T, n int64) {
	t.Helper()
	old := usageReadCap
	usageReadCap = n
	t.Cleanup(func() { usageReadCap = old })
}

func closings(es []record.Entry) int {
	n := 0
	for _, e := range es {
		if e.Kind == record.KindCollectionGap && strings.HasPrefix(e.Summary, usageResolved) {
			n++
		}
	}
	return n
}

func deferrals(es []record.Entry) int {
	n := 0
	for _, e := range es {
		if e.Kind == record.KindCollectionGap && strings.HasPrefix(e.Summary, usageDeferredPrefix) {
			n++
		}
	}
	return n
}

// b1: the transcript is cut shorter than the saved offset after capped Stops. The messages past the cut were never
// counted, the restart at 0 must not count the first ones twice, and the session must stay a gap.
func TestTruncatedTranscriptAtSessionEndIsNotClosed(t *testing.T) {
	capUsage(t, 4096)
	s := store(t)
	tp := bigTranscript(t)
	fire(t, s, "Stop", map[string]any{"transcript_path": tp})
	fire(t, s, "Stop", map[string]any{"transcript_path": tp})
	before := len(usageRows(t, s))
	if err := os.Truncate(tp, 3000); err != nil {
		t.Fatal(err)
	}
	usageReadCap = 64 << 20
	fire(t, s, "SessionEnd", map[string]any{"reason": "exit", "transcript_path": tp})
	es := entries(t, s, hbSession)
	if closings(es) != 0 {
		t.Errorf("the deferral was closed over a truncated transcript: %q", gapsOf(es))
	}
	if ss, _ := Find(s, hbSession); ss.Gaps == 0 {
		t.Errorf("a truncated transcript must stay a gap: %q", gapsOf(es))
	}
	seen := map[string]int{}
	for _, u := range usageRows(t, s) {
		seen[u.MessageID]++
		if seen[u.MessageID] > 1 {
			t.Errorf("message %s counted twice (%d rows before the cut, %d after)", u.MessageID, before, len(usageRows(t, s)))
		}
	}
}

// b2b: the usage rows were deleted after a capped Stop; the transcript is read to the end at SessionEnd but the rows
// do not cover it.
func TestMissingUsageRowsAtSessionEndAreNotClosed(t *testing.T) {
	capUsage(t, 4096)
	s := store(t)
	tp := bigTranscript(t)
	fire(t, s, "Stop", map[string]any{"transcript_path": tp})
	if err := os.Remove(filepath.Join(UsageDir(s), fileKey(hbSession)+".jsonl")); err != nil {
		t.Fatal(err)
	}
	usageReadCap = 64 << 20
	fire(t, s, "SessionEnd", map[string]any{"reason": "exit", "transcript_path": tp})
	es := entries(t, s, hbSession)
	if closings(es) != 0 {
		t.Errorf("closed although the rows do not cover the transcript: %q", gapsOf(es))
	}
	if ss, _ := Find(s, hbSession); ss.Gaps == 0 {
		t.Errorf("rows missing must stay a gap: %q", gapsOf(es))
	}
	found := false
	for _, g := range usageGaps(es) {
		if strings.Contains(g, "no usage row") {
			found = true
		}
	}
	if !found {
		t.Errorf("an ordinary gap must say what is missing: %q", usageGaps(es))
	}
}

// Resume hole: a closed deferral must not suppress a new one.
func TestClosedDeferralDoesNotSuppressANewOne(t *testing.T) {
	capUsage(t, 4096)
	s := store(t)
	tp := bigTranscript(t)
	fire(t, s, "Stop", map[string]any{"transcript_path": tp})
	usageReadCap = 64 << 20
	fire(t, s, "SessionEnd", map[string]any{"reason": "exit", "transcript_path": tp})
	if ss, _ := Find(s, hbSession); ss.Gaps != 0 {
		t.Fatalf("the honest case must close: %q", gapsOf(entries(t, s, hbSession)))
	}
	var lines []string
	for i := 0; i < 120; i++ {
		lines = append(lines, uLine("r"+strconv.Itoa(i), "claude-opus-5-5", t.TempDir(), 10, 20, 0, 0))
	}
	appendLines(t, tp, lines...)
	usageReadCap = 4096
	fire(t, s, "Stop", map[string]any{"transcript_path": tp})
	es := entries(t, s, hbSession)
	if deferrals(es) != 2 {
		t.Errorf("a new capped Stop after a closed deferral must record a new one, got %d: %q", deferrals(es), gapsOf(es))
	}
	if ss, _ := Find(s, hbSession); ss.Gaps != 1 {
		t.Errorf("Gaps = %d, want 1 (the new deferral): %q", ss.Gaps, gapsOf(es))
	}
}

func gapEntry(summary string) record.Entry {
	return record.Entry{Kind: record.KindCollectionGap, Summary: summary}
}

func tallyOf(es ...record.Entry) int {
	var g gapTally
	for _, e := range es {
		g.add(e)
	}
	return g.n()
}

// gapTally keeps every ordinary gap; only a deferral followed by a closing that covers it is cancelled.
func TestGapTallyClosesOnlyWhatItCovers(t *testing.T) {
	def := func(readTo int) record.Entry {
		return gapEntry(usageDeferredText + " [read_to=" + strconv.Itoa(readTo) + " size=900]")
	}
	closing := func(covers int) record.Entry {
		return gapEntry(usageResolved + " [covers=" + strconv.Itoa(covers) + " msgs=3]")
	}
	other := gapEntry("usage not counted at Stop: x")
	cases := []struct {
		name string
		es   []record.Entry
		want int
	}{
		{"closing with nothing to close", []record.Entry{closing(900)}, 0},
		{"closing before the deferral", []record.Entry{closing(900), def(500)}, 1},
		{"closing covers the deferral", []record.Entry{def(500), closing(900)}, 0},
		{"closing smaller than the read", []record.Entry{def(500), closing(100)}, 1},
		{"closing without its numbers", []record.Entry{def(500), gapEntry(usageResolved)}, 1},
		{"ordinary gaps stay", []record.Entry{other, def(500), other, closing(900), other}, 3},
		{"closing does not reach a later deferral", []record.Entry{def(500), closing(900), def(950)}, 1},
	}
	for _, c := range cases {
		if got := tallyOf(c.es...); got != c.want {
			t.Errorf("%s: %d gaps, want %d", c.name, got, c.want)
		}
	}
}
