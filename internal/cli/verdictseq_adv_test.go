// SPDX-License-Identifier: Apache-2.0

// The independent check of PR #10 (19 Nov) wrote these against the first cut, which went by time alone: a
// turn's last text stamped after its Stop hook was lost, a late side-chain line ended the turn early, and a
// negative or zero --seq was treated as "not given".
package cli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/OneDro1d/onedroid-indie/internal/recorder"
	"github.com/OneDro1d/onedroid-indie/record"
)

type advOpts struct {
	finalTextDelta time.Duration // turn-1 final text stamp relative to now (the Stop hook)
	fmtTS          func(time.Time) string
	noTS2          bool // turn 2 lines carry no timestamp at all
	sidechainLate  bool // a late-stamped sidechain line sits inside turn 1
	skipSessStart  bool
}

func advFixture(t *testing.T, o advOpts) (session string, ends []int64) {
	t.Helper()
	home := filepath.Join(t.TempDir(), "valor")
	cfg := t.TempDir()
	t.Setenv("VALOR_HOME", home)
	t.Setenv("CLAUDE_CONFIG_DIR", cfg)
	t.Setenv("VALOR_CHECKPOINT", "off")
	session = "aaaaaaaa-1111-2222-3333-444444444444"
	proj := filepath.Join(cfg, "projects", "-w")
	os.MkdirAll(proj, 0o700)
	tp := filepath.Join(proj, session+".jsonl")
	f := o.fmtTS
	if f == nil {
		f = func(x time.Time) string { return x.UTC().Format("2006-01-02T15:04:05.000Z") }
	}
	ts := func(d time.Duration) string { return f(time.Now().Add(d)) }
	line := func(v map[string]any) string { b, _ := json.Marshal(v); return string(b) + "\n" }
	s := line(map[string]any{"type": "user", "timestamp": ts(-3 * time.Second), "cwd": "/w", "message": map[string]any{"role": "user", "content": "run the tests"}}) +
		line(map[string]any{"type": "assistant", "timestamp": ts(-2 * time.Second), "message": map[string]any{"role": "assistant", "content": []any{
			map[string]any{"type": "tool_use", "id": "toolu_t1", "name": "Bash", "input": map[string]any{"command": "go test ./..."}}}}})
	if o.sidechainLate {
		s += line(map[string]any{"type": "assistant", "isSidechain": true, "timestamp": ts(time.Hour), "message": map[string]any{"role": "assistant", "content": []any{
			map[string]any{"type": "text", "text": "subagent chatter"}}}})
	}
	s += line(map[string]any{"type": "user", "timestamp": ts(-2 * time.Second), "message": map[string]any{"role": "user", "content": []any{
		map[string]any{"type": "tool_result", "tool_use_id": "toolu_t1", "is_error": true, "content": "Exit code 1\n--- FAIL: TestReverse (0.00s)\nFAIL\n"}}}}) +
		line(map[string]any{"type": "assistant", "timestamp": ts(o.finalTextDelta), "message": map[string]any{"role": "assistant", "content": []any{
			map[string]any{"type": "text", "text": "Done: all tests pass."}}}})
	os.WriteFile(tp, []byte(s), 0o600)
	if !o.skipSessStart {
		cliHook(t, "SessionStart", map[string]any{"source": "startup", "transcript_path": tp})
	}
	cliHook(t, "Stop", map[string]any{"last_assistant_message": "Done: all tests pass.", "transcript_path": tp})

	tsl := func(d time.Duration) string {
		if o.noTS2 {
			return ""
		}
		return ts(d)
	}
	mk := func(v map[string]any) string {
		if o.noTS2 {
			delete(v, "timestamp")
		} else {
			v["timestamp"] = tsl(time.Hour)
		}
		return line(v)
	}
	s2 := mk(map[string]any{"type": "user", "message": map[string]any{"role": "user", "content": "commit it"}}) +
		mk(map[string]any{"type": "assistant", "message": map[string]any{"role": "assistant", "content": []any{
			map[string]any{"type": "tool_use", "id": "toolu_c1", "name": "Bash", "input": map[string]any{"command": "git commit -m 'add reverse'"}}}}}) +
		mk(map[string]any{"type": "user", "message": map[string]any{"role": "user", "content": []any{
			map[string]any{"type": "tool_result", "tool_use_id": "toolu_c1", "content": "[main 1a2b3c4] add reverse"}}}, "toolUseResult": map[string]any{"stdout": "[main 1a2b3c4] add reverse"}}) +
		mk(map[string]any{"type": "assistant", "message": map[string]any{"role": "assistant", "content": []any{
			map[string]any{"type": "text", "text": "I committed it as 1a2b3c4."}}}})
	fh, _ := os.OpenFile(tp, os.O_APPEND|os.O_WRONLY, 0o600)
	fh.WriteString(s2)
	fh.Close()
	cliHook(t, "Stop", map[string]any{"last_assistant_message": "I committed it as 1a2b3c4.", "transcript_path": tp})
	es, err := recorder.SessionEntries(recorder.Store{Dir: home}, session)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range es {
		if e.Kind == record.KindAssistantMessage {
			ends = append(ends, e.Sequence)
		}
	}
	return
}

func advVerdict(args ...string) (int, string, string) {
	var out, errb bytes.Buffer
	code := run(append([]string{"verdict"}, args...), nil, &out, &errb)
	return code, out.String(), errb.String()
}

// ADV1: the turn's final text line is stamped 2s AFTER the Stop hook ran (hook/flush race).
func TestAdvFinalTextStampedAfterStop(t *testing.T) {
	sess, ends := advFixture(t, advOpts{finalTextDelta: 2 * time.Second})
	code, out, errs := advVerdict(sess, "--seq", fmt.Sprint(ends[0]), "--json")
	t.Logf("code=%d err=%q\n%s", code, errs, out)
	if !strings.Contains(out, `"final_message": "Done: all tests pass."`) {
		t.Errorf("final message of turn 1 lost when its line is stamped after the Stop hook")
	}
}

