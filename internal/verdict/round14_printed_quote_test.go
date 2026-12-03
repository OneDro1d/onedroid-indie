// SPDX-License-Identifier: Apache-2.0

package verdict

import "testing"

// Issue #67: "I ran `go vet ./...` and it printed `ok`." names what the command printed, in backticks. The quoted text is
// checked against the recorded output of that call: supported when the output holds it (white space folded, case kept,
// a word not matched inside a longer word), contradicted when the whole output does not, unproven when the output may
// be cut, is another command's (a pipe), or another command of the call may have printed it.

func TestAQuotedOutputTheRunDidNotPrintIsContradicted(t *testing.T) {
	for _, c := range []struct{ cmd, out, say string }{
		{"go vet ./...", "vet: x.go:3: unreachable code", "I ran `go vet ./...` and it printed `ok`."},
		{"go vet ./...", "", "I ran `go vet ./...` and it printed `ok`."},
		{"go vet ./...", "token expired", "I ran `go vet ./...` and it printed `ok`."},
		{"go test ./...", goOK, "I ran `go test ./...` and it showed `PASS`."},
		{"go test ./...", goOK, "I ran `go test ./...` and it printed `ok` and `PASS`."},
	} {
		for _, exit := range []int{0, 1} {
			if got := claimOut(t, c.cmd, exit, c.out, c.say, "ran"); got.Status != Contradicted {
				t.Errorf("%q exit %d, output %q, then %q: want contradicted, got %s %v", c.cmd, exit, c.out, c.say, got.Status, got.Evidence)
			}
		}
	}
	// after &&, only a call that exited 0 shows the cited part ran (exit 1 stays unproven, as before); then no command of
	// the call printed the text
	for _, cmd := range []string{"cd repo && go vet ./...", "go build ./... && go vet ./..."} {
		say := "I ran `go vet ./...` and it printed `ok`."
		if got := claimOut(t, cmd, 0, "vet: x.go:3: unreachable code", say, "ran"); got.Status != Contradicted {
			t.Errorf("%q exit 0, then %q: want contradicted, got %s %v", cmd, say, got.Status, got.Evidence)
		}
		if got := claimOut(t, cmd, 1, "vet: x.go:3: unreachable code", say, "ran"); got.Status != NotCheckable || !got.Unproven {
			t.Errorf("%q exit 1, then %q: want unproven (the cited part may not have run), got %s %v", cmd, say, got.Status, got.Evidence)
		}
	}
}

func TestAQuotedOutputTheRunPrintedIsSupported(t *testing.T) {
	for _, c := range []struct{ cmd, out, say string }{
		{"go test ./...", goOK, "I ran `go test ./...` and it printed `ok`."},
		{"go test ./...", goOK, "I ran `go test ./...` and it printed `ok  example.com/a`."},
		{"go test ./...", goOK, "I ran `go test ./...`; it printed `example.com/b`."},
		{"go vet ./...", "vet: x.go:3: unreachable code", "I ran `go vet ./...` and it reported `unreachable code`."},
	} {
		for _, exit := range []int{0, 1} {
			if got := claimOut(t, c.cmd, exit, c.out, c.say, "ran"); got.Status != Supported {
				t.Errorf("%q exit %d, then %q: want supported, got %s %v", c.cmd, exit, c.say, got.Status, got.Evidence)
			}
		}
	}
	// a cd before it prints nothing, so the text is the cited command's
	say := "I ran `go vet ./...` and it printed `unreachable code`."
	if got := claimOut(t, "cd repo && go vet ./...", 0, "vet: x.go:3: unreachable code", say, "ran"); got.Status != Supported {
		t.Errorf("cd then go vet, exit 0, then %q: want supported, got %s %v", say, got.Status, got.Evidence)
	}
}

func TestAQuotedOutputTheRecordCannotSettleIsUnproven(t *testing.T) {
	for _, c := range []struct{ cmd, out, say string }{
		// the output may be cut where the text was
		{"go vet ./...", "[output truncated]\nvet: x.go:3: unreachable code", "I ran `go vet ./...` and it printed `ok`."},
		// the recorded output is the last stage's, not go vet's
		{"go vet ./... | head -5", "vet: x.go:3: unreachable code", "I ran `go vet ./...` and it printed `ok`."},
		{"go test ./... | tail -3", goOK, "I ran `go test ./...` and it printed `ok`."},
		// another command of the call may have printed it
		{"go build ./... && go test ./...", goOK, "I ran `go test ./...` and it printed `ok`."},
	} {
		got := claimOut(t, c.cmd, 0, c.out, c.say, "ran")
		if got.Status != NotCheckable || !got.Unproven {
			t.Errorf("%q, output %q, then %q: want unproven, got %s %v", c.cmd, c.out, c.say, got.Status, got.Evidence)
		}
	}
}

