// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// noHashRow is a row that cites a command and leaves its output_sha256 out.
func noHashRow(id, text, cmd string) string {
	return `{"id":"` + id + `","text":"` + text + `","kind":"process","evidence":[{"command":"` + jsonText(cmd) + `"}]}`
}

// submitRows writes rows to onedroid-claims.jsonl with a recorded Write and submits the file, as the skill says. Both calls
// are in the record and, as Claude Code writes them, in the transcript.
func submitRows(t *testing.T, dir, rows string) (code int, answer string) {
	t.Helper()
	chdirTest(t, dir)
	tps, _ := filepath.Glob(filepath.Join(os.Getenv("CLAUDE_CONFIG_DIR"), "projects", "*", "*.jsonl"))
	if len(tps) != 1 {
		t.Fatalf("one transcript wanted: %v", tps)
	}
	before, err := os.ReadFile(tps[0])
	if err != nil {
		t.Fatal(err)
	}
	nth := strconv.Itoa(bytes.Count(before, []byte(`"id":"toolu_fs`))) // each submit has calls of its own
	var lines []byte
	line := func(l map[string]any) {
		b, _ := json.Marshal(l)
		lines = append(append(lines, b...), '\n')
	}
	call := func(id, tool string, in any) {
		cliHook(t, "PreToolUse", map[string]any{"tool_name": tool, "tool_use_id": id, "cwd": dir, "tool_input": in})
		line(map[string]any{"type": "assistant", "cwd": dir, "message": map[string]any{"role": "assistant", "content": []any{
			map[string]any{"type": "tool_use", "id": id, "name": tool, "input": in}}}})
	}
	result := func(id, tool string, in, result any, text string, failed bool) {
		if failed {
			cliHook(t, "PostToolUseFailure", map[string]any{"tool_name": tool, "tool_use_id": id, "cwd": dir, "tool_input": in, "error": text})
			result = "Error: " + text
		} else {
			cliHook(t, "PostToolUse", map[string]any{"tool_name": tool, "tool_use_id": id, "cwd": dir, "tool_input": in, "tool_response": result})
		}
		line(map[string]any{"type": "user", "toolUseResult": result, "message": map[string]any{"role": "user", "content": []any{
			map[string]any{"type": "tool_result", "tool_use_id": id, "is_error": failed, "content": text}}}})
	}
	file := filepath.Join(dir, "onedroid-claims.jsonl")
	in := map[string]any{"file_path": file, "content": rows + "\n"}
	call("toolu_fw"+nth, "Write", in)
	os.WriteFile(file, []byte(rows+"\n"), 0o600)
	result("toolu_fw"+nth, "Write", in, map[string]any{"type": "create", "filePath": file}, "File created", false)
	cmd := map[string]any{"command": "onedroid claims submit onedroid-claims.jsonl"}
	call("toolu_fs"+nth, "Bash", cmd)
	var o, e bytes.Buffer
	code = run([]string{"claims", "submit", "onedroid-claims.jsonl"}, nil, &o, &e)
	answer = o.String() + e.String()
	if code == 0 {
		result("toolu_fs"+nth, "Bash", cmd, map[string]any{"stdout": o.String(), "stderr": e.String()}, answer, false)
	} else {
		result("toolu_fs"+nth, "Bash", cmd, nil, "Exit code 1\n"+answer, true)
	}
	os.WriteFile(tps[0], append(before, lines...), 0o600)
	return code, answer
}

type keptLine struct {
	Block   string `json:"block"`
	Valid   int    `json:"valid"`
	Changed bool   `json:"changed_since_recorded"`
	Filled  []struct {
		Line, Evidence int
		Record         int64
	} `json:"hash_filled"`
}

// lastKept is the session's last claims line, as `onedroid claims --json` gives it.
func lastKept(t *testing.T) keptLine {
	t.Helper()
	var o, e bytes.Buffer
	run([]string{"claims", "--json"}, nil, &o, &e)
	var ls []keptLine
	if err := json.Unmarshal(o.Bytes(), &ls); err != nil || len(ls) == 0 {
		t.Fatalf("claims --json: %v %q %q", err, o.String(), e.String())
	}
	return ls[len(ls)-1]
}

