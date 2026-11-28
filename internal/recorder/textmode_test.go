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

// The record keeps text in one of three modes (config "text_mode"): short (the default, the first 200
// characters), full (the whole text) and hash (only its sha256).

const modeSession = "7e47e47e-0000-4000-8000-000000000042"

// a GitHub-token-shaped secret, built here so the file never holds it whole
var modeSecret = "ghp_" + strings.Repeat("Qw8Zr3Lk", 5)[:36]

func setConfigJSON(t *testing.T, s Store, raw string) {
	t.Helper()
	if err := os.MkdirAll(s.Dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(configPath(s), []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}
}

func modeFire(t *testing.T, s Store, event string, kv ...any) {
	t.Helper()
	p := map[string]any{"session_id": modeSession}
	for i := 0; i+1 < len(kv); i += 2 {
		p[kv[i].(string)] = kv[i+1]
	}
	fire(t, s, event, p)
}

func summaryOf(t *testing.T, s Store, kind record.Kind) string {
	t.Helper()
	for _, e := range entries(t, s, modeSession) {
		if e.Kind == kind {
			return e.Summary
		}
	}
	t.Fatalf("no %s entry", kind)
	return ""
}

// words is n characters of single-spaced text.
func words(n int) string {
	return strings.TrimSpace(strings.Repeat("lorem ipsum dolor ", n/18+1))[:n]
}

// Default: the first 200 characters, then the marker.
func TestTextModeDefaultIsShort(t *testing.T) {
	s := store(t)
	long := words(3000)
	modeFire(t, s, "SessionStart", "source", "startup")
	modeFire(t, s, "UserPromptSubmit", "prompt", long)
	got := summaryOf(t, s, record.KindPrompt)
	if got != "prompt: "+long[:200]+"…" {
		t.Errorf("default summary = %q", got)
	}
}

// Full: the whole text of a prompt, a tool input, the agent's message, an error and a denial reason.
func TestTextModeFullKeepsWholeText(t *testing.T) {
	s := store(t)
	setConfigJSON(t, s, `{"text_mode":"full"}`)
	long := words(5000)
	modeFire(t, s, "SessionStart", "source", "startup")
	modeFire(t, s, "UserPromptSubmit", "prompt", long)
	modeFire(t, s, "PreToolUse", "tool_name", "Bash", "tool_use_id", "t1", "tool_input", map[string]any{"command": "echo " + long})
	modeFire(t, s, "PostToolUseFailure", "tool_name", "Bash", "tool_use_id", "t1", "error", "boom "+long)
	modeFire(t, s, "PermissionDenied", "tool_name", "Bash", "tool_use_id", "t2", "reason", "no "+long)
	modeFire(t, s, "Stop", "last_assistant_message", "answer "+long)
	seen := map[record.Kind]bool{}
	for _, e := range entries(t, s, modeSession) {
		seen[e.Kind] = true
		ok := true
		switch e.Kind {
		case record.KindPrompt:
			ok = e.Summary == "prompt: "+long
		case record.KindToolCall:
			ok = e.Summary == "Bash: echo "+long
		case record.KindToolFailure:
			ok = strings.HasSuffix(e.Summary, "boom "+long)
		case record.KindPermissionDenied:
			ok = strings.HasSuffix(e.Summary, "reason=no "+long)
		case record.KindAssistantMessage:
			ok = strings.HasSuffix(e.Summary, "answer "+long)
		}
		if !ok {
			t.Errorf("%s kept %d characters, want the whole text", e.Kind, len(e.Summary))
		}
		if err := record.ValidateEntryMax(e, FullTextRunes+4096); err != nil {
			t.Errorf("%s entry: %v", e.Kind, err)
		}
	}
	for _, k := range []record.Kind{record.KindPrompt, record.KindToolCall, record.KindToolFailure, record.KindPermissionDenied, record.KindAssistantMessage} {
		if !seen[k] {
			t.Errorf("no %s entry", k)
		}
	}
}

// Full still redacts: a secret at any position is replaced, never kept, never on disk.
func TestTextModeFullRedactsAtAnyPosition(t *testing.T) {
	for _, at := range []int{0, 150, 195, 199, 205, 400, 60000, 150000} {
		s := store(t)
		setConfigJSON(t, s, `{"text_mode":"full"}`)
		prompt := words(at) + " " + modeSecret + " " + words(200000-at)
		modeFire(t, s, "SessionStart", "source", "startup")
		modeFire(t, s, "UserPromptSubmit", "prompt", prompt)
		modeFire(t, s, "PreToolUse", "tool_name", "Bash", "tool_use_id", "t1", "tool_input", map[string]any{"command": "curl -H 'x: " + modeSecret + "' " + words(3000)})
		for _, k := range []record.Kind{record.KindPrompt, record.KindToolCall} {
			got := summaryOf(t, s, k)
			if strings.Contains(got, modeSecret[4:20]) {
				t.Fatalf("secret at %d kept in the %s summary", at, k)
			}
			if !strings.Contains(got, "[REDACTED") {
				t.Errorf("secret at %d: no redaction marker in the %s summary", at, k)
			}
		}
		if got := summaryOf(t, s, record.KindPrompt); len(got) < 190000 {
			t.Errorf("secret at %d: summary has only %d characters", at, len(got))
		}
		nowhere(t, s, modeSecret[4:20])
	}
}

// A registered own key is hidden in full mode too, at a position past 200 characters.
func TestTextModeFullHidesOwnKeyPast200(t *testing.T) {
	s := store(t)
	setConfigJSON(t, s, `{"text_mode":"full"}`)
	if err := AddKey(s, "work-token", ownKeyV, time.Now()); err != nil {
		t.Fatal(err)
	}
	modeFire(t, s, "UserPromptSubmit", "prompt", words(5000)+" "+ownKeyV+" "+words(500))
	got := summaryOf(t, s, record.KindPrompt)
	if strings.Contains(got, ownTail) || !strings.Contains(got, "[REDACTED:own-key]") {
		t.Errorf("own key not hidden: %.60q", got)
	}
	nowhere(t, s, ownTail)
}

// The alert excerpt of a credential stays a short window in short and full, and is empty in hash.
func TestTextModeAlertExcerpt(t *testing.T) {
	for cfg, wantExcerpt := range map[string]bool{`{}`: true, `{"text_mode":"full"}`: true, `{"text_mode":"hash"}`: false, `{"hash_text":true}`: false} {
		s := store(t)
		setConfigJSON(t, s, cfg)
		modeFire(t, s, "UserPromptSubmit", "prompt", words(1000)+" the key "+modeSecret+" ok "+words(1000))
		as := mustAlerts(t, s)
		if len(as) != 1 {
			t.Fatalf("%s: %d alerts", cfg, len(as))
		}
		x := as[0].ExcerptRedacted
		if (x != "") != wantExcerpt || len(x) > 300 || strings.Contains(x, modeSecret[4:20]) {
			t.Errorf("%s: excerpt %q", cfg, x)
		}
	}
}

// Hash keeps only the sha256; an old config (hash_text true) still reads as hash; where both are set the
// more private one wins; a mode this binary does not know is read as hash, never as more text.
func TestTextModeHashAndOldConfig(t *testing.T) {
	long := words(3000)
	for _, cfg := range []string{`{"text_mode":"hash"}`, `{"hash_text":true}`, `{"text_mode":"full","hash_text":true}`,
		`{"text_mode":"hash","hash_text":true}`, `{"text_mode":"none-of-the-above"}`} {
		s := store(t)
		setConfigJSON(t, s, cfg)
		modeFire(t, s, "UserPromptSubmit", "prompt", long)
		if got := summaryOf(t, s, record.KindPrompt); got != "prompt: "+TextHash(long) {
			t.Errorf("%s: summary %q", cfg, got)
		}
	}
}

// What the config says, for the commands to print and for an old binary: hash_text stays true for hash,
// and is never true for full, so an old binary reads full as short (less text), never as more.
func TestTextModeConfigValues(t *testing.T) {
	cases := []struct {
		raw  string
		mode string
	}{{`{}`, "short"}, {`{"text_mode":"short"}`, "short"}, {`{"text_mode":"full"}`, "full"},
		{`{"hash_text":true}`, "hash"}, {`{"text_mode":"hash"}`, "hash"}, {`{"text_mode":"full","hash_text":true}`, "hash"}}
	for _, c := range cases {
		s := store(t)
		setConfigJSON(t, s, c.raw)
		if got := LoadConfig(s).TextMode(); got != c.mode {
			t.Errorf("%s reads as %q, want %q", c.raw, got, c.mode)
		}
	}
	s := store(t)
	for _, mode := range []string{"full", "hash", "short"} {
		c := LoadConfig(s)
		if err := c.SetTextMode(mode); err != nil {
			t.Fatal(err)
		}
		if err := SaveConfig(s, c); err != nil {
			t.Fatal(err)
		}
		b, _ := os.ReadFile(configPath(s))
		oldBinaryHashes := strings.Contains(string(b), `"hash_text": true`)
		if oldBinaryHashes != (mode == "hash") || LoadConfig(s).TextMode() != mode {
			t.Errorf("after %s the config is %s", mode, b)
		}
	}
	if err := (&Config{}).SetTextMode("everything"); err == nil {
		t.Error("an unknown mode was accepted")
	}
}

// A 200 KB prompt in full mode: recorded whole, valid, signed, and readable back.
func TestTextModeFull200KB(t *testing.T) {
	s := store(t)
	setConfigJSON(t, s, `{"text_mode":"full"}`)
	long := words(200 * 1024)
	modeFire(t, s, "SessionStart", "source", "startup")
	modeFire(t, s, "UserPromptSubmit", "prompt", long)
	modeFire(t, s, "Stop", "last_assistant_message", "done")
	modeFire(t, s, "SessionEnd")
	if got := summaryOf(t, s, record.KindPrompt); got != "prompt: "+long {
		t.Fatalf("kept %d of %d characters", len(got), len(long))
	}
	ss, err := Find(s, modeSession)
	if err != nil {
		t.Fatal(err)
	}
	if v, err := VerifySession(s, ss, ""); err != nil || !v.OK() {
		t.Errorf("verify = %+v %v", v, err)
	}
	if n := len(entries(t, s, modeSession)); n < 4 {
		t.Errorf("only %d entries read back", n)
	}
}

// A text longer than the full limit is cut with the marker, and the record stays readable.
func TestTextModeFullLimit(t *testing.T) {
	s := store(t)
	setConfigJSON(t, s, `{"text_mode":"full"}`)
	modeFire(t, s, "UserPromptSubmit", "prompt", words(FullTextRunes+5000))
	modeFire(t, s, "Stop", "last_assistant_message", "done")
	got := summaryOf(t, s, record.KindPrompt)
	if !strings.HasSuffix(got, "…") || len([]rune(got)) > FullTextRunes+100 {
		t.Errorf("a prompt past the limit kept %d characters", len([]rune(got)))
	}
	if n := len(entries(t, s, modeSession)); n != 2 {
		t.Errorf("%d entries read back, want 2", n)
	}
}

// A text over 1 MiB with no white space keeps its summary in a home with own keys (the cut is at a
// token boundary, not "nothing").
func TestLongTextWithoutSpacesKeepsItsSummary(t *testing.T) {
	for _, mode := range []string{"short", "full"} {
		s := store(t)
		setConfigJSON(t, s, `{"text_mode":"`+mode+`"}`)
		if err := AddKey(s, "work-token", ownKeyV, time.Now()); err != nil {
			t.Fatal(err)
		}
		modeFire(t, s, "SessionStart", "source", "startup")
		modeFire(t, s, "UserPromptSubmit", "prompt", strings.Repeat("A", 2<<20))
		modeFire(t, s, "PreToolUse", "tool_name", "Bash", "tool_use_id", "t1", "tool_input", map[string]any{"command": "echo " + strings.Repeat("c", 2<<20)})
		modeFire(t, s, "PostToolUseFailure", "tool_name", "Bash", "tool_use_id", "t1", "error", `{"a":"`+strings.Repeat("b", 2<<20)+`"}`)
		for k, want := range map[record.Kind]string{record.KindPrompt: "AAAAAAAAAA", record.KindToolCall: "cccccccccc", record.KindToolFailure: "bbbbbbbbbb"} {
			if got := summaryOf(t, s, k); !strings.Contains(got, want) {
				t.Errorf("%s mode: %s summary lost its text: %.80q", mode, k, got)
			}
		}
	}
}

// An alert's excerpt never shows part of an own key that straddles the 1 MiB scan bound right
// after a credential the scan did find.
func TestAlertExcerptKeepsNoPartOfAStraddlingOwnKey(t *testing.T) {
	// longer than the excerpt's 40-character window, so the window ends inside it
	longKey := "pww_" + strings.Repeat(ownTail[:8], 9)
	for head := maxScan - 400; head < maxScan; head += 8 {
		s := store(t)
		if err := AddKey(s, "work-token", longKey, time.Now()); err != nil {
			t.Fatal(err)
		}
		pre := "hello" + strings.Repeat(" ", head-len("hello")-len(modeSecret)-1) + modeSecret + " "
		modeFire(t, s, "SessionStart", "source", "startup")
		modeFire(t, s, "UserPromptSubmit", "prompt", pre+longKey+" tail")
		modeFire(t, s, "PostToolUse", "tool_name", "Bash", "tool_use_id", "t1", "tool_response", map[string]any{"stdout": pre + longKey + " tail"})
		b, err := os.ReadFile(filepath.Join(s.Dir, "alerts.jsonl"))
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(b), longKey[:12]) {
			t.Fatalf("head %d: alerts.jsonl keeps part of the own key", head)
		}
	}
}

