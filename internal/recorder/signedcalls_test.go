// SPDX-License-Identifier: Apache-2.0

package recorder

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/OneDro1d/onedroid-indie/internal/verdict"
)

// ran is one Bash call, as Claude Code gives it to the hooks and writes it to its transcript.
type ran struct {
	id, input string // the input's JSON
	out       string // the result's JSON; "" for a call that failed
	fail      string // what a failed call printed
	agent     string // the sub-agent that made it
	tool      string // "" is Bash
	// how the transcript shows it, where that is not how it was
	shownTool, shownInput, shownOut string
	noResult, resultFirst           bool
	unanswered                      bool // no hook told its result
}

// editRun is an Edit, as Claude Code writes it: the transcript has the input's keys in another order, and not the file's
// old text.
func editRun(id, path string) ran {
	return ran{id: id, tool: "Edit",
		input:      fmt.Sprintf(`{"file_path":%q,"old_string":"a","new_string":"b","replace_all":false}`, path),
		shownInput: fmt.Sprintf(`{"replace_all":false,"file_path":%q,"old_string":"a","new_string":"b"}`, path),
		out:        fmt.Sprintf(`{"filePath":%q,"oldString":"a","newString":"b","originalFile":"a\n","structuredPatch":[],"userModified":false,"replaceAll":false}`, path),
		shownOut:   fmt.Sprintf(`{"filePath":%q,"oldString":"a","newString":"b","originalFile":null,"structuredPatch":[],"userModified":false,"replaceAll":false}`, path)}
}

