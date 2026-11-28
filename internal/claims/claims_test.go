// SPDX-License-Identifier: Apache-2.0

package claims

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"testing"
)

const goodRows = `{"id":"C-001","text":"the tests pass","kind":"process","evidence":[{"command":"go test ./...","output_sha256":"` + hex64 + `"}]}
{"id":"C-002","text":"no credential is in the record","kind":"negative","evidence":[{"record":"s1#12"},{"file":"internal/x.go","line":40}]}
{"id":"C-003","text":"the endpoint answers 200","kind":"figure","checkable":true,"evidence":[{"test":"TestHealthz","output_sha256":"` + hex64 + `"}],"note":"local only"}`

const hex64 = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

func sha(s string) string { h := sha256.Sum256([]byte(s)); return hex.EncodeToString(h[:]) }

func TestFindAGoodBlock(t *testing.T) {
	msg := "Done. The parser is in.\n\n```onedroid-claims\n" + goodRows + "\n```\n"
	b := Find(msg)
	if !b.Found || b.Raw != goodRows || b.SHA256 != sha(goodRows) || b.Rows != 3 || b.Valid != 3 || len(b.Problems) != 0 {
		t.Fatalf("Find: found=%v rows=%d valid=%d problems=%v raw-equal=%v", b.Found, b.Rows, b.Valid, b.Problems, b.Raw == goodRows)
	}
}

func TestNoBlockIsNotFilledIn(t *testing.T) {
	for _, msg := range []string{"", "All tests pass.", "```json\n{\"id\":\"C-001\"}\n```", "```onedroid-claims-v2\n{}\n```"} {
		if b := Find(msg); b.Found || b.Raw != "" || b.SHA256 != "" || b.Rows != 0 {
			t.Errorf("Find(%q) = %+v, want no block", msg, b)
		}
	}
}

func TestTheLastBlockWinsAndIsKeptByteForByte(t *testing.T) {
	// Odd but legal bytes inside: CRLF on a row, trailing spaces, a blank line, unicode. All kept.
	inner := "{\"id\":\"C-001\",\"text\":\"żółw — ok  \",\"kind\":\"other\",\"evidence\":[{\"record\":\"s#1\"}]}\r\n\n" +
		`{"id":"C-002","text":"b","kind":"rule","evidence":[{"file":"a.go","line":1}]}  `
	msg := "first:\n```onedroid-claims\n{\"id\":\"C-009\"}\n```\nthen the real one:\n~~~~ onedroid-claims\n" + inner + "\n~~~~\nbye"
	b := Find(msg)
	if b.Raw != inner || b.SHA256 != sha(inner) {
		t.Fatalf("raw %q\nwant %q", b.Raw, inner)
	}
	if b.Rows != 2 || b.Valid != 2 {
		t.Fatalf("rows %d valid %d problems %v", b.Rows, b.Valid, b.Problems)
	}
}

func TestUnclosedBlock(t *testing.T) {
	b := Find("```onedroid-claims\n" + goodRows)
	if !b.Found || b.Raw != goodRows || len(b.Problems) != 1 || !strings.Contains(b.Problems[0], "no closing fence") {
		t.Fatalf("%+v", b)
	}
}