// A credential that crosses the 1 MiB scan bound is still found: an alert is written, and with
// block_all the tool call is refused.
func TestCredentialCrossingTheScanBoundIsAlertedAndBlocked(t *testing.T) {
	for _, before := range []int{6, 20, 30} {
		s := store(t)
		setConfigJSON(t, s, `{"block_all":true}`)
		modeFire(t, s, "SessionStart", "source", "startup")
		// the JSON wrapper of the event adds a few bytes before the command; sweep so one case crosses
		cmd := strings.Repeat(" ", maxScan-before-40) + modeSecret + " tail"
		for d := 0; d < 48; d += 4 {
			p := map[string]any{"session_id": modeSession, "hook_event_name": "PreToolUse", "tool_name": "Bash",
				"tool_use_id": "t1", "tool_input": map[string]any{"command": strings.Repeat(" ", d) + cmd}}
			b, _ := json.Marshal(p)
			out := Hook(s, "PreToolUse", bytes.NewReader(b), time.Now())
			if !strings.Contains(string(out), "deny") && !strings.Contains(string(out), "block") {
				t.Errorf("before=%d d=%d: a credential at the bound was not refused: %.200s", before, d, out)
			}
		}
		b, err := os.ReadFile(filepath.Join(s.Dir, "alerts.jsonl"))
		if err != nil || !strings.Contains(string(b), "github") {
			t.Errorf("before=%d: no alert for a credential at the bound", before)
		}
	}
}

