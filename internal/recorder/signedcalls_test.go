// SPDX-License-Identifier: Apache-2.0

package recorder

import (
	"bytes"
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
	p := fmt.Sprintf(`{"session_id":%q,"hook_event_name":%q,"tool_name":"Bash","tool_use_id":%q,"agent_id":%q,"tool_input":%s%s}`,
		hbSession, event, c.id, c.agent, c.input, more)
	Hook(s, event, strings.NewReader(p), time.Now())
}

func (c ran) record(t *testing.T, s Store) {
	t.Helper()
	c.hook(t, s, "PreToolUse", "")
	if c.out != "" {
		c.hook(t, s, "PostToolUse", `,"tool_response":`+c.out)
		return
	}
	e, _ := json.Marshal("Exit code 1\n" + c.fail)
	c.hook(t, s, "PostToolUseFailure", `,"error":`+string(e))
}

func (c ran) lines() []string {
	use := fmt.Sprintf(`{"type":"assistant","cwd":"/w","message":{"role":"assistant","content":[{"type":"tool_use","id":%q,"name":"Bash","input":%s}]}}`, c.id, c.input)
	if c.out == "" {
		text, _ := json.Marshal("Exit code 1\n" + c.fail)
		tur, _ := json.Marshal("Error: Exit code 1\n" + c.fail)
		return []string{use, fmt.Sprintf(`{"type":"user","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":%q,"is_error":true,"content":%s}]},"toolUseResult":%s}`, c.id, text, tur)}
	}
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
		{name: "an earlier call that the transcript lacks", recorded: []ran{fail, pass}, shown: []ran{pass}, want: verdict.Supported},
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

// Records written before the kit noted a sub-agent's calls: the call is in the sub-agent's own transcript.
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
		want := map[bool]string{true: verdict.Supported, false: "unproven"}[own]
		if len(cs) != 1 || markOf(cs[0]) != want {
			t.Errorf("in its own transcript %v: %+v, want %s", own, cs, want)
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
