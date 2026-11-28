// SPDX-License-Identifier: Apache-2.0

//go:build unix

package recorder

import (
	"os"
	"testing"
	"time"
)

// The sixth check of #28, N2 (m6): with sessions/ a FIFO, the record's look failed and the sweep took the leftovers'
// own times, removing a live session's claims Write. The look now fails at once (no open of the FIFO) and the
// leftovers are kept.
func TestSweepKeepsLeftoversWhenSessionsIsAFIFO(t *testing.T) {
	now := time.Now()
	s := Store{Dir: t.TempDir()}
	l := makeLeftovers(t, s, "zz", now.Add(-2*time.Hour))
	if err := os.RemoveAll(s.sessions()); err != nil {
		t.Fatal(err)
	}
	mkfifo(t, s.sessions())
	done := make(chan struct{})
	go func() {
		sweepClaimsCalls(s, now, swapStarting)
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the sweep blocked on sessions/ as a FIFO")
	}
	for _, p := range []string{l.pending, l.submitted, l.content, l.written} {
		if !exists(p) {
			t.Errorf("%s was swept while the record could not be looked at", rel(s, p))
		}
	}
}
