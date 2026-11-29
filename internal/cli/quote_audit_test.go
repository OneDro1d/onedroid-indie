// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"strings"
	"testing"
)

// A row with `quote` says the cited command output holds that exact text. The local audit checks it against the output the
// session recorded, under the witness's matching rule (canon-style normalising, a line break is a space, case kept).
// The quote never makes a row better than its pointers' mark.

const quoteCmd = "git rev-parse HEAD"

func quoteRowText(id, quote, cmd, hash string) string {
	return `{"id":"` + id + `","text":"HEAD is the commit","kind":"figure","quote":` + quote + `,"evidence":[{"command":"` + cmd + `","output_sha256":"` + hash + `"}]}`
}

func TestAuditQuoteFoundInTheCitedOutputIsGreen(t *testing.T) {
	out := "Header line\n  47923d2f0a   the tip\nlast line\n"
	dir, tp := auditSession(t, []auditCall{{id: "toolu_q1", cmd: quoteCmd, out: out}})
	a := stopWith(t, dir, tp, block(
		quoteRowText("C-001", `"47923d2f0a the tip"`, quoteCmd, sha(out)), // spaces folded
		quoteRowText("C-002", `"the tip last line"`, quoteCmd, sha(out)),  // across lines
		quoteRowText("C-003", `"line\n47923d2f0a"`, quoteCmd, sha(out)),   // a line break in the quote
	))
	m := a["systemMessage"]
	for _, id := range []string{"C-001", "C-002", "C-003"} {
		if !strings.Contains(m, "🟢 "+id) {
			t.Errorf("%s not green:\n%s", id, m)
		}
	}
	if a["decision"] != "" {
		t.Errorf("sent back: %v", a)
	}
}

func TestAuditQuoteAbsentFromTheCitedOutputIsRed(t *testing.T) {
	out := "Header line\n47923d2f0a the tip\n"
	dir, tp := auditSession(t, []auditCall{{id: "toolu_q1", cmd: quoteCmd, out: out}})
	a := stopWith(t, dir, tp, block(
		quoteRowText("C-001", `"47923D2F0A"`, quoteCmd, sha(out)), // case kept: a different case is absent
		quoteRowText("C-002", `"nowhere"`, quoteCmd, sha(out)),
	))
	m := a["systemMessage"]
	if a["decision"] == "block" {
		m = a["reason"]
	}
	for _, want := range []string{"🔴 C-001", "🔴 C-002", "the cited output does not contain the quote"} {
		if !strings.Contains(m, want) {
			t.Errorf("lacks %q:\n%v", want, a)
		}
	}
	if strings.Contains(m, "nowhere") {
		t.Errorf("the quote is echoed in the audit text:\n%s", m)
	}
}

func TestAuditQuoteNeverBeatsAWrongHash(t *testing.T) {
	out := "47923d2f0a the tip\n"
	dir, tp := auditSession(t, []auditCall{{id: "toolu_q1", cmd: quoteCmd, out: out}})
	wrong := strings.Repeat("ab", 32)
	a := stopWith(t, dir, tp, block(quoteRowText("C-001", `"47923d2f0a"`, quoteCmd, wrong)))
	m := a["systemMessage"]
	if a["decision"] == "block" {
		m = a["reason"]
	}
	if !strings.Contains(m, "🟠 C-001") || strings.Contains(m, "🟢 C-001") || strings.Contains(m, "🔴 C-001") {
		t.Errorf("a wrong hash must stay orange:\n%s", m)
	}
	if strings.Contains(m, "does not contain the quote") {
		t.Errorf("the quote was judged against an output the hash does not match:\n%s", m)
	}
}

func TestAuditQuoteCheckedAgainstTheOutputTheHashNames(t *testing.T) {
	// two runs of two commands: the quote is in the other command's output, not in the cited one
	a1, b1 := "alpha output\n", "beta output with the-key\n"
	dir, tp := auditSession(t, []auditCall{{id: "toolu_a", cmd: "echo alpha", out: a1}, {id: "toolu_b", cmd: "echo beta", out: b1}})
	a := stopWith(t, dir, tp, block(quoteRowText("C-001", `"the-key"`, "echo alpha", sha(a1))))
	m := a["systemMessage"] + a["reason"]
	if !strings.Contains(m, "🔴 C-001") {
		t.Errorf("want red:\n%s", m)
	}
}

func TestAuditRowWithoutQuoteIsAsToday(t *testing.T) {
	out := "x\n"
	dir, tp := auditSession(t, []auditCall{{id: "toolu_q1", cmd: quoteCmd, out: out}})
	a := stopWith(t, dir, tp, block(`{"id":"C-001","text":"it ran","kind":"process","evidence":[{"command":"`+quoteCmd+`","output_sha256":"`+sha(out)+`"}]}`))
	if !strings.Contains(a["systemMessage"], "🟢 C-001") {
		t.Errorf("not green:\n%v", a)
	}
}

func TestQuoteMatchRule(t *testing.T) {
	cases := []struct {
		out, quote string
		found      bool
		sure       bool
	}{
		{"a  b\tc\n", "a b c", true, true},
		{"one\r\ntwo\r\n", "one two", true, true},
		{"one\n\n\n  two  \n", "one two", true, true},
		{"Hello", "hello", false, true},
		{"abc", "abd", false, true},
		{"it\u2019s \u2014 ok", "it's - ok", true, true}, // quotes and dashes unified
		{"caf\u00e9 x", "cafe", false, false},            // non-ASCII: the kit cannot be sure the witness agrees
	}
	for _, c := range cases {
		found, sure := quoteIn(c.out, c.quote)
		if found != c.found || (!found && sure != c.sure) {
			t.Errorf("quoteIn(%q, %q) = %v, %v; want %v, %v", c.out, c.quote, found, sure, c.found, c.sure)
		}
	}
}
