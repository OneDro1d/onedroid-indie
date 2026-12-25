// SPDX-License-Identifier: Apache-2.0

package recorder

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type panicReader struct{}

func (panicReader) Read([]byte) (int, error) { panic("made up") }

type errReader struct{}

func (errReader) Read([]byte) (int, error) { return 0, errors.New("made up") }

func refuses(event string, out []byte) bool {
	if event == "UserPromptSubmit" {
		return bytes.Contains(out, []byte(`"decision":"block"`))
	}
	return bytes.Contains(out, []byte(`"permissionDecision":"deny"`))
}

const okCall = `{"session_id":"` + sess + `","tool_name":"Bash","tool_use_id":"toolu_1","prompt":"hello","tool_input":{"command":"ls"}}`

// The two hooks that can refuse must refuse when they cannot do their check: no output means "allow" to Claude Code.
// The other hooks never answer, whatever fails.
func TestAHookThatCannotCheckRefuses(t *testing.T) {
	put := func(name, content string) func(*testing.T, Store) {
		return func(t *testing.T, s Store) {
			if err := os.WriteFile(filepath.Join(s.Dir, name), []byte(content), 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}
	folder := func(path func(Store) string) func(*testing.T, Store) {
		return func(t *testing.T, s Store) { // a folder where a file is expected: unreadable for root too
			if err := os.MkdirAll(path(s), 0o700); err != nil {
				t.Fatal(err)
			}
		}
	}
	read := func(x string) func() io.Reader { return func() io.Reader { return strings.NewReader(x) } }
	for _, r := range []struct {
		name  string
		setup func(*testing.T, Store)
		in    func() io.Reader
		says  string
	}{
		{"input that is not JSON", nil, read("{not json"), "could not be read"},
		{"no session id", nil, read(`{"tool_name":"Bash"}`), "could not be read"},
		{"empty input", nil, read(""), "could not be read"},
		{"input that breaks off", nil, func() io.Reader { return errReader{} }, "could not be read"},
		{"input over the limit", nil, func() io.Reader {
			return io.MultiReader(strings.NewReader(`{"session_id":"`+sess+`","prompt":"`), io.LimitReader(zeros{}, maxPayload))
		}, "too large"},
		{"a crash", nil, func() io.Reader { return panicReader{} }, "crashed"},
		{"keys.json not JSON", put("keys.json", "{"), read(okCall), "keys.json"},
		{"keys.json with a broken salt", put("keys.json", `{"salt":"zz","keys":[{"label":"a","mac":"00","len":12}]}`), read(okCall), "keys.json"},
		{"keys.json unreadable", folder(keysPath), read(okCall), "keys.json"},
		{"config.json not JSON", put("config.json", "{"), read(okCall), "config.json"},
		{"config.json unreadable", folder(configPath), read(okCall), "config.json"},
	} {
		for _, event := range []string{"UserPromptSubmit", "PreToolUse", "PostToolUse", "Stop", "SessionEnd"} {
			s := store(t)
			if err := os.MkdirAll(s.sessions(), 0o700); err != nil {
				t.Fatal(err)
			}
			if r.setup != nil {
				r.setup(t, s)
			}
			out, err := hookOrCrash(s, event, r.in())
			if event != "UserPromptSubmit" && event != "PreToolUse" {
				if refuses("PreToolUse", out) || refuses("UserPromptSubmit", out) {
					t.Errorf("%s, %s: this hook never refuses, got %q", r.name, event, out)
				}
				continue
			}
			if !refuses(event, out) {
				t.Errorf("%s, %s: want a refusal, got %q (%v)", r.name, event, out, err)
			} else if !strings.Contains(string(out), r.says) {
				t.Errorf("%s, %s: the refusal does not say %q: %s", r.name, event, r.says, out)
			}
		}
	}
}

type zeros struct{}

func (zeros) Read(p []byte) (int, error) {
	for i := range p {
		p[i] = '0'
	}
	return len(p), nil
}

// hookOrCrash keeps a crash of a hook that may crash (the caller of the others recovers) out of the test's way.
func hookOrCrash(s Store, event string, in io.Reader) (out []byte, err error) {
	defer func() {
		if r := recover(); r != nil {
			err = errors.New("crashed")
		}
	}()
	return HookChecked(s, event, in, time.Now())
}

// A pause file that is there and cannot be read is a pause, everywhere, and a person can lift it.
func TestAPauseThatCannotBeReadHolds(t *testing.T) {
	s := store(t)
	answer(t, s, "SessionStart", map[string]any{})
	if err := os.MkdirAll(pausedPath(s, sess), 0o700); err != nil {
		t.Fatal(err)
	}
	call := map[string]any{"tool_name": "Bash", "tool_use_id": "toolu_1", "tool_input": map[string]any{"command": "ls"}}
	out := answer(t, s, "PreToolUse", call)
	if !refuses("PreToolUse", out) || !strings.Contains(string(out), "onedroid resume") {
		t.Fatalf("want a refusal that names resume, got %q", out)
	}
	if !Paused(s, sess) {
		t.Error("Paused says no")
	}
	if ok, err := Resume(s, sess, time.Now()); !ok || err != nil {
		t.Fatalf("resume: %v %v", ok, err)
	}
	if out := answer(t, s, "PreToolUse", call); len(out) != 0 {
		t.Errorf("after resume: %q", out)
	}
}

// What the record keeps of it: the refused call, and why it was refused.
func TestACheckThatCouldNotBeDoneIsInTheRecord(t *testing.T) {
	s := store(t)
	answer(t, s, "SessionStart", map[string]any{})
	if err := os.WriteFile(configPath(s), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	answer(t, s, "PreToolUse", map[string]any{"tool_name": "Bash", "tool_use_id": "toolu_1", "tool_input": map[string]any{"command": "ls"}})
	answer(t, s, "Stop", map[string]any{"last_assistant_message": "done"}) // refuses nothing, so has nothing to say of it
	es := entries(t, s, sess)
	refused := false
	for _, e := range es {
		refused = refused || strings.HasPrefix(e.Summary, "refused")
	}
	if gs := gapsOf(es); !refused || len(gs) != 1 || !strings.Contains(gs[0], "config.json") {
		t.Fatalf("refused %v, gaps %q", refused, gs)
	}
}

// No settings and no keys is a new install, not a failure.
func TestAnEmptyStoreAllows(t *testing.T) {
	for _, event := range []string{"UserPromptSubmit", "PreToolUse"} {
		if out, err := HookChecked(store(t), event, strings.NewReader(okCall), time.Now()); len(out) != 0 || err != nil {
			t.Errorf("%s: %q %v", event, out, err)
		}
	}
}
