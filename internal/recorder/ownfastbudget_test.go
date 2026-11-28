// SPDX-License-Identifier: Apache-2.0

package recorder

// #31's round-4 check, F1. Keys WITH a current prefix tag still cost per text with no bound per hook: own() computes
// one tag HMAC per offset of every token run, and one full HMAC per distinct key length whose tag matches there, and
// nothing added that up over a guard's own() calls. A hook that redacts many texts (the Stop's verdict each Bash
// command of the session) paid it for every text: 100 keys starting "sk-ant-api03" and two commands of 4 MB of
// "sk-ant-api03" repeated ran a Stop 64 s where main took 7.5 s. That work is now counted per guard (one hook uses one
// guard) against ownFastBudget, as the work of the keys with no usable tag is against ownSlowBudget; once a text would
// take the guard past it, the keys with a current tag are searched main's way (ownLegacy) on the rest of that text and
// on every later one, and the hook says so. N2 (the same check): nothing pinned that a second text which fits in what
// is left of a budget is still searched at every offset. Every key here is made up; no message prints one whole.

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/OneDro1d/onedroid-indie/internal/verdict"
)

// fbBudget is ownFastBudget's value, written out so a test that pins it cannot follow it.
const fbBudget = 4_000_000

// fbNotice is the notice a hook gives when it searched n keys with a current tag main's way.
func fbNotice(n int) string {
	return fmt.Sprintf("this hook read more text than it can search in time: in the rest of it, %d registered key(s) were looked for as whole tokens, path segments and after '=', not inside longer tokens.", n)
}

