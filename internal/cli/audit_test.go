// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// noOutputText is what Claude Code shows the model for a Bash call that printed nothing.
const noOutputText = "(Bash completed with no output)"

// auditSession is one recorded session with a transcript: a Bash call per cmd (its output out, exit 1 when fail), each
// both in Claude Code's transcript and in the session record (Pre/PostToolUse hooks), in a repository folder dir with
// reverse.go (5 lines).
type auditCall struct {
	id, cmd, out string
	fail         bool
	cwd          string // the folder the call ran in, as Claude Code's transcript line says (relative: inside the session's)
	refuse       bool   // pause the session before the call, so the kit refuses it (and every call after it)
	content      string // the tool_result text, when it is not out (Claude Code writes "(Bash completed with no output)")
	stderr       string // what the call printed on stderr, as toolUseResult keeps it
	result       any    // the toolUseResult as written, when not the default {stdout, stderr}
	noResult     bool   // write no toolUseResult at all (as for some error results)
	noCwd        bool   // write the call's transcript line without a cwd
	recCmd       string // the command the hooks (the signed record) see, when not cmd
}

func auditSession(t *testing.T, calls []auditCall) (dir, tp string) {
	t.Helper()
	home := filepath.Join(t.TempDir(), "valor")
	cfg := t.TempDir()
	dir = t.TempDir()
	t.Setenv("VALOR_HOME", home)
	t.Setenv("CLAUDE_CONFIG_DIR", cfg)
	t.Setenv("VALOR_CHECKPOINT", "off")
	os.WriteFile(filepath.Join(dir, "reverse.go"), []byte("package reverse\n\n// Reverse reverses s.\nfunc Reverse(s string) string {\n\treturn s\n}\n"), 0o600)
	session := "aaaaaaaa-1111-2222-3333-444444444444"
	t.Setenv("CLAUDE_CODE_SESSION_ID", session) // as Claude Code tells the session's Bash calls
	proj := filepath.Join(cfg, "projects", "-w")
	os.MkdirAll(proj, 0o700)
	tp = filepath.Join(proj, session+".jsonl")
	ts := func() string { return time.Now().Add(-time.Minute).UTC().Format("2006-01-02T15:04:05.000Z") }
	line := func(v map[string]any) string { b, _ := json.Marshal(v); return string(b) + "\n" }
	var s strings.Builder
	s.WriteString(line(map[string]any{"type": "user", "timestamp": ts(), "cwd": dir, "message": map[string]any{"role": "user", "content": "do it"}}))
	cliHook(t, "SessionStart", map[string]any{"source": "startup", "transcript_path": tp, "cwd": dir})
	cliHook(t, "UserPromptSubmit", map[string]any{"prompt": "do it"})
	for _, c := range calls {
		callDir := dir
		if c.cwd != "" {
			callDir = filepath.Join(dir, c.cwd)
			os.MkdirAll(callDir, 0o700)
		}
		call := map[string]any{"type": "assistant", "timestamp": ts(), "cwd": callDir, "message": map[string]any{"role": "assistant", "content": []any{
			map[string]any{"type": "tool_use", "id": c.id, "name": "Bash", "input": map[string]any{"command": c.cmd}}}}}
		if c.noCwd {
			delete(call, "cwd")
		}
		s.WriteString(line(call))
		content := c.out
		if c.fail {
			content = "Exit code 1\n" + c.out
		}
		if c.content != "" {
			content = c.content
		}
		res := map[string]any{"type": "user", "timestamp": ts(), "message": map[string]any{"role": "user", "content": []any{
			map[string]any{"type": "tool_result", "tool_use_id": c.id, "is_error": c.fail, "content": content}}}}
		var result any = map[string]any{"stdout": c.out, "stderr": c.stderr}
		if c.fail {
			result = "Error: " + content // as Claude Code writes it: only the text beside it is what the hook got
		}
		if c.result != nil {
			result = c.result
		}
		if !c.noResult {
			res["toolUseResult"] = result
		}
		s.WriteString(line(res))
		in := map[string]any{"command": c.cmd}
		if c.recCmd != "" {
			in = map[string]any{"command": c.recCmd}
		}
		if c.refuse {
			var o, e bytes.Buffer
			run([]string{"pause", session}, nil, &o, &e)
		}
		cliHook(t, "PreToolUse", map[string]any{"tool_name": "Bash", "tool_use_id": c.id, "tool_input": in, "transcript_path": tp})
		if c.fail {
			cliHook(t, "PostToolUseFailure", map[string]any{"tool_name": "Bash", "tool_use_id": c.id, "tool_input": in, "error": content})
		} else {
			cliHook(t, "PostToolUse", map[string]any{"tool_name": "Bash", "tool_use_id": c.id, "tool_input": in,
				"tool_response": result}) // the same bytes as the transcript's, as Claude Code writes them
		}
	}
	os.WriteFile(tp, []byte(s.String()), 0o600)
	return dir, tp
}

