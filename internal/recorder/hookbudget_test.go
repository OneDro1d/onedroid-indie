// SPDX-License-Identifier: Apache-2.0

package recorder

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/OneDro1d/onedroid-indie/record"
)

// within runs f and fails the test when it has not returned after d: a hook that reads a device or a
// pipe must end, whatever it is pointed at.
func within(t *testing.T, d time.Duration, what string, f func()) {
	t.Helper()
	done := make(chan struct{})
	go func() { defer close(done); f() }()
	select {
	case <-done:
	case <-time.After(d):
		t.Fatalf("%s did not return within %v", what, d)
	}
}

// The Stop hook never reads a device: /dev/zero has no end, and a transcript_path pointed at it ran
// the hook for over 30 seconds.
func TestUsageRefusesADeviceAsTranscript(t *testing.T) {
	if _, err := os.Stat("/dev/zero"); err != nil {
		t.Skip("no /dev/zero")
	}
	s := store(t)
	var err error
	within(t, 500*time.Millisecond, "spoolUsage on /dev/zero", func() {
		_, err = spoolUsage(s, hbSession, "/dev/zero", false, time.Now())
	})
	if err == nil || !strings.Contains(err.Error(), "regular file") {
		t.Fatalf("want a refusal naming regular files, got %v", err)
	}
}

// The same through the hook: the turn ends at once and the record says the usage was not counted.
func TestStopHookWithDeviceTranscriptEndsAndSaysSo(t *testing.T) {
	if _, err := os.Stat("/dev/zero"); err != nil {
		t.Skip("no /dev/zero")
	}
	s := store(t)
	start := time.Now()
	within(t, 3*time.Second, "the Stop hook on /dev/zero", func() {
		fire(t, s, "Stop", map[string]any{"transcript_path": "/dev/zero"})
	})
	if d := time.Since(start); d > 2*time.Second {
		t.Errorf("the hook took %v", d)
	}
	gap := false
	for _, e := range entries(t, s, hbSession) {
		if e.Kind == record.KindCollectionGap && strings.Contains(e.Summary, "usage not counted") {
			gap = true
		}
	}
	if !gap {
		t.Error("no collection_gap says the usage was not counted")
	}
}

// A big transcript is read in bounded slices from the last offset: one hook reads at most
// usageReadCap bytes, says it was cut, and the next hook goes on from there, so nothing is lost
// and no single hook runs long.
func TestUsageReadIsCappedAndResumes(t *testing.T) {
	old := usageReadCap
	usageReadCap = 4096
	defer func() { usageReadCap = old }()
	s := store(t)
	dir := t.TempDir()
	tp := filepath.Join(dir, hbSession+".jsonl")
	const n = 120
	var lines []string
	for i := 0; i < n; i++ {
		lines = append(lines, uLine("m"+strconv.Itoa(i), "claude-opus-5-5", dir, 10, 20, 0, 0))
	}
	appendLines(t, tp, lines...)
	if size := sizeOf(t, tp); size < 3*usageReadCap {
		t.Fatalf("the test file is only %d bytes", size)
	}
	_, err := spoolUsage(s, hbSession, tp, false, time.Now())
	if err == nil || !strings.Contains(err.Error(), "cut") {
		t.Fatalf("the first read of a file over the cap must say it was cut, got %v", err)
	}
	first := len(usageRows(t, s))
	if first == 0 || first >= n-1 {
		t.Fatalf("the first read counted %d of %d messages", first, n)
	}
	for i := 0; i < 100; i++ {
		if _, err := spoolUsage(s, hbSession, tp, false, time.Now()); err == nil {
			break
		}
	}
	if _, err := spoolUsage(s, hbSession, tp, true, time.Now()); err != nil {
		t.Fatalf("final read: %v", err)
	}
	if got := len(usageRows(t, s)); got != n {
		t.Fatalf("%d of %d messages counted after the reads resumed", got, n)
	}
}

func sizeOf(t *testing.T, p string) int64 {
	t.Helper()
	fi, err := os.Stat(p)
	if err != nil {
		t.Fatal(err)
	}
	return fi.Size()
}