// fbTagged registers keys with AddKey (current tags) and returns the store.
func fbTagged(t *testing.T, keys map[string]string) Store {
	t.Helper()
	s := store(t)
	for label, v := range keys {
		if err := AddKey(s, label, v, time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	return s
}

// fbWork is the fast search's work on text by the guard's keys with a usable tag, computed apart from own(): for every
// offset of every token run that has 12 characters from it, one tag HMAC, plus one full HMAC per distinct length of
// the keys whose stored tag is the tag there and that fit in the run from it. The test's oracle for ownFastBudget.
func fbWork(g *guard, text string) int64 {
	byTag := map[string][]int{}
	for _, k := range g.keys {
		if !k.hasPrefix() {
			continue
		}
		p, _ := hex.DecodeString(k.Prefix)
		ls := byTag[string(p)]
		dup := false
		for _, n := range ls {
			dup = dup || n == k.Len
		}
		if !dup {
			byTag[string(p)] = append(ls, k.Len)
		}
	}
	if len(byTag) == 0 {
		return 0
	}
	m := hmac.New(sha256.New, g.salt)
	var sum []byte
	var w int64
	for _, loc := range reToken.FindAllStringIndex(text, -1) {
		s, e := loc[0], loc[1]
		for i := s; i+12 <= e; i++ {
			w++
			m.Reset()
			m.Write([]byte("own-key-prefix\x00" + text[i:i+12]))
			sum = m.Sum(sum[:0])
			for _, n := range byTag[string(sum[:2])] {
				if i+n <= e {
					w++
				}
			}
		}
	}
	return w
}

// fbFill is lines of 76 random letters and digits whose fast work (fbWork) adds up to about work.
func fbFill(r *rand.Rand, work int) string {
	var b strings.Builder
	for n := 0; n < work; n += 76 - 11 {
		b.WriteString(ofRand(r, 76, slAlnum) + "\n")
	}
	return b.String()
}

// ownFastBudget is pinned at 4,000,000, with no timing: lines of filler, then one key with a current tag glued inside
// a token at the end of the text ("tok_<key>~zz"), so its tag hit is the text's last (the filler's chance hits, about
// 60, come before it), the whole text's fast work (fbWork) exactly 4,000,000: the glued key is found. With the filler's
// last line one character longer (4,000,001) the full HMAC at the key's tag hit would take the guard past the budget:
// the key is searched main's way, which does not look inside a longer token, so it is not found. On 369b2fa nothing
// bounded this work, and the key was found in both.
func TestOwnFastBudgetIsExactlyFourMillion(t *testing.T) {
	r := rand.New(rand.NewSource(7101))
	key := ofRand(r, 20, slAlnum)
	s := fbTagged(t, map[string]string{"k": key})
	g0 := loadGuard(s)
	tail := "tok_" + key + "~zz\n"
	var b strings.Builder
	w := fbWork(g0, tail)
	if w < 17 {
		t.Fatalf("the glued token's work is %d, want at least 16 tag HMACs and the key's full HMAC", w)
	}
	for fbBudget-w >= 2*65 {
		line := ofRand(r, 76, slAlnum) + "\n"
		b.WriteString(line)
		w += fbWork(g0, line)
	}
	body := b.String()
	// the last line: exactly the work that is left (a line of L characters is L-11 tag HMACs, unless a tag there
	// happens to match the key's: then another is drawn)
	last := func(work int64) string {
		for {
			line := ofRand(r, int(work)+11, slAlnum)
			if fbWork(g0, line) == work {
				return line + "\n"
			}
		}
	}
	for _, c := range []struct {
		work  int64
		found bool
	}{{fbBudget, true}, {fbBudget + 1, false}} {
		text := body + last(c.work-w) + tail
		if got := w - fbWork(g0, tail) + fbWork(g0, text[len(body):]); got != c.work {
			t.Fatalf("the text's fast work is %d, want %d", got, c.work)
		}
		g := loadGuard(s)
		if found := lpOwnAt(g.own(text), "k", len(text)-len(tail)+len("tok_"), len(key)); found != c.found {
			t.Errorf("fast work %d: the key glued inside a token found = %v, want %v (the budget is 4,000,000 per guard)", c.work, found, c.found)
		}
	}
}

// One guard, several texts with keys that have a current tag. The first and the second fit in the budget together
// (2.5 and 1.0 million), the second only in what the first left of it (N2: a total that counted each text twice, or
// a budget per text halved, takes the fallback there): both are searched at every offset, a key glued inside a token
// found. The third takes the guard past the budget: the keys are searched main's way there, and found wherever main
// found them. Later texts, short ones too, stay main's way (the fallback is kept).
func TestOwnFastBudgetIsPerGuard(t *testing.T) {
	r := rand.New(rand.NewSource(7102))
	keys := map[string]string{}
	for _, n := range []int{20, 21, 22, 23, 24, 25, 26} {
		keys[fmt.Sprintf("T%d", n)] = ofRand(r, n, slAlnum)
	}
	s := fbTagged(t, keys)
	g := loadGuard(s)
	glued := func(label string) string { return "tok_" + keys[label] + "~zz" }

	first := glued("T20") + "\n" + fbFill(r, 2_500_000)
	if !pbHas(g.own(first), "T20") {
		t.Errorf("a first text of 2.5 million: the key glued inside a token is not found")
	}
	second := glued("T21") + "\n" + fbFill(r, 1_000_000)
	if w := fbWork(g, first) + fbWork(g, second); w > fbBudget || 2*fbWork(g, first)+fbWork(g, second) <= fbBudget {
		t.Fatalf("the two texts' work, %d, does not fit in the budget only when counted once", w)
	}
	if !pbHas(g.own(second), "T21") {
		t.Errorf("a second text that fits in what the first left of the budget is not searched at every offset: the glued key is not found")
	}

	var b strings.Builder
	b.WriteString(glued("T22") + "\n" + fbFill(r, 1_000_000))
	plants := map[string]string{
		"T23": "use " + keys["T23"] + " now",                   // a whole token
		"T24": "see https://h.example/a/" + keys["T24"] + "/x", // a path segment
		"T25": "API_TOKEN=" + keys["T25"],                      // after '='
		"T26": "it is " + keys["T26"] + ".",                    // before a trailing '.'
	}
	for _, p := range plants {
		b.WriteString(p + "\n")
	}
	ms := g.own(b.String())
	if pbHas(ms, "T22") {
		t.Errorf("a third text that takes the guard past 4,000,000 is still searched at every offset: the glued key is found")
	}
	for label := range plants {
		if !pbHas(ms, label) {
			t.Errorf("past the budget the %s key, where main found it, is not found", label)
		}
	}
	for label, p := range plants {
		if !pbHas(g.own(p), label) {
			t.Errorf("on a later text the %s key, where main found it, is not found: %q", label, strings.ReplaceAll(p, keys[label], "<key>"))
		}
	}
	if pbHas(g.own("x "+glued("T20")+" y"), "T20") {
		t.Errorf("once the fallback was taken, a later text is searched at every offset again: the fallback is not kept")
	}
}

// Both budgets spent in one guard (keys with no usable tag and keys with a current tag): main's search covers both
// kinds, each key found wherever main found it, and neither kind is searched at every offset any more.
func TestOwnBothBudgetsSpentFindWhereMainFound(t *testing.T) {
	r := rand.New(rand.NewSource(7106))
	old := map[string]string{"L20": ofRand(r, 20, slAlnum), "L21": ofRand(r, 21, slAlnum), "L22": ofRand(r, 22, slAlnum)}
	tagged := map[string]string{"T30": ofRand(r, 30, slAlnum), "T31": ofRand(r, 31, slAlnum), "T32": ofRand(r, 32, slAlnum)}
	s := fbTagged(t, tagged)
	slLegacy(t, s, old) // keeps the tagged keys' tags (tsSetPrefix changes only the labels it is given)
	g := loadGuard(s)
	n := 0
	for _, k := range g.keys {
		if k.hasPrefix() {
			n++
		}
	}
	if len(g.keys) != 6 || n != 3 {
		t.Fatalf("keys.json holds %d keys, %d with a usable tag; want 6 and 3", len(g.keys), n)
	}
	g.own(slPad(r, 400<<10))    // 3 lengths x 400 KB: past ownSlowBudget
	g.own(fbFill(r, 4_100_000)) // past ownFastBudget
	if g.olderKeysFell() != 3 {
		t.Fatalf("the slow budget is not spent: olderKeysFell = %d", g.olderKeysFell())
	}
	all := map[string]string{}
	for l, v := range old {
		all[l] = v
	}
	for l, v := range tagged {
		all[l] = v
	}
	for label, v := range all {
		for _, p := range []string{"use " + v + " now", "see https://h.example/a/" + v + "/x", "API_TOKEN=" + v, "it is " + v + "."} {
			if !pbHas(g.own(p), label) {
				t.Errorf("both budgets spent: %s, where main found it, is not found in %q", label, strings.ReplaceAll(p, v, "<key>"))
			}
		}
		if pbHas(g.own("x tok_"+v+"~zz y"), label) {
			t.Errorf("both budgets spent: %s glued inside a token is still searched for at every offset", label)
		}
	}
}

// N2 for the keys with no usable tag: a second text that fits in what the first left of ownSlowBudget (600,000 and
// 350,000 of slow work, one length) is still searched at every offset. Counting each text twice takes the fallback.
func TestOwnSlowBudgetSecondTextThatFitsIsSearched(t *testing.T) {
	r := rand.New(rand.NewSource(7103))
	key := ofRand(r, 20, slAlnum)
	other := ofRand(r, 20, slAlnum)
	s := store(t)
	slLegacy(t, s, map[string]string{"old": key})
	g := loadGuard(s)
	g.own(lpBudgetText(t, r, other, 600_000)) // no key of the guard's: work only
	if n := g.olderKeysFell(); n != 0 {
		t.Fatalf("a first text of 600,000 took the fallback")
	}
	if !lpOwnAt(g.own(lpBudgetText(t, r, key, 350_000)), "old", len("tok_"), len(key)) || g.olderKeysFell() != 0 {
		t.Errorf("a second text of 350,000, which fits in what the first left of the budget, is not searched at every offset: the glued key found = false or olderKeysFell = %d", g.olderKeysFell())
	}
}

// fbSkKeys: 100 made-up keys "sk-ant-api03" + random characters, of the lengths 14, 17, ..., 311: every one shares
// its first 12 characters, so their tags are one.
func fbSkKeys(r *rand.Rand) map[string]string {
	out := map[string]string{}
	for i := 0; i < 100; i++ {
		n := 14 + 3*i
		out[fmt.Sprintf("sk%03d", n)] = "sk-ant-api03" + ofRand(r, n-12, slAlnum)
	}
	return out
}

// The check's shape, counted: the 100 keys above and texts of "sk-ant-api03" repeated, where every 12th offset is a tag
// hit for 100 lengths (on 369b2fa about 8.7 million full HMACs per MB, per text). Over three texts of 1 MB, one guard
// computes at most ownFastBudget HMACs for the fast search and a few per token for main's: 4,100,000 in all.
func TestOwnFastWorkIsBoundedPerGuardOnRepeatedPrefix(t *testing.T) {
	r := rand.New(rand.NewSource(7104))
	s := fbTagged(t, fbSkKeys(r))
	g := loadGuard(s)
	before := ownHashes.Load()
	for i := 0; i < 3; i++ {
		g.own(fmt.Sprintf("printf %d ", i) + strings.Repeat("sk-ant-api03", (1<<20)/12))
	}
	if n := ownHashes.Load() - before; n > fbBudget+100_000 {
		t.Errorf("three texts of 1 MB through one guard computed %d HMACs, want at most %d: the fast search is not bounded per guard", n, fbBudget+100_000)
	}
}

// Through the Stop hook: three Bash commands of about 2 MB of base64-like lines each (6 million of fast work in all)
// with keys that have a current tag; the third also holds a key as a whole token. The hook says so (the notice, with
// the count, and a collection_gap with the same text), and the key is redacted from the verdict and everything stored.
func TestOwnFastBudgetPerHookStopSaysSo(t *testing.T) {
	r := rand.New(rand.NewSource(7105))
	keys := map[string]string{}
	for _, n := range []int{20, 30, 40} {
		keys[fmt.Sprintf("T%d", n)] = ofRand(r, n, slAlnum)
	}
	s := fbTagged(t, keys)
	cmds := []string{"cat <<EOF\n" + slPad(r, 2<<20) + "EOF", "cat <<EOF\n" + slPad(r, 2<<20) + "EOF",
		"echo " + keys["T30"] + " now\n" + slPad(r, 2<<20)}
	tp := pbStopTranscript(t, cmds)
	out := slFire(t, s, "Stop", map[string]any{"last_assistant_message": "Done.", "transcript_path": tp})
	want := fbNotice(3)
	if got := slNotice(out); got != "onedroid: "+want {
		t.Errorf("the Stop hook's systemMessage = %q, want %q", got, "onedroid: "+want)
	}
	for label, v := range keys {
		if strings.Contains(string(out), label) || strings.Contains(string(out), v[2:14]) {
			t.Errorf("the hook's answer holds the label or a part of %s", label)
		}
	}
	found := false
	for _, gp := range slGaps(t, s) {
		found = found || strings.Contains(gp, want)
	}
	if !found {
		t.Errorf("no collection_gap carries the notice: %q", slGaps(t, s))
	}
	b, err := os.ReadFile(filepath.Join(s.Dir, "verdicts", hbSession+".json"))
	if err != nil {
		t.Fatalf("no verdict saved: %v", err)
	}
	var v verdict.Verdict
	if err := json.Unmarshal(b, &v); err != nil || len(v.Commands) != 3 {
		t.Fatalf("the verdict: %v, %d commands", err, len(v.Commands))
	}
	if c := v.Commands[2].Command; !strings.HasPrefix(c, "echo [REDACTED:own-key] now") {
		t.Errorf("the third command's key is not redacted in the verdict: %.60q", c)
	}
	nowhere(t, s, keys["T30"][2:14])
}
