// SPDX-License-Identifier: Apache-2.0

package redact

import (
	"math"
	"regexp/syntax"
	"strings"
	"testing"
)

// minLen is the fewest runes a regexp node matches (adapted from the third check of #26's TestAdv26r3RuleMinimums).
func minLen(re *syntax.Regexp) int {
	const inf = math.MaxInt32
	switch re.Op {
	case syntax.OpLiteral:
		return len(re.Rune)
	case syntax.OpCharClass, syntax.OpAnyChar, syntax.OpAnyCharNotNL:
		return 1
	case syntax.OpConcat:
		n := 0
		for _, s := range re.Sub {
			if m := minLen(s); m >= inf || n+m >= inf {
				return inf
			} else {
				n += m
			}
		}
		return n
	case syntax.OpAlternate:
		n := inf
		for _, s := range re.Sub {
			if m := minLen(s); m < n {
				n = m
			}
		}
		return n
	case syntax.OpCapture, syntax.OpPlus:
		return minLen(re.Sub[0])
	case syntax.OpStar, syntax.OpQuest:
		return 0
	case syntax.OpRepeat:
		return re.Min * minLen(re.Sub[0])
	}
	return 0 // empty-width
}

func capture(re *syntax.Regexp, n int) *syntax.Regexp {
	if re.Op == syntax.OpCapture && re.Cap == n {
		return re
	}
	for _, s := range re.Sub {
		if c := capture(s, n); c != nil {
			return c
		}
	}
	return nil
}

// The third check of #26, F1: the bound test passed with a wrong bound (its 8-rune case had no marker beside it, and
// its constant check could not fail). minRuleValue must be the shortest secret any rule's regexp accepts, read from
// the rules themselves, so a new or changed rule with a shorter value fails here; and both sides of the bound are
// pinned beside a marker.
func TestKeptJoinersIsBelowEveryRulesShortestValue(t *testing.T) {
	shortest := math.MaxInt32
	for _, r := range rules {
		p, err := syntax.Parse(r.re.String(), syntax.Perl)
		if err != nil {
			t.Fatal(err)
		}
		node := p
		if r.group > 0 {
			if node = capture(p, r.group); node == nil {
				t.Fatalf("rule %s: no group %d", r.id, r.group)
			}
		}
		if n := minLen(node); n < shortest {
			shortest = n
		}
	}
	if minRuleValue != shortest {
		t.Errorf("minRuleValue = %d, but the shortest secret a rule accepts is %d runes", minRuleValue, shortest)
	}
	// beside a marker: one rune past the bound is redacted, the bound itself stays
	for _, c := range []struct{ in, joiners string }{
		{"postgres://app:[REDACTED:own-key],;:=-_.,@db.local:5432/x", ",;:=-_.,"},
		{"password=[REDACTED:own-key];:=-_./,", ";:=-_./,"},
	} {
		if out := Redact(c.in); strings.Contains(out, c.joiners) {
			t.Errorf("%q -> %q keeps %d joiners beside a marker", c.in, out, len(c.joiners))
		}
	}
	for _, in := range []string{"password=[REDACTED:own-key];:=-_./", "token=[REDACTED:jwt],;:=-_[REDACTED:own-key]."} {
		if out := Redact(in); out != in {
			t.Errorf("%q -> %q, want %d joiners beside markers kept", in, out, keptJoiners)
		}
	}
}

// The third check of #26, P6 (older than #26): entropy summed over a Go map, whose order changes from call to call,
// so a value at the 3.0 bar was redacted on some calls and kept on others, and redacting twice could differ from once.
func TestRedactIsDeterministic(t *testing.T) {
	const v = "password=2nZnnnpZZZZ8ZZw38ZnZntnZqnRZnb9LMXnZZZXZZVnZMn5Z" // made up; its entropy is 3.0 exactly
	first := Redact(v)
	for i := 0; i < 500; i++ {
		if out := Redact(v); out != first {
			t.Fatalf("call %d: %q, first call %q", i, out, first)
		}
	}
	if strings.Contains(first, "2nZnnnpZ") {
		t.Errorf("a value at the entropy bar is kept: %q", first)
	}
	for _, s := range []string{",;:=-_.,;:", "token=[REDACTED];", v} {
		e := entropy(s)
		for i := 0; i < 500; i++ {
			if f := entropy(s); f != e {
				t.Fatalf("entropy(%q) = %v and %v", s, e, f)
			}
		}
	}
}
