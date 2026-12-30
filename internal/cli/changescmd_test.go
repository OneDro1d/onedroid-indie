// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/OneDro1d/onedroid-indie/internal/recorder"
)

// Every command that changes the guard, or what is checked and sent, leaves its line in the log.
func TestEveryChangingCommandIsInTheLog(t *testing.T) {
	const id = "11111111-2222-4333-8444-555555555555"
	home := textHome(t)
	for _, c := range []struct {
		args  []string
		stdin string
		want  string
	}{
		{[]string{"block", "--all", "on"}, "", "block_all: false -> true"},
		{[]string{"block", "--all", "off"}, "", "block_all: true -> false"},
		{[]string{"keys", "add", "work"}, "zq9-demo-own-key-7f3a91c2d8e4b605\n", "own key work added"},
		{[]string{"keys", "remove", "work"}, "", "own key work removed"},
		{[]string{"text", "hash"}, "", `text_mode: not set -> "hash"`},
		{[]string{"claims", "ask", "on"}, "", "claims_ask: false -> true"},
		{[]string{"claims", "ask", "off", "--session", id}, "", "claims ask of session " + id + ": off"},
		{[]string{"claims", "fix", "off"}, "", "claims_fix_off: not set -> true"},
		{[]string{"claims", "remote", "off", "--session", id}, "", "claim witness check of session " + id + ": off"},
		{[]string{"claims", "remote", "key"}, rcKey + "\n", "key of the claim witness stored"},
		{[]string{"claims", "remote", "key", "--remove"}, "", "key of the claim witness removed"},
		{[]string{"claims", "remote", "default", "--session", id}, "", "claim witness check of session " + id + ": the home's setting again"},
	} {
		before, _ := recorder.Changes(store())
		var out, errb strings.Builder
		if code := run(c.args, strings.NewReader(c.stdin), &out, &errb); code != 0 {
			t.Fatalf("%v: %d %s%s", c.args, code, out.String(), errb.String())
		}
		after, err := recorder.Changes(store())
		if err != nil || len(after) != len(before)+1 {
			t.Fatalf("%v: %d lines, then %d (%v)", c.args, len(before), len(after), err)
		}
		if got := after[len(after)-1]; !strings.Contains(got.What, c.want) || got.From != "command" {
			t.Errorf("%v: %+v, want %q", c.args, got, c.want)
		}
	}
	if code, out, errs := cliRun(t, "changes"); code != 0 || !strings.Contains(out, "Signed: every line") || !strings.Contains(out, "own key work removed") {
		t.Errorf("changes: %d %s%s", code, out, errs)
	}
	if _, err := os.Stat(filepath.Join(home, "sessions")); err == nil {
		t.Error("the log made a sessions folder")
	}
}

func TestChangesCommand(t *testing.T) {
	home := textHome(t)
	t.Setenv("CLAUDECODE", "")
	if code, out, _ := cliRun(t, "changes"); code != 0 || !strings.HasPrefix(out, "No change is logged") {
		t.Errorf("an empty home: %d %s", code, out)
	}
	if code, out, _ := cliRun(t, "changes", "--json"); code != 0 || !strings.Contains(out, `"changes": []`) || !strings.Contains(out, `"ok": true`) {
		t.Errorf("an empty home as JSON: %d %s", code, out)
	}
	if code, _, _ := cliRun(t, "changes", "all"); code != 2 {
		t.Errorf("a word that is no flag: %d", code)
	}
	recorder.Hook(store(), "UserPromptSubmit", strings.NewReader(`{"session_id":"s1","prompt":"zebra AKIAIOSFODNN7EXAMPLE giraffe"}`), time.Now())
	for i := range 26 {
		for _, on := range []string{"on", "off"} {
			if code, _, errs := cliRun(t, "block", "--all", on); code != 0 {
				t.Fatal(i, errs)
			}
		}
	}
	code, out, _ := cliRun(t, "changes")
	if code != 0 || !strings.HasPrefix(out, "The last 50 changes; 2 earlier") || strings.Contains(out, "credential seen") || !strings.Contains(out, "Credentials seen: 1 ") {
		t.Errorf("%d %s", code, out)
	}
	if n := strings.Count(out, "block_all"); n != 50 {
		t.Errorf("%d changes listed", n)
	}
	code, out, _ = cliRun(t, "changes", "--all")
	if n := strings.Count(out, "block_all"); code != 0 || n != 52 || !strings.Contains(out, "hook") || !strings.Contains(out, "credential seen: ") {
		t.Errorf("--all: %d, %d changes:\n%s", code, n, out)
	}
	t.Setenv("CLAUDECODE", "1")
	cliRun(t, "claims", "fix", "off")
	if _, out, _ = cliRun(t, "changes"); strings.Count(out, "command in Claude Code") != 1 || !strings.Contains(out, "claims_fix_off: not set -> true") {
		t.Errorf("a change in Claude Code: %s", out)
	}
	p := filepath.Join(home, "changes.jsonl")
	b, _ := os.ReadFile(p)
	if err := os.WriteFile(p, []byte(strings.Replace(string(b), "block_all: true", "block_all: trux", 1)), 0o600); err != nil {
		t.Fatal(err)
	}
	if code, out, _ = cliRun(t, "changes"); code != 1 || !strings.Contains(out, "PROBLEM: ") || strings.Contains(out, "Signed: ") {
		t.Errorf("a changed line: %d %s", code, out)
	}
	code, out, _ = cliRun(t, "changes", "--json")
	var j struct {
		OK       bool
		Problems []string
		Changes  []recorder.Change
	}
	if err := json.Unmarshal([]byte(out), &j); err != nil || code != 1 || j.OK || len(j.Problems) == 0 || len(j.Changes) != 54 {
		t.Errorf("a changed line as JSON: %d %v %+v", code, err, j)
	}
}

