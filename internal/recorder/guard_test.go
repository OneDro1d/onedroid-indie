// SPDX-License-Identifier: Apache-2.0

package recorder

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/OneDro1d/onedroid-indie/record"
)

// A synthetic "own" key: generated-looking, split so this file never holds it whole.
var (
	ownTail = strings.Join([]string{"q8Lz2WkT", "v5Nd7RxY", "3mHc9JpB"}, "")
	ownKeyV = "pww_" + ownTail
)

const sess = "11111111-2222-3333-4444-555555555555"

func answer(t *testing.T, s Store, event string, p map[string]any) []byte {
	t.Helper()
	if _, ok := p["session_id"]; !ok {
		p["session_id"] = sess
	}
	p["hook_event_name"] = event
	b, _ := json.Marshal(p)
	return Hook(s, event, bytes.NewReader(b), time.Now())
}

// nowhere fails when any file under the store holds the tail of a secret.
func nowhere(t *testing.T, s Store, tails ...string) {
	t.Helper()
	filepath.Walk(s.Dir, func(p string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() {
			return nil
		}
		b, _ := os.ReadFile(p)
		for _, tail := range tails {
			if bytes.Contains(b, []byte(tail)) {
				t.Errorf("%s holds a secret's tail", p)
			}
		}
		return nil
	})
}

func mustAlerts(t *testing.T, s Store) []Alert {
	t.Helper()
	as, err := Alerts(s)
	if err != nil {
		t.Fatal(err)
	}
	return as
}

// The developer's own registered key is refused in a prompt by default, with Claude Code's
// documented block answer naming the label and never the value; the alert says blocked; nothing on
// disk holds the key; the record says the prompt was refused.
func TestOwnKeyBlocksPrompt(t *testing.T) {
	s := store(t)
	if err := AddKey(s, "work-token", ownKeyV, time.Now()); err != nil {
		t.Fatal(err)
	}
	out := answer(t, s, "UserPromptSubmit", map[string]any{"prompt": "deploy with " + ownKeyV + " please"})
	var a struct{ Decision, Reason string }
	if err := json.Unmarshal(out, &a); err != nil || a.Decision != "block" {
		t.Fatalf("answer %q: want decision block", out)
	}
	if !strings.Contains(a.Reason, `"work-token"`) || strings.Contains(a.Reason, ownTail) {
		t.Fatalf("reason must name the label and not the value: %q", a.Reason)
	}
	if !strings.Contains(a.Reason, "transcript on disk") {
		t.Fatalf("reason must say the text is still in the transcript (VR-V5): %q", a.Reason)
	}
	as := mustAlerts(t, s)
	if len(as) != 1 || as[0].RuleID != OwnKeyRule || as[0].FingerprintName != "work-token" || !as[0].Blocked || as[0].Source != "prompt" {
		t.Fatalf("alerts %+v", as)
	}
	es := entries(t, s, sess)
	if len(es) != 1 || !strings.HasPrefix(es[0].Summary, "refused: ") || as[0].Sequence != es[0].Sequence {
		t.Fatalf("entry %+v, alert seq %d", es, as[0].Sequence)
	}
	nowhere(t, s, ownTail)
}

// A tool call carrying the own key is denied with PreToolUse's documented answer.
func TestOwnKeyDeniesToolCall(t *testing.T) {
	s := store(t)
	AddKey(s, "work-token", ownKeyV, time.Now())
	out := answer(t, s, "PreToolUse", map[string]any{"tool_name": "Bash", "tool_use_id": "toolu_9",
		"tool_input": map[string]any{"command": "curl -H 'Authorization: Bearer " + ownKeyV + "' https://api.example.org"}})
	var a struct {
		H struct {
			Event    string `json:"hookEventName"`
			Decision string `json:"permissionDecision"`
			Reason   string `json:"permissionDecisionReason"`
		} `json:"hookSpecificOutput"`
	}
	if err := json.Unmarshal(out, &a); err != nil || a.H.Decision != "deny" || a.H.Event != "PreToolUse" {
		t.Fatalf("answer %q: want permissionDecision deny", out)
	}
	if strings.Contains(a.H.Reason, ownTail) {
		t.Fatal("the reason holds the key")
	}
	es := entries(t, s, sess)
	if len(es[0].Hosts) != 1 || es[0].Hosts[0] != "api.example.org" {
		t.Fatalf("hosts %v", es[0].Hosts)
	}
	nowhere(t, s, ownTail)
}

