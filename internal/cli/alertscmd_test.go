// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/OneDro1d/onedroid-indie/internal/recorder"
)

func writeAlerts(t *testing.T, home string, as ...recorder.Alert) {
	t.Helper()
	var b []byte
	for _, a := range as {
		line, err := json.Marshal(a)
		if err != nil {
			t.Fatal(err)
		}
		b = append(append(b, line...), '\n')
	}
	os.MkdirAll(home, 0o700)
	if err := os.WriteFile(filepath.Join(home, "alerts.jsonl"), b, 0o600); err != nil {
		t.Fatal(err)
	}
}

// `onedroid alerts` lists one line per credential and text, with how often it was seen and its latest
// event; --open leaves out the closed ones; ack|fp|reopen take several ids and close a whole group.
func TestAlertsCommandGroups(t *testing.T) {
	home := textHome(t)
	at := time.Date(2026, 11, 23, 9, 0, 0, 0, time.UTC)
	alert := func(id string, seq int64, ex string) recorder.Alert {
		return recorder.Alert{AlertID: id, SessionID: "ssssssss-1", Sequence: seq, Source: "tool_result", ToolName: "Read",
			RuleID: "secret-assignment", ExcerptRedacted: ex, Status: "open", OpenedAt: at.Add(time.Duration(seq) * time.Minute)}
	}
	writeAlerts(t, home,
		alert("aaaa1111-0000", 3, "password = [REDACTED:secret-assignment]"),
		alert("bbbb2222-0000", 9, "password = [REDACTED:secret-assignment]"),
		alert("cccc3333-0000", 12, "token: [REDACTED:secret-assignment] in config"),
		alert("dddd4444-0000", 15, "password = [REDACTED:secret-assignment]"),
	)
	code, out, errs := cliRun(t, "alerts")
	if code != 0 {
		t.Fatalf("alerts: %d %q", code, errs)
	}
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if len(lines) != 3 || !strings.Contains(lines[0], "SEEN") {
		t.Fatalf("want a header and 2 lines:\n%s", out)
	}
	// ALERT, TIME (two fields: date and time), SESSION, SEQ, SEEN, ...
	if f := strings.Fields(lines[1]); f[0] != "aaaa1111" || f[4] != "15" || f[5] != "3" {
		t.Fatalf("the grouped line names its first id, last seq and count: %q", lines[1])
	}
	if strings.Contains(out, "bbbb2222") || strings.Contains(out, "dddd4444") {
		t.Fatalf("a repeat has its own line:\n%s", out)
	}

	// fp by a repeat's id and by another group's id at once: both groups closed, one line said each.
	code, out, errs = cliRun(t, "alerts", "fp", "dddd", "cccc")
	if code != 0 || !strings.Contains(out, "aaaa1111-0000 is now false_positive (all 3 times it was seen)") ||
		!strings.Contains(out, "cccc3333-0000 is now false_positive.") {
		t.Fatalf("fp: %d %q %q", code, out, errs)
	}
	if _, out, _ = cliRun(t, "alerts", "--open"); strings.TrimSpace(out) != "No open alert." {
		t.Fatalf("--open after closing all: %q", out)
	}
	if _, out, _ = cliRun(t, "alerts"); strings.Count(out, "false_positive") != 2 {
		t.Fatalf("closed groups still listed by plain alerts:\n%s", out)
	}

	// One bad id among good ones: the good one is changed, the bad one named, exit 1.
	code, out, errs = cliRun(t, "alerts", "reopen", "cccc", "zzzz")
	if code != 1 || !strings.Contains(out, "cccc3333-0000 is now open") || !strings.Contains(errs, `no alert starts with "zzzz"`) {
		t.Fatalf("reopen with a bad id: %d %q %q", code, out, errs)
	}
	if _, out, _ = cliRun(t, "alerts", "--open"); !strings.Contains(out, "cccc3333") || strings.Contains(out, "aaaa1111") {
		t.Fatalf("--open: %q", out)
	}
	for _, bad := range [][]string{{"alerts", "fp"}, {"alerts", "nonsense", "x"}, {"alerts", "--open", "x"}} {
		if code, _, errs := cliRun(t, bad...); code != 2 || !strings.Contains(errs, "usage: onedroid alerts") {
			t.Errorf("%v: %d %q", bad, code, errs)
		}
	}
}
