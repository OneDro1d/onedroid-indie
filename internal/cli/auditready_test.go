// SPDX-License-Identifier: Apache-2.0

//go:build !windows

package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/OneDro1d/onedroid-indie/internal/recorder"
)

// `onedroid audit` and `onedroid audit resume` look for what the run's last two steps need, the claim witness key and
// `onedroid` on the PATH, before Claude Code starts: without them the run does all of Claude's work, at its full cost, and
// only then stops.

const arURL = "https://example.com/"

// arStoreKey stores a key as `onedroid claims remote key` does, in the store's own file.
func arStoreKey(t *testing.T, s recorder.Store, key string) {
	t.Helper()
	p := remoteKeyPath(s)
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(key+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
}

// arCase is what the machine lacks or has, and what the start must do.
type arCase struct {
	name  string
	setup func(t *testing.T, e *acEnv)
	flags []string
	want  []string // in the one refusal line; empty: Claude Code starts
}

func arCases() []arCase {
	noKey := func(t *testing.T, _ *acEnv) { t.Setenv(keyEnv, "") }
	noOnedroid := func(t *testing.T, e *acEnv) {
		if err := os.Remove(filepath.Join(e.bin, "onedroid")); err != nil {
			t.Fatal(err)
		}
	}
	whereToGetIt := []string{"no claim witness key", "https://evidence.onedroid.ai/account/api-keys", "onedroid claims remote key", keyEnv, "--key-later"}
	toThePublicOne := []string{"this key belongs to a private Evidence instance", "so nothing was started. Set the instance's address: onedroid claims remote show --url https://..."}
	return []arCase{
		{"no key", noKey, nil, whereToGetIt},
		{"a key of spaces", func(t *testing.T, _ *acEnv) { t.Setenv(keyEnv, "  ") }, nil, whereToGetIt},
		{"a key in the environment", func(*testing.T, *acEnv) {}, nil, nil},
		{"a key in the store", func(t *testing.T, e *acEnv) { noKey(t, e); arStoreKey(t, e.store, "odk_stored") }, nil, nil},
		{"no key, --key-later", noKey, []string{"--key-later"}, nil},
		{"no onedroid", noOnedroid, nil, []string{"onedroid is needed and is not on PATH"}},
		{"no onedroid, --key-later", noOnedroid, []string{"--key-later"}, []string{"onedroid is needed and is not on PATH"}},
		{"a private instance's key, the public witness", func(t *testing.T, _ *acEnv) { t.Setenv(keyEnv, "instance-key") }, nil, toThePublicOne},
		{"the same with --key-later", func(t *testing.T, _ *acEnv) { t.Setenv(keyEnv, "instance-key") }, []string{"--key-later"}, toThePublicOne},
		{"a private instance's key and address", func(t *testing.T, e *acEnv) {
			t.Setenv(keyEnv, "instance-key")
			cfg := recorder.LoadConfig(e.store)
			cfg.ClaimsRemoteURL = "https://evidence.example.com/mcp"
			if err := recorder.SaveConfig(e.store, cfg); err != nil {
				t.Fatal(err)
			}
		}, nil, nil},
	}
}

func (c arCase) check(t *testing.T, e *acEnv, code int, out, errs string) {
	t.Helper()
	if len(c.want) == 0 {
		if code != 0 || !e.claudeRan() {
			t.Fatalf("exit %d, claude started %v: want 0 and started; stderr %q", code, e.claudeRan(), errs)
		}
		return
	}
	if code != 2 || e.claudeRan() {
		t.Errorf("exit %d, claude started %v: want 2 and not started", code, e.claudeRan())
	}
	if out != "" || strings.Count(strings.TrimSpace(errs), "\n") != 0 {
		t.Errorf("want one line on stderr and nothing on stdout, got %q and %q", errs, out)
	}
	for _, w := range c.want {
		if !strings.Contains(errs, w) {
			t.Errorf("the message lacks %q: %q", w, errs)
		}
	}
	if strings.Contains(errs, "instance-key") {
		t.Errorf("the message holds the key: %q", errs)
	}
}

func TestAuditLooksForTheKeyAndOnedroidBeforeClaudeStarts(t *testing.T) {
	for _, c := range arCases() {
		t.Run(c.name, func(t *testing.T) {
			e := acStart(t, "3 12", "claude", 0)
			e.consent(t)
			c.setup(t, e)
			code, out, errs := audit(t, "", append([]string{arURL, "--print", "--run", "r1"}, c.flags...)...)
			c.check(t, e, code, out, errs)
			if _, err := os.Lstat(filepath.Join(e.project, auditRunsFolder)); len(c.want) > 0 && err == nil {
				t.Error("a run folder was written")
			}
		})
	}
}

func TestAuditResumeLooksForTheKeyAndOnedroidBeforeClaudeStarts(t *testing.T) {
	for _, c := range arCases() {
		t.Run(c.name, func(t *testing.T) {
			e := acStart(t, "3 12", "claude", 0)
			e.consent(t)
			runs := filepath.Join(e.project, auditRunsFolder)
			if err := os.MkdirAll(filepath.Join(runs, "r1"), 0o755); err != nil {
				t.Fatal(err)
			}
			for _, p := range []string{filepath.Join(runs, "r1", "run.json"), filepath.Join(runs, "r1.onedroid.json")} {
				if err := os.WriteFile(p, []byte("{}\n"), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			c.setup(t, e)
			code, out, errs := audit(t, "", append([]string{"resume", "r1", "--print"}, c.flags...)...)
			c.check(t, e, code, out, errs)
		})
	}
}

// Without a key nothing is asked either: the refusal comes before the cost and the consent question.
func TestAuditWithoutAKeyAsksForNoConsent(t *testing.T) {
	e := acStart(t, "3 12", "claude", 0)
	t.Setenv(keyEnv, "")
	withTTY(t)
	code, out, errs := audit(t, "y\n", arURL)
	if code != 2 || out != "" || !strings.Contains(errs, "no claim witness key") || e.claudeRan() {
		t.Fatalf("exit %d, stdout %q, stderr %q", code, out, errs)
	}
	if recorder.LoadConfig(e.store).AuditConsent != "" {
		t.Error("the consent was recorded")
	}
}