func stopWith(t *testing.T, dir, tp, message string) map[string]string {
	t.Helper()
	out := cliHook(t, "Stop", map[string]any{"last_assistant_message": message, "transcript_path": tp, "cwd": dir})
	m := map[string]string{}
	if out != "" {
		if err := json.Unmarshal([]byte(out), &m); err != nil {
			t.Fatalf("Stop answer is not JSON: %q", out)
		}
	}
	return m
}

func block(rows ...string) string {
	return "Done.\n```onedroid-claims\n" + strings.Join(rows, "\n") + "\n```"
}

func sha(s string) string { h := sha256.Sum256([]byte(s)); return hex.EncodeToString(h[:]) }

// Product decision, 19 Nov 2026: proven green, disproven red, unproven orange, each claim on its own line, and a turn with a red or
// orange claim goes back to the agent to fix, at most twice per prompt.
func TestStopAuditMarksAndSendsBack(t *testing.T) {
	hash := sha("ok  example.com/reverse\n")
	dir, tp := auditSession(t, []auditCall{
		{id: "toolu_h1", cmd: "go test ./... 2>&1", out: "ok  example.com/reverse\n"},
		{id: "toolu_t1", cmd: "go test ./...", out: "--- FAIL: TestReverse\nFAIL\n", fail: true},
	})
	msg := "The tests fail.\n```onedroid-claims\n" + strings.Join([]string{
		`{"id":"C-001","text":"Reverse is defined","kind":"rule","evidence":[{"file":"reverse.go","line":4}]}`,
		`{"id":"C-002","text":"it is on line 50","kind":"rule","evidence":[{"file":"reverse.go","line":50}]}`,
		`{"id":"C-003","text":"the hashed run","kind":"process","evidence":[{"command":"` + jsonText("cd "+shellPath(dir)+" && go test ./... 2>&1") + `","output_sha256":"` + hash + `"}]}`,
		`{"id":"C-004","text":"vet is clean","kind":"process","evidence":[{"command":"go vet ./...","output_sha256":"` + strings.Repeat("ab", 32) + `"}]}`,
		`{"id":"C-005","text":"no key in the file","kind":"negative","evidence":[{"file":"reverse.go","line":1}]}`,
		`{"id":"C-006","text":"placeholder","kind":"process","evidence":[{"command":"go test ./...","output_sha256":"not-computed"}]}`,
	}, "\n") + "\n```"

	// round 1: sent back, naming each red and orange claim and how to fix it
	a := stopWith(t, dir, tp, msg)
	r := a["reason"]
	if a["decision"] != "block" || !strings.Contains(r, "check 1 of 2") {
		t.Fatalf("round 1: want a send-back, got %v", a)
	}
	for _, want := range []string{"🔴 C-002", "line(s), no line 50", "🟠 C-004", "no call in this session ran exactly `go vet ./...`", "🟠 C-006", "not valid",
		"To fix:"} {
		if !strings.Contains(r, want) {
			t.Errorf("round 1 reason lacks %q:\n%s", want, r)
		}
	}
	for _, not := range []string{"C-001", "C-003", "C-005", "The tests fail."} { // green and grey are not sent back
		if strings.Contains(r, not) {
			t.Errorf("round 1 reason names %q, which needs no fix:\n%s", not, r)
		}
	}
	// round 2, still not fixed: sent back once more
	if a := stopWith(t, dir, tp, msg); a["decision"] != "block" || !strings.Contains(a["reason"], "check 2 of 2") {
		t.Fatalf("round 2: want a second send-back, got %v", a)
	}
	// round 3: the limit; the person sees the audit, one line per claim, with what is left
	a = stopWith(t, dir, tp, msg)
	m := a["systemMessage"]
	if a["decision"] != "" || m == "" {
		t.Fatalf("round 3: want only the audit message, got %v", a)
	}
	for _, want := range []string{"OneDroid Indie · 7 claim(s)", "\n🟢 The tests fail.", "\n🟢 C-001", "reverse.go:4: func Reverse",
		"\n🔴 C-002", "\n🟢 C-003", "the hash is the sha256 of what it printed", "\n🟠 C-004", "\n⚪ C-005", "\n🟠 C-006", "sent back 2 times"} {
		if !strings.Contains(m, want) {
			t.Errorf("audit message lacks %q:\n%s", want, m)
		}
	}
	if strings.Contains(m, `{"id"`) {
		t.Errorf("the audit message shows raw JSON:\n%s", m)
	}

	// a new prompt starts the count again
	cliHook(t, "UserPromptSubmit", map[string]any{"prompt": "fix them"})
	if a := stopWith(t, dir, tp, msg); a["decision"] != "block" || !strings.Contains(a["reason"], "check 1 of 2") {
		t.Fatalf("after a new prompt: want a send-back again, got %v", a)
	}

	// all fixed: no send-back, all green
	cliHook(t, "UserPromptSubmit", map[string]any{"prompt": "again"})
	a = stopWith(t, dir, tp, block(`{"id":"C-001","text":"Reverse is defined","kind":"rule","evidence":[{"file":"reverse.go","line":4}]}`))
	if a["decision"] != "" || !strings.Contains(a["systemMessage"], "1 claim(s): 1 🟢") {
		t.Fatalf("all proven: want the audit only, got %v", a)
	}
	// the dashboard's per-turn file holds every audit
	b, _ := os.ReadFile(filepath.Join(os.Getenv("VALOR_HOME"), "audits", "aaaaaaaa-1111-2222-3333-444444444444.jsonl"))
	if n := strings.Count(string(b), "\n"); n != 5 {
		t.Errorf("audits file: want 5 turn lines, got %d", n)
	}
}

