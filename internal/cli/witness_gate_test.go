// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"os"
	"strings"
	"testing"
)

func readFileT(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// The gate on PR #102 (B2): matching must never make a claim more supported than the record shows. A command that
// cannot have run (after `||`, after exit, in a heredoc body, in a comment) is not a match; one that ran only on a
// condition (after `&&`), or narrower than claimed (extra arguments), is shown with the caveat.

const (
	noteAnd   = "ran only if what came before succeeded"
	noteOr    = "only if what came before failed"
	noteExtra = "ran with extra arguments: "
)

func TestMatchCommandGateTable(t *testing.T) {
	cases := []struct {
		ran, claimed string
		found        bool
		note         string // a substring of the notes (found) or of the reason (not found); "" = plain
	}{
		// cannot have run, or the claim is not what ran
		{"true || go test ./...", "go test ./...", false, noteOr},
		{"false || go test ./...", "go test ./...", false, noteOr},
		{"true || bash -c 'go test ./...'", "go test ./...", false, noteOr},
		{"exit 1; go test ./...", "go test ./...", false, "exit"},
		{"exit 1 && go test ./...", "go test ./...", false, "exit"},
		{"return 1; go test ./...", "go test ./...", false, "exit"},
		{"cat > f <<EOF\nline1; go test ./...\nEOF", "go test ./...", false, ""},
		{"cat > f <<EOF\nline1 && go test ./...\nEOF", "go test ./...", false, ""},
		{"cat > f <<'EOF'\nline1; go test ./...\nEOF", "go test ./...", false, ""},
		{"cat > f <<-EOF\nline1; go test ./...\nEOF", "go test ./...", false, ""},
		{"cat > f << EOF\nline1; go test ./...\nEOF", "go test ./...", false, ""},
		{"echo a # && go test ./...", "go test ./...", false, ""},
		{"echo a #; go test ./...", "go test ./...", false, ""},
		{"echo a # note\ngo test ./...", "go test ./...", false, ""}, // folded: the record cannot show the line break
		// ran on a condition: matched, with the note
		{"true && go test ./...", "go test ./...", true, noteAnd},
		{"false && go test ./...", "go test ./...", false, "never ran"},
		{"cd /a/b && go test ./...", "go test ./...", true, noteAnd},
		{"bash -c 'true && go test ./...'", "go test ./...", true, noteAnd},
		{"true && bash -c 'go test ./...'", "go test ./...", true, noteAnd},
		// narrower than claimed
		{"go test ./... -run X", "go test ./...", true, noteExtra + "-run X"},
		{"go test ./... ./internal/foo", "go test ./...", true, noteExtra + "./internal/foo"},
		{"go test ./... -run X | tee out", "go test ./...", true, noteExtra + "-run X"},
		// the correct matches stay plain
		{"go test ./... | tee out", "go test ./...", true, ""},
		{"bash -c 'go test ./...'", "go test ./...", true, ""},
		{"CGO_ENABLED=0 go test ./...", "go test ./...", true, ""},
		{"go test ./... 2>&1", "go test ./...", true, ""},
		{"go test ./... > out.txt 2>&1 && echo ok", "go test ./...", true, ""},
		{"go test ./... && go vet ./...", "go test ./...", true, ""},
		{"go test ./... || echo failed", "go test ./...", true, ""},
		{"cat > f <<EOF\nline1\nEOF\ngo test ./...", "go test ./...", true, "folded"}, // round 3: a folded heredoc cannot show where it ends
		{"echo a; go test ./...", "go test ./...", true, ""},
		{"(cd sub; go test ./...)", "go test ./...", true, "not proven"}, // a subshell: a note (round 2)
	}
	for _, c := range cases {
		m := matchCommandDetail("Bash: "+foldCommand(c.ran), c.claimed, false)
		if m.Found != c.found {
			t.Errorf("ran %q, claimed %q: found %v, want %v (%+v)", c.ran, c.claimed, m.Found, c.found, m)
			continue
		}
		got := strings.Join(m.Notes, "; ")
		if !c.found {
			got = m.Skipped
		}
		switch {
		case c.note == "" && c.found && got != "":
			t.Errorf("ran %q: want a plain match, got notes %q", c.ran, got)
		case c.note != "" && !strings.Contains(got, c.note):
			t.Errorf("ran %q: want %q in %q", c.ran, c.note, got)
		}
	}
}

// With the record showing the call's exit status 0, a part after only `&&` ran: a plain match.
func TestMatchCommandAfterAndIsPlainWhenTheCallSucceeded(t *testing.T) {
	for _, ran := range []string{"true && go test ./...", "cd /a/b && go test ./...", "cd /a && go build ./... && go test ./... && go vet ./...",
		"cd /a && go test ./... | tee out", "cd /a && go test ./... 2>&1 | tail -20"} { // round 3 (C): a pipe does not end an && list
		m := matchCommandDetail("Bash: "+ran, "go test ./...", true)
		if !m.Found || len(m.Notes) != 0 {
			t.Errorf("%q with exit 0: %+v", ran, m)
		}
	}
	// exit 0 of the whole line does not show that a part ran when the line has `;` or `||`: the note stays
	for _, ran := range []string{"true && go test ./... ; echo done", "true && go test ./... || echo done"} {
		m := matchCommandDetail("Bash: "+ran, "go test ./...", true)
		if !m.Found || !strings.Contains(strings.Join(m.Notes, ";"), noteAnd) {
			t.Errorf("%q with exit 0: want the note, got %+v", ran, m)
		}
	}
	// extra arguments stay a caveat whatever the exit status
	if m := matchCommandDetail("Bash: go test ./... -run X", "go test ./...", true); !strings.Contains(strings.Join(m.Notes, ";"), noteExtra) {
		t.Errorf("%+v", m)
	}
}

func TestWitnessShowsTheCaveatsOfAConditionalMatch(t *testing.T) {
	chainSetup(t,
		[]string{"true && go test ./...", "true || go test ./...", "go test ./... -run X", "exit 1; go test ./..."},
		[]string{"go test ./...", "go test ./...", "go test ./...", "go test ./..."}, false)
	// every claim cites the same command: show the sections of the first one only, so run one claim per call
	_, out, _ := witnessRun(t, "", "--dir", t.TempDir())
	sec := claimSection(out, "C-001")
	for _, want := range []string{"record #1", noteAnd, "record #3", noteExtra + "-run X"} {
		if !strings.Contains(sec, want) {
			t.Errorf("no %q in:\n%s", want, sec)
		}
	}
	if strings.Contains(sec, "record #2:") || strings.Contains(sec, "record #4:") {
		t.Errorf("a call that cannot have run is shown as a match:\n%s", sec)
	}
}

func TestWitnessSaysWhyAnOrPartIsNotAMatch(t *testing.T) {
	chainSetup(t, []string{"false || go test ./..."}, []string{"go test ./..."}, false)
	_, out, _ := witnessRun(t, "", "--dir", t.TempDir())
	sec := claimSection(out, "C-001")
	if !strings.Contains(sec, "no tool call in this session's record names it") || !strings.Contains(sec, noteOr) || !strings.Contains(sec, "#1") {
		t.Errorf("%s", sec)
	}
}

// A part after && is plain when the record shows the call succeeded (a PostToolUse, not a PostToolUseFailure).
func TestWitnessDropsTheAndNoteWhenTheRecordShowsSuccess(t *testing.T) {
	chainSetup(t, []string{"cd /a && go test ./..."}, []string{"go test ./..."}, false)
	_, out, _ := witnessRun(t, "", "--dir", t.TempDir())
	if sec := claimSection(out, "C-001"); !strings.Contains(sec, noteAnd) {
		t.Fatalf("no note without a result:\n%s", sec)
	}
	cliHook(t, "PostToolUse", map[string]any{"tool_name": "Bash", "tool_use_id": "toolu_1", "tool_input": map[string]any{"command": "cd /a && go test ./..."}})
	_, out, _ = witnessRun(t, "", "--dir", t.TempDir())
	if sec := claimSection(out, "C-001"); strings.Contains(sec, noteAnd) || !strings.Contains(sec, "record #1") {
		t.Fatalf("the note stayed after a recorded success:\n%s", sec)
	}
}

// The code comment said the witness is never shown calls that merely name the command; the legacy test pointer shows
// them (namesCommand), so the comment must say what each pointer does.
func TestMatchingCommentIsHonest(t *testing.T) {
	b := readFileT(t, "witness_match.go")
	if strings.Contains(b, "never calls that merely name it") {
		t.Error("the comment claims the witness is never shown calls that merely name the command")
	}
}