func TestRowProblemsAreNamedNotFixed(t *testing.T) {
	inner := strings.Join([]string{
		`{"id":"C-001","text":"x","kind":"process","evidence":[{"command":"go test","output_sha256":"` + hex64 + `"}]}`,
		`{"id":"C-001","text":"dup","kind":"process","evidence":[{"record":"s#2"}]}`,
		`{"id":"7","text":"bad id","kind":"process","evidence":[{"record":"s#2"}]}`,
		`{"id":"C-004","text":"","kind":"process","evidence":[{"record":"s#2"}]}`,
		`{"id":"C-005","text":"bad kind","kind":"vibe","evidence":[{"record":"s#2"}]}`,
		`{"id":"C-006","text":"no evidence","kind":"process","evidence":[]}`,
		`{"id":"C-007","text":"a promise","kind":"promise","evidence":[]}`,
		`{"id":"C-008","text":"short hash","kind":"process","evidence":[{"command":"ls","output_sha256":"abc"}]}`,
		`{"id":"C-009","text":"line 0","kind":"process","evidence":[{"file":"a.go","line":0}]}`,
		`{"id":"C-010","text":"two shapes","kind":"process","evidence":[{"file":"a.go","line":1,"record":"s#1"}]}`,
		`{"id":"C-011","text":"bad record","kind":"process","evidence":[{"record":"no-hash"}]}`,
		`{"id":"C-012","text":"extra field","kind":"process","verdict":"EVIDENCED","evidence":[{"record":"s#1"}]}`,
		`not json`,
	}, "\n")
	b := Find("```onedroid-claims\n" + inner + "\n```")
	if b.Raw != inner {
		t.Fatal("a block with problems was changed")
	}
	if b.Rows != 13 || b.Valid != 2 {
		t.Fatalf("rows %d valid %d (want 13, 2: C-001 and the promise)\n%s", b.Rows, b.Valid, strings.Join(b.Problems, "\n"))
	}
	for _, want := range []string{"line 2: id C-001 twice", "line 3: id \"7\"", "line 4: text is", "line 5: kind \"vibe\"",
		"line 6: no evidence pointer", "line 8: evidence 1: a test or command", "line 9: evidence 1: a file pointer",
		"line 10: evidence 1: not one of", "line 11: evidence 1: a record pointer", "line 12: not a claim object",
		"line 13: not a claim object"} {
		found := false
		for _, p := range b.Problems {
			if strings.HasPrefix(p, want) {
				found = true
			}
		}
		if !found {
			t.Errorf("no problem starting %q in:\n%s", want, strings.Join(b.Problems, "\n"))
		}
	}
}

func TestEmptyAndOversizedBlocks(t *testing.T) {
	if b := Find("```onedroid-claims\n```"); !b.Found || b.Rows != 0 || len(b.Problems) != 1 || b.Problems[0] != "the block is empty" {
		t.Errorf("empty: %+v", b)
	}
	big := strings.Repeat("x", maxBlock+1)
	if b := Find("```onedroid-claims\n" + big + "\n```"); b.Rows != 0 || b.SHA256 != sha(big) || !strings.Contains(b.Problems[0], "rows were not read") {
		t.Errorf("oversized: rows %d problems %v", b.Rows, b.Problems)
	}
}

func TestAskTextAsksForTheLineAndTheBlock(t *testing.T) {
	// in `claude -p` the printed result is the last message: the ask ends the reply with a human line; the claims go to
	// `onedroid claims submit`, a folded tool call, so the person does not read raw JSON (19 Nov)
	// the rows go in a file the agent Writes: Claude Code refuses a heredoc of JSON rows before it runs (live run, 23 Nov)
	for _, want := range []string{"onedroid claims submit onedroid-claims.jsonl", "Write", "then end with one line saying what you did",
		"one JSON object per line", "the onedroid-claims skill", "onedroid claims ask off"} {
		if !strings.Contains(AskText, want) {
			t.Errorf("the ask does not say %q", want)
		}
	}
}

// Claude Code shows a Stop hook's reason to the person as "Stop hook reported a problem", in full. A long,
// multi-line reason with a code fence filled the screen and redrew over itself in a macOS terminal (a user
// session, 19 Nov). The ask is one short line; the format and its example live in the onedroid-claims skill
// (internal/skills, whose test checks that example is a block the kit accepts).
func TestAskTextIsOneShortLine(t *testing.T) {
	if strings.ContainsAny(AskText, "\r\n") {
		t.Errorf("the ask has a line break:\n%s", AskText)
	}
	if n := len(AskText); n > 400 {
		t.Errorf("the ask is %d bytes, want at most 400:\n%s", n, AskText)
	}
	if b := Find(AskText); b.Found {
		t.Errorf("the ask holds a claims block of its own, which the kit would read: %+v", b)
	}
}

// `init --claude --claims-ask` turns the ask on for every session, which `ask off --session` does not undo: the
// ask names the switch that turns it off everywhere, and the per-session one.
func TestAskTextNamesBothOffSwitches(t *testing.T) {
	for _, want := range []string{"onedroid claims ask off,", "onedroid claims ask off --session"} {
		if !strings.Contains(AskText, want) {
			t.Errorf("the ask does not name %q:\n%s", want, AskText)
		}
	}
}
