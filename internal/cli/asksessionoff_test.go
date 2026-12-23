// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/OneDro1d/onedroid-indie/internal/recorder"
)

// `claims ask off --session` is what the ask itself tells the agent to run "for this session only". With the ask on for
// every session (init's default) it has to turn it off for that one.

func askOn(t *testing.T) {
	t.Helper()
	if code, out, errs := initRun(t, "claims", "ask", "on"); code != 0 {
		t.Fatalf("claims ask on: %d %s %s", code, out, errs)
	}
}

// mainGo makes this turn one that changed something, and none of B12's kinds.
func mainGo(t *testing.T, dir, tp string) {
	t.Helper()
	cliHook(t, "PreToolUse", map[string]any{"tool_name": "Write", "tool_use_id": "toolu_go", "cwd": dir, "transcript_path": tp,
		"tool_input": map[string]any{"file_path": filepath.Join(dir, "main.go"), "content": "package main\n"}})
}

func TestAskOffForOneSessionWinsOverTheAskOnForEvery(t *testing.T) {
	for name, make := range map[string]func(*testing.T, string, string){"ordinary work": mainGo, "document": b14Doc} {
		t.Run(name, func(t *testing.T) {
			dir, tp, _ := rcStart(t, &rcFake{reply: rcSupported}, nil, "")
			askOn(t)
			t.Setenv(sessionEnv, b14Session)
			make(t, dir, tp)
			if a := wtStop(t, dir, tp, nil); a["decision"] != "block" {
				t.Fatalf("control: with the ask on the turn is asked: %v", a)
			}
			if code, out, _ := initRun(t, "claims", "ask", "off", "--session"); code != 0 || !strings.Contains(out, "off for session "+b14Session) {
				t.Fatalf("off --session: %d %q", code, out)
			}
			make(t, dir, tp)
			if a := wtStop(t, dir, tp, nil); a["decision"] != "" {
				t.Fatalf("off for this session, still asked: %v", a)
			}
			if got := cliHook(t, "SessionStart", map[string]any{"source": "compact"}); strings.Contains(got, "additionalContext") {
				t.Fatalf("off for this session, still told to hand over claims at its start: %q", got)
			}
			if _, out, _ := initRun(t, "claims", "ask"); !strings.Contains(out, "Claims ask: on, for every session") || !strings.Contains(out, "Claims ask: off for this session ("+b14Session+")") {
				t.Fatalf("status: %q", out)
			}
			// other sessions keep the home's setting, and this one can turn it on again
			s := recorder.Store{Dir: recorder.Home()}
			if on, _ := recorder.AskInForce(s, recorder.LoadConfig(s), b14Other); !on {
				t.Fatal("off --session touched another session")
			}
			initRun(t, "claims", "ask", "on", "--session")
			make(t, dir, tp)
			if a := wtStop(t, dir, tp, nil); a["decision"] != "block" {
				t.Fatalf("on --session after off: %v", a)
			}
		})
	}
}

// With the ask off for every session, a session that turned it on is told at its start and asked at its end.
func TestAskOnForOneSessionIsToldAtItsStart(t *testing.T) {
	rcStart(t, &rcFake{reply: rcSupported}, nil, "")
	askOff(t)
	if code, _, errs := initRun(t, "claims", "ask", "on", "--session", b14Session); code != 0 {
		t.Fatal(errs)
	}
	if got := cliHook(t, "SessionStart", map[string]any{"source": "compact"}); !strings.Contains(got, "onedroid claims submit") {
		t.Fatalf("on for this session, not told: %q", got)
	}
}

// A turn asked although the ask is off says why and what stops it, and so do `claims ask` and `claims ask off`.
func TestAskOffSaysTheWitnessStillAsks(t *testing.T) {
	const stop = "onedroid claims remote off"
	dir, tp, _ := rcStart(t, &rcFake{reply: rcSupported}, nil, "releases", "--only", "document")
	_, out, _ := initRun(t, "claims", "ask", "off")
	if !strings.Contains(out, "Still asked") || !strings.Contains(out, "a turn that made a document, ") || !strings.Contains(out, stop) {
		t.Fatalf("claims ask off with the witness on: %q", out)
	}
	b14Doc(t, dir, tp)
	if a := wtStop(t, dir, tp, nil); a["decision"] != "block" || !strings.Contains(a["reason"], "although the claims ask is off") || !strings.Contains(a["reason"], stop) {
		t.Fatalf("the ask must say why: %v", a)
	}
	// that command really stops it
	rcMust(t, "off")
	b14Doc(t, dir, tp)
	if a := wtStop(t, dir, tp, nil); a["decision"] != "" {
		t.Fatalf("witness off, ask off, still asked: %v", a)
	}
	if _, out, _ := initRun(t, "claims", "ask"); strings.Contains(out, "Still asked") {
		t.Fatalf("status with the witness off: %q", out)
	}
	// the witness on for this session only: the command named is the one that stops that, and it does
	t.Setenv(sessionEnv, b14Session)
	rcMust(t, "releases", "--session", "--yes")
	if _, out, _ := initRun(t, "claims", "ask", "off", "--session"); !strings.Contains(out, "Still asked") || !strings.Contains(out, stop+" --session") {
		t.Fatalf("claims ask off --session with the witness on for the session: %q", out)
	}
	b14Doc(t, dir, tp)
	if a := wtStop(t, dir, tp, nil); a["decision"] != "block" || !strings.Contains(a["reason"], "`"+stop+" --session`") {
		t.Fatalf("the ask must name the session's off: %v", a)
	}
	rcMust(t, "off", "--session")
	b14Doc(t, dir, tp)
	if a := wtStop(t, dir, tp, nil); a["decision"] != "" {
		t.Fatalf("witness off for the session, still asked: %v", a)
	}
	// never chosen: the usual ask, without that sentence
	dir, tp, _ = rcStart(t, &rcFake{reply: rcSupported}, nil, "releases")
	b14Doc(t, dir, tp)
	if a := wtStop(t, dir, tp, nil); a["decision"] != "block" || strings.Contains(a["reason"], "although the claims ask is off") {
		t.Fatalf("never chosen: %v", a)
	}
}