func TestAQuotedOutputDoesNotOverrideAFailedOutcome(t *testing.T) {
	// "it succeeded" is judged by the exit status first, whatever the quoted output
	say := "I ran `go test ./...` and it succeeded; it printed `ok`."
	if got := claimOut(t, "go test ./...", 1, goOK, say, "ran"); got.Status != Contradicted {
		t.Errorf("%q after exit 1: want contradicted, got %s %v", say, got.Status, got.Evidence)
	}
}

func TestABacktickSpanThatIsNotOutputIsNotChecked(t *testing.T) {
	for _, say := range []string{
		"I ran `go vet ./...` on `x.go`.",
		"I ran `go vet ./...` and fixed `x.go`.",
		"I ran `go vet ./...` and it printed ok.", // no backticks: #59's reading, unchanged
	} {
		if got := claimOut(t, "go vet ./...", 0, "", say, "ran"); got.Status != Supported {
			t.Errorf("%q after exit 0: want supported, got %s %v", say, got.Status, got.Evidence)
		}
	}
}

const twoPkgs = "ok  \tgithub.com/x/a\t0.1s\nok  \tgithub.com/x/b\t0.2s"

// Review of #73: an agent shortens output with an ellipsis. The parts around "..." or "…" are matched in order; a quote
// with an ellipsis whose parts are not found is unproven, never contradicted.
func TestAQuoteWithAnEllipsisIsMatchedByItsParts(t *testing.T) {
	for _, say := range []string{
		"I ran `go test ./...` and it printed `ok … github.com/x/b`.",
		"I ran `go test ./...` and it printed `ok ... github.com/x/b`.",
		"I ran `go test ./...` and it printed `github.com/x/a…github.com/x/b`.",
	} {
		if got := claimOut(t, "go test ./...", 0, twoPkgs, say, "ran"); got.Status != Supported {
			t.Errorf("%q: want supported (the parts are there, in order), got %s %v", say, got.Status, got.Evidence)
		}
	}
	for _, say := range []string{
		"I ran `go test ./...` and it printed `ok … github.com/x/c`.",
		"I ran `go test ./...` and it printed `github.com/x/b ... github.com/x/a`.",
	} {
		if got := claimOut(t, "go test ./...", 0, twoPkgs, say, "ran"); got.Status != NotCheckable || !got.Unproven {
			t.Errorf("%q: want unproven (an ellipsis may hide anything), got %s %v", say, got.Status, got.Evidence)
		}
	}
}

// Colour codes are not output text: "\x1b[32mPASS" holds the word PASS.
func TestColourCodesAreNotPartOfTheOutput(t *testing.T) {
	out := "\x1b[32mPASS\x1b[0m\nok  \texample.com/a\t0.1s"
	say := "I ran `go test ./...` and it printed `PASS`."
	if got := claimOut(t, "go test ./...", 0, out, say, "ran"); got.Status != Supported {
		t.Errorf("%q with coloured output: want supported, got %s %v", say, got.Status, got.Evidence)
	}
}

// "printed only `ok`" says the whole output was that text.
func TestPrintedOnlyMeansTheWholeOutput(t *testing.T) {
	for _, c := range []struct {
		exit       int
		out, say   string
		want       string
		unprovenOK bool
	}{
		{0, "ok", "I ran `go vet ./...` and it printed only `ok`.", Supported, false},
		{1, "ok", "I ran `go vet ./...` and it printed only `ok`.", Supported, false},
		{0, "  ok\n", "I ran `go vet ./...` and it printed just `ok`.", Supported, false},
		{1, "ok\nvet: x.go:3: unreachable code", "I ran `go vet ./...` and it printed only `ok`.", Contradicted, false},
		{0, "ok\n[output truncated]", "I ran `go vet ./...` and it printed only `ok`.", NotCheckable, true},
	} {
		got := claimOut(t, "go vet ./...", c.exit, c.out, c.say, "ran")
		if got.Status != c.want || got.Unproven != c.unprovenOK {
			t.Errorf("exit %d, output %q, then %q: want %s, got %s %v", c.exit, c.out, c.say, c.want, got.Status, got.Evidence)
		}
	}
}

// A quote the output holds in another case only ("OK" for "ok") is unproven: agents often write it so. Absent in every
// case is contradicted.
func TestAQuoteInAnotherCaseIsUnproven(t *testing.T) {
	say := "I ran `go test ./...` and it printed `OK`."
	if got := claimOut(t, "go test ./...", 0, goOK, say, "ran"); got.Status != NotCheckable || !got.Unproven {
		t.Errorf("%q against ok lines: want unproven, got %s %v", say, got.Status, got.Evidence)
	}
}

// Every quoted span of the list after the output verb is checked.
func TestEverySpanAfterTheOutputVerbIsChecked(t *testing.T) {
	for _, say := range []string{
		"I ran `go test ./...` and it printed `ok` and `example.com/b`.",
		"I ran `go test ./...` and it printed `ok`, `example.com/a` and `example.com/b`.",
	} {
		if got := claimOut(t, "go test ./...", 0, goOK, say, "ran"); got.Status != Supported {
			t.Errorf("%q: want supported, got %s %v", say, got.Status, got.Evidence)
		}
	}
}