// A generic credential raises an alert and lets the call through by default; with block --all on it
// is refused.
func TestGenericKeyAlertsThenBlocksWithAll(t *testing.T) {
	s := store(t)
	in := map[string]any{"tool_name": "Bash", "tool_input": map[string]any{"command": "export AWS_ACCESS_KEY_ID=" + fakeKey}}
	if out := answer(t, s, "PreToolUse", in); !onlyTold(out) {
		t.Fatalf("blocking off: want a message to the person and nothing else, got %q", out)
	}
	as := mustAlerts(t, s)
	if len(as) == 0 || as[0].Blocked || as[0].FingerprintName != "" {
		t.Fatalf("alerts %+v", as)
	}
	if err := SaveConfig(s, Config{BlockAll: true}); err != nil {
		t.Fatal(err)
	}
	in = map[string]any{"tool_name": "Bash", "tool_input": map[string]any{"command": "export AWS_ACCESS_KEY_ID=" + fakeKey}}
	if out := answer(t, s, "PreToolUse", in); !bytes.Contains(out, []byte(`"deny"`)) {
		t.Fatalf("block --all on: want deny, got %q", out)
	}
	nowhere(t, s, keyTail)
}

// onlyTold: the hook's answer is a message to the person (notices.go) and decides nothing.
func onlyTold(answer []byte) bool {
	var m map[string]any
	if json.Unmarshal(answer, &m) != nil || len(m) != 1 {
		return false
	}
	text, _ := m["systemMessage"].(string)
	return strings.Contains(text, "a credential was seen and not refused")
}

// A tool result carrying a credential is never refused (the call already ran) but raises an alert.
func TestToolResultAlertsOnly(t *testing.T) {
	s := store(t)
	AddKey(s, "work-token", ownKeyV, time.Now())
	out := answer(t, s, "PostToolUse", map[string]any{"tool_name": "Read", "tool_response": map[string]any{"content": "TOKEN=" + ownKeyV}})
	if !onlyTold(out) {
		t.Fatalf("PostToolUse must only tell the person: %q", out)
	}
	as := mustAlerts(t, s)
	if len(as) != 1 || as[0].Source != "tool_result" || as[0].FingerprintName != "work-token" || as[0].Blocked {
		t.Fatalf("alerts %+v", as)
	}
	nowhere(t, s, ownTail)
}

// After a pause every tool call of that session is denied until a person resumes; pause and resume
// are entries; another session is unaffected.
func TestPauseHoldsUntilResume(t *testing.T) {
	s := store(t)
	answer(t, s, "SessionStart", map[string]any{"source": "startup"})
	if err := Pause(s, sess, "checking a deploy", time.Now()); err != nil {
		t.Fatal(err)
	}
	ls := map[string]any{"tool_name": "Bash", "tool_input": map[string]any{"command": "ls"}}
	for i := 0; i < 2; i++ {
		if out := answer(t, s, "PreToolUse", ls); !bytes.Contains(out, []byte(`"deny"`)) || !bytes.Contains(out, []byte("paused")) {
			t.Fatalf("paused call %d: %q", i, out)
		}
	}
	other := map[string]any{"session_id": "99999999-2222-3333-4444-555555555555", "tool_name": "Bash", "tool_input": map[string]any{"command": "ls"}}
	if out := answer(t, s, "PreToolUse", other); len(out) != 0 {
		t.Fatalf("another session must not be paused: %q", out)
	}
	if ok, err := Resume(s, sess, time.Now()); !ok || err != nil {
		t.Fatalf("resume %v %v", ok, err)
	}
	if out := answer(t, s, "PreToolUse", ls); len(out) != 0 {
		t.Fatalf("after resume: %q", out)
	}
	var kinds []record.Kind
	for _, e := range entries(t, s, sess) {
		kinds = append(kinds, e.Kind)
		if err := record.ValidateEntry(e); err != nil {
			t.Fatalf("invalid entry %+v: %v", e, err)
		}
	}
	want := []record.Kind{record.KindSessionStart, record.KindPause, record.KindToolCall, record.KindToolCall, record.KindResume, record.KindToolCall}
	if len(kinds) != len(want) {
		t.Fatalf("kinds %v, want %v", kinds, want)
	}
	for i := range want {
		if kinds[i] != want[i] {
			t.Fatalf("kinds %v, want %v", kinds, want)
		}
	}
}

