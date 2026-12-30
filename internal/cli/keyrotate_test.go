// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/OneDro1d/onedroid-indie/internal/passlist"
	"github.com/OneDro1d/onedroid-indie/internal/recorder"
	"github.com/OneDro1d/onedroid-indie/record"
)

// The signing key is replaced after a person agreed, and not before.
func TestKeyRotateAsksAPerson(t *testing.T) {
	was := rotateTTY
	defer func() { rotateTTY = was }()
	for _, c := range []struct {
		name     string
		terminal bool
		typed    string
		args     []string
		done     bool
		says     string
	}{
		{"no terminal", false, "rotate\n", nil, false, "Run it in a terminal, or add --yes"},
		{"nothing typed", true, "", nil, false, "Nothing was changed."},
		{"yes is not the word", true, "yes\n", nil, false, "Nothing was changed."},
		{"another argument", true, "rotate\n", []string{"now"}, false, "usage: onedroid key rotate"},
		{"the word", true, "rotate\n", nil, true, "The signing key is replaced."},
		{"a script's own yes", false, "", []string{"--yes"}, true, "The signing key is replaced."},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := purgeHome(t)
			rotateTTY = func(io.Reader) bool { return c.terminal }
			before, old := names(t, s.Dir), passlist.PublicOf(s.Dir)
			var out, errb strings.Builder
			code := run(append([]string{"key", "rotate"}, c.args...), strings.NewReader(c.typed), &out, &errb)
			if (code == 0) != c.done || !strings.Contains(out.String()+errb.String(), c.says) {
				t.Fatalf("%d %s%s", code, out.String(), errb.String())
			}
			if (passlist.PublicOf(s.Dir) != old) != c.done {
				t.Errorf("the key was %s and is %s", old, passlist.PublicOf(s.Dir))
			}
			if !c.done {
				if after := names(t, s.Dir); after != before {
					t.Errorf("the home had %s and has %s", before, after)
				}
			}
		})
	}
}

