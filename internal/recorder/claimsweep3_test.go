// SPDX-License-Identifier: Apache-2.0

package recorder

import (
	"testing"
	"time"
)

// N2: a turn ended by SessionEnd with no Stop (a person quitting mid-turn, or /clear) kept its received rows, raw, for up
// to a day; the docs say nothing of the claims calls is kept once the turn ends.
func TestSessionEndDropsReceivedRows(t *testing.T) {
	s := Store{Dir: t.TempDir()}
	answer(t, s, "SessionStart", map[string]any{"source": "startup"})
	answer(t, s, "UserPromptSubmit", map[string]any{"prompt": "do it"})
	keepPending(s, sess, `{"claim":"x"}`, "", "toolu_b")
	if r := ReceiveSubmitted(s, sess, `{"claim":"x"}`, "", time.Minute); !r.OK {
		t.Fatalf("setup: not received: %+v", r)
	}
	answer(t, s, "SessionEnd", map[string]any{"reason": "prompt_input_exit"})
	if exists(submittedPath(s, sess)) {
		t.Errorf("received rows kept after the SessionEnd")
	}
}

// N9: another session's start sweeps a silent session's leftovers whatever its source (a resume or a /clear too).
func TestEverySessionStartSweeps(t *testing.T) {
	for _, source := range []string{"resume", "clear", "compact"} {
		t.Run(source, func(t *testing.T) {
			s := Store{Dir: t.TempDir()}
			l := makeLeftovers(t, s, "killed-1", time.Now().Add(-2*time.Hour))
			answer(t, s, "SessionStart", map[string]any{"source": source})
			if exists(l.pending) {
				t.Errorf("a SessionStart with source %q did not sweep a silent session's pending call", source)
			}
		})
	}
}
