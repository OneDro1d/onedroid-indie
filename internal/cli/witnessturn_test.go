// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// B12 stage 3: the turn-end lines of a turn that made a release, a pull request, a deploy or a document; the forced
// remote check (mode releases, or key + consent in any mode); `claims remote releases`; `claims footer`.

const (
	wtRow4 = `{"id":"C-004","text":"it is the reverse function","kind":"rule","evidence":[{"file":"reverse.go","line":4}]}`

	wtNoKey = "claims not checked by witness (no key or consent: onedroid claims remote key, then onedroid claims remote releases --yes)"
	wtOff   = "claims not checked by witness (witness off)"
)

func wtRelease(t *testing.T, dir, tp string) {
	t.Helper()
	time.Sleep(5 * time.Millisecond)
	cliHook(t, "PreToolUse", map[string]any{"tool_name": "Bash", "tool_use_id": "toolu_rel", "cwd": dir, "transcript_path": tp,
		"tool_input": map[string]any{"command": "gh release create v0.7.0 --notes x"}})
}

func wtStop(t *testing.T, dir, tp string, extra map[string]any) map[string]string {
	t.Helper()
	p := map[string]any{"last_assistant_message": "Done.", "transcript_path": tp, "cwd": dir}
	for k, v := range extra {
		p[k] = v
	}
	out := cliHook(t, "Stop", p)
	m := map[string]string{}
	if out != "" {
		if err := json.Unmarshal([]byte(out), &m); err != nil {
			t.Fatalf("Stop answer is not JSON: %q", out)
		}
	}
	return m
}

func wtSupportedExcept(bad string) func(rcCall) rcReply {
	return func(c rcCall) rcReply {
		if c.Statement == bad {
			return rcAnswer("NOT_SUPPORTED", "judged-contradicted", "", c.Statement, 0, 0)
		}
		return rcSupported(c)
	}
}

func TestWitnessedLineAtAReleaseTurnInReleasesMode(t *testing.T) {
	f := &rcFake{reply: wtSupportedExcept("Reverse is defined")}
	dir, tp, _ := rcStart(t, f, nil, "releases")
	wtRelease(t, dir, tp)
	a := wtStop(t, dir, tp, map[string]any{"last_assistant_message": block(rcRow1, rcRow3, wtRow4)})
	m := a["systemMessage"]
	want := "witnessed (release: gh release create v0.7.0): 2 supported, 1 not supported, 0 cannot witness; 33 credits"
	if !strings.Contains(m, want) {
		t.Fatalf("want %q in:\n%s", want, m)
	}
	if a["decision"] != "" {
		t.Errorf("releases mode sends nothing back to the agent: %v", a)
	}
	if n := len(f.claimCalls()); n != 3 {
		t.Errorf("sent %d claims, want 3", n)
	}
	// the signed records are kept as B9 keeps them
	if fs, _ := filepath.Glob(filepath.Join(os.Getenv("VALOR_HOME"), "claims-remote", "records", "*.json")); len(fs) != 3 {
		t.Errorf("%d records kept, want 3", len(fs))
	}
}

func TestReleasesModeChecksOnlyTurnsWithANote(t *testing.T) {
	f := &rcFake{reply: rcSupported}
	dir, tp, _ := rcStart(t, f, nil, "releases")
	a := wtStop(t, dir, tp, map[string]any{"last_assistant_message": block(rcRow1)})
	if n := len(f.claimCalls()); n != 0 {
		t.Fatalf("a turn with no note was sent: %d claims", n)
	}
	if strings.Contains(a["systemMessage"], "witnessed") || strings.Contains(a["systemMessage"], "witness:") {
		t.Errorf("no note, no witness line: %v", a)
	}
	if !strings.Contains(a["systemMessage"], "🟢 C-001") {
		t.Errorf("Indie's own audit must still show: %v", a)
	}
}

func TestShowModeStillWitnessesAReleaseTurnWithTheLine(t *testing.T) {
	f := &rcFake{reply: rcSupported}
	dir, tp, _ := rcStart(t, f, nil, "show")
	wtRelease(t, dir, tp)
	a := wtStop(t, dir, tp, map[string]any{"last_assistant_message": block(rcRow1)})
	if !strings.Contains(a["systemMessage"], "witnessed (release: gh release create v0.7.0): 1 supported, 0 not supported, 0 cannot witness; 11 credits") {
		t.Fatalf("show: %v", a)
	}
}