// A log whose lines are gone is not an empty one: the command says it and exits 1, as text and as JSON.
func TestChangesCommandWhenLinesAreGone(t *testing.T) {
	for _, c := range []struct {
		name string
		do   func(log string) error
		want string
		left int
	}{
		{"deleted", func(log string) error { return os.Remove(log + ".jsonl") }, "its lines are gone", 0},
		{"emptied", func(log string) error { return os.Truncate(log+".jsonl", 0) }, "its lines are gone", 0},
		{"only the counter left", func(log string) error { return errors.Join(os.Remove(log+".jsonl"), os.Remove(log+".sigs")) }, "its lines are gone", 0},
		{"the end", func(log string) error { return os.WriteFile(log+".seq", []byte("9\n"), 0o600) }, "its end is gone", 1},
	} {
		t.Run(c.name, func(t *testing.T) {
			home := textHome(t)
			if code, _, errs := cliRun(t, "block", "--all", "on"); code != 0 {
				t.Fatal(errs)
			}
			if err := c.do(filepath.Join(home, "changes")); err != nil {
				t.Fatal(err)
			}
			if code, out, _ := cliRun(t, "changes"); code != 1 || !strings.Contains(out, "PROBLEM: "+c.want) || strings.Contains(out, "No change is logged") || strings.Contains(out, "Signed: ") {
				t.Errorf("%d %s", code, out)
			}
			code, out, _ := cliRun(t, "changes", "--json")
			var j struct {
				OK       bool
				Problems []string
				Changes  []recorder.Change
			}
			if err := json.Unmarshal([]byte(out), &j); err != nil || code != 1 || j.OK || len(j.Problems) != 1 || !strings.HasPrefix(j.Problems[0], c.want) || len(j.Changes) != c.left {
				t.Errorf("as JSON: %d %v %+v", code, err, j)
			}
		})
	}
}

// `onedroid alerts` says which alerts are gone from its file, also when none is left in it.
func TestAlertsNamesTheOnesThatAreGone(t *testing.T) {
	home := textHome(t)
	recorder.Hook(store(), "UserPromptSubmit", strings.NewReader(`{"session_id":"s1","prompt":"zebra AKIAIOSFODNN7EXAMPLE giraffe"}`), time.Now())
	if _, out, _ := cliRun(t, "alerts"); strings.Contains(out, "Gone from") {
		t.Errorf("nothing is gone: %s", out)
	}
	as, err := recorder.Alerts(store())
	if err != nil || len(as) != 1 {
		t.Fatal(as, err)
	}
	if err := os.Remove(filepath.Join(home, "alerts.jsonl")); err != nil {
		t.Fatal(err)
	}
	if code, out, _ := cliRun(t, "alerts"); code != 0 || !strings.Contains(out, "Gone from alerts.jsonl, and still in the signed log of changes: 1.") || !strings.Contains(out, as[0].AlertID[:8]) {
		t.Errorf("%d %s", code, out)
	}
}
