// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// #47: the run's own JSONL files are read through the same no-links helper as its corpus text. A claims.jsonl linked to
// another run's would send that run's claims as this run's: the witness step refuses it and sends nothing.
func TestAuditWitnessALinkedClaimsFileIsNeverRead(t *testing.T) {
	f := &awFake{}
	e := awStart(t, f, true, true)
	claims := filepath.Join(e.run, "claims.jsonl")
	other := filepath.Join(t.TempDir(), "other-run-claims.jsonl")
	if err := os.WriteFile(other, []byte(readFile(t, claims)), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(claims); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(other, claims); err != nil {
		t.Skipf("no symlinks here: %v", err)
	}
	code := e.witness(t)
	if code == 0 || !strings.Contains(e.stderr.String(), "claims.jsonl") {
		t.Fatalf("exit %d, want a refusal naming claims.jsonl; stderr:\n%s", code, e.stderr.String())
	}
	for _, m := range []string{"match.text", "quote.in-source", "judge.supports", "page.live"} {
		if n := len(f.checksOf(m)); n != 0 {
			t.Fatalf("%d %s call(s) sent from a linked claims.jsonl", n, m)
		}
	}
}

// The run folder itself may be a link (trilix's H6 on #48): it is refused before anything is read or sent, and the
// message says what happened and what to give instead, not that the folder is "not a folder of the run".
func TestAuditALinkedRunFolderIsRefusedSayingSo(t *testing.T) {
	f := &awFake{}
	e := awStart(t, f, true, true)
	real := filepath.Join(t.TempDir(), filepath.Base(e.run))
	if err := os.Rename(e.run, real); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(real, e.run); err != nil {
		t.Skipf("no symlinks here: %v", err)
	}
	resolved, err := filepath.EvalSymlinks(real) // Windows may name the temp folder short (RUNNER~1) here, long there
	if err != nil {
		t.Fatal(err)
	}
	for _, cmd := range []string{"witness", "report"} {
		var out, errs strings.Builder
		code := run([]string{"audit", cmd, e.run}, strings.NewReader(""), &out, &errs)
		named := strings.Contains(errs.String(), "(to "+real+")") || strings.Contains(errs.String(), "(to "+resolved+")")
		if code != 3 || !strings.Contains(errs.String(), "the run folder "+e.run+" is a link") ||
			!named || strings.Contains(errs.String(), "not a folder of the run") {
			t.Fatalf("%s: exit %d, stderr:\n%s", cmd, code, errs.String())
		}
	}
	for _, m := range []string{"match.text", "quote.in-source", "judge.supports", "page.live"} {
		if n := len(f.checksOf(m)); n != 0 {
			t.Fatalf("%d %s call(s) sent through a linked run folder", n, m)
		}
	}
}

// A dangling run folder link is refused the same way, and the message still names where it points (trilix's H9).
func TestLinkedRunFolderNamesADanglingTarget(t *testing.T) {
	dir := t.TempDir()
	link := filepath.Join(dir, "a-run")
	if err := os.Symlink(filepath.Join(dir, "gone"), link); err != nil {
		t.Skipf("no symlinks here: %v", err)
	}
	why := linkedRunFolder(link)
	if !strings.Contains(why, "is a link (to "+filepath.Join(dir, "gone")+")") {
		t.Fatalf("message: %q", why)
	}
}

// The askback folder is the run's too: a linked askback/ folder is not read through, so the report does not take another
// run's revisions as this run's.
func TestAuditReportALinkedAskbackFolderIsNeverRead(t *testing.T) {
	f := &awFake{}
	e := awStart(t, f, true, true)
	if code := e.witness(t); code != 0 {
		t.Fatalf("witness exit %d\n%s", code, e.stderr.String())
	}
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "revised.jsonl"), []byte(`{"id":"C-001","action":"unproven","facts":[],"refs":[],"wording":null,"note":"OUTSIDE-NOTE-5e2c","missing":"x","at":"t"}`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(e.run, "askback")); err != nil {
		t.Skipf("no symlinks here: %v", err)
	}
	code := run([]string{"audit", "report", e.run}, strings.NewReader(""), &e.stdout, &e.stderr)
	if code == 0 {
		if md := readFile(t, filepath.Join(e.run, "audit-report.md")); strings.Contains(md, "OUTSIDE-NOTE-5e2c") {
			t.Fatalf("the report took a revision from a linked askback folder:\n%s", md)
		}
		return
	}
	if !strings.Contains(e.stderr.String(), "askback") {
		t.Fatalf("exit %d, want a refusal naming askback; stderr:\n%s", code, e.stderr.String())
	}
}