// A JWT or a PEM key with headers that crosses the 1 MiB bound and is longer than any look-ahead
// keeps no part in the record.
func TestLongCredentialsCrossingTheBoundKeepNoPart(t *testing.T) {
	jwt := "eyJ" + strings.Repeat("hbGciOiJIUzI1NiJ9", 2) + ".eyJ" + strings.Repeat("zdWIiOiIxMjM0NTY3ODkwIn0", 260) + "." + strings.Repeat("SflKxwRJ", 6)
	pem := "-----BEGIN RSA PRIVATE KEY-----\nProc-Type: 4,ENCRYPTED\nDEK-Info: AES-128-CBC,0123456789ABCDEF\n\n" +
		strings.Repeat(strings.Repeat("MIIEowIBAAKCAQEA", 4)+"\n", 160) + "-----END RSA PRIVATE KEY-----"
	for name, sec := range map[string]string{"jwt": jwt, "pem": pem} {
		for _, mode := range []string{"short", "full"} {
			s := store(t)
			setConfigJSON(t, s, `{"text_mode":"`+mode+`"}`)
			if err := AddKey(s, "k", ownKeyV, time.Now()); err != nil {
				t.Fatal(err)
			}
			modeFire(t, s, "SessionStart", "source", "startup")
			for _, before := range []int{1, 20, 50} {
				modeFire(t, s, "UserPromptSubmit", "prompt", strings.Repeat(" ", maxScan-before)+sec+" tail")
			}
			frag := sec[:min(20, len(sec))]
			if name == "pem" {
				frag = "BEGIN RSA PRIVATE"
			}
			nowhere(t, s, frag)
		}
	}
}

