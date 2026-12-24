// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"strings"
	"testing"
)

// hashOf runs `claims hash` in the session's folder.
func hashOf(t *testing.T, cited string) (code int, out, errs string) {
	t.Helper()
	var o, e bytes.Buffer
	code = run([]string{"claims", "hash", cited}, nil, &o, &e)
	return code, o.String(), e.String()
}

const unknownFolder = "the folder it ran in is not known"

// 24 Dec 2026: a check failed, was fixed and ran again, beside a `sed` that Indie cannot prove leaves the folder alone.
// `claims hash` gave the hash of the failed run and said nothing of the newer one.
func TestClaimsHashNamesANewerRunInAnUnknownFolder(t *testing.T) {
	calls := []auditCall{
		{id: "toolu_1", cmd: "echo a", out: "failed\n"},
		{id: "toolu_s", cmd: `sed -i "s/a$/b/" f`, out: ""},
		{id: "toolu_2", cmd: "echo a", out: "passed\n"},
	}
	dir, tp := auditSession(t, calls)
	editCallLines(t, tp, []string{"toolu_s", "toolu_2"}, func(id string, l map[string]any) {
		l["message"].(map[string]any)["id"] = "msg_same"
	})
	chdirTest(t, dir)
	for _, cited := range []string{"echo a", "cd " + shellPath(dir) + " && echo a"} {
		code, out, errs := hashOf(t, cited)
		if code != 0 || !strings.HasPrefix(out, sha("failed\n")) || !strings.Contains(out, "at record #2,") {
			t.Fatalf("%q: the run Indie can place gives its hash: %d %q %q", cited, code, out, errs)
		}
		for _, want := range []string{"a later run of it: record #6 ran `echo a`", unknownFolder, "this hash is not of that one", "in a message with no other call"} {
			if !strings.Contains(out, want) {
				t.Errorf("%q: %q, want %q", cited, out, want)
			}
		}
	}
}

// `claims submit` says it takes the newest run. When that one cannot be placed it does not take an older one instead: it
// names both, and a hash that the agent writes for the older one is taken.
func TestSubmitDoesNotFillInAnOlderRunsHash(t *testing.T) {
	calls := []auditCall{
		{id: "toolu_1", cmd: "echo a", out: "failed\n"},
		{id: "toolu_2", cmd: "echo a", out: "passed\n", noCwd: true},
	}
	dir, tp := auditSession(t, calls)
	code, got := submitRows(t, dir, noHashRow("C-001", "it passed", "echo a"))
	if code == 0 || !strings.Contains(got, "NOT received") || strings.Contains(got, "filled in the output_sha256 you left out") {
		t.Fatalf("submit: %d %q", code, got)
	}
	for _, want := range []string{"C-001: record #4 ran `echo a`", unknownFolder, "newer than record #2", "in a message with no other call", "if you mean record #2"} {
		if !strings.Contains(got, want) {
			t.Errorf("%q, want %q", got, want)
		}
	}
	if code, got = submitRows(t, dir, cmdRow("C-001", "echo a", sha("failed\n"))); code != 0 || !strings.Contains(got, "1 claim(s) received") {
		t.Fatalf("the older run's hash, written: %d %q", code, got)
	}
	if a := stopWith(t, dir, tp, "Done."); !strings.Contains(a["systemMessage"], "🟢 C-001") {
		t.Errorf("an older run can still be cited: %v", a)
	}
}

// Only a newer run counts: one before the run that is cited changes nothing.
func TestAnOlderRunInAnUnknownFolderIsNotNamed(t *testing.T) {
	dir, _ := auditSession(t, []auditCall{
		{id: "toolu_1", cmd: "echo a", out: "failed\n", noCwd: true},
		{id: "toolu_2", cmd: "echo a", out: "passed\n"},
	})
	chdirTest(t, dir)
	if code, out, errs := hashOf(t, "echo a"); code != 0 || !strings.HasPrefix(out, sha("passed\n")) || strings.Contains(out, "later run") {
		t.Errorf("claims hash: %d %q %q", code, out, errs)
	}
	if code, got := submitRows(t, dir, noHashRow("C-001", "it passed", "echo a")); code != 0 || !strings.Contains(got, sha("passed\n")) {
		t.Errorf("submit: %d %q", code, got)
	}
}

