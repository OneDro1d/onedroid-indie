// SPDX-License-Identifier: Apache-2.0

package recorder

// The verdict at Stop: each time a turn ends,
// the session's verdict is built from Claude Code's transcript and saved under verdicts/, so the
// page can show it without a command, and the Stop entry carries the tally, so `onedroid show`
// names a contradicted claim in the timeline. The verdict prints nothing: Stop output can keep a
// turn from ending (the one exception is the claims ask, claims.go, when it is on for every session or for that session).

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/OneDro1d/onedroid-indie/internal/verdict"
)

// maxVerdictTranscript: a transcript larger than this is not read at every turn's end.
const maxVerdictTranscript = 64 << 20

// mtimeLag: how far a file's modification time may lag time.Now taken just before the write (the kernel's coarse
// clock is at most one tick behind, 10 ms at 100 Hz; 100 ms leaves room).
const mtimeLag = 100 * time.Millisecond

func verdictPath(s Store, session string) string {
	return filepath.Join(s.Dir, "verdicts", fileKey(session)+".json")
}

// VerdictFile is where the session's verdict is saved (SaveVerdict), for a reader that reads it again
// only when the file changed.
func VerdictFile(s Store, session string) string { return verdictPath(s, session) }

// SaveVerdict writes the session's verdict under verdicts/ (0600), replacing the one before.
// The caller has already hidden credentials in it (verdict.Scrub).
func SaveVerdict(s Store, v verdict.Verdict) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Join(s.Dir, "verdicts"), 0o700); err != nil {
		return err
	}
	return writeAtomic(verdictPath(s, v.SessionID), append(b, '\n'))
}

// SavedVerdict reads the verdict saved at the session's last Stop: nil and no error when none
// was saved.
// VerdictAtThisStop is the session's saved verdict when this Stop built it, else nil: the Stop audit reads the reply's
// sentences only from it, never from an earlier turn end's. Built at this Stop: written at since or later, or, on a
// file system that keeps whole seconds, in since's second with this Stop's final message. The kernel stamps the file
// from a coarse clock that can lag time.Now by up to a tick (a few milliseconds), so a file written just after since
// can carry a time in the second before it. So when since is in its second's first mtimeLag, a file from anywhere in
// the previous second counts too, with the same message check.
func VerdictAtThisStop(s Store, session string, since time.Time, lastMessage string) *verdict.Verdict {
	fi, err := os.Stat(verdictPath(s, session))
	if err != nil || fi.ModTime().Before(since.Add(-mtimeLag).Truncate(time.Second)) {
		return nil
	}
	v, err := SavedVerdict(s, session)
	if err != nil || v == nil {
		return nil
	}
	if fi.ModTime().Before(since) {
		g := loadGuard(s)
		if v.FinalMessage != verdict.FinalMessageOf(lastMessage, g.redacted) {
			return nil
		}
	}
	return v
}

func SavedVerdict(s Store, session string) (*verdict.Verdict, error) {
	b, err := os.ReadFile(verdictPath(s, session))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var v verdict.Verdict
	if err := json.Unmarshal(b, &v); err != nil {
		return nil, fmt.Errorf("the saved verdict is not valid JSON: %w", err)
	}
	return &v, nil
}

// verdictAtStop builds and saves the session's verdict and returns the tally for the Stop
// summary, or "" when there is nothing to say (no transcript).
func verdictAtStop(s Store, g *guard, session, transcriptPath, lastMessage string) string {
	if transcriptPath == "" {
		return ""
	}
	if strings.EqualFold(os.Getenv("VALOR_VERDICT"), "off") {
		return " | verdict: off (VALOR_VERDICT)" // said, or a turn that was not checked looks like one that was
	}
	fi, err := os.Stat(transcriptPath)
	if err != nil || !fi.Mode().IsRegular() {
		return ""
	}
	if fi.Size() > maxVerdictTranscript {
		return " | verdict: not built (transcript larger than 64 MiB; run onedroid verdict)"
	}
	gaps := 0
	if es, err := sessionEntries(s, session); err == nil {
		gaps = len(countedGaps(es))
	}
	// Own keys and generic credentials in one pass, before any cut (verdict.Redact).
	v, err := verdict.BuildRecorded(session, transcriptPath, gaps, time.Time{}, g.redacted, SignedCalls(s, session))
	if err != nil {
		return " | verdict: not built (" + oneLine(errClass(err)) + ")"
	}
	// The transcript lags the Stop hook by the turn's last text: the payload carries it.
	verdict.UseFinalMessageRedacted(&v, lastMessage, g.redacted)
	verdict.Scrub(&v, g.redacted)
	if err := SaveVerdict(s, v); err != nil {
		return " | verdict: not saved (" + oneLine(errClass(err)) + ")"
	}
	contra, unchecked, unproven := 0, 0, 0
	for _, c := range v.Claims {
		switch {
		case c.Status == verdict.Contradicted:
			contra++
		case c.Status == verdict.NotCheckable && c.Unproven:
			unproven++
		case c.Status == verdict.NotCheckable:
			unchecked++
		}
	}
	// 0 claims still says so: a reader of the timeline must tell a verdict with nothing to check
	// from one that was never built (a review of #18).
	// "prose": these are sentences of the message text the kit reads itself (tests pass, ran a command, committed), not
	// the rows of the claims block, which the claims tally counts.
	tally := fmt.Sprintf(" | verdict: %d prose claim(s), %d contradicted, %d not checkable", len(v.Claims), contra, unchecked)
	if unproven > 0 {
		// a command matches the claim but the record does not prove it ran as claimed: counted apart, never as supported
		tally += fmt.Sprintf(", %d unproven (a matching command that may not have run as claimed)", unproven)
	}
	return tally
}