// An alert excerpt that runs into the end of what was read keeps no part of a key or credential
// that crosses that end, right after the credential the alert is about.
func TestAlertExcerptAtTheWindowEndKeepsNoPart(t *testing.T) {
	longKey := "pww_" + strings.Repeat(ownTail[:8], 9)
	for _, second := range []string{longKey, "sk-ant-api03-" + strings.Repeat("Ab3dE5gH", 12)} {
		for d := 0; d < 64; d += 6 {
			s := store(t)
			if err := AddKey(s, "work-token", longKey, time.Now()); err != nil {
				t.Fatal(err)
			}
			pre := strings.Repeat(" ", maxScan+scanAhead-len(modeSecret)-40+d) + modeSecret + " "
			modeFire(t, s, "SessionStart", "source", "startup")
			modeFire(t, s, "UserPromptSubmit", "prompt", pre+second+" tail")
			b, err := os.ReadFile(filepath.Join(s.Dir, "alerts.jsonl"))
			if os.IsNotExist(err) {
				continue // the first credential is past what was read: no alert, nothing kept
			}
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(string(b), second[:6]) {
				t.Fatalf("d=%d: alerts.jsonl keeps part of %.8s…", d, second)
			}
		}
	}
}

// A claims block too long to check whole is kept only as its hash.
func TestClaimsBlockTooLongToCheckIsWithheld(t *testing.T) {
	s := store(t)
	if err := AddKey(s, "k", ownKeyV, time.Now()); err != nil {
		t.Fatal(err)
	}
	modeFire(t, s, "SessionStart", "source", "startup")
	block := "```onedroid-claims\n" + strings.Repeat(" ", maxScan+5000) + ownKeyV + "\n```"
	modeFire(t, s, "Stop", "last_assistant_message", "done\n\n"+block)
	nowhere(t, s, ownKeyV[:12])
}

