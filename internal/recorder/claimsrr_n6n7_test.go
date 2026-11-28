// SPDX-License-Identifier: Apache-2.0

package recorder

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/OneDro1d/onedroid-indie/internal/claims"
)

// The ninth check of #28, N6: receivedRowsIn (claimsubmit.go) takes a kept <k>.submitted only when it is a JSON object
// that holds received_rows. A mutant that took an object without that field as "" rows survived every suite: a kept
// <k>.submitted that is a JSON object but not what ReceiveSubmitted writes (raw one-row rows kept by the previous build,
// d970ed3, at an upgrade in the middle of a turn; a {}; a pending call's content) was taken at the Stop as a submitted
// block of no rows, so the claims line said found and submitted with 0 rows, and with the claims ask on no ask was sent.
// These drive the real Stop hook with each such file at claims/<k>.submitted: nothing was submitted, the ask is sent,
// and the file does not outlive the Stop.
func TestStopNeverTakesAKeptObjectWithoutReceivedRows(t *testing.T) {
	const oneRow = `{"id":"C-001","text":"kept by the previous build","kind":"other","evidence":[{"file":"a.go","line":1}]}`
	pending := func(t *testing.T) []byte { // what keepPending keeps for a submit call, in a store of its own
		t.Helper()
		s := Store{Dir: t.TempDir()}
		keepPending(s, sess, oneRow, "", "toolu_pending")
		b, err := os.ReadFile(pendingPath(s, sess))
		if err != nil {
			t.Fatalf("setup: no pending call kept: %v", err)
		}
		return b
	}
	for _, c := range []struct {
		name string
		kept func(t *testing.T) []byte
	}{
		{"raw one-row rows, as the previous build (d970ed3) kept them", func(*testing.T) []byte { return []byte(oneRow) }},
		{"an empty object {}", func(*testing.T) []byte { return []byte("{}") }},
		{"a pending call's content", pending},
		{"an object whose received_rows is null", func(*testing.T) []byte { return []byte(`{"received_rows":null}`) }},
	} {
		t.Run(c.name, func(t *testing.T) {
			kept := c.kept(t)
			var probe map[string]any
			if err := json.Unmarshal(kept, &probe); err != nil {
				t.Fatalf("setup: the planted file is not a JSON object: %v", err)
			}
			if probe["received_rows"] != nil {
				t.Fatalf("setup: the planted file holds received_rows: %s", kept)
			}

			s := store(t)
			if err := SaveConfig(s, Config{ClaimsAsk: true}); err != nil {
				t.Fatal(err)
			}
			answer(t, s, "SessionStart", map[string]any{"source": "startup"})
			answer(t, s, "UserPromptSubmit", map[string]any{"prompt": "fix it"})
			answer(t, s, "PreToolUse", map[string]any{"tool_name": "Edit", "tool_input": map[string]any{"file_path": "a.go"}})
			p := submittedPath(s, sess)
			if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(p, kept, 0o600); err != nil {
				t.Fatal(err)
			}

			out := answer(t, s, "Stop", map[string]any{"last_assistant_message": "Fixed."})

			var a struct {
				Decision string `json:"decision"`
				Reason   string `json:"reason"`
			}
			if err := json.Unmarshal(out, &a); err != nil || a.Decision != "block" || a.Reason != claims.AskText {
				t.Errorf("with the claims ask on and %s at %s, the Stop sent no ask: %q %v", c.name, filepath.Base(p), out, err)
			}
			ls := claimsLines(t, s)
			if len(ls) != 1 {
				t.Fatalf("claims lines: %+v", ls)
			}
			if l := ls[0]; l.Found || l.Submitted || l.Block != nil || l.SHA256 != "" || l.Rows != 0 || !l.Asked {
				t.Errorf("%s at %s was taken as submitted: the claims line is %+v, want found false, submitted false, asked", c.name, filepath.Base(p), l)
			}
			sum := lastStop(t, s).Summary
			if strings.Contains(sum, "submitted (onedroid claims submit)") || !strings.Contains(sum, "claims: none, asked for a block") {
				t.Errorf("the Stop summary %q says rows were submitted, or no ask", sum)
			}
			if exists(p) {
				t.Errorf("%s at %s outlived the Stop that refused it", c.name, filepath.Base(p))
			}
		})
	}
}
