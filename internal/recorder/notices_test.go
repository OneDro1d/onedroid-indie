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
)

// told fires one hook and returns what the person is told, and the hook's answer.
func told(t *testing.T, s Store, session, event string, fields map[string]any) (notice, answer string) {
	t.Helper()
	p := map[string]any{"session_id": session}
	for k, v := range fields {
		p[k] = v
	}
	b, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	a, n, err := HookNoticed(s, event, bytes.NewReader(b), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	return n, string(a)
}

// madeUp looks like a token and is none, put together here so that no scanner takes this file for a leak.
func madeUp(c string) string { return "ghp_" + strings.Repeat(c+"1B2c3D4e5", 3) + "f6G7h8" }

func TestAPersonIsToldOfACredential(t *testing.T) {
	s := store(t)
	result := func(tool, text string) map[string]any {
		return map[string]any{"tool_name": tool, "tool_use_id": "t", "tool_response": text}
	}
	n, answer := told(t, s, "one", "PostToolUse", result("Bash", "token: "+madeUp("a")))
	if !strings.Contains(n, "github-token in the result of Bash") || strings.Contains(n, madeUp("a")) || answer != "" {
		t.Errorf("the first: %q, answer %q", n, answer)
	}
	if n, _ := told(t, s, "one", "PostToolUse", result("Read", "another: "+madeUp("b"))); n != "" {
		t.Errorf("the same kind again in the session: %q", n)
	}
	if n, _ := told(t, s, "one", "PreToolUse", map[string]any{"tool_name": "Bash", "tool_use_id": "u", "tool_input": map[string]any{"command": "aws --key AKIA" + "Q3EXAMPL7QWERTYU"}}); !strings.Contains(n, "aws-access-key-id in a call of Bash") {
		t.Errorf("another kind: %q", n)
	}
	if n, _ := told(t, s, "two", "UserPromptSubmit", map[string]any{"prompt": "use " + madeUp("c")}); !strings.Contains(n, "github-token in your prompt") {
		t.Errorf("another session: %q", n)
	}
	if n, _ := told(t, s, "three", "PostToolUse", result("odd\x1b[2J name", "token: "+madeUp("a"))); !strings.Contains(n, "the result of a tool") {
		t.Errorf("a tool's odd name: %q", n)
	}
	if n, _ := told(t, s, "four", "PostToolUse", result("Bash", "nothing here")); n != "" {
		t.Errorf("no credential: %q", n)
	}
}

func TestAPersonIsNotToldTwiceOfARefusalOrAFalsePositive(t *testing.T) {
	s := store(t)
	if err := AddKey(s, "deploy", "an-own-key-of-some-length-93", time.Now()); err != nil {
		t.Fatal(err)
	}
	if n, answer := told(t, s, "one", "UserPromptSubmit", map[string]any{"prompt": "use an-own-key-of-some-length-93"}); n != "" || answer == "" {
		t.Errorf("a refused prompt: %q, answer %q", n, answer)
	}
	// it was refused before, and is not refused in a result
	res := map[string]any{"tool_name": "Bash", "tool_use_id": "t", "tool_response": "it is an-own-key-of-some-length-93"}
	if n, _ := told(t, s, "one", "PostToolUse", res); !strings.Contains(n, "your key deploy in the result of Bash") {
		t.Errorf("an own key in a result: %q", n)
	}
	// a refused call that also holds a credential of a kind that is not refused by itself: the refusal is all that is said
	both := map[string]any{"tool_name": "Bash", "tool_use_id": "v", "tool_input": map[string]any{"command": "an-own-key-of-some-length-93 " + madeUp("d")}}
	if n, answer := told(t, s, "five", "PreToolUse", both); n != "" || answer == "" {
		t.Errorf("a refused call: %q, answer %q", n, answer)
	}
	seen := map[string]any{"tool_name": "Bash", "tool_use_id": "t", "tool_response": "token: " + madeUp("a")}
	if n, _ := told(t, s, "two", "PostToolUse", seen); n == "" {
		t.Fatal("not told")
	}
	as, err := Alerts(s)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := SetAlertStatus(s, as[len(as)-1].AlertID, "false_positive", time.Now()); err != nil {
		t.Fatal(err)
	}
	if n, _ := told(t, s, "three", "PostToolUse", seen); n != "" {
		t.Errorf("a text that a person called a false positive: %q", n)
	}
	other := map[string]any{"tool_name": "Bash", "tool_use_id": "t", "tool_response": "a real one this time: " + madeUp("b")}
	if n, _ := told(t, s, "two", "PostToolUse", other); !strings.Contains(n, "github-token") {
		t.Errorf("another text of that kind, in the session of the false positive: %q", n)
	}
}

func TestAPersonIsToldOfHooksThatAreGone(t *testing.T) {
	s := store(t)
	settings := filepath.Join(t.TempDir(), "settings.json")
	change := map[string]any{"source": "user_settings", "file_path": settings}
	if n, _ := told(t, s, "one", "ConfigChange", change); n != "" {
		t.Errorf("never installed: %q", n)
	}
	if _, err := InstallClaude(s, settings, "/opt/onedroid", time.Now()); err != nil {
		t.Fatal(err)
	}
	all, err := os.ReadFile(settings)
	if err != nil {
		t.Fatal(err)
	}
	without := func(events ...string) {
		t.Helper()
		doc := map[string]any{}
		if err := json.Unmarshal(all, &doc); err != nil {
			t.Fatal(err)
		}
		for _, ev := range events {
			delete(doc["hooks"].(map[string]any), ev)
		}
		b, _ := json.Marshal(doc)
		if err := os.WriteFile(settings, b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	const pause = "a pause or a registered key does not stop a call"
	for _, c := range []struct {
		gone      []string
		want, not string
	}{
		{nil, "", ""},
		{[]string{"PreToolUse", "Stop"}, "hooks for PreToolUse, Stop are gone from " + settings, "every event"},
		{[]string{"SessionEnd"}, "hooks for SessionEnd are gone", pause},
		{ClaudeEvents, "hooks for every event are gone", "SessionEnd"},
	} {
		without(c.gone...)
		for _, event := range []string{"ConfigChange", "SessionStart"} {
			n, _ := told(t, s, "one", event, change)
			if (c.want == "") != (n == "") || !strings.Contains(n, c.want) || c.not != "" && strings.Contains(n, c.not) {
				t.Errorf("%s without %v: %q", event, c.gone, n)
			}
		}
		if n, _ := told(t, s, "one", "Stop", nil); n != "" {
			t.Errorf("at a turn's end: %q", n)
		}
	}
	without("PreToolUse")
	if n, _ := told(t, s, "one", "ConfigChange", change); !strings.Contains(n, pause) {
		t.Errorf("without PreToolUse: %q", n)
	}
	if _, err := UninstallClaude(s, settings); err != nil {
		t.Fatal(err)
	}
	if n, _ := told(t, s, "one", "ConfigChange", change); n != "" {
		t.Errorf("after an uninstall: %q", n)
	}
}
