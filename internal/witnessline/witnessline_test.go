// SPDX-License-Identifier: Apache-2.0

package witnessline

import (
	"strings"
	"testing"
)

const yes, no, cant = "SUPPORTED", "NOT_SUPPORTED", "CANNOT_WITNESS"

func TestFoundIsOnlyForAMechanicalAnswer(t *testing.T) {
	for _, c := range [][3]string{{"", yes, "judged-supports"}, {"judge.supports", no, "judged-contradicted"}, {"page.live", yes, ""},
		{QuoteInSource, cant, "unreadable"}, {TestsPass, cant, "unreadable"}, {QuoteInSource, "", ""}} {
		if got := Found(c[0], c[1], c[2], `"x"`); got != "" {
			t.Errorf("%v: want nothing, got %q", c, got)
		}
	}
	for _, c := range [][4]string{
		{QuoteInSource, yes, "quote-found", `the cited output contains "x"`},
		{QuoteInSource, no, "quote-absent", `the cited output does not contain "x"`},
		{TestsPass, yes, "tests-passed", "the cited test log shows that the tests passed"},
		{TestsPass, no, "tests-passed", "the cited test log shows that the tests passed, not a failure"},
		{TestsPass, yes, "tests-failed", "the cited test log shows failing tests"},
		{TestsPass, no, "tests-failed", "the cited test log shows failing tests, not a pass"},
		{TestsPass, yes, "", "the cited test log shows what the row expects"},
		{TestsPass, no, "", "the cited test log does not show what the row expects"},
	} {
		got := Found(c[0], c[1], c[2], `"x"`)
		if want := c[3] + "; the claim itself was not judged"; got != want {
			t.Errorf("%v\n got %q\nwant %q", c[:3], got, want)
		}
		if strings.Contains(strings.ToUpper(got), "SUPPORTED") {
			t.Errorf("%v: says SUPPORTED: %q", c[:3], got)
		}
	}
}

func TestCounts(t *testing.T) {
	var c Counts
	for _, a := range [][2]string{{"", yes}, {QuoteInSource, yes}, {QuoteInSource, yes}, {QuoteInSource, no}, {QuoteInSource, no},
		{TestsPass, yes}, {TestsPass, yes}, {TestsPass, no}, {TestsPass, no}, {"", no}, {"", cant}, {QuoteInSource, cant}, {TestsPass, ""}} {
		c.Add(a[0], a[1])
	}
	if c.Answered() != 12 {
		t.Errorf("want 12 answers, got %d", c.Answered())
	}
	if got, want := c.Line(), "1 supported, 2 quotes found, 2 test logs as claimed, 1 not supported, 2 quotes not found, 2 test logs not as claimed, 2 cannot witness"; got != want {
		t.Errorf("line\n got %s\nwant %s", got, want)
	}
	if got, want := c.Summary(), "1 SUPPORTED, 2 quotes found, 2 test logs as claimed, 1 NOT SUPPORTED, 2 quotes not found, 2 test logs not as claimed, 2 CANNOT WITNESS"; got != want {
		t.Errorf("summary\n got %s\nwant %s", got, want)
	}
	if got, want := c.Word(9), "checked=12 supported=1 not_supported=1 cannot_witness=2 credits=9 quotes_found=2 quotes_absent=2 tests_as_claimed=2 tests_not_as_claimed=2"; got != want {
		t.Errorf("word\n got %s\nwant %s", got, want)
	}
	r, credits, ok := ReadWord(c.Word(9))
	if !ok || credits != 9 || r != (Counts{Supported: 1, NotSupported: 1, Cannot: 2}) {
		t.Errorf("read back: %+v %d %v", r, credits, ok)
	}
	if _, _, ok := ReadWord("claims not checked by witness (off)"); ok {
		t.Error("read a not-checked line as counts")
	}
}

func TestKind(t *testing.T) {
	for _, c := range [][3]string{{QuoteInSource, yes, "quote found"}, {QuoteInSource, no, "quote not found"}, {TestsPass, yes, "test log as claimed"},
		{TestsPass, no, "test log not as claimed"}, {"", yes, ""}, {"", no, ""}, {QuoteInSource, cant, ""}} {
		if got := Kind(c[0], c[1]); got != c[2] {
			t.Errorf("%v: got %q", c, got)
		}
	}
}
