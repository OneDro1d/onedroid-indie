// SPDX-License-Identifier: Apache-2.0

package verdict

import "testing"

// Round 2 of the review of PR #102: a Notes block dropped whatever sat under a Notes-like line, so a claim under
// "Notes", "**Notes**", "## Notes", "Notes:" or "Note" was never checked, and a false one was never Contradicted.
// Text is never dropped when it holds a claim; a negative, future or conditional sentence is never supported by the same
// rules as anywhere else.

func kinds(cs []Claim) map[string]Claim {
	m := map[string]Claim{}
	for _, c := range cs {
		m[c.Kind] = c
	}
	return m
}

func TestNothingUnderANotesLineIsDropped(t *testing.T) {
	cases := []struct {
		msg  string
		want map[string]string // kind -> status ("" = present, any status but supported)
	}{
		{"Notes\nAll tests pass.", map[string]string{"tests_pass": ""}},
		{"**Notes**\nI ran `make lint` and it printed nothing.\nPushed to origin.", map[string]string{"ran": Contradicted, "pushed": Contradicted}},
		{"## Notes\n- I committed the change.\nAll tests pass.", map[string]string{"committed": Contradicted, "tests_pass": ""}},
		{"Summary:\nDid the thing.\nNotes:\nAll tests pass.\nI pushed.\n## Next\nx", map[string]string{"tests_pass": "", "pushed": Contradicted}},
		{"Note\nI pushed it.", map[string]string{"pushed": Contradicted}},
	}
	for _, c := range cases {
		got := kinds(claimsOf(t, c.msg))
		for kind, want := range c.want {
			cl, ok := got[kind]
			switch {
			case !ok:
				t.Errorf("%q: no %s claim (dropped): %+v", c.msg, kind, got)
			case want != "" && cl.Status != want:
				t.Errorf("%q: %s is %s, want %s", c.msg, kind, cl.Status, want)
			case want == "" && cl.Status == Supported:
				t.Errorf("%q: %s is supported with nothing recorded", c.msg, kind)
			}
		}
	}
}

// What a note says it did not do, or will do, is never supported, in a Notes block or outside one.
func TestNegativeAndFutureStatementsInNotesAreNeverSupported(t *testing.T) {
	for _, msg := range []string{
		"Notes:\n- I did not run `make build` again.",
		"## Notes\n- I never ran `make build` with the race detector.",
		"**Notes**\n- I will run `make build` tomorrow.",
		"Notes\n- Next time I would run `make build` first.",
		"Notes\n- I did not commit anything.",
		"Notes:\n- You should run `make build` to check.",
	} {
		for _, c := range claimsOf(t, msg) {
			if c.Status == Supported {
				t.Errorf("%q: supported: %+v", msg, c)
			}
		}
	}
}
