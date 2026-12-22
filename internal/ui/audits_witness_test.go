// SPDX-License-Identifier: Apache-2.0

package ui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/OneDro1d/onedroid-indie/internal/recorder"
)

// The session page shows each claim's answer from the OneDroid claim witness next to Indie's own mark
// (cli/remotecheck.go writes it into the turn audit as "remote").
func TestDashboardShowsTheWitnessAnswerNextToIndiesMark(t *testing.T) {
	s := newStore(t)
	session(t, s)
	line := `{"session_id":"` + sid + `","sequence":9,"ts":"2026-11-26T10:00:00Z","claims":[` +
		`{"mark":"🟢","id":"C-001","text":"Reverse is defined","why":"reverse.go:4: func Reverse","source":"block","remote":{"outcome":"NOT_SUPPORTED","finding":"judged-contradicted","credits":11}},` +
		`{"mark":"🟢","id":"C-002","text":"the package is named reverse","why":"reverse.go:1","source":"block","remote":{"outcome":"SUPPORTED","finding":"judged-supports","cached":true}},` +
		`{"mark":"🟢","id":"C-003","text":"a promise","why":"x","source":"block","remote":{"note":"not sent: a promise"}},` +
		`{"mark":"🟢","id":"C-004","text":"no witness","why":"y","source":"block"}]}` + "\n"
	p := recorder.AuditFile(s.Dir, sid, ".jsonl")
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(line), 0o600); err != nil {
		t.Fatal(err)
	}
	body := get(t, server(t, s), "/session?id="+sid)
	for _, want := range []string{"Reverse is defined", "witness: NOT SUPPORTED (judged-contradicted)", "witness: SUPPORTED (judged-supports, cached)", "witness: not sent: a promise"} {
		if !strings.Contains(body, want) {
			t.Errorf("session page lacks %q", want)
		}
	}
	if strings.Count(body, "witness:") != 3 {
		t.Errorf("a claim with no witness answer shows one: %d", strings.Count(body, "witness:"))
	}
}

// B14: each turn end's word on the witness shows on the turn: the not-checked line as it is, the record's counts in words.
func TestDashboardShowsWhetherTheWitnessCheckedTheTurn(t *testing.T) {
	s := newStore(t)
	session(t, s)
	lines := `{"session_id":"` + sid + `","sequence":5,"ts":"2026-12-22T10:00:00Z","claims":[{"mark":"🟢","id":"C-001","text":"one","why":"a","source":"block"}],"witness":"claims not checked by witness (witness off for this session)"}` + "\n" +
		`{"session_id":"` + sid + `","sequence":9,"ts":"2026-12-22T10:05:00Z","claims":[{"mark":"🟢","id":"C-001","text":"two","why":"b","source":"block"}],"witness":"checked=2 supported=1 not_supported=1 cannot_witness=0 credits=23"}` + "\n" +
		`{"session_id":"` + sid + `","sequence":12,"ts":"2026-12-22T10:09:00Z","claims":[{"mark":"🟢","id":"C-001","text":"three","why":"c","source":"block"}]}` + "\n"
	p := recorder.AuditFile(s.Dir, sid, ".jsonl")
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(lines), 0o600); err != nil {
		t.Fatal(err)
	}
	body := get(t, server(t, s), "/session?id="+sid)
	for _, want := range []string{
		`<div class="witness muted">claims not checked by witness (witness off for this session)</div>`,
		`<div class="witness">witness: 1 supported, 1 not supported, 0 cannot witness; 23 credits</div>`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("session page lacks %q", want)
		}
	}
	if strings.Count(body, `<div class="witness`) != 2 {
		t.Errorf("a turn saved before B14 (no witness field) shows a witness line: %d", strings.Count(body, `<div class="witness`))
	}
}