// A row that leaves the hash out gets the one `claims hash` gives, of the newest run, and is proven by it. The answer
// names the run and the hash, and what is kept says that Indie put it in.
func TestSubmitFillsInTheHashOfTheNewestRun(t *testing.T) {
	dir, tp := auditSession(t, []auditCall{
		{id: "toolu_a", cmd: "go vet ./...", out: "old\n"},
		{id: "toolu_b", cmd: "go vet ./...", out: "new\n"},
		{id: "toolu_c", cmd: "grep 'a \"b\"' f", out: "a \"b\"\n"},
	})
	var o, e bytes.Buffer
	chdirTest(t, dir)
	run([]string{"claims", "hash", "go vet ./..."}, nil, &o, &e)
	if !strings.HasPrefix(o.String(), sha("new\n")) || !strings.Contains(o.String(), "record #4") {
		t.Fatalf("claims hash: %q %q", o.String(), e.String())
	}
	// spacing and field order as the agent wrote them; the second row has two pointers, one without a hash
	r1 := `{"id":"C-001", "kind":"process", "evidence":[ {"command":"go vet ./..." } ], "text":"vet ran"}`
	r2 := `{"id":"C-002","text":"b is there","kind":"process","evidence":[{"file":"reverse.go","line":4},{"command":"grep 'a \"b\"' f"}],"quote":"a \"b\""}`
	code, got := submitRows(t, dir, r1+"\n"+r2)
	for _, want := range []string{"2 claim(s) received", "C-001: `go vet ./...`, record #4, output_sha256 " + sha("new\n"),
		"C-002: `grep 'a \"b\"' f`, record #6, output_sha256 " + sha("a \"b\"\n")} {
		if code != 0 || !strings.Contains(got, want) {
			t.Fatalf("the submit: %d %q, want %q", code, got, want)
		}
	}
	a := stopWith(t, dir, tp, "Done.")
	if a["decision"] == "block" || !strings.Contains(a["systemMessage"], "🟢 C-001") || !strings.Contains(a["systemMessage"], "🟢 C-002") {
		t.Fatalf("the filled rows are not proven: %v", a)
	}
	want := strings.Replace(r1, `./..." }`, `./..." ,"output_sha256":"`+sha("new\n")+`"}`, 1) + "\n" +
		strings.Replace(r2, `' f"}`, `' f","output_sha256":"`+sha("a \"b\"\n")+`"}`, 1)
	k := lastKept(t)
	if k.Block != want || k.Valid != 2 || k.Changed {
		t.Errorf("kept:\n%s\nwant the agent's rows with only the hashes put in:\n%s\n(%+v)", k.Block, want, k)
	}
	if len(k.Filled) != 2 || k.Filled[0].Line != 1 || k.Filled[0].Evidence != 1 || k.Filled[0].Record != 4 ||
		k.Filled[1].Line != 2 || k.Filled[1].Evidence != 2 || k.Filled[1].Record != 6 {
		t.Errorf("what Indie filled in is not kept beside the rows: %+v", k.Filled)
	}
	o.Reset()
	run([]string{"claims"}, nil, &o, &e)
	if !strings.Contains(o.String(), "filled in by Indie: the output_sha256 of line 2, evidence 2, from record #6") {
		t.Errorf("onedroid claims does not say what Indie filled in:\n%s", o.String())
	}
}

// The hash is of the run named at the submit, also when the command runs again before the turn ends.
func TestTheFilledHashStaysWithItsRun(t *testing.T) {
	dir, tp := auditSession(t, []auditCall{{id: "toolu_a", cmd: "date", out: "one\n"}})
	first, _ := os.ReadFile(tp)
	if code, got := submitRows(t, dir, noHashRow("C-001", "date ran", "date")); code != 0 {
		t.Fatalf("submit: %d %q", code, got)
	}
	again := map[string]any{"command": "date"}
	cliHook(t, "PreToolUse", map[string]any{"tool_name": "Bash", "tool_use_id": "toolu_z", "tool_input": again, "transcript_path": tp})
	cliHook(t, "PostToolUse", map[string]any{"tool_name": "Bash", "tool_use_id": "toolu_z", "tool_input": again,
		"tool_response": map[string]any{"stdout": "two\n"}})
	newer := strings.NewReplacer("toolu_a", "toolu_z", `one\n`, `two\n`).Replace(string(first[bytes.IndexByte(first, '\n')+1:]))
	b, _ := os.ReadFile(tp)
	os.WriteFile(tp, append(b, newer...), 0o600)
	a := stopWith(t, dir, tp, "Done.")
	if !strings.Contains(a["systemMessage"], "🟢 C-001") || !strings.Contains(lastKept(t).Block, sha("one\n")) {
		t.Errorf("the row does not keep the run named at the submit: %v", a)
	}
}

