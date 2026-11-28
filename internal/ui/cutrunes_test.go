// SPDX-License-Identifier: Apache-2.0

package ui

import (
	"runtime"
	"strings"
	"testing"
)

// Cutting a long text keeps only what it returns: it does not convert the whole text to runes, a
// slice four times the text's size (the #18 round 3 check, nit N2).
func TestCutRunesDoesNotCopyTheWholeText(t *testing.T) {
	long := strings.Repeat("x", 3<<20)
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	out := cutRunes(long, PanicTextMax)
	runtime.ReadMemStats(&after)
	if out != long[:PanicTextMax]+"…" {
		t.Fatalf("cut to %d bytes", len(out))
	}
	if got := after.TotalAlloc - before.TotalAlloc; got > 1<<20 {
		t.Fatalf("cutting a 3 MiB text allocated %d bytes", got)
	}
}
