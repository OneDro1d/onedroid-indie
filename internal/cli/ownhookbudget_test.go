// SPDX-License-Identifier: Apache-2.0

package cli

// #31's round-3 check. F1: ownSlowBudget bounded one own() call, not a hook, so a hook that redacts many texts (the
// Stop's verdict redacts every Bash command of the session apart; PreToolUse redacts each key name of a tool input
// apart) paid up to the budget per text, past Claude Code's hook timeout, with no notice. F2: the older-keys notice
// replaced the Stop audit's report to the person (both are a systemMessage). These run through the hook command the
// hook binary runs (`onedroid hook claude <event>`), with keys.json as main writes it (no prefix tags). Every key here
// is made up.

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/OneDro1d/onedroid-indie/internal/recorder"
)

const pbAlnum = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789"

func pbRand(r *rand.Rand, n int, alphabet string) string {
	b := make([]byte, n)
	for i := range b {
		b[i] = alphabet[r.Intn(len(alphabet))]
	}
	return string(b)
}

// pbHome is a fresh VALOR_HOME for the hook command.
func pbHome(t *testing.T) recorder.Store {
	t.Helper()
	home := filepath.Join(t.TempDir(), "valor")
	t.Setenv("VALOR_HOME", home)
	t.Setenv("VALOR_CHECKPOINT", "off")
	return recorder.Store{Dir: home}
}