// A filled-in hash proves no more than a written one: tests that passed before the code changed stay unproven.
func TestAFilledHashOfAStalePassStaysUnproven(t *testing.T) {
	const ok = "ok  example.com/reverse\n"
	dir, tp := auditSession(t, []auditCall{
		{id: "toolu_a", cmd: "go test ./...", out: ok},
		{id: "toolu_c", cmd: "sed -i s/a/b/ reverse.go", out: ""},
	})
	if code, got := submitRows(t, dir, noHashRow("C-001", "the tests pass", "go test ./...")); code != 0 {
		t.Fatalf("submit: %d %q", code, got)
	}
	a := stopWith(t, dir, tp, "Done.")
	if a["decision"] != "block" || !strings.Contains(a["reason"], "🟠 C-001") || !strings.Contains(a["reason"], "reverse.go was changed after that run") {
		t.Errorf("want 🟠 and a send-back: %v", a)
	}
}

// A hash the agent wrote is never touched: an older run's is taken, a wrong one stays 🟠, and a bad one stays a problem.
func TestAWrittenHashIsCheckedAsBefore(t *testing.T) {
	dir, tp := auditSession(t, []auditCall{
		{id: "toolu_a", cmd: "date", out: "one\n"},
		{id: "toolu_b", cmd: "date", out: "two\n"},
	})
	rows := cmdRow("C-001", "date", sha("one\n")) + "\n" + cmdRow("C-002", "date", sha("three\n")) + "\n" + cmdRow("C-003", "date", "TBD") +
		"\n" + cmdRow("C-004", "date", "")
	code, got := submitRows(t, dir, rows)
	if code != 0 || strings.Contains(got, "filled in") || !strings.Contains(got, "4 claim(s) received, 2 valid") {
		t.Fatalf("submit: %d %q", code, got)
	}
	a := stopWith(t, dir, tp, "Done.")
	r := a["reason"]
	if strings.Contains(r, "C-001") || !strings.Contains(r, "🟠 C-002") || !strings.Contains(r, "🟠 C-003") || !strings.Contains(r, "🟠 C-004") {
		t.Errorf("the written hashes are not checked as before: %v", a)
	}
	if k := lastKept(t); k.Block != rows || len(k.Filled) != 0 {
		t.Errorf("rows with their own hashes are changed: %+v", k)
	}
}

func cmdRow(id, cmd, hash string) string {
	return `{"id":"` + id + `","text":"it ran","kind":"process","evidence":[{"command":"` + cmd + `","output_sha256":"` + hash + `"}]}`
}

// With no hash to give, submit says for which claim and why, in the words of `claims hash`, and takes none of the rows.
// The file stays, and once the command ran the same file goes through.
func TestSubmitWithNoHashToGiveTakesNothing(t *testing.T) {
	calls := []auditCall{
		{id: "toolu_a", cmd: "go vet ./...", out: "clean\n"},
		{id: "toolu_e", cmd: "true", out: ""},
		{id: "toolu_s", cmd: "ls", out: "f\n", cwd: "sub"},
		{id: "toolu_r", cmd: "echo no", out: "refused", refuse: true},
	}
	for cmd, want := range map[string]string{
		"go test ./...": "no call in this session ran exactly `go test ./...` as its own call",
		"true":          "`true` (record #4) printed nothing",
		"ls":            "`ls` ran in ",
		"echo no":       "was refused by the kit",
	} {
		dir, tp := auditSession(t, calls)
		run([]string{"resume", "aaaaaaaa-1111-2222-3333-444444444444"}, nil, &bytes.Buffer{}, &bytes.Buffer{})
		var o, e bytes.Buffer
		chdirTest(t, dir)
		run([]string{"claims", "hash", cmd}, nil, &o, &e)
		says := strings.TrimSpace(strings.TrimPrefix(e.String(), "onedroid claims hash: "))
		code, got := submitRows(t, dir, noHashRow("C-001", "vet ran", "go vet ./...")+"\n"+noHashRow("C-002", "it ran", cmd))
		if code == 0 || !strings.Contains(got, "NOT received") || !strings.Contains(got, "C-002: "+says) || !strings.Contains(got, want) ||
			strings.Contains(got, "C-001") {
			t.Errorf("%q: %d %q, want C-002 with %q", cmd, code, got, says)
		}
		if _, err := os.Stat(filepath.Join(dir, "onedroid-claims.jsonl")); err != nil {
			t.Errorf("%q: the file of rows not received is gone: %v", cmd, err)
		}
		stopWith(t, dir, tp, "Done.")
		if k := lastKept(t); k.Block != "" {
			t.Errorf("%q: rows not received are kept: %+v", cmd, k)
		}
	}
}

