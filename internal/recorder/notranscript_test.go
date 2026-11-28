// SPDX-License-Identifier: Apache-2.0

package recorder

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/OneDro1d/onedroid-indie/record"
)

// A session that only started and ended (a shell that ran /login, 16 Nov 2026 in OpenShell) has no
// transcript, and Claude Code writes none for it: no gap, and the session_end entry says why.
func TestNoTranscriptWithoutAPromptIsNotAGap(t *testing.T) {
	s := store(t)
	tp := filepath.Join(t.TempDir(), hbSession+".jsonl") // never written
	fire(t, s, "SessionStart", map[string]any{"source": "startup"})
	fire(t, s, "SessionEnd", map[string]any{"reason": "prompt_input_exit", "transcript_path": tp})
	es := entries(t, s, hbSession)
	if g := gapsOf(es); len(g) != 0 {
		t.Fatalf("gaps for a session without a prompt: %v", g)
	}
	var end string
	for _, e := range es {
		if e.Kind == record.KindSessionEnd {
			end = e.Summary
		}
	}
	if !strings.Contains(end, "no transcript") {
		t.Errorf("session_end does not say there is no transcript: %q", end)
	}
}

// After a prompt, a missing transcript at SessionEnd is still a gap, and so is the usage.
func TestNoTranscriptAfterAPromptIsAGap(t *testing.T) {
	s := store(t)
	tp := filepath.Join(t.TempDir(), hbSession+".jsonl")
	fire(t, s, "SessionStart", map[string]any{"source": "startup"})
	fire(t, s, "UserPromptSubmit", map[string]any{"prompt": "hello"})
	fire(t, s, "SessionEnd", map[string]any{"reason": "exit", "transcript_path": tp})
	g := strings.Join(gapsOf(entries(t, s, hbSession)), " | ")
	for _, want := range []string{"transcript not readable as a .jsonl file", "usage not counted at SessionEnd"} {
		if !strings.Contains(g, want) {
			t.Errorf("missing gap %q in %q", want, g)
		}
	}
}

// Doctor says Claude Code wrote no transcript for a session without a prompt, not that one was not found (laptop, 16 Nov
// 2026: "not found (it keeps them 30 days)" for sessions 4e98de97 and 742b9991, which never had one).
func TestDoctorNamesNoTranscriptWritten(t *testing.T) {
	s, settings, _ := doctorEnv(t)
	tp := filepath.Join(t.TempDir(), hbSession+".jsonl")
	fire(t, s, "SessionStart", map[string]any{"source": "startup"})
	fire(t, s, "SessionEnd", map[string]any{"reason": "prompt_input_exit", "transcript_path": tp})
	out := texts(Doctor(s, settings, "", time.Now()))
	if !strings.Contains(out, "note: Claude Code wrote no transcript for it") {
		t.Errorf("doctor does not say no transcript was written:\n%s", out)
	}
	if strings.Contains(out, "keeps them 30 days") {
		t.Errorf("doctor says the transcript was not found, for a session that never had one:\n%s", out)
	}
}

// After a prompt, a transcript that is not there is still "not found".
func TestDoctorMissingTranscriptAfterAPromptIsNotFound(t *testing.T) {
	s, settings, _ := doctorEnv(t)
	tp := filepath.Join(t.TempDir(), hbSession+".jsonl")
	fire(t, s, "SessionStart", map[string]any{"source": "startup"})
	fire(t, s, "UserPromptSubmit", map[string]any{"prompt": "hello"})
	fire(t, s, "SessionEnd", map[string]any{"reason": "exit", "transcript_path": tp})
	out := texts(Doctor(s, settings, "", time.Now()))
	if !strings.Contains(out, "keeps them 30 days") || strings.Contains(out, "wrote no transcript") {
		t.Errorf("a missing transcript after a prompt is not reported as not found:\n%s", out)
	}
}

// The marker alone does not make doctor say no transcript was written: not when the reason Claude Code
// gives carries the marker's text after a prompt, and not when the same session id resumed with a prompt after a
// no-prompt end.
func TestDoctorNoTranscriptNoteNeedsNoConversation(t *testing.T) {
	cases := map[string][]struct {
		event   string
		payload map[string]any
	}{
		"marker in the reason": {
			{"SessionStart", map[string]any{"source": "startup"}},
			{"UserPromptSubmit", map[string]any{"prompt": "hello"}},
			{"SessionEnd", map[string]any{"reason": "other" + noTranscriptMarker}},
		},
		"resumed with a prompt": {
			{"SessionStart", map[string]any{"source": "startup"}},
			{"SessionEnd", map[string]any{"reason": "exit"}},
			{"SessionStart", map[string]any{"source": "resume"}},
			{"UserPromptSubmit", map[string]any{"prompt": "hello"}},
			{"SessionEnd", map[string]any{"reason": "exit"}},
		},
	}
	for name, evs := range cases {
		t.Run(name, func(t *testing.T) {
			s, settings, _ := doctorEnv(t)
			tp := filepath.Join(t.TempDir(), hbSession+".jsonl")
			for _, ev := range evs {
				if ev.event == "SessionEnd" {
					ev.payload["transcript_path"] = tp
				}
				fire(t, s, ev.event, ev.payload)
			}
			out := texts(Doctor(s, settings, "", time.Now()))
			if strings.Contains(out, "wrote no transcript") || !strings.Contains(out, "keeps them 30 days") {
				t.Errorf("a session with a prompt is said to have had no transcript written:\n%s", out)
			}
		})
	}
}

// A transcript path that exists but is not a regular .jsonl file is a gap even without a prompt.
func TestUnreadableTranscriptWithoutAPromptIsAGap(t *testing.T) {
	s := store(t)
	dir := t.TempDir() // exists, is a directory
	fire(t, s, "SessionStart", map[string]any{"source": "startup"})
	fire(t, s, "SessionEnd", map[string]any{"reason": "exit", "transcript_path": dir})
	if g := strings.Join(gapsOf(entries(t, s, hbSession)), " | "); !strings.Contains(g, "transcript not readable") {
		t.Errorf("no gap for a transcript path that is a directory: %q", g)
	}
}