func TestWitnessedLineCountsOneCreditSingular(t *testing.T) {
	a := turnAudit{Lines: []auditLine{{Source: "block", ID: "C-001", Remote: &remoteInfo{Outcome: "SUPPORTED", Credits: 1}},
		{Source: "block", ID: "C-002", Remote: &remoteInfo{Outcome: "CANNOT_WITNESS", Cached: true}}}}
	got := witnessedLine("document", "Write guide.md", a)
	want := "witnessed (document: Write guide.md): 1 supported, 0 not supported, 1 cannot witness; 1 credit"
	if got != want {
		t.Fatalf("got %q want %q", got, want)
	}
	a.Lines[1].Remote.Credits = 1
	if got := witnessedLine("document", "Write guide.md", a); !strings.HasSuffix(got, "; 2 credits") {
		t.Fatalf("plural: %q", got)
	}
}

func TestNotWitnessedWithoutKeyOrConsent(t *testing.T) {
	// a key and no consent: the witness was never turned on (B14 says so as "witness off")
	f := &rcFake{reply: rcSupported}
	dir, tp, _ := rcStart(t, f, nil, "")
	wtRelease(t, dir, tp)
	a := wtStop(t, dir, tp, map[string]any{"last_assistant_message": block(rcRow1)})
	if !strings.Contains(a["systemMessage"], wtOff) {
		t.Fatalf("no consent: %v", a)
	}
	if len(f.rpcs) != 0 {
		t.Fatalf("nothing is sent without consent: %v", f.rpcs)
	}
	// consent, then the key is gone
	f2 := &rcFake{reply: rcSupported}
	dir, tp, _ = rcStart(t, f2, nil, "releases")
	os.Remove(filepath.Join(os.Getenv("VALOR_HOME"), "claims-remote", "key"))
	wtRelease(t, dir, tp)
	a = wtStop(t, dir, tp, map[string]any{"last_assistant_message": block(rcRow1)})
	if !strings.Contains(a["systemMessage"], wtNoKey) || len(f2.rpcs) != 0 {
		t.Fatalf("no key: %v rpcs=%v", a, f2.rpcs)
	}
}

func TestReleaseTurnWithoutClaimsIsAskedThenNotWitnessed(t *testing.T) {
	f := &rcFake{reply: rcSupported}
	dir, tp, _ := rcStart(t, f, nil, "releases")
	wtRelease(t, dir, tp)
	a := wtStop(t, dir, tp, nil)
	if a["decision"] != "block" || !strings.Contains(a["reason"], "onedroid claims footer") {
		t.Fatalf("the first end is asked for claims: %v", a)
	}
	a = wtStop(t, dir, tp, map[string]any{"stop_hook_active": true})
	if !strings.Contains(a["systemMessage"], "not witnessed: no claims") || a["decision"] != "" {
		t.Fatalf("after the ask, no claims: %v", a)
	}
	if len(f.rpcs) != 0 {
		t.Errorf("no claims, nothing sent: %v", f.rpcs)
	}
}

func TestNotWitnessedWhenTheWitnessRefusesOrIsSlow(t *testing.T) {
	f := &rcFake{reply: func(rcCall) rcReply { return rcRefusal(402, "insufficient_credits") }}
	dir, tp, _ := rcStart(t, f, nil, "releases")
	wtRelease(t, dir, tp)
	a := wtStop(t, dir, tp, map[string]any{"last_assistant_message": block(rcRow1)})
	m := a["systemMessage"]
	if !strings.Contains(m, "\nclaims not checked by witness (claim witness refused (HTTP 402") || !strings.Contains(m, "insufficient_credits") || a["decision"] != "" {
		t.Fatalf("402: %v", a)
	}
	if strings.Contains(m, rcKey) || strings.Contains(m, "witnessed (") {
		t.Errorf("402 message: %s", m)
	}

	old := remoteBudget
	remoteBudget = 300 * time.Millisecond
	defer func() { remoteBudget = old }()
	f2 := &rcFake{reply: rcSupported, hang: true}
	dir, tp, _ = rcStart(t, f2, nil, "releases")
	wtRelease(t, dir, tp)
	a = wtStop(t, dir, tp, map[string]any{"last_assistant_message": block(rcRow1)})
	if !strings.Contains(a["systemMessage"], "\nclaims not checked by witness (out of time)") {
		t.Fatalf("timeout: %v", a)
	}
}

