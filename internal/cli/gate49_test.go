// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Removing the FIRST claims line (or the whole file) is named, from the Stop summary's tally.
func TestClaimsFirstLineRemovedIsNamed(t *testing.T) {
	home, _ := witnessSetup(t)
	files, _ := filepath.Glob(filepath.Join(home, "claims", "*.jsonl"))
	if len(files) != 1 {
		t.Fatalf("claims files %v", files)
	}
	os.Remove(files[0])
	var out, errb bytes.Buffer
	code := run([]string{"claims"}, nil, &out, &errb)
	if code != 1 || !strings.Contains(out.String(), "MISSING: Stop #") {
		t.Fatalf("whole file removed: %d\n%s%s", code, out.String(), errb.String())
	}
	// two turn ends, the first line removed: the second line alone no longer hides the first
	cliHook(t, "Stop", map[string]any{"last_assistant_message": "Again.\n```onedroid-claims\n" + witnessBlock + "\n```"})
	out.Reset()
	code = run([]string{"claims"}, nil, &out, &errb)
	if code != 1 || strings.Count(out.String(), "MISSING: Stop #") != 1 {
		t.Fatalf("first line removed: %d\n%s", code, out.String())
	}
}

// Found in the first live run (12 Nov): a real agent names files absolutely. A path inside --dir is shown by the
// witness and copied by the bundle under its relative path, the pointer kept as written so the checker matches it; a
// path outside --dir is never read.
func TestAbsolutePointersInsideDir(t *testing.T) {
	home := filepath.Join(t.TempDir(), "valor")
	t.Setenv("VALOR_HOME", home)
	t.Setenv("VALOR_CHECKPOINT", "off")
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "notes.txt"), []byte("alpha\nbeta\ngamma\n"), 0o600)
	outside := filepath.Join(t.TempDir(), "secret.txt")
	os.WriteFile(outside, []byte("not yours\n"), 0o600)
	block := `{"id":"C-001","text":"notes.txt line 3 is gamma","kind":"process","evidence":[{"file":"` + jsonText(filepath.Join(dir, "notes.txt")) + `","line":3}]}` + "\n" +
		`{"id":"C-002","text":"the other file says so","kind":"process","evidence":[{"file":"` + jsonText(outside) + `","line":1}]}`
	cliHook(t, "SessionStart", map[string]any{"source": "startup"})
	cliHook(t, "Stop", map[string]any{"last_assistant_message": "Done.\n```onedroid-claims\n" + block + "\n```"})
	code, out, errs := witnessRun(t, "", "--dir", dir)
	if code != 0 || !strings.Contains(out, "notes.txt:3: gamma") {
		t.Fatalf("witness does not show the absolute pointer: %d\n%s%s", code, out, errs)
	}
	k := sshKeyFor(t)
	dec := filepath.Join(t.TempDir(), "d.jsonl")
	os.WriteFile(dec, []byte(`{"id":"C-001","verdict":"EVIDENCED","confidence":"high","on":{"proofs":[0]},"note":"line 3 is gamma"}`+"\n"+
		`{"id":"C-002","verdict":"NO EVIDENCE PUBLISHED","confidence":"high","on":{"proofs":[]},"note":"outside the repository"}`+"\n"), 0o600)
	if code, out, errs := witnessRun(t, "", "--dir", dir, "--name", "alice", "--decisions", dec, "--key", k, "--identity", "alice@example.com"); code != 0 {
		t.Fatalf("witness: %s %s", out, errs)
	}
	outDir := t.TempDir()
	code, out, errs = bundleRun(t, "--dir", dir, "--out", outDir)
	if code != 0 || !strings.Contains(errs, "is not a path inside --dir: not read") {
		t.Fatalf("bundle: %d\n%s%s", code, out, errs)
	}
	b := onlyBundle(t, outDir)
	if got, _ := os.ReadFile(filepath.Join(b, "sources", "files", "notes.txt")); string(got) != "alpha\nbeta\ngamma\n" {
		t.Fatalf("notes.txt not copied under its relative path: %q", got)
	}
	if files, _ := filepath.Glob(filepath.Join(b, "sources", "files", "*")); len(files) != 1 {
		t.Fatalf("copied %v: a file outside --dir was read", files)
	}
	checkPy(t, b, 0)
}

// When the newest block was withheld, `witness` without --seq says so before showing an older one.
func TestWitnessSaysTheNewestWasWithheld(t *testing.T) {
	_, dir := witnessSetup(t)
	leak := `{"id":"C-001","text":"token ghp_` + strings.Repeat("a1B2", 9) + ` works","kind":"process","evidence":[{"file":"hello.txt","line":1}]}`
	cliHook(t, "Stop", map[string]any{"last_assistant_message": "More.\n```onedroid-claims\n" + leak + "\n```"})
	code, out, errs := witnessRun(t, "", "--dir", dir)
	if code != 0 || !strings.Contains(errs, "(newer) wrote a claims block") || !strings.Contains(errs, "was withheld") {
		t.Fatalf("%d\n%s\n%s", code, out, errs)
	}
	if strings.Contains(out+errs, "ghp_") {
		t.Fatal("the withheld credential was printed")
	}
}
