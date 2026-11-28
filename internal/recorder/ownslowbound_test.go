// SPDX-License-Identifier: Apache-2.0

package recorder

// #31's round-2 check, F3. A key registered by main or earlier has no "prefix" in keys.json, so own() hashed every
// stretch of its length at every offset of every token run: (token bytes) x (distinct legacy lengths) full HMACs, a
// hook past Claude Code's 60 s timeout on input main handled in seconds. The fix bounds that search (work over
// ownSlowBudget falls back to main's search: the whole token, '/' and '.' segments, the '=' splits, a trailing '.', the
// escape skip) and says so: a systemMessage the user sees, and a collection_gap in the record. Every key here is made
// up; no message prints one whole.

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math/rand"
	"strings"
	"testing"
	"time"

	"github.com/OneDro1d/onedroid-indie/record"
)

const slAlnum = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789"

// slLegacy registers keys as main wrote them: the length and the MACs, no "prefix". It returns the key values by label.
func slLegacy(t *testing.T, s Store, keys map[string]string) {
	t.Helper()
	nop := map[string]string{}
	for label, v := range keys {
		if err := AddKey(s, label, v, time.Now()); err != nil {
			t.Fatal(err)
		}
		nop[label] = tsNoPrefix
	}
	tsSetPrefix(t, s, nop)
}

// slKeys makes n made-up keys of the lengths from, from+1, ...; labels L<length>.
func slKeys(r *rand.Rand, n, from int) map[string]string {
	out := map[string]string{}
	for i := 0; i < n; i++ {
		out[fmt.Sprintf("L%d", from+i)] = ofRand(r, from+i, slAlnum)
	}
	return out
}

// slPad is base64-like text of about n bytes, in lines of 76, holding none of the keys.
func slPad(r *rand.Rand, n int) string {
	var b strings.Builder
	for b.Len() < n {
		b.WriteString(ofRand(r, 76, ofB64))
		b.WriteByte('\n')
	}
	return b.String()
}

func slFire(t *testing.T, s Store, event string, p map[string]any) []byte {
	t.Helper()
	if _, ok := p["session_id"]; !ok {
		p["session_id"] = sess
	}
	p["hook_event_name"] = event
	b, _ := json.Marshal(p)
	out, _ := HookChecked(s, event, bytes.NewReader(b), time.Now())
	return out
}

// slGaps are the collection_gap summaries of the session.
func slGaps(t *testing.T, s Store) []string {
	t.Helper()
	var out []string
	for _, e := range entries(t, s, sess) {
		if e.Kind == record.KindCollectionGap {
			out = append(out, e.Summary)
		}
	}
	return out
}

func slNotice(out []byte) string {
	var a struct {
		SystemMessage string `json:"systemMessage"`
	}
	json.Unmarshal(out, &a)
	return a.SystemMessage
}

// (a) 100 legacy keys of the lengths 12..111, as main writes keys.json, and a 4 MB base64-like prompt holding none of
// them: the UserPromptSubmit hook ends in seconds. On ba6a1c8 it ran 58 s with 20 keys and past 300 s with 100.
func TestLegacyKeysUserPromptSubmitFinishesInTime(t *testing.T) {
	r := rand.New(rand.NewSource(3131))
	s := store(t)
	slLegacy(t, s, slKeys(r, 100, 12))
	prompt := slPad(r, 4<<20)
	start := time.Now()
	within(t, 15*time.Second, "the UserPromptSubmit hook, 100 legacy keys, 4 MB", func() {
		slFire(t, s, "UserPromptSubmit", map[string]any{"prompt": prompt})
	})
	t.Logf("took %v", time.Since(start))
}

// (b) The same for the Stop hook with a 4 MB final message (main: 39 s with 100 keys, which this does not have to beat,
// only to stay near).
func TestLegacyKeysStopFinishesInTime(t *testing.T) {
	r := rand.New(rand.NewSource(3132))
	s := store(t)
	slLegacy(t, s, slKeys(r, 100, 12))
	msg := slPad(r, 4<<20)
	start := time.Now()
	within(t, 15*time.Second, "the Stop hook, 100 legacy keys, 4 MB", func() {
		slFire(t, s, "Stop", map[string]any{"last_assistant_message": msg})
	})
	t.Logf("took %v", time.Since(start))
}

// slPlants: a legacy key placed where main found it.
func slPlants(keys map[string]string) map[string]string {
	return map[string]string{
		"whole":     "use " + keys["L20"] + " now",
		"segment":   "see https://h.example/a/" + keys["L30"] + "/x ok",
		"assigned":  "API_TOKEN=" + keys["L40"] + " ok",
		"trailing":  "it is " + keys["L50"] + ".",
		"after-esc": `{"text":"a\n` + keys["L60"] + `"}`,
	}
}