// An unreadable pause file is still a pause: nothing resumes on its own.
func TestBrokenPauseFileStillPauses(t *testing.T) {
	s := store(t)
	answer(t, s, "SessionStart", map[string]any{})
	os.WriteFile(pausedPath(s, sess), []byte("{not json"), 0o600)
	if out := answer(t, s, "PreToolUse", map[string]any{"tool_name": "Bash", "tool_input": map[string]any{"command": "ls"}}); !bytes.Contains(out, []byte(`"deny"`)) {
		t.Fatalf("want deny, got %q", out)
	}
}

// keys.json holds labels, a salt and HMACs, never a value; remove forgets the key.
func TestKeysFileHoldsNoValue(t *testing.T) {
	s := store(t)
	if err := AddKey(s, "work-token", ownKeyV+"\n", time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := AddKey(s, "bad label", ownKeyV, time.Now()); err == nil {
		t.Fatal("a label with a space must be refused")
	}
	if err := AddKey(s, "short", "abc", time.Now()); err == nil {
		t.Fatal("a too-short key must be refused")
	}
	b, _ := os.ReadFile(keysPath(s))
	if bytes.Contains(b, []byte(ownTail)) {
		t.Fatal("keys.json holds the value")
	}
	if fi, _ := os.Stat(keysPath(s)); fi.Mode().Perm() != 0o600 {
		t.Fatalf("keys.json mode %v", fi.Mode().Perm())
	}
	labels, _, _ := KeyLabels(s)
	if len(labels) != 1 || labels[0] != "work-token" {
		t.Fatalf("labels %v", labels)
	}
	if ok, _ := RemoveKey(s, "work-token"); !ok {
		t.Fatal("remove")
	}
	if out := answer(t, s, "UserPromptSubmit", map[string]any{"prompt": "x " + ownKeyV}); len(out) != 0 {
		t.Fatalf("a removed key must not block: %q", out)
	}
}

// The own key inside KEY=value, a URL query and before a full stop is still found.
func TestOwnKeyFoundInsideTokens(t *testing.T) {
	s := store(t)
	AddKey(s, "work-token", ownKeyV, time.Now())
	g := loadGuard(s)
	for _, text := range []string{"TOKEN=" + ownKeyV, "https://x.example/?k=" + ownKeyV, "the key is " + ownKeyV + ".",
		"https://hooks.example.com/services/" + ownKeyV, "https://hooks.example.com/" + ownKeyV + "/send", "/home/u/" + ownKeyV + ".txt"} {
		if len(g.own(text)) != 1 {
			t.Errorf("not found in %q", strings.ReplaceAll(text, ownTail, "…"))
		}
		if strings.Contains(g.line(text), ownTail) {
			t.Errorf("line() kept the key")
		}
	}
	// A longer token that holds the key is found, the key's span and no more (the checks of #26, P3: a key glued into
	// a longer token was kept whole; this line used to require that it not be found). The match is exact: the key
	// with one character changed, or cut short, is not found.
	if ms := g.own("pww_" + ownTail + "Z"); len(ms) != 1 || ms[0].Start != 0 || ms[0].End != len(ownKeyV) {
		t.Errorf("the key inside a longer token: %+v", ms)
	}
	if len(g.own("pww_"+ownTail[:len(ownTail)-1]+"Z")) != 0 || len(g.own("pww_"+ownTail[:len(ownTail)-1])) != 0 {
		t.Error("a token that is not the key matches")
	}
}

// The hooks check raw JSON, where a key at the start of a line follows an escape ("\n", "\t",
// "'"): the escape's letter must not hide it.
func TestOwnKeyAfterJSONEscape(t *testing.T) {
	s := store(t)
	AddKey(s, "work-token", ownKeyV, time.Now())
	g := loadGuard(s)
	for _, raw := range []string{`{"command":"echo start\n` + ownKeyV + `\nend"}`, `{"c":"a\t` + ownKeyV + `"}`, "{\"c\":\"\\" + "u0027" + ownKeyV + "\\" + "u0027\"}"} {
		if len(g.own(raw)) != 1 {
			t.Errorf("not found in %q", strings.ReplaceAll(raw, ownTail, "…"))
		}
	}
	out := answer(t, s, "PreToolUse", map[string]any{"tool_name": "Bash", "tool_use_id": "toolu_e",
		"tool_input": map[string]any{"command": "cat <<EOF\n" + ownKeyV + "\nEOF"}})
	if !strings.Contains(string(out), `"permissionDecision":"deny"`) {
		t.Fatalf("a multi-line command carrying the own key was not refused: %s", out)
	}
	es := entries(t, s, "1111")
	if strings.Contains(es[len(es)-1].Summary, ownTail) {
		t.Fatal("summary kept the key")
	}
}

// Every summary hides the developer's own keys, not only those of the events that can refuse:
// the agent quoting a registered key in its last message must not put it on disk (live session
// 9a9a9a9a…01e0, 10 Nov: the Stop entry held it).
func TestOwnKeyHiddenInEverySummary(t *testing.T) {
	s := store(t)
	AddKey(s, "work-token", ownKeyV, time.Now())
	fire(t, s, "Stop", map[string]any{"last_assistant_message": "Refused, because the command held `" + ownKeyV + "`."})
	fire(t, s, "PostToolUseFailure", map[string]any{"tool_name": "Bash", "tool_use_id": "toolu_f", "error": "bad token " + ownKeyV})
	fire(t, s, "PermissionDenied", map[string]any{"tool_name": "Bash", "reason": "held " + ownKeyV})
	fire(t, s, "ConfigChange", map[string]any{"source": "user_settings", "file_path": "/x/" + ownKeyV + "/settings.json"})
	for _, e := range entries(t, s, "1111") {
		if strings.Contains(e.Summary, ownTail) {
			t.Errorf("%s summary kept the own key", e.Kind)
		}
	}
	if gs := gapsOf(entries(t, s, "1111")); len(gs) != 0 {
		t.Errorf("gaps %q", gs)
	}
}

// Unreadable keys are said on the events that check content, not on every hook.
func TestBrokenKeysGapOnlyOnCheckedEvents(t *testing.T) {
	s := store(t)
	os.MkdirAll(s.Dir, 0o700)
	os.WriteFile(filepath.Join(s.Dir, "keys.json"), []byte("{not json"), 0o600)
	fire(t, s, "Stop", map[string]any{"last_assistant_message": "done"})
	fire(t, s, "SessionEnd", map[string]any{"reason": "exit"})
	if gs := gapsOf(entries(t, s, "1111")); len(gs) != 0 {
		t.Fatalf("gaps on unchecked events: %q", gs)
	}
	fire(t, s, "PreToolUse", map[string]any{"tool_name": "Bash", "tool_use_id": "toolu_1", "tool_input": map[string]any{"command": "ls"}})
	if gs := gapsOf(entries(t, s, "1111")); len(gs) != 1 || !strings.Contains(gs[0], "own keys not checked") {
		t.Fatalf("gaps %q", gs)
	}
}

// Status changes are new lines; the first line is never edited.
func TestAlertStatusIsAppended(t *testing.T) {
	s := store(t)
	answer(t, s, "UserPromptSubmit", map[string]any{"prompt": "id " + fakeKey})
	as := mustAlerts(t, s)
	if len(as) != 1 {
		t.Fatalf("alerts %+v", as)
	}
	before, _ := os.ReadFile(alertsPath(s))
	if _, err := SetAlertStatus(s, as[0].AlertID[:8], "false_positive", time.Now()); err != nil {
		t.Fatal(err)
	}
	after, _ := os.ReadFile(alertsPath(s))
	if !bytes.HasPrefix(after, before) {
		t.Fatal("the first line was edited")
	}
	if got := mustAlerts(t, s); got[0].Status != "false_positive" {
		t.Fatalf("status %q", got[0].Status)
	}
}

// Running init again puts "onFailure": "block" back where a hook can refuse, and nowhere else; the user's own hooks and
// other fields stay as they are.
func TestInstallAgainPutsTheRefusalBack(t *testing.T) {
	s := Store{Dir: t.TempDir()}
	settings := filepath.Join(t.TempDir(), "settings.json")
	now := time.Now()
	if _, err := InstallClaude(s, settings, "/opt/onedroid", now); err != nil {
		t.Fatal(err)
	}
	whole, err := os.ReadFile(settings)
	if err != nil {
		t.Fatal(err)
	}
	if n := bytes.Count(whole, []byte(`"onFailure": "block"`)); n != 2 {
		t.Fatalf("%d hooks refuse after the install, want 2:\n%s", n, whole)
	}
	for name, change := range map[string]func(hook map[string]any){
		"taken out": func(h map[string]any) { delete(h, "onFailure") },
		"allow":     func(h map[string]any) { h["onFailure"] = "allow" },
	} {
		doc := map[string]any{}
		if err := json.Unmarshal(whole, &doc); err != nil {
			t.Fatal(err)
		}
		hooks := doc["hooks"].(map[string]any)
		for _, ev := range []string{"PreToolUse", "UserPromptSubmit"} {
			g := hooks[ev].([]any)[0].(map[string]any)
			h := g["hooks"].([]any)[0].(map[string]any)
			change(h)
			h["timeout"] = 7
			g["hooks"] = append(g["hooks"].([]any), map[string]any{"type": "command", "command": "my-own"})
		}
		b, _ := json.Marshal(doc)
		if err := os.WriteFile(settings, b, 0o600); err != nil {
			t.Fatal(err)
		}
		added, err := InstallClaude(s, settings, "/opt/onedroid", now)
		if err != nil || len(added) != 2 {
			t.Fatalf("%s: init again changed %v, %v", name, added, err)
		}
		after, _ := os.ReadFile(settings)
		if bytes.Count(after, []byte(`"onFailure": "block"`)) != 2 || bytes.Count(after, []byte(`"onFailure"`)) != 2 ||
			bytes.Count(after, []byte(`"timeout": 7`)) != 2 || bytes.Count(after, []byte("my-own")) != 2 {
			t.Errorf("%s: after init again:\n%s", name, after)
		}
		if added, err := InstallClaude(s, settings, "/opt/onedroid", now); err != nil || len(added) != 0 {
			t.Errorf("%s: a third init changed %v, %v", name, added, err)
		}
	}
}

// The blocking hooks are installed to fail closed; the recording-only ones are not.
func TestInstallFailClosed(t *testing.T) {
	s := store(t)
	settings := filepath.Join(t.TempDir(), "settings.json")
	if _, err := InstallClaude(s, settings, "/opt/bin/valor", time.Now()); err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Hooks map[string][]struct {
			Hooks []map[string]any `json:"hooks"`
		} `json:"hooks"`
	}
	b, _ := os.ReadFile(settings)
	json.Unmarshal(b, &doc)
	for ev, groups := range doc.Hooks {
		of := groups[0].Hooks[0]["onFailure"]
		if failClosed[ev] && of != "block" {
			t.Errorf("%s: onFailure %v, want block", ev, of)
		}
		if !failClosed[ev] && of != nil {
			t.Errorf("%s: onFailure %v, want none", ev, of)
		}
	}
	if removed, err := UninstallClaude(s, settings); err != nil || len(removed) != len(ClaudeEvents) {
		t.Fatalf("uninstall %v %v", removed, err)
	}
}