func TestKeyRotateIsShown(t *testing.T) {
	s := purgeHome(t)
	_, out, _ := cliRun(t, "key")
	_, after, _ := strings.Cut(out, "ssh-ed25519 ")
	first, _, _ := strings.Cut(after, "\n")
	if first == "" || strings.Contains(out, "earlier") {
		t.Fatalf("key: %s", out)
	}
	if code, out, errs := cliRun(t, "key", "rotate", "--yes"); code != 0 || !strings.Contains(out, "The earlier one was ssh-ed25519 "+first+"\n") {
		t.Fatalf("%d %s%s", code, out, errs)
	}
	if code, out, _ := cliRun(t, "key"); code != 0 || !strings.Contains(out, "An earlier key, replaced ") || !strings.Contains(out, ": ssh-ed25519 "+first+"\n") {
		t.Errorf("key: %d %s", code, out)
	}
	if code, out, _ := cliRun(t, "changes"); code != 0 || !strings.Contains(out, "the home's signing key was replaced") || !strings.Contains(out, "Signed: every line") {
		t.Errorf("changes: %d %s", code, out)
	}
	if code, out, _ := cliRun(t, "sessions", "verify", "done-1"); code != 0 || !strings.Contains(out, "is signed, in one chain, by that key.") {
		t.Errorf("a session of the earlier key: %d %s", code, out)
	}
	if err := s.Append("done-1", []record.Entry{{Agent: "claude-code", SessionID: "done-1", Kind: record.KindSessionStart, Summary: "again", TSAgent: time.Now().UTC()}}, nil); err != nil {
		t.Fatal(err)
	}
	if code, out, _ := cliRun(t, "sessions", "verify", "done-1"); code != 0 || !strings.Contains(out, "\n  then key ssh-ed25519 ") || !strings.Contains(out, "by those keys, each until this home replaced it.") {
		t.Errorf("a session that both keys signed: %d %s", code, out)
	}
	if code, out, _ := cliRun(t, "sessions", "verify", "done-1", "--json"); code != 0 || strings.Count(out, "ssh-ed25519 ") != 3 { // key, and both of keys
		t.Errorf("as JSON: %d %s", code, out)
	}
	list := filepath.Join(s.Dir, recorder.SigningKeysName)
	if err := os.WriteFile(list, []byte("{}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	const problem = "line 1 of " + recorder.SigningKeysName
	for _, args := range [][]string{{"key"}, {"doctor"}, {"sessions", "verify", "done-1"}} {
		if code, out, errs := cliRun(t, args...); code == 0 || !strings.Contains(out, problem) {
			t.Errorf("%v with a damaged list of keys: %d %s%s", args, code, out, errs)
		}
	}
	// a purge takes the list and a next key along
	if err := os.WriteFile(filepath.Join(s.Dir, passlist.NextKeyFile), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if code, out, errs := cliRun(t, "uninstall", "--claude", "--purge", "--yes"); code != 0 || names(t, s.Dir) != recorder.PurgesName {
		t.Errorf("a purge: %d, left %s\n%s%s", code, names(t, s.Dir), out, errs)
	}
}

func TestKeyRotateRefuses(t *testing.T) {
	t.Run("a home without a key", func(t *testing.T) {
		dir := textHome(t)
		if code, _, errs := cliRun(t, "key", "rotate", "--yes"); code != 1 || !strings.Contains(errs, "holds no signing key") {
			t.Errorf("%d %s", code, errs)
		}
		if passlist.PublicOf(dir) != "" {
			t.Error("it made a key")
		}
	})
	for name, conn := range map[string]string{"connected": `{"url":"https://plane.example"}`, "a connection that cannot be read": `{`} {
		t.Run(name, func(t *testing.T) {
			s := purgeHome(t)
			old := passlist.PublicOf(s.Dir)
			if err := os.MkdirAll(filepath.Join(s.Dir, "plane"), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(s.Dir, "plane", "connection.json"), []byte(conn), 0o600); err != nil {
				t.Fatal(err)
			}
			if code, _, errs := cliRun(t, "key", "rotate", "--yes"); code != 1 || !strings.Contains(errs, "Nothing was changed.") {
				t.Errorf("%d %s", code, errs)
			}
			if passlist.PublicOf(s.Dir) != old {
				t.Error("the key changed")
			}
		})
	}
}

// VR-I11: a key that this home had before is as little a witness of its own work as the one it has now. The kit's keys are no
// SSH key files, so the test gives the public half, which is what the check reads; nothing is signed before it.
func TestAnEarlierKeyIsNoWitness(t *testing.T) {
	sshKeyFor(t) // ssh-keygen is there
	for _, c := range []struct {
		name     string
		listGone bool
	}{{"in the list", false}, {"the list is gone", true}} {
		t.Run(c.name, func(t *testing.T) {
			home, dir := witnessSetup(t)
			earlier := func() string {
				_, out, _ := cliRun(t, "key")
				_, after, _ := strings.Cut(out, "ssh-ed25519 ")
				first, _, _ := strings.Cut(after, "\n")
				return strings.Fields(first)[0]
			}()
			for range 2 {
				if code, out, errs := cliRun(t, "key", "rotate", "--yes"); code != 0 {
					t.Fatalf("%d %s%s", code, out, errs)
				}
			}
			if c.listGone {
				if err := os.Remove(filepath.Join(home, recorder.SigningKeysName)); err != nil {
					t.Fatal(err)
				}
			}
			k := filepath.Join(t.TempDir(), "id")
			for p, text := range map[string]string{k: "a copy of the earlier key\n", k + ".pub": "ssh-ed25519 " + earlier + " someone\n"} {
				if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			code, out, errs := witnessRun(t, "", "--dir", dir, "--name", "agent", "--decisions", signedDecisions(t), "--key", k, "--identity", "agent")
			if code != 1 || !strings.Contains(errs, "the witness is never the auditor (VR-I11)") {
				t.Errorf("witness: %d %s%s", code, out, errs)
			}
			if files, _ := filepath.Glob(filepath.Join(home, "witness", "*", "agent.jsonl")); len(files) != 0 {
				t.Error("a refused witness was written")
			}
			part := recPart(t, "--identity", "ci-fleet", "--key", sshKeyFor(t))
			t.Setenv("VALOR_HOME", home) // recPart has a home of its own
			code, out, errs = recCLI(t, "witness", "--part", part, "--method", "read", "--name", "ci", "--decisions", decisions(t, allEvidenced...), "--key", k, "--identity", "someone-else")
			if code != 1 || !strings.Contains(errs, "the witness is never the runner (VR-I11)") {
				t.Errorf("record witness: %d %s%s", code, out, errs)
			}
		})
	}
}

func TestDoctorNamesWhatAChangeOfTheKeyLeftBehind(t *testing.T) {
	s := purgeHome(t)
	next := filepath.Join(s.Dir, passlist.NextKeyFile)
	if err := os.MkdirAll(filepath.Join(next, "x"), 0o700); err != nil {
		t.Fatal(err)
	}
	if code, out, _ := cliRun(t, "doctor"); code == 0 || !strings.Contains(out, next+" is no file") {
		t.Errorf("doctor: %d %s", code, out)
	}
	if err := os.RemoveAll(next); err != nil {
		t.Fatal(err)
	}
	if code, out, errs := cliRun(t, "key", "rotate", "--yes"); code != 0 {
		t.Fatalf("%d %s%s", code, out, errs)
	}
	if err := os.Remove(filepath.Join(s.Dir, recorder.SigningKeysName)); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"key"}, {"doctor"}} {
		if code, out, _ := cliRun(t, args...); code == 0 || !strings.Contains(out, recorder.SigningKeysName+" is gone") {
			t.Errorf("%v without the list: %d %s", args, code, out)
		}
	}
}
