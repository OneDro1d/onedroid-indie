// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"strings"
	"testing"
)

// noHashFor asks `claims hash` and `claims submit` for the hash of a command: neither gives one, and both say the same.
func noHashFor(t *testing.T, dir, cited string, want ...string) {
	t.Helper()
	chdirTest(t, dir)
	var o, e bytes.Buffer
	code := run([]string{"claims", "hash", cited}, nil, &o, &e)
	says := strings.TrimSpace(strings.TrimPrefix(e.String(), "onedroid claims hash: "))
	if code == 0 || o.Len() > 0 {
		t.Errorf("claims hash %q gives a hash: %q", cited, o.String())
	}
	for _, w := range want {
		if !strings.Contains(says, w) {
			t.Errorf("claims hash %q: %q, want %q", cited, says, w)
		}
	}
	code, got := submitRows(t, dir, noHashRow("C-001", "All tests pass", cited))
	if code == 0 || !strings.Contains(got, "NOT received") || !strings.Contains(got, "C-001: "+says) {
		t.Errorf("submit %q: %d %q, want none received and %q", cited, code, got, says)
	}
}

const unknownFolder = "the folder it ran in is not known"

// 24 Dec 2026: a check ran, then ran again beside a `sed` that Indie cannot prove leaves the folder alone. `claims hash`
// gave the older run's hash and said nothing of the newer one, and submit put it in as "the newest run's". Both ways:
// failed then passed, and passed then failed, which made "All tests pass" green after a failed run.
func TestNoHashWhenANewerRunIsInAnUnknownFolder(t *testing.T) {
	for _, outs := range [][2]string{{"FAIL\n", "ok\n"}, {"ok\n", "FAIL\n"}} {
		dir, tp := auditSession(t, []auditCall{
			{id: "toolu_1", cmd: "go test ./...", out: outs[0], fail: outs[0] == "FAIL\n"},
			{id: "toolu_s", cmd: `sed -i "s/a$/b/" f`, out: ""},
			{id: "toolu_2", cmd: "go test ./...", out: outs[1], fail: outs[1] == "FAIL\n"},
		})
		editCallLines(t, tp, []string{"toolu_s", "toolu_2"}, func(id string, l map[string]any) {
			l["message"].(map[string]any)["id"] = "msg_same"
		})
		for _, cited := range []string{"go test ./...", "cd " + shellPath(dir) + " && go test ./..."} {
			noHashFor(t, dir, cited, "record #6 ran `go test ./...`", unknownFolder, "newer than record #2", "in a message with no other call")
		}
	}
}

// A call that the transcript holds on two lines with different folders ran, but where is not known: the same.
func TestNoHashWhenTheNewerRunHasTwoFolders(t *testing.T) {
	dir, tp := auditSession(t, []auditCall{
		{id: "toolu_1", cmd: "echo a", out: "old\n"},
		{id: "toolu_2", cmd: "echo a", out: "new\n"},
	})
	b, err := os.ReadFile(tp)
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range strings.Split(string(b), "\n") {
		var l map[string]any
		if !strings.Contains(line, `"id":"toolu_2"`) || json.Unmarshal([]byte(line), &l) != nil {
			continue
		}
		l["cwd"] = dir + "/sub"
		again, _ := json.Marshal(l)
		b = append(append(b, again...), '\n')
	}
	os.WriteFile(tp, b, 0o600)
	noHashFor(t, dir, "echo a", "record #4 ran `echo a`", unknownFolder, "newer than record #2")
}

// A run with a known folder that is newer than the one set aside counts as before, and an older run's hash that the agent
// writes itself is checked as before.
func TestAKnownRunNewerThanTheUnknownOneCounts(t *testing.T) {
	dir, tp := auditSession(t, []auditCall{
		{id: "toolu_0", cmd: "echo a", out: "first\n"},
		{id: "toolu_1", cmd: "echo a", out: "second\n", noCwd: true},
		{id: "toolu_2", cmd: "echo a", out: "third\n"},
	})
	chdirTest(t, dir)
	var o, e bytes.Buffer
	if code := run([]string{"claims", "hash", "echo a"}, nil, &o, &e); code != 0 || !strings.HasPrefix(o.String(), sha("third\n")) {
		t.Errorf("claims hash: %d %q %q", code, o.String(), e.String())
	}
	code, got := submitRows(t, dir, noHashRow("C-001", "it ran", "echo a")+"\n"+cmdRow("C-002", "echo a", sha("first\n")))
	if code != 0 || !strings.Contains(got, sha("third\n")) {
		t.Errorf("submit: %d %q", code, got)
	}
	if a := stopWith(t, dir, tp, "Done."); !strings.Contains(a["systemMessage"], "🟢 C-001") || !strings.Contains(a["systemMessage"], "🟢 C-002") {
		t.Errorf("want both green: %v", a)
	}
}

// When the older run was refused, or printed nothing, the newer one is the reason said: "it never ran" would be wrong.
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
		noHashFor(t, dir, "echo a", "ran `echo a`, but "+unknownFolder)
	}
}

// The newer call is named as it ran, so a key of the person's own in it is hidden, as elsewhere.
func TestTheNewerRunShowsNoOwnKey(t *testing.T) {
	key := "Xk9mZ2vQw7Lp" + "3Rt8Yb5N"
	dir, _ := auditSession(t, []auditCall{
		{id: "toolu_1", cmd: "echo a", out: "one\n"},
		{id: "toolu_2", cmd: "cd " + strings.Repeat("d", 105) + "/" + key + " && echo a", out: "two\n", noCwd: true},
	})
	if code := run([]string{"keys", "add", "mine"}, strings.NewReader(key+"\n"), discard{}, discard{}); code != 0 {
		t.Fatalf("keys add: %d", code)
	}
	noHashFor(t, dir, "echo a", unknownFolder)
	var o, e bytes.Buffer
	run([]string{"claims", "hash", "echo a"}, nil, &o, &e)
	if strings.Contains(e.String(), key[:4]) {
		t.Errorf("the key, or its start, is shown: %q", e.String())
	}
}