// A token at the start of a line of a written file, a script or a file that was read: the hook's payload is JSON, where that
// line break is an escape. It is refused with block --all on, and raises an alert without it.
func TestATokenAtTheStartOfALineIsSeen(t *testing.T) {
	token := "gh" + "p_" + strings.Repeat("a1B2c3", 6)
	for _, block := range []bool{true, false} {
		s := store(t)
		if err := SaveConfig(s, Config{BlockAll: block}); err != nil {
			t.Fatal(err)
		}
		n := 0
		for tool, in := range map[string]map[string]any{
			"Write": {"file_path": "/w/.env", "content": "# keys\n" + token + "\n"},
			"Edit":  {"file_path": "/w/.env", "old_string": "x", "new_string": "\t" + token},
			"Bash":  {"command": "cat > t <<'E'\n" + token + "\nE"},
		} {
			out := answer(t, s, "PreToolUse", map[string]any{"tool_name": tool, "tool_use_id": "toolu_" + tool, "tool_input": in})
			if denied := strings.Contains(string(out), `"deny"`); denied != block {
				t.Errorf("%s, block --all %v: %q", tool, block, out)
			}
			n++
			as, err := Alerts(s)
			if err != nil || len(as) != n || as[n-1].RuleID != "github-token" {
				t.Errorf("%s, block --all %v: alerts %+v %v", tool, block, as, err)
			}
		}
		fire(t, s, "PostToolUse", map[string]any{"tool_name": "Read", "tool_response": map[string]any{"content": "a\n" + token}})
		if as, _ := Alerts(s); len(as) != n+1 {
			t.Errorf("a file that was read, block --all %v: %d alerts, want %d", block, len(as), n+1)
		}
	}
}
