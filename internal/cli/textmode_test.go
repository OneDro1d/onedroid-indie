// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const cliSession = "aaaaaaaa"

func cliRun(t *testing.T, args ...string) (int, string, string) {
	t.Helper()
	var out, errb bytes.Buffer
	code := run(args, nil, &out, &errb)
	return code, out.String(), errb.String()
}

func textHome(t *testing.T) string {
	t.Helper()
	home := filepath.Join(t.TempDir(), "valor")
	t.Setenv("VALOR_HOME", home)
	t.Setenv("VALOR_CHECKPOINT", "off")
	return home
}

func words(n int) string {
	return strings.TrimSpace(strings.Repeat("lorem ipsum dolor ", n/18+1))[:n]
}

// `onedroid text` with no argument says the current mode and what it means; with an argument it sets it.
func TestTextCommand(t *testing.T) {
	home := textHome(t)
	code, out, errs := cliRun(t, "text")
	if code != 0 || !strings.Contains(out, "Text mode: short") || !strings.Contains(out, "200 characters") {
		t.Fatalf("text: %d %q %q", code, out, errs)
	}
	for mode, want := range map[string]string{"full": "whole text", "hash": "sha256", "short": "200 characters"} {
		code, out, errs = cliRun(t, "text", mode)
		if code != 0 || !strings.Contains(out, "Text mode: "+mode) || !strings.Contains(out, want) {
			t.Fatalf("text %s: %d %q %q", mode, code, out, errs)
		}
		if _, o2, _ := cliRun(t, "text"); !strings.Contains(o2, "Text mode: "+mode) {
			t.Errorf("after text %s, text says %q", mode, o2)
		}
	}
	cliRun(t, "text", "full")
	if !strings.Contains(textOut(t, "text"), "on disk") {
		t.Error("the full mode does not say the whole prompts are kept on disk")
	}
	code, _, errs = cliRun(t, "text", "everything")
	if code != 2 || !strings.Contains(errs, "usage: onedroid text [short|full|hash]") {
		t.Errorf("a bad mode: %d %q", code, errs)
	}
	if _, err := os.Stat(filepath.Join(home, "config.json")); err != nil {
		t.Errorf("no config.json: %v", err)
	}
}

func textOut(t *testing.T, args ...string) string {
	_, out, _ := cliRun(t, args...)
	return out
}

// hash-text on|off keep working, as aliases, and say so; an old config with hash_text true reads as hash.
func TestHashTextIsAnAlias(t *testing.T) {
	home := textHome(t)
	code, out, _ := cliRun(t, "hash-text", "on")
	if code != 0 || !strings.Contains(out, "onedroid text hash") || !strings.Contains(out, "Text mode: hash") {
		t.Fatalf("hash-text on: %d %q", code, out)
	}
	code, out, _ = cliRun(t, "hash-text", "off")
	if code != 0 || !strings.Contains(out, "onedroid text short") || !strings.Contains(out, "Text mode: short") {
		t.Fatalf("hash-text off: %d %q", code, out)
	}
	os.WriteFile(filepath.Join(home, "config.json"), []byte(`{"hash_text":true}`), 0o600)
	if out := textOut(t, "text"); !strings.Contains(out, "Text mode: hash") {
		t.Errorf("an old config reads as %q", out)
	}
	if out := textOut(t, "hash-text"); !strings.Contains(out, "Text mode: hash") {
		t.Errorf("hash-text with no argument: %q", out)
	}
}

// The same prompt, in each of the three modes, through the real command.
func TestThreeModesRecordThePrompt(t *testing.T) {
	long := "Please review clause 7. " + words(1000) + " THE-END"
	for mode, check := range map[string]func(string) bool{
		"short": func(s string) bool {
			return strings.Contains(s, "Please review clause 7.") && !strings.Contains(s, "THE-END") && strings.Contains(s, "…")
		},
		"full": func(s string) bool {
			return strings.Contains(s, "Please review clause 7.") && strings.Contains(s, "THE-END") && !strings.Contains(s, "…")
		},
		"hash": func(s string) bool { return strings.Contains(s, "sha256:") && !strings.Contains(s, "clause 7") },
	} {
		textHome(t)
		cliRun(t, "text", mode)
		cliHook(t, "SessionStart", map[string]any{"source": "startup"})
		cliHook(t, "UserPromptSubmit", map[string]any{"prompt": long})
		_, out, _ := cliRun(t, "show", cliSession)
		var line string
		for _, l := range strings.Split(out, "\n") {
			if strings.Contains(l, "prompt") {
				line = l
			}
		}
		if line == "" || !check(line) {
			t.Errorf("%s: show printed %.300q", mode, out)
		}
	}
}

