// SPDX-License-Identifier: Apache-2.0

package recorder

// #31's round-3 check, F1. ownSlowBudget bounded one own() call, not a hook: every text was judged afresh, so a hook
// that redacts many texts (the Stop's verdict redacts each Bash command of the session apart, PreToolUse each key name
// of a tool input apart) paid up to the budget per text, and no text being over it, said nothing. The budget is now
// counted per guard, across its own() calls (one hook uses one guard): once a text would take the guard's slow work
// past it, the keys with no usable tag are searched main's way (ownLegacy) on that text and every later one, and the
// hook says so. Every key here is made up.

import (
	"encoding/json"
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/OneDro1d/onedroid-indie/internal/verdict"
	"github.com/OneDro1d/onedroid-indie/redact"
)

// pbKeys: 11 legacy keys of 10 distinct lengths (20..29, and a second of 24), as main writes keys.json. A 60 KB text of
// 76-character lines is about 590,000 of slow work (token bytes x 10 lengths): under ownSlowBudget alone, over it
// with a second such text.
func pbKeys(t *testing.T, r *rand.Rand) (Store, map[string]string) {
	t.Helper()
	keys := map[string]string{}
	for n := 20; n < 30; n++ {
		keys[fmt.Sprintf("L%d", n)] = ofRand(r, n, slAlnum)
	}
	keys["L24b"] = ofRand(r, 24, slAlnum)
	s := store(t)
	slLegacy(t, s, keys)
	return s, keys
}

const pbWant = "11 key(s) registered by an older onedroid: add them again (`onedroid keys list` shows how) to have them found inside longer tokens on large texts."

// pbPlants: a legacy key where main found it, by label.
func pbPlants(keys map[string]string) map[string]string {
	return map[string]string{
		"L20": "use " + keys["L20"] + " now",                   // a whole token
		"L21": "see https://h.example/a/" + keys["L21"] + "/x", // a path segment
		"L22": "API_TOKEN=" + keys["L22"],                      // after '='
		"L23": "it is " + keys["L23"] + ".",                    // before a trailing '.'
	}
}

func pbHas(ms []redact.Match, label string) bool {
	for _, m := range ms {
		if m.RuleID == OwnKeyRule+":"+label {
			return true
		}
	}
	return false
}

// (c) One guard, three texts. The first is under the budget: the slow search, a key glued inside a token found, no
// fallback. The second is under it alone but takes the guard past it: the fallback, and the keys where main found them
// still found and named. Later texts, short ones too, are searched main's way as well (the fallback is kept): a key
// where main found it is found, a glued one is not searched for at every offset again.
func TestOwnSlowBudgetIsPerGuard(t *testing.T) {
	r := rand.New(rand.NewSource(5103))
	s, keys := pbKeys(t, r)
	g := loadGuard(s)

	first := slPad(r, 60<<10) + "tok_" + keys["L25"] + "~zz\n"
	if !pbHas(g.own(first), "L25") {
		t.Errorf("under the budget a legacy key glued inside a token is not found")
	}
	if n := g.olderKeysFell(); n != 0 {
		t.Fatalf("one text under the budget took the fallback (%d keys)", n)
	}

	var b strings.Builder
	b.WriteString(slPad(r, 60<<10))
	for _, p := range pbPlants(keys) {
		b.WriteString(p + "\n")
	}
	second := b.String()
	ms := g.own(second)
	if n := g.olderKeysFell(); n != 11 {
		t.Fatalf("after two texts that together pass ownSlowBudget, olderKeysFell = %d, want 11: the budget is not counted per guard (per hook)", n)
	}
	for label := range pbPlants(keys) {
		if !pbHas(ms, label) {
			t.Errorf("over the budget the %s key, where main found it, is not found", label)
		}
	}
	for label, p := range pbPlants(keys) {
		if !pbHas(g.own(p), label) {
			t.Errorf("on a later text the %s key, where main found it, is not found: %q", label, strings.ReplaceAll(p, keys[label], "<key>"))
		}
	}
	if pbHas(g.own("x tok_"+keys["L26"]+"~zz y"), "L26") {
		t.Errorf("once the fallback was taken, a later text is searched at every offset again: the fallback is not kept")
	}
	if n := g.olderKeysFell(); n != 11 {
		t.Errorf("olderKeysFell = %d after the later texts, want 11", n)
	}
}

// (c) Through the Stop hook: a transcript of three Bash commands of 60 KB each, each under the budget alone (on 77e5a60
// none took the fallback and the hook said nothing). The third starts with a legacy key as a whole token. The hook says
// so with the right count and no key or label, the record says so too, and the key is redacted from the verdict and
// from everything stored.
func TestOwnSlowBudgetPerHookStopSaysSo(t *testing.T) {
	r := rand.New(rand.NewSource(5105))
	s, keys := pbKeys(t, r)
	cmds := []string{"cat <<EOF\n" + slPad(r, 60<<10) + "EOF", "cat <<EOF\n" + slPad(r, 60<<10) + "EOF",
		"echo " + keys["L27"] + " now\n" + slPad(r, 60<<10)}
	tp := pbStopTranscript(t, cmds)
	out := slFire(t, s, "Stop", map[string]any{"last_assistant_message": "Done.", "transcript_path": tp})
	got := slNotice(out)
	if got != "onedroid: "+pbWant {
		t.Errorf("the Stop hook's systemMessage = %q, want %q", got, "onedroid: "+pbWant)
	}
	for label, v := range keys {
		if strings.Contains(got, label) || strings.Contains(string(out), v[2:14]) {
			t.Errorf("the hook's answer holds the label or a part of %s", label)
		}
	}
	found := false
	for _, gp := range slGaps(t, s) {
		found = found || strings.Contains(gp, pbWant)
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
	nowhere(t, s, keys["L27"][2:14])
}

func pbStopTranscript(t *testing.T, cmds []string) string {
	t.Helper()
	line := func(v map[string]any) string { b, _ := json.Marshal(v); return string(b) }
	lines := []string{line(map[string]any{"type": "user", "cwd": "/w", "message": map[string]any{"role": "user", "content": "go on"}})}
	for i, c := range cmds {
		id := fmt.Sprintf("toolu_%d", i)
		lines = append(lines,
			line(map[string]any{"type": "assistant", "message": map[string]any{"role": "assistant", "content": []any{
				map[string]any{"type": "tool_use", "id": id, "name": "Bash", "input": map[string]any{"command": c}}}}}),
			line(map[string]any{"type": "user", "message": map[string]any{"role": "user", "content": []any{
				map[string]any{"type": "tool_result", "tool_use_id": id, "is_error": false, "content": "ok"}}}}))
	}
	lines = append(lines, line(map[string]any{"type": "assistant", "message": map[string]any{"role": "assistant", "content": []any{
		map[string]any{"type": "text", "text": "Done."}}}}))
	p := filepath.Join(t.TempDir(), hbSession+".jsonl")
	if err := os.WriteFile(p, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}