func TestStopAuditFixOffOnlyReports(t *testing.T) {
	dir, tp := auditSession(t, nil)
	var out, errb bytes.Buffer
	if code := run([]string{"claims", "fix", "off"}, nil, &out, &errb); code != 0 || !strings.Contains(out.String(), "Claims fix: off") {
		t.Fatalf("claims fix off: %d %s %s", code, out.String(), errb.String())
	}
	a := stopWith(t, dir, tp, block(`{"id":"C-001","text":"x","kind":"rule","evidence":[{"file":"nope.go","line":1}]}`))
	if a["decision"] != "" || !strings.Contains(a["systemMessage"], "🔴 C-001") {
		t.Fatalf("fix off: want the audit only, got %v", a)
	}
	out.Reset()
	if code := run([]string{"claims", "fix", "on"}, nil, &out, &errb); code != 0 || !strings.Contains(out.String(), "Claims fix: on") {
		t.Fatalf("claims fix on: %d %s", code, out.String())
	}
}

// A turn with no claim says nothing: the audit adds no noise.
func TestStopAuditSilentWithoutClaims(t *testing.T) {
	dir, tp := auditSession(t, nil)
	if a := stopWith(t, dir, tp, "Here is the plan."); len(a) != 0 {
		t.Fatalf("no claim: want no answer, got %v", a)
	}
}

// The claims can come from `onedroid claims submit` (a folded tool call) instead of the reply: the reply stays prose.
func TestStopAuditReadsSubmittedClaims(t *testing.T) {
	sub := "onedroid claims submit <<'EOF'\n" + `{"id":"C-001","text":"Reverse is defined","kind":"rule","evidence":[{"file":"reverse.go","line":4}]}` + "\nEOF"
	dir, tp := auditSession(t, []auditCall{{id: "toolu_s1", cmd: sub, out: "onedroid: 1 claim(s) received"}})
	// the command the call ran receives the rows (only then do they count: the first check of #25)
	var rout, rerr bytes.Buffer
	if code := run([]string{"claims", "submit"}, strings.NewReader(`{"id":"C-001","text":"Reverse is defined","kind":"rule","evidence":[{"file":"reverse.go","line":4}]}`+"\n"), &rout, &rerr); code != 0 {
		t.Fatalf("claims submit: %d %q %q", code, rout.String(), rerr.String())
	}
	a := stopWith(t, dir, tp, "I defined Reverse.")
	if !strings.Contains(a["systemMessage"], "🟢 C-001 Reverse is defined") {
		t.Fatalf("submitted claims not audited: %v", a)
	}
	var out, errb bytes.Buffer
	run([]string{"claims", "--json"}, nil, &out, &errb)
	if !strings.Contains(out.String(), `"submitted": true`) {
		t.Errorf("claims line does not say submitted: %s", out.String())
	}
	// the command itself answers in one line (after the recorder kept the rows, as the PreToolUse hook does)
	out.Reset()
	row := `{"id":"C-001","text":"t","kind":"rule","evidence":[{"file":"a.go","line":1}]}`
	cliHook(t, "PreToolUse", map[string]any{"tool_name": "Bash", "tool_use_id": "toolu_s2", "tool_input": map[string]any{"command": "onedroid claims submit <<'EOF'\n" + row + "\nEOF"}})
	if code := run([]string{"claims", "submit"}, strings.NewReader(row+"\n"), &out, &errb); code != 0 ||
		!strings.Contains(out.String(), "1 claim(s) received") {
		t.Errorf("claims submit: %d %q %q", code, out.String(), errb.String())
	}
	out.Reset()
	if run([]string{"claims", "submit"}, strings.NewReader(`{"id":"C-001","text":"t","kind":"rule","evidence":[]}`+"\n"), &out, &errb); !strings.Contains(out.String(), "Fix and submit again") {
		t.Errorf("claims submit with a bad row: %q", out.String())
	}
}

