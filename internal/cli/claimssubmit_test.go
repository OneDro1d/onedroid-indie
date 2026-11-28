// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"bytes"
	"strings"
	"testing"
)

// `onedroid claims submit` says "received" only when the recorder kept these very rows. Seen live (19 Nov, Sonnet):
// the agent computed a hash into a shell variable in the same call (`T=$(… | sha256sum …)`, then rows with $T piped
// to the submit); the recorder, which reads the call before it runs, kept nothing, the command still said
// "4 claim(s) received", and the turn's claims were lost without a word.
func TestClaimsSubmitSaysReceivedOnlyWhenKept(t *testing.T) {
	auditSession(t, nil)
	row := `{"id":"C-001","text":"Reverse is defined","kind":"rule","evidence":[{"file":"reverse.go","line":4}]}`
	submit := func(stdin string) (int, string) {
		var out, errb bytes.Buffer
		code := run([]string{"claims", "submit"}, strings.NewReader(stdin), &out, &errb)
		return code, out.String() + errb.String()
	}

	// the documented call: its own Bash call, literal rows in a quoted heredoc
	cmd := "onedroid claims submit <<'EOF'\n" + row + "\nEOF"
	cliHook(t, "PreToolUse", map[string]any{"tool_name": "Bash", "tool_use_id": "toolu_ok", "tool_input": map[string]any{"command": cmd}})
	if code, got := submit(row + "\n"); code != 0 || !strings.Contains(got, "1 claim(s) received") {
		t.Fatalf("the documented call: %d %q", code, got)
	}

	// rows the recorder never saw (the submit is not the call's first command)
	unseen := strings.Replace(row, "C-001", "C-009", 1)
	if code, got := submit(unseen + "\n"); code == 0 || strings.Contains(got, "received;") || !strings.Contains(got, "its own Bash call") {
		t.Fatalf("rows the recorder did not keep: want a failure that says how to submit, got %d %q", code, got)
	}

	// rows the shell changed after the recorder read them (a $variable in an unquoted heredoc)
	withVar := strings.Replace(row, "Reverse is defined", "Reverse is defined at $L", 1)
	cmd = "L=4\nonedroid claims submit <<EOF\n" + withVar + "\nEOF"
	cliHook(t, "PreToolUse", map[string]any{"tool_name": "Bash", "tool_use_id": "toolu_var", "tool_input": map[string]any{"command": cmd}})
	expanded := strings.Replace(withVar, "$L", "4", 1)
	if code, got := submit(expanded + "\n"); code == 0 || strings.Contains(got, "received;") {
		t.Fatalf("rows changed by the shell: want a failure, got %d %q", code, got)
	}
}
