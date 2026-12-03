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
		{"go test ./...", goOK, "I ran `go test ./...` and it printed `OK`."},
		{"go test ./...", goOK, "I ran `go test ./...` and it showed `PASS`."},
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
