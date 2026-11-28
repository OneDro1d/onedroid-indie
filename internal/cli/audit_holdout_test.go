// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"strings"
	"testing"
	"time"

	"github.com/OneDro1d/onedroid-indie/internal/recorder"
)

// A submit call the kit refuses (it carries the developer's own key) never ran: its rows are not the turn's claims.
func TestHoldoutRefusedSubmitIsNotKept(t *testing.T) {
	dir, tp := auditSession(t, nil)
	key := "zq9-holdout-own-key-7f3a91c2d8e4b605"
	if err := recorder.AddKey(recorder.Store{Dir: recorderHome()}, "demo", key, time.Now()); err != nil {
		t.Fatal(err)
	}
	sub := "onedroid claims submit <<'EOF'\n" + `{"id":"C-001","text":"uses ` + key + `","kind":"rule","evidence":[{"file":"reverse.go","line":4}]}` + "\nEOF"
	out := cliHook(t, "PreToolUse", map[string]any{"tool_name": "Bash", "tool_use_id": "toolu_x", "tool_input": map[string]any{"command": sub}})
	if !strings.Contains(out, "deny") && !strings.Contains(out, "block") {
		t.Fatalf("the call was not refused: %q", out)
	}
	if a := stopWith(t, dir, tp, "Done."); strings.Contains(a["systemMessage"], "C-001") || strings.Contains(a["reason"], "C-001") {
		t.Fatalf("a refused submit's rows were audited: %v", a)
	}
}

// A fence in the reply is the agent's last word: it wins over rows submitted earlier in the turn.
func TestHoldoutFenceWinsOverSubmitted(t *testing.T) {
	sub := "onedroid claims submit <<'EOF'\n" + `{"id":"C-001","text":"submitted row","kind":"rule","evidence":[{"file":"reverse.go","line":4}]}` + "\nEOF"
	dir, tp := auditSession(t, []auditCall{{id: "toolu_s1", cmd: sub, out: "ok"}})
	a := stopWith(t, dir, tp, block(`{"id":"C-001","text":"fenced row","kind":"rule","evidence":[{"file":"reverse.go","line":4}]}`))
	if !strings.Contains(a["systemMessage"], "fenced row") || strings.Contains(a["systemMessage"], "submitted row") {
		t.Fatalf("want the fenced row only: %v", a)
	}
}

func recorderHome() string { return recorder.Home() }
