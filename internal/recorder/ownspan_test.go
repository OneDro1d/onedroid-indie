// SPDX-License-Identifier: Apache-2.0

package recorder

import (
	"strings"
	"testing"
	"time"
)

// bearTail is the rest of a bearer token whose first dotted segment is an own key.
var bearTail = strings.Join([]string{"Hx7Lq2Wv", "9Rt4Mz6K"}, "")

// A generic credential with an own key inside it is redacted whole (#18 round 2 check, D2). Hiding
// the own key first put "[REDACTED:own-key]" where the key was, the bearer pattern no longer matched,
// and the rest of the token stayed in the record.
func TestGenericCredentialAroundOwnKeyRedactedWhole(t *testing.T) {
	s := store(t)
	if err := AddKey(s, "work-token", ownKeyV, time.Now()); err != nil {
		t.Fatal(err)
	}
	text := "Authorization: Bearer " + ownKeyV + "." + bearTail
	answer(t, s, "UserPromptSubmit", map[string]any{"prompt": text})
	nowhere(t, s, bearTail)
	nowhere(t, s, ownTail)

	g := loadGuard(s)
	for name, out := range map[string]string{"line": g.line(text), "hide": g.hide(text)} {
		if strings.Contains(out, bearTail) || strings.Contains(out, ownTail) {
			t.Errorf("%s keeps part of the credential: %q", name, out)
		}
	}
	hide, err := HideOwnKeys(s)
	if err != nil {
		t.Fatal(err)
	}
	if out := hide(text); strings.Contains(out, bearTail) || strings.Contains(out, ownTail) {
		t.Errorf("HideOwnKeys keeps part of the credential: %q", out)
	}
}

// The full text mode keeps the whole text, so the same holds there.
func TestGenericCredentialAroundOwnKeyRedactedWholeFullText(t *testing.T) {
	s := store(t)
	if err := AddKey(s, "work-token", ownKeyV, time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := SaveConfig(s, Config{Text: ModeFull}); err != nil {
		t.Fatal(err)
	}
	text := "use Authorization: Bearer " + ownKeyV + "." + bearTail + " for the call"
	answer(t, s, "UserPromptSubmit", map[string]any{"prompt": text})
	nowhere(t, s, bearTail)
	nowhere(t, s, ownTail)
}

// An own key on its own still reads [REDACTED:own-key], with no label, and a generic credential
// elsewhere in the same text is still redacted with its own rule.
func TestOwnKeyAndSeparateGenericKeepTheirMarkers(t *testing.T) {
	s := store(t)
	if err := AddKey(s, "work-token", ownKeyV, time.Now()); err != nil {
		t.Fatal(err)
	}
	g := loadGuard(s)
	out := g.line("key " + ownKeyV + " and AWS_ACCESS_KEY_ID=" + fakeKey)
	if !strings.Contains(out, "key [REDACTED:"+OwnKeyRule+"] and") || strings.Contains(out, "work-token") {
		t.Fatalf("own key marker: %q", out)
	}
	if strings.Contains(out, keyTail) || !strings.Contains(out, "[REDACTED:") {
		t.Fatalf("generic credential: %q", out)
	}
}

// A generic credential keeps the rule that names it when an own key is in the same text (#19
// check, N1): the text is redacted once, so its marker is not redacted again as an assignment.
func TestGenericMarkerUnchangedBesideOwnKey(t *testing.T) {
	s := store(t)
	if err := AddKey(s, "work-token", ownKeyV, time.Now()); err != nil {
		t.Fatal(err)
	}
	g := loadGuard(s)
	without := g.line("AWS_ACCESS_KEY_ID=" + fakeKey)
	with := g.line("key " + ownKeyV + " and AWS_ACCESS_KEY_ID=" + fakeKey)
	if with != "key [REDACTED:"+OwnKeyRule+"] and "+without {
		t.Fatalf("beside an own key %q, alone %q", with, without)
	}
	full := g.cfg
	full.Text = ModeFull
	g.cfg = full
	if got := g.text("key " + ownKeyV + " and AWS_ACCESS_KEY_ID=" + fakeKey); got != with {
		t.Fatalf("full text mode: %q, want %q", got, with)
	}
}

// An own key inside a generic credential is refused and alerted on as the developer's own key (#19
// check, P3). The generic match is the longer span and used to swallow the own key's, so the
// prompt went through and the alert did not name the key.
func TestOwnKeyInsideGenericIsRefusedAndNamed(t *testing.T) {
	for name, text := range map[string]string{
		"bearer":      "Authorization: Bearer " + ownKeyV + "." + bearTail,
		"assignment":  "export API_KEY=" + ownKeyV + "." + bearTail,
		"on its own":  "key " + ownKeyV,
		"in a header": "curl -H 'Authorization: Bearer " + ownKeyV + "' https://api.example.org",
	} {
		s := store(t)
		if err := AddKey(s, "work-token", ownKeyV, time.Now()); err != nil {
			t.Fatal(err)
		}
		out := answer(t, s, "UserPromptSubmit", map[string]any{"prompt": text})
		if !strings.Contains(string(out), `"block"`) {
			t.Errorf("%s: not refused: %q", name, out)
		}
		named := false
		for _, a := range mustAlerts(t, s) {
			if a.RuleID == OwnKeyRule && a.FingerprintName == "work-token" {
				named = true
			}
		}
		if !named {
			t.Errorf("%s: no alert names the own key: %+v", name, mustAlerts(t, s))
		}
		nowhere(t, s, ownTail)
		nowhere(t, s, bearTail)
	}
}

// An own key used as a key NAME in a tool input is hidden too (#19 check, P2): a tool input with
// none of the fields the summary knows is summarised by its key names.
func TestToolInputKeyNamesAreRedacted(t *testing.T) {
	s := store(t)
	if err := AddKey(s, "work-token", ownKeyV, time.Now()); err != nil {
		t.Fatal(err)
	}
	answer(t, s, "PreToolUse", map[string]any{"tool_name": "mcp__x__set", "tool_use_id": "toolu_k",
		"tool_input": map[string]any{ownKeyV: "v", "AWS_ACCESS_KEY_ID=" + fakeKey: "w"}})
	nowhere(t, s, ownTail)
	nowhere(t, s, keyTail)
}