// An own key of any allowed shape (with '/', '.', '=', '+', '-', '~'; 12 to 512 characters) that
// straddles the 1 MiB bound keeps no first part, whatever its position across the bound.
func TestOwnKeyOfAnyShapeStraddlingTheBoundKeepsNoPart(t *testing.T) {
	b64 := func(n int) string {
		const a = "Qw8Zr3Lk+/aB9xY2"
		return strings.Repeat(a, n/len(a)+1)[:n]
	}
	keys := map[string]string{
		"slash-40":   "k3y" + strings.Repeat("abc/", 9) + "z",
		"dot-76":     strings.Repeat("seg9.", 15) + "e",
		"pad-12":     "AbCdEfGhIj==",
		"pad-200":    b64(198) + "==",
		"base64-44":  b64(43) + "=",
		"base64-512": b64(512),
		"eq-30":      "user=" + strings.Repeat("p4Ss", 6) + "x",
		"dash-tilde": "ab-cd~ef-gh~ij-kl",
	}
	for name, key := range keys {
		s := store(t)
		if err := AddKey(s, "k", key, time.Now()); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		g := loadGuard(s)
		step := max(1, len(key)/40)
		for before := 1; before < len(key); before += step {
			text := strings.Repeat(" ", maxScan-before) + key + " tail"
			got := strings.TrimSpace(g.hide(text))
			if before >= 4 && strings.HasSuffix(got, key[:before]) {
				t.Errorf("%s, %d bytes before the bound: hide keeps its first %d bytes", name, before, before)
			}
			if !strings.Contains(got, "[REDACTED:own-key]") {
				t.Errorf("%s, %d bytes before the bound: the key is not hidden", name, before)
			}
		}
	}
}

// An own key that straddles the 1 MiB scan bound is hidden whole: no first part of it is kept, in
// short or full mode (spaces fold away, so the part just before the bound reaches the summary).
func TestOwnKeyStraddlingScanBoundIsHiddenWhole(t *testing.T) {
	for _, mode := range []string{"short", "full"} {
		for _, before := range []int{6, 14, 27} {
			s := store(t)
			setConfigJSON(t, s, `{"text_mode":"`+mode+`"}`)
			if err := AddKey(s, "work-token", ownKeyV, time.Now()); err != nil {
				t.Fatal(err)
			}
			head := "hello" + strings.Repeat(" ", maxScan-before-len("hello"))
			text := head + ownKeyV + " tail"
			modeFire(t, s, "SessionStart", "source", "startup")
			modeFire(t, s, "UserPromptSubmit", "prompt", text)
			modeFire(t, s, "PreToolUse", "tool_name", "Bash", "tool_use_id", "t1", "tool_input", map[string]any{"command": text})
			modeFire(t, s, "Stop", "last_assistant_message", text)
			// A generic credential at the same bound, in a home with own keys, loses no part either.
			modeFire(t, s, "PostToolUseFailure", "tool_name", "Bash", "tool_use_id", "t1", "error", "hello"+strings.Repeat(" ", maxScan-before-len("hello"))+modeSecret+" tail")
			if got := summaryOf(t, s, record.KindToolFailure); strings.Contains(got, modeSecret[:before]) {
				t.Errorf("%s mode, %d bytes before the bound: tool_failure keeps %q", mode, before, modeSecret[:before])
			}
			frag := ownKeyV[:before]
			for _, k := range []record.Kind{record.KindPrompt, record.KindToolCall, record.KindAssistantMessage} {
				if got := summaryOf(t, s, k); strings.Contains(got, frag) {
					t.Errorf("%s mode, %d bytes before the bound: %s summary keeps %q: %.80q", mode, before, k, frag, got)
				}
			}
			nowhere(t, s, frag)
		}
	}
}