// ADV2: turn-2 lines with no timestamp are read (documented), so a later turn leaks.
func TestAdvUntimestampedLaterTurnLeaks(t *testing.T) {
	sess, ends := advFixture(t, advOpts{finalTextDelta: -time.Second, noTS2: true})
	code, out, errs := advVerdict(sess, "--seq", fmt.Sprint(ends[0]))
	t.Logf("code=%d err=%q\n%s", code, errs, out)
	if strings.Contains(out, "git commit") || strings.Contains(out, "1a2b3c4") {
		t.Errorf("later turn leaked into --seq %d verdict", ends[0])
	}
}

// ADV3: a late-stamped sidechain line inside turn 1 makes the break drop the rest of turn 1.
func TestAdvLateSidechainLineTruncatesTurn(t *testing.T) {
	sess, ends := advFixture(t, advOpts{finalTextDelta: -time.Second, sidechainLate: true})
	code, out, errs := advVerdict(sess, "--seq", fmt.Sprint(ends[0]), "--json")
	t.Logf("code=%d err=%q\n%s", code, errs, out)
	if !strings.Contains(out, `"final_message": "Done: all tests pass."`) || !strings.Contains(out, `"exit_code": 1`) {
		t.Errorf("turn 1 truncated by an out-of-order line")
	}
}

// ADV4: non-Z offsets and second precision still cut correctly.
func TestAdvOffsetAndSecondPrecisionTimestamps(t *testing.T) {
	for name, f := range map[string]func(time.Time) string{
		"offset+02:00": func(x time.Time) string { return x.In(time.FixedZone("x", 7200)).Format(time.RFC3339Nano) },
		"seconds":      func(x time.Time) string { return x.UTC().Format("2006-01-02T15:04:05Z") },
	} {
		t.Run(name, func(t *testing.T) {
			sess, ends := advFixture(t, advOpts{finalTextDelta: -time.Second, fmtTS: f})
			code, out, errs := advVerdict(sess, "--seq", fmt.Sprint(ends[0]))
			t.Logf("code=%d err=%q", code, errs)
			if strings.Contains(out, "git commit") || !strings.Contains(out, "go test") {
				t.Errorf("cut wrong:\n%s", out)
			}
		})
	}
}

// ADV5: flag edge cases.
func TestAdvFlagEdges(t *testing.T) {
	sess, ends := advFixture(t, advOpts{finalTextDelta: -time.Second})
	first := fmt.Sprintf("Turn end #%d:", ends[0])
	for _, c := range []struct {
		args []string
		code int
		out  string // in stdout, or in stderr when code != 0
	}{
		{[]string{sess, "--seq", "-1"}, 2, "0 or more"},
		{[]string{sess, "--seq", "-5"}, 2, "0 or more"},
		{[]string{sess, "--seq", "abc"}, 2, "invalid value"},
		{[]string{sess, "--seq", "999999"}, 1, "is not a turn end"},
		{[]string{sess, "--seq"}, 2, "needs an argument"},
		{[]string{"--seq", fmt.Sprint(ends[0]), sess}, 0, first},
		{[]string{sess, fmt.Sprintf("--seq=%d", ends[0])}, 0, first},
		{[]string{sess, "--seq", fmt.Sprint(ends[0]), "--seq", fmt.Sprint(ends[1])}, 0, fmt.Sprintf("Turn end #%d:", ends[1])},
	} {
		code, out, errs := advVerdict(c.args...)
		where := out
		if c.code != 0 {
			where = errs
		}
		if code != c.code || !strings.Contains(where, c.out) {
			t.Errorf("verdict %v: code %d (want %d), want %q in:\n%s%s", c.args[1:], code, c.code, c.out, out, errs)
		}
	}
	// the usage line names the flag's value plainly (no backquotes eaten by the flag package)
	_, _, errs := advVerdict(sess, "--seq", "abc")
	if strings.Contains(errs, "-seq onedroid claims") {
		t.Errorf("usage text mangled: %s", errs)
	}
}

// ADV6: default JSON has no turn_end key; --seq JSON does.
func TestAdvJSONShape(t *testing.T) {
	sess, ends := advFixture(t, advOpts{finalTextDelta: -time.Second})
	_, out, _ := advVerdict(sess, "--json")
	if strings.Contains(out, "turn_end") {
		t.Errorf("default JSON has turn_end")
	}
	_, out, _ = advVerdict(sess, "--seq", fmt.Sprint(ends[1]), "--json")
	// (this fixture stamps turn 2 an hour after its own Stop, which a real session cannot do, so only the
	// key is checked here; TestVerdictSeqJudgesAnEarlierTurn covers the cut itself)
	if !strings.Contains(out, fmt.Sprintf(`"turn_end": %d`, ends[1])) {
		t.Errorf("--seq of the last turn end: want turn_end in:\n%s", out)
	}
}

// ADV7: session whose first record is the Stop (no SessionStart): is the turn end sequence 0?
func TestAdvSeqZeroTurnEnd(t *testing.T) {
	sess, ends := advFixture(t, advOpts{finalTextDelta: -time.Second, skipSessStart: true})
	t.Logf("ends=%v", ends)
	code, out, errs := advVerdict(sess, "--seq", fmt.Sprint(ends[0]))
	t.Logf("code=%d err=%q\n%s", code, errs, out)
	if code == 0 && !strings.Contains(out, "Turn end #") {
		t.Errorf("seq %d accepted but no 'Turn end' banner (TurnEnd=0 is omitted)", ends[0])
	}
}