// (c) Over the bound (100 legacy keys, 100 KB of text: 100 lengths x 100 KB is 10 million) a legacy key that is a whole
// token, a path segment, after '=', before a trailing '.', or after an escape is still found by own(), refused in a
// prompt and named. A key glued into a longer token is not required to be found then; under the bound it is.
func TestLegacyKeysFallbackStillFindsWhereMainFound(t *testing.T) {
	r := rand.New(rand.NewSource(3133))
	keys := slKeys(r, 100, 12)
	s := store(t)
	slLegacy(t, s, keys)
	g := loadGuard(s)
	pad := slPad(r, 100<<10)
	for name, plant := range slPlants(keys) {
		t.Run(name, func(t *testing.T) {
			label := map[string]string{"whole": "L20", "segment": "L30", "assigned": "L40", "trailing": "L50", "after-esc": "L60"}[name]
			text := pad + plant + "\n" + pad
			found := false
			for _, m := range g.own(text) {
				if m.RuleID == OwnKeyRule+":"+label {
					found = true
				}
			}
			if !found {
				t.Fatalf("own() does not find the %s key (%s) in a %d-byte text", name, label, len(text))
			}
			if name == "after-esc" {
				return // a raw escape cannot be sent through a prompt: JSON turns it into a newline
			}
			out := slFire(t, s, "UserPromptSubmit", map[string]any{"prompt": text})
			var a struct{ Decision, Reason string }
			if err := json.Unmarshal(out, &a); err != nil || a.Decision != "block" {
				t.Fatalf("a prompt carrying the %s key is not refused (%d-byte answer, decision %q)", name, len(out), a.Decision)
			}
			if !strings.Contains(a.Reason, `"`+label+`"`) {
				t.Errorf("the refusal does not name %s", label)
			}
			for _, part := range []string{keys[label], keys[label][3:13]} {
				if strings.Contains(string(out), part) {
					t.Errorf("the answer holds a part of the %s key", name)
				}
			}
		})
	}
}

func TestLegacyKeysGluedIsFoundUnderTheBoundAndCurrentKeysAlwaysAre(t *testing.T) {
	r := rand.New(rand.NewSource(3134))
	small := store(t)
	few := map[string]string{"L20": ofRand(r, 20, slAlnum), "L30": ofRand(r, 30, slAlnum), "L40": ofRand(r, 40, slAlnum)}
	slLegacy(t, small, few)
	g := loadGuard(small)
	glued := "tok_" + few["L30"] + "~zz and AKIA" + few["L20"] + "x"
	got := map[string]bool{}
	for _, m := range g.own(glued) {
		got[strings.TrimPrefix(m.RuleID, OwnKeyRule+":")] = true
	}
	if !got["L30"] || !got["L20"] {
		t.Errorf("under the bound a legacy key glued inside a token is not found: %v", got)
	}

	// over the bound, with a current key too: the current key is found glued, whatever
	keys := slKeys(r, 100, 12)
	cur := ofRand(r, 28, slAlnum)
	s := store(t)
	slLegacy(t, s, keys)
	if err := AddKey(s, "current", cur, time.Now()); err != nil {
		t.Fatal(err)
	}
	g = loadGuard(s)
	text := slPad(r, 100<<10) + " tok_" + cur + "~zz " + slPad(r, 1<<10)
	found := false
	for _, m := range g.own(text) {
		if m.RuleID == OwnKeyRule+":current" {
			found = true
		}
	}
	if !found {
		t.Errorf("over the bound a key with a current tag, glued inside a token, is not found")
	}
}

