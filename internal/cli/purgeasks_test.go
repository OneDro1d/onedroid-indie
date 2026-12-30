// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/OneDro1d/onedroid-indie/internal/recorder"
	"github.com/OneDro1d/onedroid-indie/record"
)

// purgeHome is a home with one ended session and a setting, and Claude Code's settings in a folder of the test.
func purgeHome(t *testing.T) recorder.Store {
	t.Helper()
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	t.Setenv("CLAUDECODE", "")
	s := recorder.Store{Dir: textHome(t)}
	now := time.Now().UTC()
	if err := s.Append("done-1", []record.Entry{
		{Agent: "claude-code", SessionID: "done-1", Kind: record.KindSessionStart, Summary: "start", TSAgent: now},
		{Agent: "claude-code", SessionID: "done-1", Kind: record.KindSessionEnd, Summary: "zebra", TSAgent: now},
	}, nil); err != nil {
		t.Fatal(err)
	}
	if err := recorder.SaveConfig(s, recorder.Config{BlockAll: true}); err != nil {
		t.Fatal(err)
	}
	return s
}

func names(t *testing.T, dir string) string {
	t.Helper()
	ents, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range ents {
		out = append(out, e.Name())
	}
	return strings.Join(out, " ")
}

// A purge deletes nothing, and takes no hook out, before a person agreed.
func TestPurgeAsksAPerson(t *testing.T) {
	was := purgeTTY
	defer func() { purgeTTY = was }()
	for _, c := range []struct {
		name     string
		terminal bool
		typed    string
		args     []string
		gone     bool
		says     string
	}{
		{"no terminal", false, "purge\n", nil, false, "Run it in a terminal, or add --yes"},
		{"nothing typed", true, "", nil, false, "Nothing was changed."},
		{"yes is not the word", true, "yes\n", nil, false, "Nothing was changed."},
		{"the word", true, "purge\n", nil, true, "1 session(s), the alerts"},
		{"a script's own yes", false, "", []string{"--yes"}, true, "Removed:"},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := purgeHome(t)
			if code, _, errs := cliRun(t, "init", "--claude"); code != 0 {
				t.Fatal(errs)
			}
			purgeTTY = func(io.Reader) bool { return c.terminal }
			before := names(t, s.Dir)
			var out, errb strings.Builder
			code := run(append([]string{"uninstall", "--claude", "--purge"}, c.args...), strings.NewReader(c.typed), &out, &errb)
			if (code == 0) != c.gone || !strings.Contains(out.String()+errb.String(), c.says) {
				t.Fatalf("%d %s%s", code, out.String(), errb.String())
			}
			hooks, _ := os.ReadFile(recorder.ClaudeSettingsPath())
			if strings.Contains(string(hooks), "hook claude") == c.gone {
				t.Errorf("the hooks: %s", hooks)
			}
			if !c.gone {
				if after := names(t, s.Dir); after != before {
					t.Errorf("the home had %s and has %s", before, after)
				}
				return
			}
			if after := names(t, s.Dir); after != recorder.PurgesName {
				t.Errorf("left: %s", after)
			}
		})
	}
}

// What a purge leaves is one signed line with nothing of a session in it; `onedroid changes` shows it, and a second purge
// of the empty home asks nothing and adds none.
func TestPurgeLeavesOneSignedLine(t *testing.T) {
	s := purgeHome(t)
	code, out, errs := cliRun(t, "uninstall", "--claude", "--purge", "--yes")
	p := filepath.Join(s.Dir, recorder.PurgesName)
	if code != 0 || !strings.Contains(out, "one signed line about this purge") || !strings.Contains(out, p) {
		t.Fatalf("%d %s%s", code, out, errs)
	}
	if strings.Contains(out, "not onedroid's") {
		t.Errorf("its own line is called somebody else's: %s", out)
	}
	ps, bad, err := recorder.Purges(s)
	if err != nil || bad != 0 || len(ps) != 1 || ps[0].Sessions != 1 || ps[0].Terminal || ps[0].ClaudeCode || time.Since(ps[0].At) > time.Minute {
		t.Fatalf("%+v %d %v", ps, bad, err)
	}
	b, _ := os.ReadFile(p)
	for _, not := range []string{"done-1", "zebra", s.Dir} {
		if strings.Contains(string(b), not) {
			t.Errorf("the line holds %q: %s", not, b)
		}
	}
	if code, out, _ := cliRun(t, "changes"); code != 0 || !strings.Contains(out, "Purged ") || !strings.Contains(out, "1 session(s), without a terminal. Signed by the key of that time, ssh-ed25519 ") {
		t.Errorf("changes: %d %s", code, out)
	}
	if code, out, _ := cliRun(t, "changes", "--json"); code != 0 || !strings.Contains(out, `"purges": [`) || !strings.Contains(out, `"sessions": 1`) || !strings.Contains(out, `"key": "ssh-ed25519 `) {
		t.Errorf("changes --json: %d %s", code, out)
	}
	if code, out, _ := cliRun(t, "uninstall", "--claude", "--purge"); code != 0 || !strings.Contains(out, "Nothing of onedroid's") {
		t.Errorf("a second purge: %d %s", code, out)
	}
	if after, _ := os.ReadFile(p); string(after) != string(b) {
		t.Errorf("the second purge changed the line: %s", after)
	}
	if err := os.WriteFile(p, []byte(strings.Replace(string(b), "sessions=1", "sessions=0", 1)), 0o600); err != nil {
		t.Fatal(err)
	}
	if code, out, _ := cliRun(t, "changes"); code != 1 || !strings.Contains(out, "PROBLEM: 1 line(s) of purges.jsonl") || strings.Contains(out, "Purged ") {
		t.Errorf("a changed line: %d %s", code, out)
	}
}

// When the line cannot be written, the record stays.
func TestPurgeThatCannotBeLoggedKeepsTheRecord(t *testing.T) {
	s := purgeHome(t)
	if err := os.Mkdir(filepath.Join(s.Dir, recorder.PurgesName), 0o700); err != nil {
		t.Fatal(err)
	}
	before := names(t, s.Dir)
	if code, out, errs := cliRun(t, "uninstall", "--claude", "--purge", "--yes"); code != 1 || !strings.Contains(errs, "the record was not deleted") {
		t.Errorf("%d %s%s", code, out, errs)
	}
	if after := names(t, s.Dir); after != before {
		t.Errorf("the home had %s and has %s", before, after)
	}
}

// With a damaged signing key the message says what a person can do, and that works.
func TestPurgeWithADamagedKey(t *testing.T) {
	s := purgeHome(t)
	if err := os.WriteFile(filepath.Join(s.Dir, "passlist.key"), []byte("no key\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if code, out, errs := cliRun(t, "uninstall", "--claude", "--purge", "--yes"); code != 1 || !strings.Contains(errs, "move passlist.key and machine-id out of "+s.Dir+" and run this again") || !strings.Contains(errs, "hooks are already out") {
		t.Errorf("%d %s%s", code, out, errs)
	}
	away := t.TempDir()
	for _, f := range []string{"passlist.key", "machine-id"} {
		if err := os.Rename(filepath.Join(s.Dir, f), filepath.Join(away, f)); err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
	}
	if code, out, errs := cliRun(t, "uninstall", "--claude", "--purge", "--yes"); code != 0 {
		t.Errorf("%d %s%s", code, out, errs)
	}
	if ps, bad, err := recorder.Purges(s); err != nil || bad != 0 || len(ps) != 1 {
		t.Errorf("%+v %d %v", ps, bad, err)
	}
}
