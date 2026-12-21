// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"strings"
	"testing"

	"github.com/OneDro1d/onedroid-indie/internal/recorder"
)

// The ask is off by default and one session turns it on for itself, as a mission
// skill does: `onedroid claims ask on --session` (the id from $CLAUDE_CODE_SESSION_ID, which Claude Code sets in every
// Bash call of a session, or given). Other sessions are not asked; a plain re-init keeps both settings.
func TestClaimsAskForOneSession(t *testing.T) {
	home, _ := gateEnv(t)
	s := recorder.Store{Dir: home}
	if code, _, errs := initRun(t, "init", "--claude", "--no-claims-ask"); code != 0 {
		t.Fatalf("init: %d %s", code, errs)
	}
	t.Setenv("CLAUDE_CODE_SESSION_ID", "3f1c2a9e-0000-4000-8000-00000000aaaa")
	code, out, errs := initRun(t, "claims", "ask", "on", "--session")
	if code != 0 || !strings.Contains(out, "Claims ask: on for session 3f1c2a9e-0000-4000-8000-00000000aaaa") {
		t.Fatalf("claims ask on --session: %d %q %s", code, out, errs)
	}
	if recorder.LoadConfig(s).ClaimsAsk {
		t.Fatal("a session's ask turned on the machine-wide ask")
	}
	if !recorder.SessionAsk(s, "3f1c2a9e-0000-4000-8000-00000000aaaa") || recorder.SessionAsk(s, "3f1c2a9e-0000-4000-8000-00000000bbbb") {
		t.Fatal("the ask must be on for that session and no other")
	}
	// an id given outright
	if code, _, errs := initRun(t, "claims", "ask", "on", "--session", "3f1c2a9e-0000-4000-8000-00000000bbbb"); code != 0 {
		t.Fatalf("claims ask on --session ID: %d %s", code, errs)
	}
	// a plain re-init keeps the session's ask and the machine's default
	if code, _, errs := initRun(t, "init", "--claude"); code != 0 || recorder.LoadConfig(s).ClaimsAsk ||
		!recorder.SessionAsk(s, "3f1c2a9e-0000-4000-8000-00000000aaaa") {
		t.Fatalf("re-init: %d %s, machine %v, session %v", code, errs, recorder.LoadConfig(s).ClaimsAsk, recorder.SessionAsk(s, "3f1c2a9e-0000-4000-8000-00000000aaaa"))
	}
	// the status names this session
	if _, out, _ := initRun(t, "claims", "ask"); !strings.Contains(out, "Claims ask: off") || !strings.Contains(out, "on for this session") {
		t.Fatalf("status: %q", out)
	}
	// off for this session only
	if code, out, _ := initRun(t, "claims", "ask", "off", "--session"); code != 0 || !strings.Contains(out, "Claims ask: off for session") {
		t.Fatalf("claims ask off --session: %d %q", code, out)
	}
	if recorder.SessionAsk(s, "3f1c2a9e-0000-4000-8000-00000000aaaa") || !recorder.SessionAsk(s, "3f1c2a9e-0000-4000-8000-00000000bbbb") {
		t.Fatal("off --session must touch this session only")
	}
	// refused: no session id anywhere, an id that is not one, a stray word
	t.Setenv("CLAUDE_CODE_SESSION_ID", "")
	if code, _, errs := initRun(t, "claims", "ask", "on", "--session"); code != 2 || !strings.Contains(errs, "no session id") {
		t.Errorf("no session id: %d %s", code, errs)
	}
	for _, bad := range [][]string{{"on", "--session", "../../config"}, {"on", "--session", "a b"}, {"on", "--sesion"}, {"maybe"}} {
		if code, _, _ := initRun(t, append([]string{"claims", "ask"}, bad...)...); code != 2 {
			t.Errorf("%v: exit %d, want 2", bad, code)
		}
	}
	if recorder.LoadConfig(s).ClaimsAsk {
		t.Error("a refused command changed the machine-wide ask")
	}
}
