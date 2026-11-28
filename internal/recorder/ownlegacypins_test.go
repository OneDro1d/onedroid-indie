// SPDX-License-Identifier: Apache-2.0

package recorder

// #31's round-3 check, F3 and N3. F3: past ownSlowBudget the keys with no usable prefix tag are searched main's way
// (ownLegacy), and six of its steps were not pinned: at 77e5a60 each could be undone with every suite passing, and a
// registered key stayed in the clear where main redacts it. Each plant below is a place only that step finds a key.
// N3: nothing pinned ownSlowBudget's size (x4 passed every suite at 77e5a60; at 18e2c5a the bound plus or minus 1
// still does). Every key here is made up.

import (
	"math/rand"
	"strings"
	"testing"

	"github.com/OneDro1d/onedroid-indie/redact"
)

// lpOwnAt reports whether ms holds label's key over exactly text[start:start+n].
func lpOwnAt(ms []redact.Match, label string, start, n int) bool {
	for _, m := range ms {
		if m.RuleID == OwnKeyRule+":"+label && m.Start == start && m.End == start+n {
			return true
		}
	}
	return false
}

// Over the budget, each step of main's search finds the key only it can find: own() finds it, over the key's exact
// span, and redacted() removes it. keys.json is as main writes it (no prefix), and the guard's budget is spent, so
// ownLegacy is what runs.
func TestLegacyKeysFallbackEveryStepOfMainsSearch(t *testing.T) {
	r := rand.New(rand.NewSource(6101))
	keys := map[string]string{
		"esc":    ofRand(r, 20, slAlnum),                                // after a \u escape: the skip is 5
		"dot":    ofRand(r, 11, slAlnum) + "." + ofRand(r, 11, slAlnum), // holds a '.', so no segment is the key
		"eq":     ofRand(r, 24, slAlnum),                                // the part before a '='
		"seg12":  ofRand(r, 12, slAlnum),                                // a '/' segment of exactly 12 characters
		"host":   ofRand(r, 26, slAlnum),                                // a '.' segment
		"same-a": ofRand(r, 28, slAlnum),                                // two keys of one length: keys.json keeps
		"same-b": ofRand(r, 28, slAlnum),                                // them by label, so same-b is the second
	}
	s := store(t)
	slLegacy(t, s, keys)
	kf, err := loadKeys(s)
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range kf.Keys {
		if k.hasPrefix() {
			t.Fatalf("%s has a usable prefix tag: keys.json is not as main writes it", k.Label)
		}
	}
	if i, j := slicesIndexLabel(kf.Keys, "same-a"), slicesIndexLabel(kf.Keys, "same-b"); i < 0 || j < i {
		t.Fatalf("keys.json order: same-a at %d, same-b at %d; same-b must come second", i, j)
	}

	g := loadGuard(s)
	// spend the budget: texts of base64-like lines (6 distinct lengths x 200 KB = 1.2 million of slow work each)
	for i := 0; i < 20 && g.olderKeysFell() == 0; i++ {
		g.own(slPad(r, 200<<10))
	}
	if n := g.olderKeysFell(); n != len(keys) {
		t.Fatalf("the guard's budget is not spent: olderKeysFell = %d, want %d", n, len(keys))
	}

	plants := []struct{ name, label, text string }{
		{"L2-escape-u-cafe", "esc", `{"t":"caf\u00e9` + keys["esc"] + `"}`}, // café, as raw JSON has it
		{"L2-escape-u-space", "esc", `{"t":"\u0020` + keys["esc"] + `"}`},   // a space, the same
		{"L3-before-trailing-dot", "dot", "the key is " + keys["dot"] + ". Done"},
		{"L4-before-equals", "eq", "set " + keys["eq"] + "=1 now"},
		{"L5-segment-of-12", "seg12", "https://h.example/a/" + keys["seg12"] + "/x"},
		{"L6-dot-segment", "host", "host a." + keys["host"] + ".example"},
		{"L7-second-key-of-a-length", "same-b", "use " + keys["same-b"] + " now"},
	}
	for _, p := range plants[:2] {
		if !strings.Contains(p.text, "\\u00") {
			t.Fatalf("the %s plant does not hold a raw backslash-u escape", p.name)
		}
	}
	for _, p := range plants {
		t.Run(p.name, func(t *testing.T) {
			key := keys[p.label]
			shown := strings.ReplaceAll(p.text, key, "<"+p.label+">")
			at := strings.Index(p.text, key)
			if !lpOwnAt(g.own(p.text), p.label, at, len(key)) {
				t.Errorf("own() does not find %s over its span in %q", p.label, shown)
			}
			red := g.redacted(p.text)
			if strings.Contains(red, key) || !strings.Contains(red, "[REDACTED:"+OwnKeyRule+"]") {
				t.Errorf("redacted() keeps %s in the clear in %q", p.label, shown)
			}
		})
	}
	if n := g.olderKeysFell(); n != len(keys) {
		t.Errorf("olderKeysFell = %d after the plants, want %d", n, len(keys))
	}
}

func slicesIndexLabel(ks []ownKey, label string) int {
	for i, k := range ks {
		if k.Label == label {
			return i
		}
	}
	return -1
}

// lpBudgetText is one legacy key glued inside a token ("tok_<key>~zz") and lines of filler tokens, the token runs
// (reToken) adding up to exactly run bytes.
func lpBudgetText(t *testing.T, r *rand.Rand, key string, run int) string {
	t.Helper()
	var b strings.Builder
	glued := "tok_" + key + "~zz"
	b.WriteString(glued + "\n")
	left := run - len(glued)
	for left > 0 {
		n := 76
		if left-n < 12 { // the last token takes what is left: 12 bytes or more
			n = left
		}
		b.WriteString(ofRand(r, n, slAlnum) + "\n")
		left -= n
	}
	text := b.String()
	got := 0
	for _, loc := range reToken.FindAllStringIndex(text, -1) {
		got += loc[1] - loc[0]
	}
	if got != run {
		t.Fatalf("the text's token runs add up to %d bytes, want %d", got, run)
	}
	return text
}

// ownSlowBudget is pinned at 1,000,000, with no timing: one legacy key (one distinct length), so the slow work is the
// token bytes. A text of exactly 1,000,000 token bytes is searched at every offset (the glued key is found, no
// fallback); 1,000,001 takes the fallback (the glued key is not searched for, and olderKeysFell says 1).
func TestOwnSlowBudgetIsExactlyOneMillion(t *testing.T) {
	r := rand.New(rand.NewSource(6102))
	key := ofRand(r, 20, slAlnum)
	s := store(t)
	slLegacy(t, s, map[string]string{"old": key})
	for _, c := range []struct {
		run      int
		fallback bool
	}{{1_000_000, false}, {1_000_001, true}} {
		text := lpBudgetText(t, r, key, c.run)
		g := loadGuard(s)
		found := lpOwnAt(g.own(text), "old", len("tok_"), len(key))
		fell := g.olderKeysFell()
		if c.fallback && (found || fell != 1) {
			t.Errorf("%d bytes x 1 length: the glued key found = %v, olderKeysFell = %d; want the fallback (false, 1): the budget is over 1,000,000", c.run, found, fell)
		}
		if !c.fallback && (!found || fell != 0) {
			t.Errorf("%d bytes x 1 length: the glued key found = %v, olderKeysFell = %d; want the slow search (true, 0): the budget is under 1,000,000", c.run, found, fell)
		}
	}
}
