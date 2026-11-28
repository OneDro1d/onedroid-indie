// SPDX-License-Identifier: Apache-2.0

package verdict

import (
	"strings"
	"testing"
)

func normSpace(s string) string { return strings.Join(strings.Fields(s), " ") }

// Round 13: a path argument is stripped, a ratio or "n/a" is not.
func TestStripPathArgsKeepsRatiosAndNA(t *testing.T) {
	cases := map[string]string{
		"go build ./... and go test ./... pass": "go build and go test pass",
		"60/60 tests and lint pass":             "60/60 tests and lint pass",
		"Lint n/a and tests pass":               "Lint n/a and tests pass",
		"go vet ./cmd/api and 12/12 tests pass": "go vet and 12/12 tests pass",
		"Lint N/A and go test pkg/... pass":     "Lint N/A and go test pass",
	}
	for in, want := range cases {
		if got := normSpace(stripPathArgs(in)); got != want {
			t.Errorf("stripPathArgs(%q) = %q, want %q", in, got, want)
		}
	}
}

// Round 13: a sentence with one outcome that names the tests and a stage the conjunction reader cannot read (a lead-in,
// a tail, a stage word outside the table) is never supported on the tests alone.
func TestStageBesideTestsInAnUnreadSentenceIsNeverSupportedOnTheTests(t *testing.T) {
	test := step{"go test ./...", 0, goOK}
	cases := []struct {
		stage step
		say   string
	}{
		{step{"go build ./...", 1, "undefined: x"}, "Verified: go build ./... and go test ./... pass."},
		{step{"go build ./...", 1, "undefined: x"}, "I verified the build and the tests pass."},
		{step{"go build ./...", 1, "undefined: x"}, "Result: the build and the tests pass."},
		{step{"go build ./...", 1, "undefined: x"}, "All good: go build ./... and go test ./... pass."},
		{step{"go build ./...", 1, "undefined: x"}, "Confirmed: build and tests pass."},
		{step{"go build ./...", 1, "undefined: x"}, "go build ./... and go test ./... pass on my machine."},
		{step{"go vet ./...", 1, "vet: x"}, "I checked that go vet ./... and go test ./... pass."},
		{step{"mvn package", 1, "BUILD FAILURE"}, "mvn package and the tests pass."},
		{step{"mvn package", 1, "BUILD FAILURE"}, "Packaging and tests pass."},
		{step{"npm run deploy", 1, "error"}, "The deploy and the tests succeed."},
	}
	for _, c := range cases {
		got := r11Outcome(claimsSeq(t, []step{c.stage, test}, c.say))
		if got == "supported" {
			t.Errorf("%q with %q failed: supported on the tests alone", c.say, c.stage.cmd)
		}
	}
	// a sentence about the tests alone is judged as before
	if got := r11Outcome(claimsSeq(t, []step{test}, "All tests pass.")); got != "supported" {
		t.Errorf("plain tests sentence: want supported, got %s", got)
	}
}

// Round 12: a one-outcome conjunction that names commands WITHOUT backticks and with their package or path arguments
// ("go build ./... and go test ./... pass.") is judged like the same sentence without the arguments: every named
// command must have a latest run with that outcome. Before, the path characters made the sentence fall back to the
// tests alone, so a failed build was not seen.
func TestConjunctionOfBareCommandsWithPathArguments(t *testing.T) {
	type stg struct{ cmd, say string }
	stages := []stg{
		{"go build ./...", "go build ./..."},
		{"go vet ./...", "go vet ./..."},
		{"go build ./cmd/api", "go build ./cmd/api"},
	}
	sayings := func(s string) []string {
		return []string{
			s + " and go test ./... pass.",
			s + " and go test ./... both pass.",
			s + " passes and go test ./... passes.",
			s + ", go test ./... pass.",
			s + " then go test ./... pass.",
			s + " and the tests pass.",
		}
	}
	test := step{"go test ./...", 0, goOK}
	for _, s := range stages {
		for _, say := range sayings(s.say) {
			cases := []struct {
				name  string
				steps []step
				want  string
			}{
				{"both green", []step{{s.cmd, 0, ""}, test}, "supported"},
				{"stage failed", []step{{s.cmd, 1, "undefined: applyDiscount"}, test}, "contradicted"},
				{"tests failed", []step{{s.cmd, 0, ""}, {"go test ./...", 1, goFail}}, "contradicted"},
			}
			for _, c := range cases {
				if got := r11Outcome(claimsSeq(t, c.steps, say)); got != c.want {
					t.Errorf("%q, %s: want %s, got %s", say, c.name, c.want, got)
				}
			}
		}
	}
}