// slOver: 8 legacy keys (7 distinct lengths) and 3 current ones; a 700 KB text is 7 x 700 KB = 4.9 million, over the
// bound; 100 KB is 0.7 million, under it.
func slMixed(t *testing.T, r *rand.Rand) (Store, map[string]string) {
	t.Helper()
	s := store(t)
	old := map[string]string{}
	for i, n := range []int{20, 24, 28, 32, 36, 40, 44} {
		old[fmt.Sprintf("old%d", i)] = ofRand(r, n, slAlnum)
	}
	old["old-dup"] = ofRand(r, 28, slAlnum) // the same length as old2
	slLegacy(t, s, old)
	for i := 0; i < 3; i++ {
		if err := AddKey(s, fmt.Sprintf("new%d", i), ofRand(r, 22+i, slAlnum), time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	return s, old
}

const slWant = "8 key(s) registered by an older onedroid: add them again (`onedroid keys list` shows how) to have them found inside longer tokens on large texts."

// (d) Over the bound the hook's output (a systemMessage: the user sees it, the agent's context does not) and the record
// (a collection_gap) carry the notice, with the number of keys and no key; under the bound there is none.
func TestLegacyKeysFallbackSaysSo(t *testing.T) {
	r := rand.New(rand.NewSource(3135))
	for _, event := range []string{"UserPromptSubmit", "Stop"} {
		t.Run(event+"-over", func(t *testing.T) {
			s, old := slMixed(t, r)
			text := slPad(r, 700<<10)
			p := map[string]any{"prompt": text}
			if event == "Stop" {
				p = map[string]any{"last_assistant_message": text}
			}
			out := slFire(t, s, event, p)
			if got := slNotice(out); !strings.Contains(got, slWant) {
				t.Errorf("the hook's output does not carry the notice; systemMessage = %q", got)
			}
			var found bool
			for _, g := range slGaps(t, s) {
				if strings.Contains(g, slWant) {
					found = true
				}
			}
			if !found {
				t.Errorf("no collection_gap carries the notice: %q", slGaps(t, s))
			}
			for label, v := range old {
				for _, part := range []string{v, v[2:14]} {
					if strings.Contains(string(out), part) {
						t.Errorf("the output holds part of the key %s", label)
					}
				}
				nowhere(t, s, v[2:14])
			}
		})
		t.Run(event+"-under", func(t *testing.T) {
			s, old := slMixed(t, r)
			text := slPad(r, 100<<10)
			p := map[string]any{"prompt": text}
			if event == "Stop" {
				p = map[string]any{"last_assistant_message": text}
			}
			out := slFire(t, s, event, p)
			if got := slNotice(out); got != "" {
				t.Errorf("under the bound the hook says %q", got)
			}
			for _, g := range slGaps(t, s) {
				if strings.Contains(g, "older onedroid") {
					t.Errorf("under the bound a collection_gap says: %q", g)
				}
			}
			// and the glued key is found, as before
			g := loadGuard(s)
			ms := g.own(text + " tok_" + old["old3"] + "~zz")
			hit := false
			for _, m := range ms {
				hit = hit || m.RuleID == OwnKeyRule+":old3"
			}
			if !hit {
				t.Errorf("under the bound a glued legacy key is not found")
			}
		})
	}
	t.Run("refused-and-noticed", func(t *testing.T) {
		s, old := slMixed(t, r)
		text := slPad(r, 700<<10) + "\nuse " + old["old4"] + " now\n"
		out := slFire(t, s, "UserPromptSubmit", map[string]any{"prompt": text})
		var a struct {
			Decision, Reason, SystemMessage string
		}
		if err := json.Unmarshal(out, &a); err != nil || a.Decision != "block" || !strings.Contains(a.Reason, `"old4"`) {
			t.Fatalf("not refused naming old4: %v, %q", err, out)
		}
		if !strings.Contains(a.SystemMessage, slWant) {
			t.Errorf("a refused prompt does not carry the notice: %q", a.SystemMessage)
		}
	})
}

// A hook that never meets a legacy key's slow case has no notice: no legacy keys at all, keys all current.
func TestNoNoticeWithoutLegacyKeys(t *testing.T) {
	r := rand.New(rand.NewSource(3136))
	s := store(t)
	for i := 0; i < 20; i++ {
		if err := AddKey(s, fmt.Sprintf("k%d", i), ofRand(r, 20+i, slAlnum), time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	out := slFire(t, s, "UserPromptSubmit", map[string]any{"prompt": slPad(r, 1<<20)})
	if got := slNotice(out); got != "" {
		t.Errorf("no legacy key, yet the hook says %q", got)
	}
	for _, g := range slGaps(t, s) {
		if strings.Contains(g, "older onedroid") {
			t.Errorf("no legacy key, yet a collection_gap says %q", g)
		}
	}
}

// doctor lists the keys to add again, by label (never a value), as a note: it is not a problem with the record.
func TestDoctorListsKeysToAddAgain(t *testing.T) {
	r := rand.New(rand.NewSource(3137))
	s, old := slMixed(t, r)
	rep := Inspect(s, "", "", time.Now())
	var line string
	for _, f := range rep.Findings {
		if strings.Contains(f.Text, "older onedroid") {
			line = f.Text
			if f.Severity != "note" {
				t.Errorf("severity %q, want note", f.Severity)
			}
		}
	}
	if line == "" {
		t.Fatalf("doctor says nothing of the keys to add again: %+v", rep.Findings)
	}
	if !strings.Contains(line, "8 key(s)") {
		t.Errorf("doctor's line has the wrong count: %q", line)
	}
	for label, v := range old {
		if !strings.Contains(line, label) {
			t.Errorf("doctor's line does not name %s: %q", label, line)
		}
		if strings.Contains(line, v[2:14]) {
			t.Errorf("doctor's line holds part of the key %s", label)
		}
	}
	for _, l := range []string{"new0", "new1", "new2"} {
		if strings.Contains(line, l) {
			t.Errorf("doctor's line names the current key %s", l)
		}
	}
	// none to add again, no line
	s2 := store(t)
	if err := AddKey(s2, "fresh", ofRand(r, 24, slAlnum), time.Now()); err != nil {
		t.Fatal(err)
	}
	for _, f := range Inspect(s2, "", "", time.Now()).Findings {
		if strings.Contains(f.Text, "older onedroid") {
			t.Errorf("doctor lists keys to add again with none: %q", f.Text)
		}
	}
}