func TestCitedVariants(t *testing.T) {
	if hashOfRun(sha(""), "go test ./...", "go test ./...", "", "/wd") || hashOfRun(sha("\n"), "go test ./...", "go test ./...", "", "/wd") {
		t.Error("no recorded output (or none found) proves no hash, the hash of nothing included")
	}
	if !hashIn(sha("abc"), "abc") || hashIn(sha("abc"), "x "+sha("abc")+"  -") || hashIn(sha("abc"), "abd") {
		t.Error("hashIn: the sha256 of the output only, never a hash printed in it")
	}
	h := sha("abc")
	for _, c := range []struct {
		cited, ran, out string
		want            bool
	}{
		// green: exactly the cited command ran as its own call, and the hash is the sha256 of what it printed
		{"go test ./...", "go test ./...", "abc", true},
		{"go test ./...", "go test ./...", "abc\n", false},        // the hash of exactly what it printed, not near it
		{"go test ./...", "cd /wd && go test ./...", "abc", true}, // cd into the session's own folder
		{"cd /wd && go test ./...", "go test ./...", "abc", true}, // cited with it, ran without
		{"go test  ./...", "go test ./...", "abc", false},         // exactly the text that ran: no space folded
		{"go test\t./...", "go test ./...", "abc", false},
		{"cd /elsewhere && go test ./...", "cd /elsewhere && go test ./...", "abc", true},
		// not green: a hash the shell printed, whatever the pipe
		{"go test ./...", "go test ./... | sha256sum", h + "  -\n", false},
		{"go test ./... | shasum -a 256", "go test ./... | shasum -a 256", h + "  -", false},
		{"go test ./...", "go test ./... | tee /dev/stderr | sha256sum", "ok\n" + h + "  -\n", false},
		{"go test ./...", "go test ./... ; echo " + h, "ok\n" + h, false},
		{"echo " + h, "echo " + h, h + "\n", false}, // echoes its own hash: the output is the hash, not hashed
		// not green: another command
		{"go test ./...", "", "abc", false},
		{"go test ./...", "go test -v ./...", "abc", false},
		{"go test ./...", "cd /elsewhere && go test ./...", "abc", false},
		{"go test ./...", "cd sub && go test ./...", "abc", false},
		{"cd /tmp;echo LS&&echo B", "cd /tmp;echo LS&&echo B", "abc", true}, // the same text: its output is its own
		{"echo LS&&echo B", "cd /tmp;echo LS&&echo B", "abc", false},        // a cd folder with ; is not a folder
		{"go test ./...", "cd /wd/;x/.. && go test ./...", "abc", false},    // cleans to /wd, but bash runs x/.. after cd /wd/
		{"go test ./...", "go test ./...", "", false},                       // no output recorded: nothing to hash
		{"echo 'a  b'", "echo 'a b'", "abc", false},                         // spaces inside quotes count
		{"echo a\u00a0b", "echo a b", "abc", false},                         // a no-break space is not a space
		{"echo 'a\tb'", "echo 'a b'", "abc", false},
	} {
		if got := hashOfRun(h, c.cited, c.ran, c.out, "/wd"); got != c.want {
			t.Errorf("hashOfRun(cited %q, ran %q): %v, want %v", c.cited, c.ran, got, c.want)
		}
	}
}