func TestReleasesModeConsentTextAndStatus(t *testing.T) {
	f := &rcFake{reply: rcSupported}
	_, _, srv := rcStart(t, f, nil, "")
	// without --yes: the text, nothing recorded
	code, out, _ := rcRun(t, "", "releases", "--url", srv.URL+"/mcp")
	if code == 0 {
		t.Fatalf("no --yes and no terminal must not agree: %s", out)
	}
	for _, want := range []string{"release", "pull request", "deploy", "document", "claims", "credit", "OneDroid claim witness", "onedroid claims remote off",
		"sealed in a batch anchored on Base mainnet: at least 1 credit more"} {
		if !strings.Contains(out, want) {
			t.Errorf("consent text lacks %q:\n%s", want, out)
		}
	}
	if _, st, _ := rcRun(t, ""); !strings.Contains(st, "consent: never given") {
		t.Fatalf("nothing may be recorded without --yes:\n%s", st)
	}
	code, out, errs := rcRun(t, "", "releases", "--url", srv.URL+"/mcp", "--yes")
	if code != 0 || !strings.Contains(out, "Claims remote check: releases (consent recorded ") {
		t.Fatalf("releases --yes: %d %s %s", code, out, errs)
	}
	if _, st, _ := rcRun(t, ""); !strings.Contains(st, "releases") || !strings.Contains(st, "consent: given ") {
		t.Fatalf("status:\n%s", st)
	}
}

func TestClaimsFooterPrintsClaimsMarksAnswersAndRecords(t *testing.T) {
	f := &rcFake{reply: wtSupportedExcept("Reverse is defined")}
	dir, tp, _ := rcStart(t, f, nil, "releases")
	wtRelease(t, dir, tp)
	wtStop(t, dir, tp, map[string]any{"last_assistant_message": block(rcRow1, rcRow3)})
	var o, e bytes.Buffer
	if code := run([]string{"claims", "footer"}, nil, &o, &e); code != 0 {
		t.Fatalf("footer: %d %s", code, e.String())
	}
	got := o.String()
	for _, want := range []string{
		"## Claims and witness record\n",
		"- 🟢 **C-001** Reverse is defined\n  - witness: NOT SUPPORTED (judged-contradicted)\n  - record: `" + rcRecord(t, "Reverse is defined") + "`\n",
		"- 🟢 **C-003** the package is named reverse\n  - witness: SUPPORTED (judged-supports)\n  - record: `" + rcRecord(t, "the package is named reverse") + "`\n",
		"\n\nEach mark is [OneDroid Indie](https://onedroid.ai/checks)'s own check of the claim against the session record; the witness line",
		// the verifier takes no bare file name, and fails without the witness's key list
		"\nVerify a record offline: [`witness-verify`](https://onedroid.ai/evidence/verify) `--envelope <record id>.json --trust <key list>` (the witness's open verifier, " +
			"run on the signed record file the person who ran the turn keeps; the key list is in the verifier's `trust/` folder).\n",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("footer lacks %q:\n%s", want, got)
		}
	}
	if n := strings.Count(got, "]("); n != 2 || strings.Contains(got, "?") {
		t.Errorf("the footer explains and does not advertise: want its two links and no parameter in them, got %d:\n%s", n, got)
	}
	if strings.Contains(got, os.Getenv("VALOR_HOME")) || strings.Contains(got, rcKey) {
		t.Errorf("the footer goes into a public place: no home path, no key:\n%s", got)
	}
	// by session and turn
	o.Reset()
	if code := run([]string{"claims", "footer", "--session", "aaaaaaaa-1111-2222-3333-444444444444", "--turn", "1"}, nil, &o, &e); code != 0 || o.String() != got {
		t.Fatalf("--session --turn 1: %d\n%s", code, o.String())
	}
	if code := run([]string{"claims", "footer", "--turn", "9"}, nil, &o, &e); code == 0 {
		t.Error("a turn that does not exist must fail")
	}
}