// When the run Indie can place has no output to cite, the newer one is the reason said: "it never ran" and "it printed
// nothing" would be wrong of the command.
func TestTheNewerRunIsNamedWhenTheOlderHasNoHash(t *testing.T) {
	for _, first := range []auditCall{
		{id: "toolu_1", cmd: "echo a", out: "refused", refuse: true},
		{id: "toolu_1", cmd: "echo a", out: ""},
	} {
		dir, tp := auditSession(t, []auditCall{first})
		run([]string{"resume", "aaaaaaaa-1111-2222-3333-444444444444"}, nil, discard{}, discard{}) // the kit refuses while paused
		in := map[string]any{"command": "echo a"}
		cliHook(t, "PreToolUse", map[string]any{"tool_name": "Bash", "tool_use_id": "toolu_2", "tool_input": in, "transcript_path": tp})
		cliHook(t, "PostToolUse", map[string]any{"tool_name": "Bash", "tool_use_id": "toolu_2", "tool_input": in,
			"tool_response": map[string]any{"stdout": "a\n"}})
		line, _ := json.Marshal(map[string]any{"type": "assistant", "message": map[string]any{"role": "assistant", "content": []any{
			map[string]any{"type": "tool_use", "id": "toolu_2", "name": "Bash", "input": in}}}}) // a line with no folder
		b, _ := os.ReadFile(tp)
		os.WriteFile(tp, append(append(b, line...), '\n'), 0o600)
		chdirTest(t, dir)
		code, out, errs := hashOf(t, "echo a")
		if code == 0 || out != "" || !strings.Contains(errs, "ran `echo a`, but "+unknownFolder) || strings.Contains(errs, "never ran") || strings.Contains(errs, "printed nothing") {
			t.Errorf("%+v: %d %q %q", first, code, out, errs)
		}
	}
}

// Two newer runs, one in another folder that is known and one in a folder that is not: both are named.
func TestBothNewerRunsAreNamed(t *testing.T) {
	dir, _ := auditSession(t, []auditCall{
		{id: "toolu_1", cmd: "echo a", out: "one\n"},
		{id: "toolu_2", cmd: "echo a", out: "two\n", cwd: "sub"},
		{id: "toolu_3", cmd: "echo a", out: "three\n", noCwd: true},
	})
	chdirTest(t, dir)
	_, out, errs := hashOf(t, "echo a")
	for _, want := range []string{"(a later run of it, record #4, ran in ", "a later run of it: record #6 ran `echo a`"} {
		if !strings.Contains(out, want) {
			t.Errorf("%q %q, want %q", out, errs, want)
		}
	}
}

// The newer call is named as it ran, so a key of the person's own in it is hidden, as elsewhere.
func TestTheNewerRunShowsNoOwnKey(t *testing.T) {
	key := "Xk9mZ2vQw7Lp" + "3Rt8Yb5N"
	dir, _ := auditSession(t, []auditCall{
		{id: "toolu_1", cmd: "echo a", out: "one\n"},
		{id: "toolu_2", cmd: "cd " + strings.Repeat("d", 105) + "/" + key + " && echo a", out: "two\n", noCwd: true},
	})
	chdirTest(t, dir)
	if code := run([]string{"keys", "add", "mine"}, strings.NewReader(key+"\n"), discard{}, discard{}); code != 0 {
		t.Fatalf("keys add: %d", code)
	}
	_, out, errs := hashOf(t, "echo a")
	_, got := submitRows(t, dir, noHashRow("C-001", "x", "echo a"))
	for _, s := range []string{out + errs, got} {
		if !strings.Contains(s, unknownFolder) || strings.Contains(s, key[:4]) {
			t.Errorf("%q", s)
		}
	}
}
