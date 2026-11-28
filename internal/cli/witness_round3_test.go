// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"strings"
	"testing"
)

// Round 3 (I): the witness matches on the same command text the verdict uses, with its line breaks, when Claude Code's
// transcript holds it; only the whitespace-folded summary is left otherwise, and then a heredoc is a caveat.

func TestWitnessReadsMultiLineCommandsWithTheirLineBreaks(t *testing.T) {
	chainSetup(t, []string{"cd repo\ngo vet ./...\ngo test ./..."}, []string{"go test ./...", "go vet ./..."}, true)
	_, out, _ := witnessRun(t, "", "--dir", t.TempDir())
	for _, id := range []string{"C-001", "C-002"} {
		sec := claimSection(out, id)
		if !strings.Contains(sec, "record #1: Bash") || strings.Contains(sec, "no tool call in this session's record names it") || strings.Contains(sec, "note:") {
			t.Errorf("%s: want a plain match:\n%s", id, sec)
		}
		if strings.Contains(sec, "transcript command:") {
			t.Errorf("%s: the signed record holds this command, it is not a transcript-only match:\n%s", id, sec)
		}
	}
}

func TestWitnessFoldedHeredocFalseMatchDisappears(t *testing.T) {
	ran := "cat <<EOF\nx EOF\ngo test ./... ; echo\nEOF"
	chainSetup(t, []string{ran}, []string{"go test ./..."}, true)
	_, out, _ := witnessRun(t, "", "--dir", t.TempDir())
	sec := claimSection(out, "C-001")
	if strings.Contains(sec, "record #1: Bash") || !strings.Contains(sec, "no tool call in this session's record names it") {
		t.Errorf("a command in a heredoc body matched:\n%s", sec)
	}
}

func TestWitnessWithOnlyTheFoldedSummaryCaveatsAHeredoc(t *testing.T) {
	ran := "cat <<EOF\nx EOF\ngo test ./... ; echo\nEOF"
	m := matchCommandDetail("Bash: "+foldCommand(ran), "go test ./...", true)
	if m.Found && len(m.Notes) == 0 {
		t.Errorf("plain: %+v", m)
	}
	chainSetup(t, []string{ran}, []string{"go test ./..."}, false)
	_, out, _ := witnessRun(t, "", "--dir", t.TempDir())
	sec := claimSection(out, "C-001")
	if strings.Contains(sec, "record #1: Bash") && !strings.Contains(sec, "note:") {
		t.Errorf("a folded heredoc matched with no caveat:\n%s", sec)
	}
}

// A transcript command that does not match the signed record is not used for line breaks.
func TestWitnessIgnoresATranscriptThatDoesNotMatchTheRecord(t *testing.T) {
	chainSetup(t, []string{"cd repo\ngo vet ./..."}, []string{"go vet ./..."}, true)
	writeTranscript(t, "echo edited\ngo vet ./...")
	_, out, _ := witnessRun(t, "", "--dir", t.TempDir())
	sec := claimSection(out, "C-001")
	if strings.Contains(sec, "transcript command:") {
		t.Errorf("an edited transcript was used:\n%s", sec)
	}
}
