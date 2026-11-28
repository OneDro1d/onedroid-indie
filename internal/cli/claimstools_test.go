// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"strings"
	"testing"

	"github.com/OneDro1d/onedroid-indie/internal/recorder"
)

func TestClaimsTools(t *testing.T) {
	home, _ := gateEnv(t)
	s := recorder.Store{Dir: home}
	if code, _, errs := initRun(t, "init", "--claude"); code != 0 {
		t.Fatalf("init: %d %s", code, errs)
	}
	code, out, errs := initRun(t, "claims", "tools")
	if code != 0 || !strings.Contains(out, "These are the defaults") || !strings.Contains(out, "does not: get list") {
		t.Fatalf("claims tools: %d %q %s", code, out, errs)
	}
	if recorder.WorkTool(recorder.LoadConfig(s), "mcp__nuntius__nuntius_send") {
		t.Fatal("send counted by default")
	}
	// a send counts once the developer says so, and no longer appears among the words that do not
	code, out, errs = initRun(t, "claims", "tools", "count", "send")
	if code != 0 || !strings.Contains(out, "Changed from the defaults") || strings.Contains(out, "does not: get list search read fetch query find describe show view send") {
		t.Fatalf("count send: %d %q %s", code, out, errs)
	}
	if !recorder.WorkTool(recorder.LoadConfig(s), "mcp__nuntius__nuntius_send") {
		t.Fatal("send not counted after count send")
	}
	// one whole tool skipped; moving an entry from count to skip leaves it in one list only
	if code, _, errs := initRun(t, "claims", "tools", "skip", "mcp__x__engram_update"); code != 0 {
		t.Fatalf("skip a tool: %d %s", code, errs)
	}
	if code, _, errs := initRun(t, "claims", "tools", "skip", "send"); code != 0 {
		t.Fatalf("skip send: %d %s", code, errs)
	}
	c := recorder.LoadConfig(s)
	if c.WorkTools == nil || contains(c.WorkTools.Count, "send") || !contains(c.WorkTools.Skip, "send") ||
		recorder.WorkTool(c, "mcp__x__engram_update") || !recorder.WorkTool(c, "mcp__y__engram_update") {
		t.Fatalf("config %+v", c.WorkTools)
	}
	// default undoes one; reset undoes all
	if code, _, errs := initRun(t, "claims", "tools", "default", "send"); code != 0 || contains(recorder.LoadConfig(s).WorkTools.Skip, "send") {
		t.Fatalf("default send: %d %s", code, errs)
	}
	if code, out, errs := initRun(t, "claims", "tools", "reset"); code != 0 || recorder.LoadConfig(s).WorkTools != nil || !strings.Contains(out, "These are the defaults") {
		t.Fatalf("reset: %d %q %s", code, out, errs)
	}
	// a bad entry or form is refused, and the config is left as it was
	for _, a := range [][]string{{"count", "Send"}, {"count", "../x"}, {"skip"}, {"drop", "send"}, {"count", "a", "b"}} {
		if code, _, _ := initRun(t, append([]string{"claims", "tools"}, a...)...); code != 2 {
			t.Errorf("claims tools %v: exit %d, want 2", a, code)
		}
	}
	if recorder.LoadConfig(s).WorkTools != nil {
		t.Fatal("a refused change was saved")
	}
	// the other settings survive a change of the lists
	if code, _, _ := initRun(t, "claims", "ask", "on"); code != 0 {
		t.Fatal("claims ask on")
	}
	initRun(t, "claims", "tools", "count", "send")
	if !recorder.LoadConfig(s).ClaimsAsk {
		t.Fatal("claims tools lost the ask")
	}
}