// pbLegacy registers keys as main wrote keys.json: the length and the MACs, no "prefix".
func pbLegacy(t *testing.T, s recorder.Store, keys map[string]string) {
	t.Helper()
	for label, v := range keys {
		if err := recorder.AddKey(s, label, v, time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	p := filepath.Join(s.Dir, "keys.json")
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	var kf map[string]any
	if err := json.Unmarshal(b, &kf); err != nil {
		t.Fatal(err)
	}
	for _, k := range kf["keys"].([]any) {
		delete(k.(map[string]any), "prefix")
	}
	b, _ = json.Marshal(kf)
	if err := os.WriteFile(p, b, 0o600); err != nil {
		t.Fatal(err)
	}
}

// pbKeys: n made-up keys of the lengths from, from+1, ...; labels L<length>.
func pbKeys(r *rand.Rand, n, from int) map[string]string {
	out := map[string]string{}
	for i := 0; i < n; i++ {
		out[fmt.Sprintf("L%d", from+i)] = pbRand(r, from+i, pbAlnum)
	}
	return out
}

// pbWithin fails when f has not returned after d. The hook goes on in the background then; the test has failed.
func pbWithin(t *testing.T, d time.Duration, what string, f func()) time.Duration {
	t.Helper()
	start := time.Now()
	done := make(chan struct{})
	go func() { defer close(done); f() }()
	select {
	case <-done:
	case <-time.After(d):
		t.Fatalf("%s did not return within %v", what, d)
	}
	return time.Since(start)
}

func pbHook(t *testing.T, event string, p map[string]any) []byte {
	t.Helper()
	p["session_id"] = "bbbbbbbb-1111-2222-3333-444444444444"
	p["hook_event_name"] = event
	b, _ := json.Marshal(p)
	var out, errb bytes.Buffer
	if code := run([]string{"hook", "claude", event}, bytes.NewReader(b), &out, &errb); code != 0 {
		t.Fatalf("hook %s: exit %d %s", event, code, errb.String())
	}
	return out.Bytes()
}

func pbAnswer(t *testing.T, out []byte) (a struct{ Decision, Reason, SystemMessage string }) {
	t.Helper()
	if len(bytes.TrimSpace(out)) == 0 {
		return a
	}
	if err := json.Unmarshal(out, &a); err != nil {
		t.Fatalf("the hook's answer is not valid JSON: %v: %q", err, out)
	}
	return a
}

// pbTranscript writes a Claude Code transcript with one Bash call (and its result) per command, then a final text.
func pbTranscript(t *testing.T, cmds []string, final string) string {
	t.Helper()
	line := func(v map[string]any) string { b, _ := json.Marshal(v); return string(b) }
	lines := []string{line(map[string]any{"type": "user", "cwd": "/w", "message": map[string]any{"role": "user", "content": "go on"}})}
	isErr := false
	for i, c := range cmds {
		id := fmt.Sprintf("toolu_%03d", i)
		lines = append(lines,
			line(map[string]any{"type": "assistant", "message": map[string]any{"role": "assistant", "content": []any{
				map[string]any{"type": "tool_use", "id": id, "name": "Bash", "input": map[string]any{"command": c}}}}}),
			line(map[string]any{"type": "user", "message": map[string]any{"role": "user", "content": []any{
				map[string]any{"type": "tool_result", "tool_use_id": id, "is_error": isErr, "content": "ok"}}}}))
	}
	lines = append(lines, line(map[string]any{"type": "assistant", "message": map[string]any{"role": "assistant", "content": []any{
		map[string]any{"type": "text", "text": final}}}}))
	p := filepath.Join(t.TempDir(), "bbbbbbbb-1111-2222-3333-444444444444.jsonl")
	if err := os.WriteFile(p, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

// (a) The Stop hook with 100 keys of 413 to 512 characters as main writes keys.json and a transcript of 50 distinct
// Bash commands of 9,900 bytes (one long token each, holding no key): each command alone is under ownSlowBudget
// (9,900 x 100 lengths = 990,000), all of them 50 times over it. The hook ends within 15 s. On 77e5a60 it took 70 s:
// the budget was counted per text.
func TestStopHookManyCommandsLegacyKeysFinishesInTime(t *testing.T) {
	r := rand.New(rand.NewSource(5101))
	s := pbHome(t)
	keys := pbKeys(r, 100, 413)
	pbLegacy(t, s, keys)
	var cmds []string
	for i := 0; i < 50; i++ {
		cmds = append(cmds, "printf %s "+pbRand(r, 9900-len("printf %s "), pbAlnum))
	}
	tp := pbTranscript(t, cmds, "Done.")
	var out []byte
	took := pbWithin(t, 15*time.Second, "the Stop hook, 100 legacy keys, 50 commands of 9,900 bytes", func() {
		out = pbHook(t, "Stop", map[string]any{"last_assistant_message": "Done.", "transcript_path": tp})
	})
	t.Logf("took %v", took)
	a := pbAnswer(t, out)
	if want := "onedroid: " + recorder.OlderKeysNotice(100); !strings.Contains(a.SystemMessage, want) {
		t.Errorf("the hook took the fallback but does not say so; systemMessage = %q", a.SystemMessage)
	}
	if _, err := os.Stat(filepath.Join(s.Dir, "verdicts")); err != nil {
		t.Errorf("no verdict was saved: %v", err)
	}
}

// (b) The same for PreToolUse: an MCP tool input of 50 distinct key names of 9,900 bytes (the summary redacts each name
// on its own), with the same 100 keys. On 77e5a60 it took 66 s.
func TestPreToolUseManyKeyNamesLegacyKeysFinishesInTime(t *testing.T) {
	r := rand.New(rand.NewSource(5102))
	s := pbHome(t)
	pbLegacy(t, s, pbKeys(r, 100, 413))
	in := map[string]any{}
	for i := 0; i < 50; i++ {
		in[pbRand(r, 9900, pbAlnum)] = i
	}
	var out []byte
	took := pbWithin(t, 15*time.Second, "the PreToolUse hook, 100 legacy keys, 50 key names of 9,900 bytes", func() {
		out = pbHook(t, "PreToolUse", map[string]any{"tool_name": "mcp__x__set", "tool_use_id": "toolu_k", "tool_input": in})
	})
	t.Logf("took %v", took)
	a := pbAnswer(t, out)
	if a.Decision != "" {
		t.Errorf("a tool input holding no key was refused: %q", a.Reason)
	}
	if want := "onedroid: " + recorder.OlderKeysNotice(100); a.SystemMessage != want {
		t.Errorf("systemMessage = %q, want %q", a.SystemMessage, want)
	}
}

// pbAuditStop: a work turn whose final message carries a claims block (whose evidence this session does not have, so the
// audit marks its rows) after pad, with keys registered: legacy ones (true) or the same with current tags (false).
func pbAuditStop(t *testing.T, legacy bool, fixOff bool, pad string, keys map[string]string) []byte {
	t.Helper()
	s := pbHome(t)
	if legacy {
		pbLegacy(t, s, keys)
	} else {
		for label, v := range keys {
			if err := recorder.AddKey(s, label, v, time.Now()); err != nil {
				t.Fatal(err)
			}
		}
	}
	if fixOff {
		var o, e bytes.Buffer
		if code := run([]string{"claims", "fix", "off"}, nil, &o, &e); code != 0 {
			t.Fatalf("claims fix off: %d %s", code, e.String())
		}
	}
	pbHook(t, "SessionStart", map[string]any{"source": "startup"})
	pbHook(t, "UserPromptSubmit", map[string]any{"prompt": "add the parser"})
	pbHook(t, "PreToolUse", map[string]any{"tool_name": "Write", "tool_use_id": "toolu_w", "tool_input": map[string]any{"file_path": "b.go"}})
	return pbHook(t, "Stop", map[string]any{"last_assistant_message": pad + "\nDone.\n```onedroid-claims\n" + cliClaims + "\n```"})
}

// (d) A Stop that takes the fallback AND has a claims audit: the person sees both, the audit first, then the notice on a
// line of its own. A send-back (decision block) keeps its decision and reason, the notice beside them. On 77e5a60 the
// notice replaced the audit.
func TestStopNoticeJoinsTheAudit(t *testing.T) {
	r := rand.New(rand.NewSource(5104))
	keys := map[string]string{}
	for i, n := range []int{20, 24, 28, 32, 36, 40, 44} {
		keys[fmt.Sprintf("old%d", i)] = pbRand(r, n, pbAlnum)
	}
	keys["old-dup"] = pbRand(r, 28, pbAlnum)
	var b strings.Builder
	for b.Len() < 700<<10 { // 7 lengths x 700 KB: over the budget in one text
		b.WriteString(pbRand(r, 76, pbAlnum+"+/"))
		b.WriteByte('\n')
	}
	pad := b.String()
	notice := "onedroid: " + recorder.OlderKeysNotice(8)

	t.Run("audit-message", func(t *testing.T) {
		plain := pbAnswer(t, pbAuditStop(t, false, true, pad, keys))
		if plain.SystemMessage == "" || strings.Contains(plain.SystemMessage, "older onedroid") || !strings.Contains(plain.SystemMessage, "C-001") {
			t.Fatalf("without legacy keys the audit is not the message: %q", plain.SystemMessage)
		}
		out := pbAuditStop(t, true, true, pad, keys)
		a := pbAnswer(t, out)
		if a.Decision != "" || a.Reason != "" {
			t.Errorf("fix off, yet decision %q reason %q", a.Decision, a.Reason)
		}
		if want := plain.SystemMessage + "\n" + notice; a.SystemMessage != want {
			t.Errorf("systemMessage = %q\nwant the audit, then the notice on its own line: %q", a.SystemMessage, want)
		}
		if i, j := strings.Index(a.SystemMessage, "C-001"), strings.Index(a.SystemMessage, notice); i < 0 || j < 0 || i > j {
			t.Errorf("the audit does not come before the notice (audit at %d, notice at %d)", i, j)
		}
		for label, v := range keys {
			if strings.Contains(string(out), v[2:14]) || strings.Contains(a.SystemMessage, label) {
				t.Errorf("the answer holds the key or the label of %s", label)
			}
		}
	})
	t.Run("send-back", func(t *testing.T) {
		plain := pbAnswer(t, pbAuditStop(t, false, false, pad, keys))
		if plain.Decision != "block" || plain.Reason == "" || plain.SystemMessage != "" {
			t.Fatalf("without legacy keys the Stop is not a send-back alone: %+v", plain)
		}
		a := pbAnswer(t, pbAuditStop(t, true, false, pad, keys))
		if a.Decision != plain.Decision || a.Reason != plain.Reason {
			t.Errorf("the send-back changed: decision %q reason %q, want %q %q", a.Decision, a.Reason, plain.Decision, plain.Reason)
		}
		if a.SystemMessage != notice {
			t.Errorf("systemMessage = %q, want the notice %q", a.SystemMessage, notice)
		}
	})
}
