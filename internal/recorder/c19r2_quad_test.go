// SPDX-License-Identifier: Apache-2.0

package recorder

// From the independent check, round 2, of PR #19: withOwn read every own span for every generic span, so a
// text dense in own keys took quadratic time (80k of each: 10.8 s, against 31 ms for MergeSpans of the same
// spans). It is one walk now.

import (
	"strings"
	"testing"
	"time"

	"github.com/OneDro1d/onedroid-indie/redact"
)

func TestWithOwnIsLinear(t *testing.T) {
	const n = 80000
	var gen, own []redact.Match
	for i := 0; i < n; i++ {
		own = append(own, redact.Match{RuleID: OwnKeyRule + ":k", Start: 100 * i, End: 100*i + 20})
		gen = append(gen, redact.Match{RuleID: "aws-access-key-id", Start: 100*i + 40, End: 100*i + 60})
	}
	t0 := time.Now()
	out := withOwn(gen, own)
	if d := time.Since(t0); d > time.Second {
		t.Errorf("withOwn of %d own and %d generic spans took %v: it must be one walk", n, n, d)
	}
	if len(out) != 2*n {
		t.Fatalf("%d spans, want %d", len(out), 2*n)
	}
}

// Every byte a span covered stays covered; spans never overlap; each own key is named once; a run holding an own
// key has no generic span.
func TestWithOwnRuns(t *testing.T) {
	m := func(rule string, s, e int) redact.Match { return redact.Match{RuleID: rule, Start: s, End: e} }
	a, b := OwnKeyRule+":a", OwnKeyRule+":b"
	for _, c := range []struct {
		name           string
		gen, own, want []redact.Match
	}{
		{"own inside generic", []redact.Match{m("bearer", 0, 30)}, []redact.Match{m(a, 7, 20)}, []redact.Match{m(a, 0, 30)}},
		{"own first, generic runs past", []redact.Match{m("secret-assignment", 10, 40)}, []redact.Match{m(a, 0, 20)},
			[]redact.Match{m(a, 0, 40)}},
		{"generic first, own runs past", []redact.Match{m("jwt", 0, 25)}, []redact.Match{m(a, 20, 40)}, []redact.Match{m(a, 0, 40)}},
		{"two own keys in one generic", []redact.Match{m("bearer", 0, 50)}, []redact.Match{m(a, 7, 20), m(b, 21, 40)},
			[]redact.Match{m(a, 0, 21), m(b, 21, 50)}},
		{"a chain: generic, own, generic", []redact.Match{m("x", 0, 12), m("y", 18, 30)}, []redact.Match{m(a, 10, 20)},
			[]redact.Match{m(a, 0, 30)}},
		{"apart", []redact.Match{m("aws", 0, 10), m("aws", 50, 60)}, []redact.Match{m(a, 20, 30)},
			[]redact.Match{m("aws", 0, 10), m(a, 20, 30), m("aws", 50, 60)}},
		{"touching is not overlapping", []redact.Match{m("aws", 0, 10)}, []redact.Match{m(a, 10, 20)},
			[]redact.Match{m("aws", 0, 10), m(a, 10, 20)}},
	} {
		got := withOwn(c.gen, c.own)
		if len(got) != len(c.want) {
			t.Errorf("%s: %+v, want %+v", c.name, got, c.want)
			continue
		}
		for i := range got {
			if got[i].RuleID != c.want[i].RuleID || got[i].Start != c.want[i].Start || got[i].End != c.want[i].End {
				t.Errorf("%s: %+v, want %+v", c.name, got, c.want)
				break
			}
		}
	}
}

// hide keeps the markers already in a record and still redacts a raw credential beside an own key, or beside a
// marker.
func TestHideKeepsMarkersRedactsTheRest(t *testing.T) {
	s := c19Store(t, "")
	g := loadGuard(s)
	for in, want := range map[string]string{
		"AWS_ACCESS_KEY_ID=[REDACTED:aws-access-key-id] and " + ownKeyV: "AWS_ACCESS_KEY_ID=[REDACTED:aws-access-key-id] and [REDACTED:own-key]",
		"AWS_ACCESS_KEY_ID=" + fakeKey + " and " + ownKeyV:              "AWS_ACCESS_KEY_ID=[REDACTED:aws-access-key-id] and [REDACTED:own-key]",
	} {
		if got := g.hide(in); got != want {
			t.Errorf("hide(%q) = %q, want %q", in, got, want)
		}
	}
	// a raw secret after a marker inside one credential's value is still redacted
	got := g.hide("password=[REDACTED:secret-assignment]Zq8vR2nWx7Lp4Ks9Tb3 and " + ownKeyV)
	if strings.Contains(got, "Zq8vR2nWx7Lp4Ks9Tb3") {
		t.Errorf("hide kept a raw value beside a marker: %q", got)
	}
}
