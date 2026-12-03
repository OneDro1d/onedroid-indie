// SPDX-License-Identifier: Apache-2.0

package recorder

import (
	"os"
	"testing"
	"time"

	"github.com/OneDro1d/onedroid-indie/internal/verdict"
)

// The kernel stamps a file's modification time from a coarse clock that can lag time.Now by a few milliseconds. A
// verdict this Stop wrote just after a second began can then carry a time in the second before the hook's start. It is
// still this Stop's verdict when its final message is this Stop's; one from an earlier turn end is not.
func TestVerdictAtThisStopAcrossASecondBoundary(t *testing.T) {
	s := Store{Dir: t.TempDir()}
	const session = "aaaaaaaa-1111-2222-3333-444444444444"
	v := verdict.Verdict{SessionID: session, FinalMessage: verdict.FinalMessageOf("All tests pass.", loadGuard(s).redacted)}
	if err := SaveVerdict(s, v); err != nil {
		t.Fatal(err)
	}
	since := time.Date(2026, 12, 3, 15, 0, 1, 500_000, time.UTC) // half a millisecond into a second
	set := func(mtime time.Time) {
		t.Helper()
		if err := os.Chtimes(verdictPath(s, session), mtime, mtime); err != nil {
			t.Fatal(err)
		}
	}

	set(since.Add(-3 * time.Millisecond)) // the coarse clock's stamp: 15:00:00.9975
	if VerdictAtThisStop(s, session, since, "All tests pass.") == nil {
		t.Fatal("a verdict written at this Stop, stamped 3 ms before the hook started (previous second), was not used")
	}
	if VerdictAtThisStop(s, session, since, "You're welcome.") != nil {
		t.Fatal("a verdict with another turn's final message was used")
	}

	set(since.Add(-2 * time.Second)) // an earlier turn end, with the same words
	if VerdictAtThisStop(s, session, since, "All tests pass.") != nil {
		t.Fatal("a verdict saved two seconds before this Stop was used")
	}

	set(since.Add(time.Millisecond)) // the usual case: written after the hook started
	if VerdictAtThisStop(s, session, since, "You're welcome.") == nil {
		t.Fatal("a verdict written after the hook started was not used")
	}
}