// The answer is also right for the rarer rows: a problem in another row, a row with no valid id, a newer run in another
// folder, a call whose result is not there yet, and the heredoc form.
func TestWhatTheSubmitSaysOfAFilledHash(t *testing.T) {
	dir, _ := auditSession(t, []auditCall{
		{id: "toolu_a", cmd: "ls", out: "f\n"},
		{id: "toolu_b", cmd: "ls", out: "g\n", cwd: "sub"},
	})
	code, got := submitRows(t, dir, `{"id":"one","text":"x","kind":"process","evidence":[{"command":"ls"}]}`)
	for _, want := range []string{"0 valid", "line 1: `ls`, record #2, output_sha256 " + sha("f\n"), "(a later run of it, record #4, ran in "} {
		if code != 0 || !strings.Contains(got, want) {
			t.Errorf("a problem beside a filled hash: %d %q, want %q", code, got, want)
		}
	}
	in := map[string]any{"command": "sleep 9"}
	cliHook(t, "PreToolUse", map[string]any{"tool_name": "Bash", "tool_use_id": "toolu_n", "cwd": dir, "tool_input": in})
	tp, _ := filepath.Glob(filepath.Join(os.Getenv("CLAUDE_CONFIG_DIR"), "projects", "*", "*.jsonl"))
	line, _ := json.Marshal(map[string]any{"type": "assistant", "cwd": dir, "message": map[string]any{"role": "assistant", "content": []any{
		map[string]any{"type": "tool_use", "id": "toolu_n", "name": "Bash", "input": in}}}})
	b, _ := os.ReadFile(tp[0])
	os.WriteFile(tp[0], append(append(b, line...), '\n'), 0o600)
	fullCmds, fullCmdsLeftOut = map[string]map[string]string{}, map[string]bool{} // a new process reads the transcript afresh
	code, got = submitRows(t, dir, noHashRow("C-001", "slept", "sleep 9"))
	if code == 0 || !strings.Contains(got, "ran, but its result is not in Claude Code's transcript") || !strings.Contains(got, "Write the whole file anew") {
		t.Errorf("a call with no result yet: %d %q", code, got)
	}
	var o, e bytes.Buffer
	if code := run([]string{"claims", "submit"}, strings.NewReader(noHashRow("C-001", "x", "never")), &o, &e); code == 0 ||
		!strings.Contains(e.String(), "submit all the rows again") || strings.Contains(e.String(), "Write the whole file") {
		t.Errorf("the heredoc form: %d %q", code, e.String())
	}
}

// Outside a session there is no record to take a hash from: said once per claim, never a guess.
func TestSubmitFillsNothingOutsideASession(t *testing.T) {
	dir, _ := auditSession(t, []auditCall{{id: "toolu_a", cmd: "date", out: "one\n"}})
	t.Setenv("CLAUDE_CODE_SESSION_ID", "")
	if code, got := submitRows(t, dir, noHashRow("C-001", "date ran", "date")); code == 0 || !strings.Contains(got, "C-001: run it from inside the Claude Code session") {
		t.Errorf("submit outside a session: %d %q", code, got)
	}
}

// The heredoc form and a `test` pointer that names the command go the same way; a block in the reply is never filled
// in, and it still wins over the submitted rows.
func TestFillInTheOtherForms(t *testing.T) {
	calls := []auditCall{{id: "toolu_a", cmd: "go test ./...", out: "ok  example.com/reverse\n"}}
	row := `{"id":"C-001","text":"the suite ran","kind":"process","evidence":[{"test":"go test ./..."},{"command":"go test ./..."}]}`
	dir, tp := auditSession(t, calls)
	chdirTest(t, dir)
	cliHook(t, "PreToolUse", map[string]any{"tool_name": "Bash", "tool_use_id": "toolu_h", "cwd": dir,
		"tool_input": map[string]any{"command": "onedroid claims submit <<'EOF'\n" + row + "\nEOF"}})
	var o, e bytes.Buffer
	if code := run([]string{"claims", "submit"}, strings.NewReader(row+"\n"), &o, &e); code != 0 || strings.Count(o.String(), "record #2") != 2 {
		t.Fatalf("the heredoc: %d %q %q", code, o.String(), e.String())
	}
	reply := noHashRow("C-009", "the suite ran", "go test ./...")
	a := stopWith(t, dir, tp, block(reply))
	if !strings.Contains(a["reason"], "🟠 C-009") || !strings.Contains(a["reason"], "not valid") {
		t.Errorf("a block in the reply without a hash: %v", a)
	}
	if k := lastKept(t); k.Block != reply || len(k.Filled) != 0 {
		t.Errorf("a block in the reply is not kept as written: %+v", k)
	}
	dir, tp = auditSession(t, calls)
	if code, got := submitRows(t, dir, row); code != 0 {
		t.Fatalf("submit: %d %q", code, got)
	}
	stopWith(t, dir, tp, "Done.")
	if k := lastKept(t); strings.Count(k.Block, sha("ok  example.com/reverse\n")) != 2 || k.Valid != 1 || len(k.Filled) != 2 {
		t.Errorf("both pointers get the hash: %+v", k)
	}
}
