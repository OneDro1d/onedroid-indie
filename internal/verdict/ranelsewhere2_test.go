// SPDX-License-Identifier: Apache-2.0

package verdict

import "testing"

// The #94 rule, second round (a reviewer's probe of 14 sentences on #99): runs elsewhere it missed, and local wording it
// took for elsewhere.

func TestMoreRunsPlacedElsewhereAreUnprovenNotContradicted(t *testing.T) {
	for _, say := range []string{
		"Actions ran `go install ./cmd/onedroid` on three systems.",
		"The ci run ran `make build` and it worked.",
		"The macOS matrix entry ran `make build` and it worked.",
		"Run #812 ran `make build` and it worked.",
		"The claims session ran `make build` and it worked.",
		"The dark-factory session's run of `make build` worked.",
		"An earlier session ran `make build` and it worked.",
		"The previous session ran `make build` and it worked.",
		"I ran `make build` in another session.",
	} {
		cs := kindsOf(claimsSeq(t, nil, say), "ran")
		if len(cs) != 1 || !cs[0].Unproven {
			t.Errorf("%q with no such run in the record: want one ran claim, unproven, got %s", say, kindStatus(cs))
		}
	}
}

func TestLocalWordingIsNotTakenForARunElsewhere(t *testing.T) {
	for _, say := range []string{
		"I ran `make build` on my workspace.",
		"I ran `make build` on my machine and it worked.",
		"I ran `make build` on a clean machine.",
		"I ran `go test ./...` with the test runner.",
		"I ran `make build` in this session.",
		"I ran `make build` in this Claude Code session.",
		"I ran `make build` in my shell session and it worked.",
		"I ran `make build` twice in the session.",
		"I ran `make build` as the next actions.",
		// "session" as an app word, "Actions:" as a heading, a local rerun's number (second review of the rule)
		"I ran `make build` with the Clerk session cookie set.",
		"I ran `go test ./...` with a fresh user session.",
		"I ran `make build` with a new session id.",
		"Actions: I ran `make build` and it worked.",
		"I ran `make build` for run #2 of the fix.",
	} {
		cs := kindsOf(claimsSeq(t, nil, say), "ran")
		if len(cs) != 1 || cs[0].Status != Contradicted {
			t.Errorf("%q with no such run in the record: want ran contradicted, got %s", say, kindStatus(cs))
		}
	}
}