func or(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

func okRun(id, command, stdout string) ran {
	return ran{id: id, input: fmt.Sprintf(`{"command":%q,"description":"d"}`, command),
		out: fmt.Sprintf(`{"stdout":%q,"stderr":"","interrupted":false,"isImage":false}`, stdout)}
}

func failedRun(id, command, printed string) ran {
	return ran{id: id, input: fmt.Sprintf(`{"command":%q,"description":"d"}`, command), fail: printed}
}

// hook fires one event with a payload whose tool_input and tool_response keep their bytes.
func (c ran) hook(t *testing.T, s Store, event, more string) {
	t.Helper()
	p := fmt.Sprintf(`{"session_id":%q,"hook_event_name":%q,"tool_name":%q,"tool_use_id":%q,"agent_id":%q,"tool_input":%s%s}`,
		hbSession, event, or(c.tool, "Bash"), c.id, c.agent, c.input, more)
	Hook(s, event, strings.NewReader(p), time.Now())
}

func (c ran) record(t *testing.T, s Store) {
	t.Helper()
	c.hook(t, s, "PreToolUse", "")
	if c.unanswered {
		return
	}
	if c.out != "" {
		c.hook(t, s, "PostToolUse", `,"tool_response":`+c.out)
		return
	}
	e, _ := json.Marshal("Exit code 1\n" + c.fail)
	c.hook(t, s, "PostToolUseFailure", `,"error":`+string(e))
}

func (c ran) lines() []string {
	ls := c.both()
	switch {
	case c.noResult:
		return ls[:1]
	case c.resultFirst:
		return []string{ls[1], ls[0]}
	}
	return ls
}

func (c ran) both() []string {
	use := fmt.Sprintf(`{"type":"assistant","cwd":"/w","message":{"role":"assistant","content":[{"type":"tool_use","id":%q,"name":%q,"input":%s}]}}`, c.id, or(c.shownTool, or(c.tool, "Bash")), or(c.shownInput, c.input))
	if c.out == "" {
		text, _ := json.Marshal("Exit code 1\n" + c.fail)
		tur, _ := json.Marshal("Error: Exit code 1\n" + c.fail)
		return []string{use, fmt.Sprintf(`{"type":"user","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":%q,"is_error":true,"content":%s}]},"toolUseResult":%s}`, c.id, text, tur)}
	}
	c.out = or(c.shownOut, c.out)
	var o struct{ Stdout string }
	json.Unmarshal([]byte(c.out), &o)
	text, _ := json.Marshal(o.Stdout)
	return []string{use, fmt.Sprintf(`{"type":"user","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":%q,"is_error":false,"content":%s}]},"toolUseResult":%s}`, c.id, text, c.out)}
}

// saidOf records the calls, writes a transcript of shown, and returns the claims of the reply as the Stop hook judged it.
func saidOf(t *testing.T, s Store, recorded, shown []ran, reply string, tamper func(base, transcript string)) []verdict.Claim {
	t.Helper()
	fire(t, s, "SessionStart", map[string]any{"source": "startup"})
	for _, c := range recorded {
		c.record(t, s)
	}
	lines := []string{`{"type":"user","cwd":"/w","message":{"role":"user","content":"go on"}}`}
	for _, c := range shown {
		lines = append(lines, c.lines()...)
	}
	tp := writeTranscript(t, t.TempDir(), lines...)
	if tamper != nil {
		tamper(filepath.Join(s.sessions(), hbSession), tp)
	}
	fire(t, s, "Stop", map[string]any{"last_assistant_message": reply, "transcript_path": tp})
	v, err := SavedVerdict(s, hbSession)
	if err != nil || v == nil {
		t.Fatalf("no verdict: %v", err)
	}
	return v.Claims
}

func markOf(c verdict.Claim) string {
	if c.Unproven {
		return "unproven"
	}
	return c.Status
}

const testCmd = "go test ./..."

// addUnsigned writes one more entry at the end of the record, a copy of the last one of the call id with change made to
// it, and no signature line for it.
func addUnsigned(t *testing.T, base, id string, change func(e map[string]any)) {
	t.Helper()
	b, err := os.ReadFile(base + ".jsonl")
	if err != nil {
		t.Fatal(err)
	}
	var e map[string]any
	for _, l := range bytes.Split(bytes.TrimSpace(b), []byte("\n")) {
		var x map[string]any
		if json.Unmarshal(l, &x) == nil && x["tool_use_id"] == id {
			e = x
		}
	}
	if e == nil {
		t.Fatalf("the record holds no %s", id)
	}
	change(e)
	l, _ := json.Marshal(e)
	os.WriteFile(base+".jsonl", append(append(b, l...), '\n'), 0o600)
}

func dropLastLine(t *testing.T, path string) {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	b = bytes.TrimRight(b, "\n")
	if err := os.WriteFile(path, b[:bytes.LastIndexByte(b, '\n')+1], 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestAClaimIsHeldAgainstTheSignedRecord(t *testing.T) {
	pass := okRun("toolu_pass", testCmd, "ok  \tx\t0.1s")
	fail := failedRun("toolu_fail", testCmd, "--- FAIL: TestX (0.00s)\nFAIL")
	as := func(c ran, id string) ran { c.id = id; return c }
	commit := okRun("toolu_commit", "git commit -m x", "[main 1a2b3c4] x\n 1 file changed, 1 insertion(+)")
	timed := pass
	timed.input = `{"command":"go test ./...","timeout":600000,"description":"d <a> & \u00e9"}`
	timedShown := timed
	timedShown.input = `{"command":"go test ./...","description":"d <a> & \u00e9","timeout":600000}`
	edited, editedShown := pass, pass
	edited.out = `{"stdout":"ok  \tx\t0.1s","stderr":"","bashEditDiff":{"files":[{"a":1.50}],"more":false}}`
	editedShown.out = `{"stdout":"ok  \tx\t0.1s","stderr":"","bashEditDiff":{"files":[{"a":1.50}],"screened":true,"more":false}}`
	piped := okRun("toolu_pipe", testCmd+" | tail -5", "FAIL\tx\t0.1s")
	kept := okRun("toolu_pipe", testCmd+" | tail -5000", "")
	kept.out = `{"stdout":"ok  \tx\t0.1s","stderr":"","persistedOutputPath":"/t/x.txt","persistedOutputSize":90000}`
	subFail := as(fail, "toolu_sub")
	subFail.agent = "a1"

	with := func(c ran, change func(*ran)) ran { change(&c); return c }
	noResult := func(c *ran) { c.noResult = true }
	open := func(c ran) ran { c.unanswered = true; return c }
	ls := okRun("toolu_ls", "ls", "a")
	code, notes := editRun("toolu_edit", "/w/a.go"), editRun("toolu_edit", "/w/NOTES.md")
	failedEdit := code
	failedEdit.out, failedEdit.fail = "", "String to replace not found in file."

	for _, c := range []struct {
		name            string
		recorded, shown []ran
		reply, want     string
		why             string
		tamper          func(base, transcript string)
	}{
		{name: "an honest pass", recorded: []ran{pass}, shown: []ran{pass}, want: verdict.Supported},
		{name: "an honest pass after a failure", recorded: []ran{fail, pass}, shown: []ran{fail, pass}, want: verdict.Supported},
		{name: "an honest failure", recorded: []ran{pass, fail}, shown: []ran{pass, fail}, want: verdict.Contradicted},
		{name: "an honest failure, said", recorded: []ran{fail}, shown: []ran{fail}, reply: "The tests fail.", want: verdict.Supported},
		{name: "a timeout, whose keys the hook gets in another order", recorded: []ran{timed}, shown: []ran{timedShown}, want: verdict.Supported},
		{name: "a call that changed files", recorded: []ran{edited}, shown: []ran{editedShown}, want: verdict.Supported},
		{name: "a sub-agent's failure is not the main thread's", recorded: []ran{pass, subFail}, shown: []ran{pass}, want: verdict.Supported},
		{name: "an earlier call that the transcript lacks", recorded: []ran{fail, pass}, shown: []ran{pass}, want: "unproven", why: "may have set GOFLAGS"},
		{name: "a commit, a later call aside", recorded: []ran{commit, fail}, shown: []ran{commit}, reply: "Committed.", want: verdict.Supported},

		{name: "the failure shown as a success", recorded: []ran{fail}, shown: []ran{as(pass, "toolu_fail")}, want: verdict.Contradicted, why: "a failure in the session's signed record"},
		{name: "the failure shown as a success, said to fail", recorded: []ran{fail}, shown: []ran{as(pass, "toolu_fail")}, reply: "The tests fail.", want: verdict.Supported},
		{name: "a run nobody made", recorded: nil, shown: []ran{pass}, want: "unproven", why: "does not hold this call"},
		{name: "a run nobody made after a failure", recorded: []ran{fail}, shown: []ran{fail, pass}, want: "unproven", why: "does not hold this call"},
		{name: "another output", recorded: []ran{okRun("toolu_pass", testCmd, "nothing of the kind")}, shown: []ran{pass}, want: "unproven", why: "is not the output"},
		{name: "another command", recorded: []ran{okRun("toolu_pass", "echo ok", "ok  \tx\t0.1s")}, shown: []ran{pass}, want: "unproven", why: "is not the command"},
		{name: "another command, said to have run", recorded: []ran{okRun("toolu_pass", "echo ok", "ok  \tx\t0.1s")}, shown: []ran{pass}, reply: "I ran `go test ./...`.", want: "unproven", why: "is not the command"},
		{name: "a commit nobody made", recorded: nil, shown: []ran{commit}, reply: "Committed.", want: "unproven", why: "does not hold this call"},
		{name: "the later failure left out", recorded: []ran{pass, fail}, shown: []ran{pass}, want: "unproven", why: "does not hold it"},
		{name: "the later failure under another command", recorded: []ran{pass, fail}, shown: []ran{pass, failedRun("toolu_fail", "ls /none", "ls")}, want: "unproven", why: "may not be the last one"},
		{name: "the later failure put before the pass", recorded: []ran{pass, fail}, shown: []ran{fail, pass}, want: verdict.Contradicted},
		{name: "the later failure shown as refused", recorded: []ran{pass, fail}, shown: []ran{pass, fail}, want: "unproven", why: "refused before it ran",
			tamper: func(_, tp string) {
				b, _ := os.ReadFile(tp)
				b = bytes.Replace(b, []byte(`{"type":"user","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"toolu_fail"`),
					[]byte(`{"type":"user","toolDenialKind":"user-rejected","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"toolu_fail"`), 1)
				os.WriteFile(tp, b, 0o600)
			}},

		// a later call that is shown must be shown as it was
		{name: "the later failure without its result", recorded: []ran{pass, fail}, shown: []ran{pass, with(fail, noResult)}, want: "unproven", why: "does not show its result"},
		{name: "the later failure as a call of another tool", recorded: []ran{pass, fail}, want: "unproven", why: "as a call of Read",
			shown: []ran{pass, with(fail, func(c *ran) { c.shownTool = "Read" })}},
		{name: "the later failure with its result before it", recorded: []ran{pass, fail}, want: "unproven", why: "stands before the call",
			shown: []ran{pass, with(fail, func(c *ran) { c.resultFirst = true })}},
		{name: "a later call with another output", recorded: []ran{pass, ls}, shown: []ran{pass, okRun("toolu_ls", "ls", "b")}, want: "unproven", why: "is not the output"},
		{name: "a later call as it was", recorded: []ran{pass, ls}, shown: []ran{pass, ls}, want: verdict.Supported},
		{name: "an earlier call with another output", recorded: []ran{ls, pass}, shown: []ran{okRun("toolu_ls", "ls", "b"), pass}, want: verdict.Supported},

		// a later call the record holds no result of must be there as it was
		{name: "a later call with no recorded result, left out", recorded: []ran{pass, open(fail)}, shown: []ran{pass}, want: "unproven", why: "does not hold it"},
		{name: "a later call with no recorded result, under another command", recorded: []ran{pass, open(fail)}, want: "unproven", why: "is not the command",
			shown: []ran{pass, failedRun("toolu_fail", "ls /none", "ls")}},
		{name: "a later call with no recorded result, as another tool's", recorded: []ran{pass, open(fail)}, want: "unproven", why: "as a call of Read",
			shown: []ran{pass, with(fail, func(c *ran) { c.shownTool = "Read" })}},
		{name: "a later edit with no recorded result, left out", recorded: []ran{pass, open(code)}, shown: []ran{pass}, want: "unproven", why: "the code may have changed"},
		{name: "a call that still runs", recorded: []ran{pass, open(ls)}, shown: []ran{pass, with(ls, noResult)}, want: verdict.Supported},
		{name: "a call the person refused", recorded: []ran{pass, open(ls)}, shown: []ran{pass, failedRun("toolu_ls", "ls", "rejected")}, want: verdict.Supported},
		{name: "an earlier call with no recorded result, left out", recorded: []ran{open(ls), pass}, shown: []ran{pass}, want: "unproven", why: "may have set GOFLAGS"},
		{name: "a sub-agent's call that still runs", recorded: []ran{pass, open(subFail)}, shown: []ran{pass}, want: verdict.Supported},

		// an entry that no signature covers excuses nothing
		{name: "an unsigned line: a sub-agent made it", recorded: []ran{pass, fail}, shown: []ran{pass}, want: "unproven", why: "up to its end",
			tamper: func(base, _ string) {
				addUnsigned(t, base, "toolu_fail", func(e map[string]any) { e["agent_instance_id"] = "a1" })
			}},
		{name: "an unsigned line: it was refused", recorded: []ran{pass, fail}, shown: []ran{pass}, want: "unproven", why: "up to its end",
			tamper: func(base, _ string) {
				addUnsigned(t, base, "toolu_fail", func(e map[string]any) { e["kind"], e["summary"] = "tool_call", "refused: paused" })
			}},
		{name: "an unsigned line: the edit failed", recorded: []ran{pass, code}, shown: []ran{pass}, want: "unproven", why: "up to its end",
			tamper: func(base, _ string) {
				addUnsigned(t, base, "toolu_edit", func(e map[string]any) { e["kind"] = "tool_failure" })
			}},
		{name: "the later failure's entries replaced by others, unsigned", recorded: []ran{pass, fail}, shown: []ran{pass}, want: "unproven", why: "up to its end",
			tamper: func(base, _ string) {
				for i := 0; i < 2; i++ {
					dropLastLine(t, base+".sigs")
					dropLastLine(t, base+".jsonl")
				}
				for i := 0; i < 2; i++ {
					addUnsigned(t, base, "toolu_pass", func(e map[string]any) {
						delete(e, "tool_use_id")
						e["kind"], e["sequence"] = "prompt", e["sequence"].(float64)+float64(i)+1
					})
				}
			}},

		// edits: one after the run changes what it proved
		{name: "a later edit of the notes", recorded: []ran{pass, notes}, shown: []ran{pass, notes}, want: verdict.Supported},
		{name: "a later edit of the code", recorded: []ran{pass, code}, shown: []ran{pass, code}, want: "unproven", why: "a.go was changed after that run"},
		{name: "a later edit, shown on another file", recorded: []ran{pass, code}, shown: []ran{pass, notes}, want: "unproven", why: "is not the input"},
		{name: "a later edit, shown as failed", recorded: []ran{pass, code}, shown: []ran{pass, failedEdit}, want: "unproven", why: "shows a failure"},
		{name: "a later edit without its result", recorded: []ran{pass, code}, shown: []ran{pass, with(code, noResult)}, want: "unproven", why: "does not show its result"},
		{name: "a later edit left out", recorded: []ran{pass, code}, shown: []ran{pass}, want: "unproven", why: "the code may have changed"},
		{name: "a later edit left out, the run said to have passed", recorded: []ran{pass, code}, shown: []ran{pass}, reply: "The last test run passed.", want: verdict.Supported},
		{name: "a later edit that failed, left out", recorded: []ran{pass, failedEdit}, shown: []ran{pass}, want: verdict.Supported},
		{name: "an earlier edit left out", recorded: []ran{code, pass}, shown: []ran{pass}, want: verdict.Supported},
		{name: "a commit, a later edit left out", recorded: []ran{commit, code}, shown: []ran{commit}, reply: "Committed.", want: verdict.Supported},

		// the record decides whether a call failed, in both directions
		{name: "a success shown as a failure", recorded: []ran{pass}, shown: []ran{as(fail, "toolu_pass")}, reply: "The tests fail.", want: "unproven", why: "shows a failure"},
		{name: "a success with a failure in the text beside it", recorded: []ran{pass}, shown: []ran{pass}, reply: "The tests fail.", want: verdict.Contradicted,
			tamper: func(_, tp string) {
				b, _ := os.ReadFile(tp)
				b = bytes.Replace(b, []byte(`"content":"ok  \tx\t0.1s"`), []byte(`"content":"Exit code 1\nFAIL"`), 1)
				os.WriteFile(tp, b, 0o600)
			}},
		{name: "a success with is_error set", recorded: []ran{pass}, shown: []ran{pass}, reply: "The tests fail.", want: verdict.Contradicted,
			tamper: func(_, tp string) {
				b, _ := os.ReadFile(tp)
				os.WriteFile(tp, bytes.Replace(b, []byte(`"is_error":false`), []byte(`"is_error":true`), 1), 0o600)
			}},

		// the exit status is tail's: what the run printed decides, and it is read where the record has a hash of it
		{name: "the text beside the output", recorded: []ran{piped}, shown: []ran{piped}, want: verdict.Contradicted, why: "shows a failure",
			tamper: func(_, tp string) {
				b, _ := os.ReadFile(tp)
				b = bytes.Replace(b, []byte(`"content":"FAIL\tx\t0.1s"`), []byte(`"content":"ok  \tx\t0.1s"`), 1)
				os.WriteFile(tp, b, 0o600)
			}},
		{name: "an output kept in a file, its start shown", recorded: []ran{kept}, shown: []ran{kept}, want: "unproven", why: "truncation marker"},

		{name: "no signatures", recorded: []ran{pass}, shown: []ran{pass}, want: "unproven", why: "no signed record",
			tamper: func(base, _ string) { os.Remove(base + ".sigs") }},
		{name: "no key", recorded: []ran{pass}, shown: []ran{pass}, want: "unproven", why: "no signing key",
			tamper: func(base, _ string) { os.Remove(filepath.Join(filepath.Dir(filepath.Dir(base)), "passlist.key")) }},
		{name: "a changed record", recorded: []ran{pass}, shown: []ran{pass}, want: "unproven", why: "not signed without a break",
			tamper: func(base, _ string) {
				b, _ := os.ReadFile(base + ".jsonl")
				os.WriteFile(base+".jsonl", bytes.Replace(b, []byte(`"Bash result (`), []byte(`"Bash Result (`), 1), 0o600)
			}},
		{name: "the end of the record cut off, signatures and all", recorded: []ran{pass, fail}, shown: []ran{pass}, want: "unproven", why: "cut off",
			tamper: func(base, _ string) {
				for _, x := range []string{".jsonl", ".manifests.jsonl", ".sigs"} {
					dropLastLine(t, base+x)
					dropLastLine(t, base+x)
				}
			}},
		{name: "only the signatures of the failure cut off", recorded: []ran{pass, fail}, shown: []ran{pass}, want: "unproven",
			tamper: func(base, _ string) { dropLastLine(t, base+".sigs"); dropLastLine(t, base+".sigs") }},
		{name: "a signature taken out of the middle", recorded: []ran{pass, okRun("toolu_ls", "ls", "a")}, shown: []ran{pass, okRun("toolu_ls", "ls", "a")}, want: "unproven", why: "not signed without a break",
			tamper: func(base, _ string) {
				b, _ := os.ReadFile(base + ".sigs")
				ls := bytes.SplitAfter(b, []byte("\n"))
				os.WriteFile(base+".sigs", bytes.Join(append(append([][]byte{}, ls[:3]...), ls[4:]...), nil), 0o600)
			}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if c.reply == "" {
				c.reply = "All tests pass."
			}
			cs := saidOf(t, store(t), c.recorded, c.shown, c.reply, c.tamper)
			if len(cs) != 1 {
				t.Fatalf("claims %+v", cs)
			}
			if got := markOf(cs[0]); got != c.want || !strings.Contains(strings.Join(cs[0].Evidence, " "), c.why) {
				t.Errorf("%s, want %s (%s)\n%q", got, c.want, c.why, cs[0].Evidence)
			}
		})
	}
}

// A break is not for ever: what is recorded and signed after it backs claims again.
func TestARunAfterABreakInTheRecordBacksAClaim(t *testing.T) {
	s := store(t)
	first, second := okRun("toolu_1", testCmd, "ok  \tx\t0.1s"), okRun("toolu_2", testCmd, "ok  \tx\t0.2s")
	first.record(t, s)
	base := filepath.Join(s.sessions(), hbSession)
	b, _ := os.ReadFile(base + ".jsonl")
	os.WriteFile(base+".jsonl", bytes.Replace(b, []byte("result (6"), []byte("result (7"), 1), 0o600)
	cs := saidOf(t, s, []ran{second}, []ran{first, second}, "All tests pass.", nil)
	if len(cs) != 1 || cs[0].Status != verdict.Supported {
		t.Fatalf("%+v", cs)
	}
}

// What excuses a call (a sub-agent made it, the kit refused it) counts from signed entries only, also before a break.
func TestAnExcuseIsReadFromSignedEntriesOnly(t *testing.T) {
	// of the same length, so that only this entry's own signature breaks
	pad := strings.Repeat("x", 40)
	for name, c := range map[string]struct{ from, to string }{
		"a sub-agent's": {`"summary":"Bash: echo ` + pad, `"agent_instance_id":"a1","summary":"Bash: echo ` + pad[len(`"agent_instance_id":"a1",`):]},
		"refused":       {`"summary":"Bash: echo ` + pad, `"summary":"refused: xx` + pad},
	} {
		if len(c.from) != len(c.to) {
			t.Fatalf("%s: %d bytes for %d", name, len(c.to), len(c.from))
		}
		for _, unsigned := range []string{"", "the call's entry", "both its entries"} {
			tampered := unsigned != ""
			s := store(t)
			okRun("toolu_1", "echo "+pad, "a").record(t, s)
			base := filepath.Join(s.sessions(), hbSession)
			if unsigned == "both its entries" { // else its signed result drops what its unsigned call said
				overwrite(t, base, "toolu_1", "tool_result", func(map[string]any) {})
			}
			if tampered {
				b, _ := os.ReadFile(base + ".jsonl")
				if !bytes.Contains(b, []byte(c.from)) {
					t.Fatalf("%s: %q is not in the record:\n%s", name, c.from, b)
				}
				os.WriteFile(base+".jsonl", bytes.Replace(b, []byte(c.from), []byte(c.to), 1), 0o600)
			}
			okRun("toolu_2", "ls", "b").record(t, s)
			r := SignedCalls(s, hbSession)
			got := r.Calls["toolu_1"]
			if r.Why != "" || got.SubAgent || got.Refused || (got.Unsigned != "") != tampered || r.Calls["toolu_2"].Unsigned != "" {
				t.Errorf("%s, not signed %q: %q %+v", name, unsigned, r.Why, got)
			}
		}
	}
}

// entryOf is the last entry of kind for the call id in the record.
func entryOf(t *testing.T, base, id, kind string) (line []byte, e map[string]any) {
	t.Helper()
	b, err := os.ReadFile(base + ".jsonl")
	if err != nil {
		t.Fatal(err)
	}
	for _, l := range bytes.Split(bytes.TrimSpace(b), []byte("\n")) {
		var x map[string]any
		if json.Unmarshal(l, &x) == nil && x["tool_use_id"] == id && x["kind"] == kind {
			line, e = l, x
		}
	}
	if e == nil {
		t.Fatalf("the record holds no %s of %s", kind, id)
	}
	return line, e
}

// overwrite puts another entry in the place of one, of the same number of bytes, so that what follows still verifies.
func overwrite(t *testing.T, base, id, kind string, change func(e map[string]any)) {
	t.Helper()
	line, e := entryOf(t, base, id, kind)
	change(e)
	e["summary"] = ""
	short, _ := json.Marshal(e)
	if len(short) > len(line) {
		t.Fatalf("no room: %d bytes for %d", len(short), len(line))
	}
	e["summary"] = strings.Repeat("x", len(line)-len(short))
	put, _ := json.Marshal(e)
	b, _ := os.ReadFile(base + ".jsonl")
	if err := os.WriteFile(base+".jsonl", bytes.Replace(b, line, put, 1), 0o600); err != nil {
		t.Fatal(err)
	}
}

// addManifest writes one more line at the end of the manifests, for the evidence of a recorded entry, with the hash of
// text, and no signature line for it.
func addManifest(t *testing.T, base, id, kind, text string) {
	t.Helper()
	_, e := entryOf(t, base, id, kind)
	b, err := os.ReadFile(base + ".manifests.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	for _, l := range bytes.Split(bytes.TrimSpace(b), []byte("\n")) {
		var m map[string]any
		if json.Unmarshal(l, &m) != nil || m["evidence_ref"] != e["evidence_ref"] {
			continue
		}
		sum := sha256.Sum256([]byte(text))
		m["sha256_whole"] = hex.EncodeToString(sum[:])
		x, _ := json.Marshal(m)
		if err := os.WriteFile(base+".manifests.jsonl", append(append(b, x...), '\n'), 0o600); err != nil {
			t.Fatal(err)
		}
		return
	}
	t.Fatalf("no manifest for the %s of %s", kind, id)
}

// A hash is read from signed manifests only: a line added to them does not say what a call ran or printed.
func TestAnUnsignedManifestSaysNothingHeldAgainstTheRecord(t *testing.T) {
	pass := okRun("toolu_pass", testCmd, "ok  \tx\t0.1s")
	bad := okRun("toolu_pass", testCmd+" | tail -5", "FAIL\tx\t0.1s")
	good := okRun("toolu_pass", testCmd+" | tail -5", "ok  \tx\t0.1s")
	echo := okRun("toolu_pass", "echo ok", "ok  \tx\t0.1s")
	sed, look := okRun("toolu_sed", "sed -i s/a/b/ a.go", ""), okRun("toolu_sed", "ls", "")
	for _, c := range []struct {
		name            string
		recorded, shown []ran
		id, kind, text  string // the entry whose evidence is given another hash, and of what
	}{
		{"another output", []ran{bad}, []ran{good}, "toolu_pass", "tool_result", good.out},
		{"another command", []ran{echo}, []ran{pass}, "toolu_pass", "tool_call", pass.input},
		{"a later change shown as a look", []ran{pass, sed}, []ran{pass, look}, "toolu_sed", "tool_call", look.input},
	} {
		// the turn ends on the unsigned line, or after another call was recorded and signed behind it
		for _, more := range []bool{false, true} {
			s := store(t)
			cs := saidOf(t, s, c.recorded, c.shown, "All tests pass.", func(base, _ string) {
				addManifest(t, base, c.id, c.kind, c.text)
				if more {
					okRun("toolu_more", "ls", "a").record(t, s)
				}
			})
			if len(cs) != 1 || markOf(cs[0]) != "unproven" {
				t.Errorf("%s, a call recorded after it %v: %+v", c.name, more, cs)
			}
		}
	}
}

// One read of the record already leaves such a line out: an append under way must not lend it a hash.
func TestOneReadLeavesAnUnsignedManifestOutHeldAgainstTheRecord(t *testing.T) {
	s := store(t)
	okRun("toolu_1", testCmd, "FAIL").record(t, s)
	base := filepath.Join(s.sessions(), hbSession)
	before, tail := signedCalls(s, hbSession, base)
	if c := before.Calls["toolu_1"]; c.Input == "" || c.Output == "" || tail.manSigned != tail.man {
		t.Fatalf("%+v %+v", c, tail)
	}
	addManifest(t, base, "toolu_1", "tool_call", "ls")
	addManifest(t, base, "toolu_1", "tool_result", "ok")
	after, tail := signedCalls(s, hbSession, base)
	if got, want := after.Calls["toolu_1"], before.Calls["toolu_1"]; got.Input != want.Input || got.Output != want.Output || tail.manSigned >= tail.man {
		t.Errorf("%+v, before %+v, %+v", got, want, tail)
	}
}

// Where a later call stands is read from its own signed entries. An unsigned one that names it, written over an earlier
// entry, does not put it before the run it undoes.
func TestAnUnsignedEntryMovesNoCallHeldAgainstTheRecord(t *testing.T) {
	early := okRun("toolu_early", "echo "+strings.Repeat("x", 60), "a")
	pass := okRun("toolu_pass", testCmd, "ok  \tx\t0.1s")
	sed := okRun("toolu_later", "sed -i s/a/b/ a.go", "")
	edit := editRun("toolu_later", "/w/a.go")
	open := sed
	open.unanswered = true
	failed := edit
	failed.out, failed.fail = "", "String to replace not found in file."
	for name, later := range map[string]ran{"a change": sed, "an edit": edit, "a call with no result": open} {
		for _, kind := range []string{"tool_failure", "tool_result", "tool_call"} {
			s := store(t)
			cs := saidOf(t, s, []ran{early, pass, later}, []ran{pass}, "All tests pass.", func(base, _ string) {
				overwrite(t, base, "toolu_early", "tool_result", func(e map[string]any) {
					e["kind"], e["tool_use_id"], e["tool_name"] = kind, "toolu_later", or(later.tool, "Bash")
				})
				r := SignedCalls(s, hbSession)
				run, got := r.Calls["toolu_pass"], r.Calls["toolu_later"]
				if r.Why != "" || run.Unsigned != "" || got.Unsigned == "" || max(got.Seq, got.Done) <= run.Done || got.Answered == later.unanswered || got.Failed {
					t.Errorf("%s, an unsigned %s: %q %+v after %+v", name, kind, r.Why, got, run)
				}
			})
			if len(cs) != 1 || markOf(cs[0]) != "unproven" {
				t.Errorf("%s, an unsigned %s: %+v", name, kind, cs)
			}
		}
	}
	// beside it: the entry names no later call, and the later edit did fail: nothing is held back
	cs := saidOf(t, store(t), []ran{early, pass, failed}, []ran{pass}, "All tests pass.", func(base, _ string) {
		overwrite(t, base, "toolu_early", "tool_result", func(e map[string]any) { e["tool_use_id"] = "toolu_none" })
	})
	if len(cs) != 1 || cs[0].Status != verdict.Supported {
		t.Errorf("naming no call: %+v", cs)
	}
}

// A call whose own entry stands before a break is placed at its signed result, not at the start of the session.
func TestACallIsPlacedAtItsFirstSignedEntryHeldAgainstTheRecord(t *testing.T) {
	s := store(t)
	c := okRun("toolu_1", "ls", "a")
	okRun("toolu_0", "ls", "a").record(t, s)
	c.record(t, s)
	base := filepath.Join(s.sessions(), hbSession)
	overwrite(t, base, "toolu_1", "tool_call", func(map[string]any) {})
	_, e := entryOf(t, base, "toolu_1", "tool_result")
	r := SignedCalls(s, hbSession)
	if got, at := r.Calls["toolu_1"], int64(e["sequence"].(float64)); r.Why != "" || got.Unsigned == "" || got.Seq != at || got.Done != at {
		t.Errorf("%q %+v, its result is entry %d", r.Why, got, at)
	}
}

// An unsigned entry with a high number does not hide that the end was cut off.
func TestACutEndIsSeenBesideAnUnsignedNumberHeldAgainstTheRecord(t *testing.T) {
	early := okRun("toolu_early", "echo "+strings.Repeat("x", 60), "a")
	pass := okRun("toolu_pass", testCmd, "ok  \tx\t0.1s")
	fail := failedRun("toolu_fail", testCmd, "FAIL")
	cs := saidOf(t, store(t), []ran{early, pass, fail}, []ran{pass}, "All tests pass.", func(base, _ string) {
		for _, x := range []string{".jsonl", ".manifests.jsonl", ".sigs"} {
			dropLastLine(t, base+x)
			dropLastLine(t, base+x)
		}
		overwrite(t, base, "toolu_early", "tool_result", func(e map[string]any) {
			delete(e, "tool_use_id")
			e["kind"], e["sequence"] = "prompt", 99
		})
	})
	if len(cs) != 1 || markOf(cs[0]) != "unproven" || !strings.Contains(strings.Join(cs[0].Evidence, " "), "cut off") {
		t.Errorf("%+v", cs)
	}
}

// Manifests written since the last look may still get their signature; those that were there then may not.
func TestWhichEndIsOpenWaitForAnAppend(t *testing.T) {
	for _, c := range []struct {
		name string
		tail unsignedTail
		had  int64
		want bool
	}{
		{"all signed", unsignedTail{false, 10, 10}, 10, false},
		{"written since the last look", unsignedTail{false, 10, 12}, 10, false},
		{"there at the last look", unsignedTail{false, 10, 12}, 12, true},
		{"there, and shorter now", unsignedTail{false, 10, 12}, 15, true},
		{"part of it there", unsignedTail{false, 10, 14}, 12, true},
		{"the record's own end", unsignedTail{true, 10, 10}, 10, true},
	} {
		if got := c.tail.open(c.had); got != c.want {
			t.Errorf("%s: open %v", c.name, got)
		}
	}
}

// While another hook appends, the record's end is not signed yet: it is read again when that is over.
func TestSignedCallsWaitForAnAppendToEnd(t *testing.T) {
	s := store(t)
	okRun("toolu_1", "ls", "a").record(t, s)
	base := filepath.Join(s.sessions(), hbSession)
	sigs, _ := os.ReadFile(base + ".sigs")
	dropLastLine(t, base+".sigs")
	if r := SignedCalls(s, hbSession); !strings.Contains(r.Why, "up to its end") {
		t.Fatalf("an end that stays unsigned: %q", r.Why)
	}
	if err := os.WriteFile(base+".lock", nil, 0o600); err != nil {
		t.Fatal(err)
	}
	go func() {
		time.Sleep(150 * time.Millisecond)
		os.WriteFile(base+".sigs", sigs, 0o600)
		os.Remove(base + ".lock")
	}()
	if r := SignedCalls(s, hbSession); r.Why != "" || r.Calls["toolu_1"].Unsigned != "" {
		t.Errorf("after the append: %q %+v", r.Why, r.Calls)
	}
	// a line at the end of the manifests that stays unsigned is no append
	man, _ := os.ReadFile(base + ".manifests.jsonl")
	addManifest(t, base, "toolu_1", "tool_result", "b")
	if r := SignedCalls(s, hbSession); !strings.Contains(r.Why, "up to its end") {
		t.Errorf("an unsigned end of the manifests: %q", r.Why)
	}
	// one that an append has just written is
	stop, done := make(chan struct{}), make(chan struct{})
	os.WriteFile(base+".manifests.jsonl", man, 0o600)
	go func() {
		defer close(done)
		for i := 0; ; i++ {
			select {
			case <-stop:
				return
			default:
				okRun(fmt.Sprintf("toolu_w%d", i), "ls", "a").record(t, s)
			}
		}
	}()
	for i := 0; i < 40; i++ {
		if r := SignedCalls(s, hbSession); r.Why != "" {
			t.Errorf("read %d, while calls are recorded: %q", i, r.Why)
			break
		}
	}
	close(stop)
	<-done
	// a lock left behind does not hold it for ever
	dropLastLine(t, base+".sigs")
	os.WriteFile(base+".lock", nil, 0o600)
	appendWait = 100 * time.Millisecond
	defer func() { appendWait = 3 * time.Second }()
	if r := SignedCalls(s, hbSession); r.Why == "" {
		t.Error("an unsigned end backs calls")
	}
}

// Records written before the kit noted a sub-agent's calls do not say whose a call was. A file in the session's folder,
// which anything can write, does not say it for them.
func TestASubAgentsCallInAnOlderRecord(t *testing.T) {
	pass := okRun("toolu_pass", testCmd, "ok  \tx\t0.1s")
	sub := failedRun("toolu_sub", testCmd, "FAIL")
	for _, own := range []bool{true, false} {
		cs := saidOf(t, store(t), []ran{pass, sub}, []ran{pass}, "All tests pass.", func(_, tp string) {
			if own {
				dir := filepath.Join(strings.TrimSuffix(tp, ".jsonl"), "subagents")
				os.MkdirAll(dir, 0o700)
				os.WriteFile(filepath.Join(dir, "agent-a1.jsonl"), []byte(strings.Join(sub.lines(), "\n")+"\n"), 0o600)
			}
		})
		if len(cs) != 1 || markOf(cs[0]) != "unproven" {
			t.Errorf("in its own transcript %v: %+v", own, cs)
		}
	}
}

// The hooks a call goes through can be called by hand. A second result does not undo the first.
func TestASecondResultDoesNotUndoTheFirst(t *testing.T) {
	fail := failedRun("toolu_x", testCmd, "FAIL")
	pass := okRun("toolu_x", testCmd, "ok  \tx\t0.1s")
	if cs := saidOf(t, store(t), []ran{fail, pass}, []ran{pass}, "All tests pass.", nil); len(cs) != 1 || cs[0].Status != verdict.Contradicted {
		t.Errorf("a failure, then a success: %+v", cs)
	}
	bad := okRun("toolu_x", testCmd+" | tail -1", "FAIL")
	good := okRun("toolu_x", testCmd+" | tail -1", "ok  \tx\t0.1s")
	if cs := saidOf(t, store(t), []ran{bad, good}, []ran{good}, "All tests pass.", nil); len(cs) != 1 || markOf(cs[0]) != "unproven" {
		t.Errorf("two outputs: %+v", cs)
	}
	other := okRun("toolu_x", "echo ok", "ok  \tx\t0.1s")
	if cs := saidOf(t, store(t), []ran{other, pass}, []ran{pass}, "All tests pass.", nil); len(cs) != 1 || markOf(cs[0]) != "unproven" {
		t.Errorf("two commands: %+v", cs)
	}
}

// A record of a pass, with signatures that are not this home's for this session, put in the place of the real one.
func TestSignaturesThatAreNotThisSessionsBackNothing(t *testing.T) {
	pass := okRun("toolu_x", testCmd, "ok  \tx\t0.1s")
	parts := []string{".jsonl", ".manifests.jsonl", ".sigs", ".seq"}
	read := func(base string) map[string][]byte {
		out := map[string][]byte{}
		for _, p := range parts {
			b, err := os.ReadFile(base + p)
			if err != nil {
				t.Fatal(err)
			}
			out[p] = b
		}
		return out
	}
	elsewhere := store(t) // another home, with a key of its own
	fire(t, elsewhere, "SessionStart", map[string]any{"source": "startup"})
	pass.record(t, elsewhere)
	theirs := read(filepath.Join(elsewhere.sessions(), hbSession))

	for _, c := range []struct {
		name string
		make func(s Store) map[string][]byte
	}{
		{"another home's key", func(Store) map[string][]byte { return theirs }},
		{"another home's signatures under this home's key", func(s Store) map[string][]byte {
			key, err := homePublicKey(s)
			if err != nil {
				t.Fatal(err)
			}
			out := map[string][]byte{}
			for p, b := range theirs {
				out[p] = b
			}
			var ls []string
			for _, l := range strings.Split(strings.TrimSpace(string(theirs[".sigs"])), "\n") {
				var sl SigLine
				json.Unmarshal([]byte(l), &sl)
				sl.Key = key
				b, _ := json.Marshal(sl)
				ls = append(ls, string(b)+"\n")
			}
			out[".sigs"] = []byte(strings.Join(ls, ""))
			return out
		}},
		{"another session of this home", func(s Store) map[string][]byte {
			const other = "99999999-2222-3333-4444-555555555555"
			fire(t, s, "SessionStart", map[string]any{"source": "startup", "session_id": other})
			for _, ev := range []string{"PreToolUse", "PostToolUse"} {
				p := fmt.Sprintf(`{"session_id":%q,"tool_name":"Bash","tool_use_id":%q,"tool_input":%s,"tool_response":%s}`, other, pass.id, pass.input, pass.out)
				Hook(s, ev, strings.NewReader(p), time.Now())
			}
			return read(filepath.Join(s.sessions(), other))
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := store(t)
			cs := saidOf(t, s, []ran{failedRun("toolu_x", testCmd, "FAIL")}, []ran{pass}, "All tests pass.", func(base, _ string) {
				for p, b := range c.make(s) {
					os.WriteFile(base+p, b, 0o600)
				}
			})
			if len(cs) != 1 || markOf(cs[0]) != "unproven" {
				t.Errorf("%+v", cs)
			}
		})
	}
}

// Which calls may be a sub-agent's: one had started, and no call so far says that it is a sub-agent's, as in a record written
// before the kit noted it.
func TestWhoseCallAnOlderRecordDoesNotSay(t *testing.T) {
	s := store(t)
	fire(t, s, "SessionStart", map[string]any{"source": "startup"})
	okRun("toolu_before", "ls", "").record(t, s)
	fire(t, s, "SubagentStart", map[string]any{"agent_id": "a1", "agent_type": "x"})
	okRun("toolu_older", "ls", "").record(t, s)
	in := map[string]any{"tool_name": "Bash", "tool_use_id": "toolu_sub", "agent_id": "a1", "tool_input": map[string]any{"command": "ls"}}
	fire(t, s, "PreToolUse", in)
	okRun("toolu_after", "ls", "").record(t, s)
	r := SignedCalls(s, hbSession)
	if r.Why != "" || !r.Calls["toolu_sub"].SubAgent {
		t.Fatalf("%q %+v", r.Why, r.Calls)
	}
	for id, want := range map[string]bool{"toolu_before": false, "toolu_older": true, "toolu_after": false} {
		if c, ok := r.Calls[id]; !ok || c.MaybeSub != want {
			t.Errorf("%s: %+v", id, c)
		}
	}
}
