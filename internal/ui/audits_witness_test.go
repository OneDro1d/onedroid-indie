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