// A 200 KB prompt in full mode, end to end: recorded, verified, shown, and doctor finds nothing wrong with it.
func TestFullMode200KBEndToEnd(t *testing.T) {
	textHome(t)
	cliRun(t, "text", "full")
	long := "BEGIN " + words(200*1024) + " FINISH"
	cliHook(t, "SessionStart", map[string]any{"source": "startup"})
	cliHook(t, "UserPromptSubmit", map[string]any{"prompt": long})
	cliHook(t, "Stop", map[string]any{"last_assistant_message": "done"})
	cliHook(t, "SessionEnd", map[string]any{"reason": "other"})
	if code, out, errs := cliRun(t, "sessions", "verify", cliSession); code != 0 || !strings.Contains(out, "OK") {
		t.Errorf("sessions verify: %d %.400q %q", code, out, errs)
	}
	if code, out, _ := cliRun(t, "show", cliSession); code != 0 || !strings.Contains(out, "BEGIN") || !strings.Contains(out, "FINISH") {
		t.Errorf("show: %d, %d bytes, no whole prompt", code, len(out))
	}
	_, shortOut, _ := cliRun(t, "doctor", cliSession)
	textHome(t) // a fresh home with the same session in short mode: doctor must say the same as for the 200 KB one
	cliHook(t, "SessionStart", map[string]any{"source": "startup"})
	cliHook(t, "UserPromptSubmit", map[string]any{"prompt": "short"})
	cliHook(t, "Stop", map[string]any{"last_assistant_message": "done"})
	cliHook(t, "SessionEnd", map[string]any{"reason": "other"})
	_, base, _ := cliRun(t, "doctor", cliSession)
	noRecordLine := func(s string) string {
		var keep []string
		for _, l := range strings.Split(s, "\n") {
			if !strings.HasPrefix(l, "Record ") {
				keep = append(keep, l)
			}
		}
		return strings.Join(keep, "\n")
	}
	if noRecordLine(shortOut) != noRecordLine(base) {
		t.Errorf("doctor differs for the 200 KB session:\n%.600s\n--- vs ---\n%.600s", shortOut, base)
	}
}

// With full, a long command is kept whole, so the witness finds it directly (no "only the start" note); in
// short it is still found by its start, as before.
func TestWitnessFindsALongCommandInFullMode(t *testing.T) {
	textHome(t)
	cliRun(t, "text", "full")
	dir := t.TempDir()
	long := "git hash-object " + strings.Repeat("/very/long/path/segment", 20) + "/a.py | sha256sum"
	block := `{"id":"C-001","text":"hashes","kind":"process","evidence":[{"command":"` + long + `","output_sha256":"0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"}]}`
	cliHook(t, "SessionStart", map[string]any{"source": "startup"})
	cliHook(t, "PreToolUse", map[string]any{"tool_name": "Bash", "tool_input": map[string]any{"command": long}})
	cliHook(t, "Stop", map[string]any{"last_assistant_message": "Done.\n```onedroid-claims\n" + block + "\n```"})
	code, out, errs := witnessRun(t, "", "--dir", dir)
	if code != 0 || strings.Contains(out, "no tool call") || !strings.Contains(out, "record #") {
		t.Fatalf("not found: %d %s %s", code, out, errs)
	}
	if strings.Contains(out, "keeps only the start") {
		t.Errorf("full mode still says the record cut the command:\n%s", out)
	}
	if !strings.Contains(out, "/a.py | sha256sum") {
		t.Errorf("the whole command is not shown:\n%s", out)
	}
}

// Help and the init text name the three modes and the default.
func TestHelpAndInitDescribeTheModes(t *testing.T) {
	textHome(t)
	_, help, _ := cliRun(t, "help")
	if !strings.Contains(help, "onedroid text [short|full|hash]") || !strings.Contains(help, "hash-text") {
		t.Errorf("help does not describe `text`: %s", help)
	}
	if strings.Contains(help, "instead of their first 200 characters") {
		t.Errorf("help still describes hash-text as the only option")
	}
	if !strings.Contains(keptOnMachine, "full") || !strings.Contains(keptOnMachine, "short") || !strings.Contains(keptOnMachine, "hash") ||
		!strings.Contains(keptOnMachine, "onedroid text") {
		t.Errorf("init's privacy text: %s", keptOnMachine)
	}
}
