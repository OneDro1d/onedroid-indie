// SPDX-License-Identifier: Apache-2.0

package verdict

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Outputs gives each output together with the record's answer to it, and backs nothing it did not compare.
func TestOutputsAreHeldAgainstTheRecord(t *testing.T) {
	use := func(id, tool, cmd string) string {
		return fmt.Sprintf(`{"type":"assistant","message":{"content":[{"type":"tool_use","id":%q,"name":%q,"input":{"command":%q}}]}}`, id, tool, cmd)
	}
	obj := func(out string) string { return fmt.Sprintf(`{"stdout":%q,"stderr":""}`, out) }
	block := func(id, text string, bad bool) string {
		return fmt.Sprintf(`{"type":"tool_result","tool_use_id":%q,"is_error":%v,"content":%q}`, id, bad, text)
	}
	result := func(tur string, blocks ...string) string {
		return fmt.Sprintf(`{"type":"user","message":{"content":[%s]},"toolUseResult":%s}`, strings.Join(blocks, ","), tur)
	}
	call := func(cmd, out string) RecordedCall {
		return RecordedCall{Tool: "Bash", Answered: true, Input: sumHex([]byte(fmt.Sprintf(`{"command":%q}`, cmd))), Output: sumHex([]byte(obj(out)))}
	}
	failed := call("vet", "")
	failed.Failed, failed.Output = true, sumHex([]byte("Exit code 1\nbad"))
	old := failed
	old.Output = ""
	rec := &Recorded{Calls: map[string]RecordedCall{"a": call("one", "1"), "b": call("two", "2"), "f": failed, "o": old, "u": {Tool: "Bash", Input: call("one", "").Input}}}

	for _, c := range []struct {
		name  string
		lines []string
		id    string
		text  string
		why   string // "" backed; "-" not named at all
	}{
		{"as it was", []string{use("a", "Bash", "one"), result(obj("1"), block("a", "1", false))}, "a", "1", ""},
		{"a line written twice", []string{use("a", "Bash", "one"), use("a", "Bash", "one"), result(obj("1"), block("a", "1", false)), result(obj("1"), block("a", "1", false))}, "a", "1", ""},
		{"another output", []string{use("a", "Bash", "one"), result(obj("9"), block("a", "9", false))}, "a", "9", "is not the output"},
		{"the text beside it", []string{use("a", "Bash", "one"), result(obj("1"), block("a", "9", false))}, "a", "1", ""},
		{"the result before the call", []string{result(obj("1"), block("a", "1", false)), use("a", "Bash", "one")}, "a", "1", "stands before the call"},
		{"a result before the call, and one after it", []string{result(obj("9"), block("a", "9", false)), use("a", "Bash", "one"), result(obj("1"), block("a", "1", false))}, "a", "1", "stands before the call"},
		{"a second result that differs", []string{use("a", "Bash", "one"), result(obj("1"), block("a", "1", false)), result(obj("9"), block("a", "9", false))}, "a", "9", "is not the output"},
		{"no result", []string{use("a", "Bash", "one")}, "a", "", "-"},
		{"no result in the record", []string{use("u", "Bash", "one"), result(obj("1"), block("u", "1", false))}, "u", "1", "holds no result"},
		{"not in the record", []string{use("x", "Bash", "one"), result(obj("1"), block("x", "1", false))}, "x", "1", "does not hold this call"},
		{"another tool's call", []string{use("a", "Read", "one"), result(obj("1"), block("a", "1", false))}, "a", "", "-"},
		{"another tool's call and its own", []string{use("a", "Read", "one"), use("a", "Bash", "one"), result(obj("1"), block("a", "1", false))}, "a", "1", "as a call of Read"},
		{"another command", []string{use("a", "Bash", "two"), result(obj("1"), block("a", "1", false))}, "a", "1", "is not the command"},
		{"two results on a line: the one whose result it is", []string{use("a", "Bash", "one"), use("b", "Bash", "two"), result(obj("1"), block("a", "1", false), block("b", "2", false))}, "a", "1", ""},
		{"two results on a line: the other", []string{use("a", "Bash", "one"), use("b", "Bash", "two"), result(obj("1"), block("a", "1", false), block("b", "2", false))}, "b", "2", "is not the output"},
		{"two results on a line, the text changed", []string{use("a", "Bash", "one"), use("b", "Bash", "two"), result(obj("1"), block("a", "9", false), block("b", "2", false))}, "a", "1", ""},
		{"a failed call", []string{use("f", "Bash", "vet"), result(`"Error: Exit code 1\nbad"`, block("f", "Exit code 1\nbad", true))}, "f", "Exit code 1\nbad", ""},
		{"a failed call with an output put beside it", []string{use("f", "Bash", "vet"), result(obj("fine"), block("f", "Exit code 1\nbad", true))}, "f", "Exit code 1\nbad", ""},
		{"a failed call shown as a success", []string{use("f", "Bash", "vet"), result(obj("fine"), block("f", "fine", false))}, "f", "fine", "shows a success"},
		{"a failed call of an older record", []string{use("o", "Bash", "vet"), result(`"x"`, block("o", "Exit code 1\nbad", true))}, "o", "Exit code 1\nbad", "holds no hash"},
		{"a success shown as a failure", []string{use("a", "Bash", "one"), result(obj("1"), block("a", "1", true))}, "a", "1", "shows a failure"},
		{"a line that is too long, after it", []string{use("a", "Bash", "one"), result(obj("1"), block("a", "1", false)), strings.Repeat("x", 70000)}, "a", "1", "could not be read to its end"},
		{"a line that is too long, before it", []string{strings.Repeat("x", 70000), use("a", "Bash", "one"), result(obj("1"), block("a", "1", false))}, "a", "", "-"},
	} {
		t.Run(c.name, func(t *testing.T) {
			keep := maxTranscriptLine
			maxTranscriptLine = 1 << 16
			defer func() { maxTranscriptLine = keep }()
			p := filepath.Join(t.TempDir(), "t.jsonl")
			if err := os.WriteFile(p, []byte(strings.Join(c.lines, "\n")+"\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			got, named := Outputs(p, rec)[c.id]
			if c.why == "-" {
				if named {
					t.Fatalf("named: %+v", got)
				}
				return
			}
			if !named || got.Text != c.text || (c.why == "") != (got.Why == "") || !strings.Contains(got.Why, c.why) {
				t.Errorf("named %v, %+v, want %q (%s)", named, got, c.text, c.why)
			}
		})
	}
	if n := len(Outputs(filepath.Join(t.TempDir(), "none"), rec)); n != 0 {
		t.Errorf("no transcript: %d outputs", n)
	}
	if o := Outputs(t.TempDir(), rec); len(o) != 0 {
		t.Errorf("a folder: %+v", o)
	}
}
