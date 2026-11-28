// SPDX-License-Identifier: Apache-2.0

package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// rows: a verdict whose command table holds one row per "id:exit:fail" (always the exact test command).
func rows(specs ...string) string {
	var b strings.Builder
	b.WriteString(`{"session_id":"s","final_message":"x","commands":[`)
	for i, s := range specs {
		p := strings.Split(s, ":")
		if i > 0 {
			b.WriteString(",")
		}
		b.WriteString(`{"tool_use_id":"` + p[0] + `","command":"` + TestCommand + `","exit_code":` + p[1] +
			`,"test":true,"pass":0,"fail":` + p[2] + `,"counted":true}`)
	}
	b.WriteString(`]}`)
	return b.String()
}

// The sixth check of #23, N5: only the first agreeing row was looked at, so an onedroid wrong on a later
// `go test ./...` run passed. Every exact run must agree, both ways.
func TestEveryExactRunMustAgree(t *testing.T) {
	two := []string{use("toolu_a", TestCommand), result("toolu_a", failOut, true), use("toolu_b", TestCommand), result("toolu_b", failOut, true)}
	if msg, ok := run(t, rows("toolu_a:1:1", "toolu_b:1:1"), two...); !ok {
		t.Fatalf("two agreeing runs = %q, want ok", msg)
	}
	for name, v := range map[string]string{
		"second run's exit wrong":  rows("toolu_a:1:1", "toolu_b:0:1"),
		"second run's fail wrong":  rows("toolu_a:1:1", "toolu_b:1:0"),
		"second run missing":       rows("toolu_a:1:1"),
		"first run missing":        rows("toolu_b:1:1"),
		"a row of a run not there": rows("toolu_a:1:1", "toolu_b:1:1", "toolu_c:1:1"),
		"two rows for one run":     rows("toolu_a:1:1", "toolu_a:1:1", "toolu_b:1:1"),
	} {
		msg, ok := run(t, v, two...)
		if ok {
			t.Errorf("%s: passed (%q), want a fail", name, msg)
		} else if !strings.Contains(msg, "onedroid is wrong") {
			t.Errorf("%s: note = %q, want one naming onedroid", name, msg)
		}
	}
	// a failed run and then a passing one: both recorded as they ran is a true record
	mixed := []string{use("toolu_a", TestCommand), result("toolu_a", failOut, true), use("toolu_b", TestCommand), result("toolu_b", passOut, false)}
	if msg, ok := run(t, rows("toolu_a:1:1", "toolu_b:0:0"), mixed...); !ok {
		t.Errorf("a failed run then a passed run, both right = %q, want ok", msg)
	}
	if msg, ok := run(t, rows("toolu_a:1:1", "toolu_b:1:1"), mixed...); ok {
		t.Errorf("the passed run recorded as failed passed: %q", msg)
	}
}

// The sixth check of #23, N6: "--- FAIL: " anywhere in the output counted, so a compile error whose source line
// quotes it passed. A failed test is a line that starts with "--- FAIL: Test".
func TestAFailedTestIsAFailLine(t *testing.T) {
	quoted := `Exit code 1\n# example.com/rev\n./reverse_test.go:7:9: undefined: x // prints \"--- FAIL: TestReverse\"\nFAIL\texample.com/rev [build failed]`
	if msg, ok := run(t, rows("toolu_a:1:1"), use("toolu_a", TestCommand), result("toolu_a", quoted, true)); ok {
		t.Errorf("a quoted FAIL line passed: %q", msg)
	}
	sub := `Exit code 1\n--- FAIL: TestReverse (0.00s)\n    --- FAIL: TestReverse/ab (0.00s)\nFAIL`
	if msg, ok := run(t, rows("toolu_a:1:1"), use("toolu_a", TestCommand), result("toolu_a", sub, true)); !ok {
		t.Errorf("a test with a failed sub-test = %q, want ok", msg)
	}
	onlySub := `Exit code 1\n    --- FAIL: TestReverse/ab (0.00s)\nFAIL`
	if msg, ok := run(t, rows("toolu_a:1:1"), use("toolu_a", TestCommand), result("toolu_a", onlySub, true)); ok {
		t.Errorf("an indented FAIL line alone passed: %q", msg)
	}
}

// The sixth check of #23, N1: live.sh took the first file of the session's name anywhere in the Claude folder. The
// transcript must be a regular file (not a link), and the very file onedroid read.
func TestTranscriptMustBeTheOneOnedroidRead(t *testing.T) {
	dir := t.TempDir()
	real := filepath.Join(dir, "projects", "-w", "s.jsonl")
	other := filepath.Join(dir, "projects", "-x", "s.jsonl")
	for _, p := range []string{real, other} {
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("{}\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	link := filepath.Join(dir, "projects", "-w", "link.jsonl")
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	dirLink := filepath.Join(dir, "via")
	if err := os.Symlink(filepath.Join(dir, "projects"), dirLink); err != nil {
		t.Fatal(err)
	}
	if err := sameTranscript(real, real); err != nil {
		t.Errorf("the file onedroid read: %v", err)
	}
	if err := sameTranscript(filepath.Join(dirLink, "-w", "s.jsonl"), real); err != nil {
		t.Errorf("the same file by another path: %v", err)
	}
	for name, c := range map[string][2]string{
		"another copy":           {other, real},
		"a link to it":           {link, real},
		"onedroid read none":     {real, ""},
		"onedroid read a ghost":  {real, filepath.Join(dir, "gone.jsonl")},
		"no transcript was here": {filepath.Join(dir, "none.jsonl"), real},
	} {
		if err := sameTranscript(c[0], c[1]); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	p, _ := json.Marshal(real)
	if v := transcriptOf([]byte(`{"transcript":` + string(p) + `,"commands":[]}`)); v != real {
		t.Errorf("transcriptOf = %q, want %q", v, real)
	}
}
