// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// A symlink inside --dir that leads out of it (a file, or a folder on the way) is never read; the
// source is listed "none" with the reason. A symlink that stays inside is followed as before.
func TestBundleNeverFollowsASymlinkOutOfDir(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlinks need privileges on Windows")
	}
	home := filepath.Join(t.TempDir(), "valor")
	t.Setenv("VALOR_HOME", home)
	t.Setenv("VALOR_CHECKPOINT", "off")
	dir, outside := t.TempDir(), t.TempDir()
	os.WriteFile(filepath.Join(outside, "secret.txt"), []byte("THE OUTSIDE BYTES\n"), 0o600)
	os.WriteFile(filepath.Join(dir, "real.txt"), []byte("inside\n"), 0o600)
	os.Symlink(filepath.Join(outside, "secret.txt"), filepath.Join(dir, "link.txt"))
	os.Symlink(outside, filepath.Join(dir, "sub"))
	os.Symlink("real.txt", filepath.Join(dir, "alias.txt")) // stays inside
	row := func(id, file string) string {
		return `{"id":"` + id + `","text":"` + file + ` says so","kind":"process","evidence":[{"file":"` + file + `","line":1}]}`
	}
	block := strings.Join([]string{row("C-001", "link.txt"), row("C-002", "sub/secret.txt"), row("C-003", "alias.txt")}, "\n")
	cliHook(t, "SessionStart", map[string]any{"source": "startup"})
	cliHook(t, "Stop", map[string]any{"last_assistant_message": "Done.\n```onedroid-claims\n" + block + "\n```"})
	k := sshKeyFor(t)
	dec := filepath.Join(t.TempDir(), "d.jsonl")
	os.WriteFile(dec, []byte(strings.Join([]string{
		`{"id":"C-001","verdict":"NO EVIDENCE PUBLISHED","confidence":"high","on":{"proofs":[]},"note":"outside"}`,
		`{"id":"C-002","verdict":"NO EVIDENCE PUBLISHED","confidence":"high","on":{"proofs":[]},"note":"outside"}`,
		`{"id":"C-003","verdict":"EVIDENCED","confidence":"high","on":{"proofs":[0]},"note":"inside"}`}, "\n")+"\n"), 0o600)
	if code, out, errs := witnessRun(t, "", "--dir", dir, "--name", "alice", "--decisions", dec, "--key", k, "--identity", "alice@example.com"); code != 0 {
		t.Fatalf("witness: %s %s", out, errs)
	}
	outDir := t.TempDir()
	code, out, errs := bundleRun(t, "--dir", dir, "--out", outDir)
	if code != 0 || strings.Count(errs, "its real path leaves --dir") != 2 {
		t.Fatalf("bundle: %d\n%s%s", code, out, errs)
	}
	b := onlyBundle(t, outDir)
	filepath.Walk(b, func(p string, fi os.FileInfo, err error) error {
		if fi != nil && !fi.IsDir() {
			if raw, _ := os.ReadFile(p); strings.Contains(string(raw), "THE OUTSIDE BYTES") {
				t.Errorf("%s holds the outside file's bytes", p)
			}
		}
		return nil
	})
	if got, _ := os.ReadFile(filepath.Join(b, "sources", "files", "alias.txt")); string(got) != "inside\n" {
		t.Fatalf("an inside symlink was not followed: %q", got)
	}
	var m struct {
		Sources []map[string]any `json:"sources"`
	}
	mb, _ := os.ReadFile(filepath.Join(b, "manifest.json"))
	json.Unmarshal(mb, &m)
	none := 0
	for _, s := range m.Sources {
		if s["copy"] == "none" && strings.Contains(s["note"].(string), "leaves --dir") {
			none++
		}
	}
	if none != 2 {
		t.Fatalf("sources: %v", m.Sources)
	}
	checkPy(t, b, 0)
}

// The witness VIEW reads only what the bundle reads. A pointer outside --dir, absolute or through a
// symlink, is shown as not read and its content never printed (a witnessing agent's transcript would carry it).
func TestWitnessViewNeverReadsOutsideDir(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlinks need privileges on Windows")
	}
	home := filepath.Join(t.TempDir(), "valor")
	t.Setenv("VALOR_HOME", home)
	t.Setenv("VALOR_CHECKPOINT", "off")
	dir, outside := t.TempDir(), t.TempDir()
	os.WriteFile(filepath.Join(outside, "id_key"), []byte("line one\nTHE PRIVATE LINE\n"), 0o600)
	os.WriteFile(filepath.Join(dir, "real.txt"), []byte("inside one\n"), 0o600)
	os.Symlink(filepath.Join(outside, "id_key"), filepath.Join(dir, "link.txt"))
	row := func(id, file string, line int) string {
		return `{"id":"` + id + `","text":"t","kind":"process","evidence":[{"file":"` + file + `","line":` + string(rune('0'+line)) + `}]}`
	}
	block := strings.Join([]string{row("C-001", filepath.Join(outside, "id_key"), 2), row("C-002", "link.txt", 2), row("C-003", "real.txt", 1)}, "\n")
	cliHook(t, "SessionStart", map[string]any{"source": "startup"})
	cliHook(t, "Stop", map[string]any{"last_assistant_message": "Done.\n```onedroid-claims\n" + block + "\n```"})
	code, out, errs := witnessRun(t, "", "--dir", dir)
	if code != 0 {
		t.Fatalf("%d %s", code, errs)
	}
	if strings.Contains(out+errs, "THE PRIVATE LINE") {
		t.Fatalf("the view printed a file outside --dir:\n%s", out)
	}
	if strings.Count(out, "not read: ") != 2 || !strings.Contains(out, "real.txt:1: inside one") {
		t.Fatalf("view:\n%s", out)
	}
}

// A HARD link inside --dir to a file outside it passes every path check, so a regular file with more
// than one link is never read, by the bundle or the witness view; it is listed none with the reason.
func TestBundleNeverReadsAHardLinkedFile(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("link counts are not read on Windows")
	}
	home := filepath.Join(t.TempDir(), "valor")
	t.Setenv("VALOR_HOME", home)
	t.Setenv("VALOR_CHECKPOINT", "off")
	base := t.TempDir() // one filesystem for both, as a repository under the developer's home
	dir, outside := filepath.Join(base, "repo"), filepath.Join(base, "home")
	os.MkdirAll(dir, 0o700)
	os.MkdirAll(outside, 0o700)
	os.WriteFile(filepath.Join(outside, "secret.txt"), []byte("THE HARD-LINKED BYTES\n"), 0o600)
	if err := os.Link(filepath.Join(outside, "secret.txt"), filepath.Join(dir, "hard.txt")); err != nil {
		t.Skipf("no hard links here: %v", err)
	}
	os.WriteFile(filepath.Join(dir, "real.txt"), []byte("inside\n"), 0o600)
	block := `{"id":"C-001","text":"hard.txt says so","kind":"process","evidence":[{"file":"hard.txt","line":1}]}` + "\n" +
		`{"id":"C-002","text":"real.txt says so","kind":"process","evidence":[{"file":"real.txt","line":1}]}`
	cliHook(t, "SessionStart", map[string]any{"source": "startup"})
	cliHook(t, "Stop", map[string]any{"last_assistant_message": "Done.\n```onedroid-claims\n" + block + "\n```"})
	_, view, _ := witnessRun(t, "", "--dir", dir)
	if strings.Contains(view, "THE HARD-LINKED BYTES") || !strings.Contains(view, "hard links") {
		t.Fatalf("the witness view read a hard-linked file:\n%s", view)
	}
	k := sshKeyFor(t)
	dec := filepath.Join(t.TempDir(), "d.jsonl")
	os.WriteFile(dec, []byte(`{"id":"C-001","verdict":"NO EVIDENCE PUBLISHED","confidence":"high","on":{"proofs":[]},"note":"not read"}`+"\n"+
		`{"id":"C-002","verdict":"EVIDENCED","confidence":"high","on":{"proofs":[0]},"note":"inside"}`+"\n"), 0o600)
	if code, out, errs := witnessRun(t, "", "--dir", dir, "--name", "alice", "--decisions", dec, "--key", k, "--identity", "alice@example.com"); code != 0 {
		t.Fatalf("witness: %s %s", out, errs)
	}
	outDir := t.TempDir()
	code, out, errs := bundleRun(t, "--dir", dir, "--out", outDir)
	if code != 0 || !strings.Contains(errs, "hard links") {
		t.Fatalf("bundle: %d\n%s%s", code, out, errs)
	}
	b := onlyBundle(t, outDir)
	filepath.Walk(b, func(p string, fi os.FileInfo, err error) error {
		if fi != nil && !fi.IsDir() {
			if raw, _ := os.ReadFile(p); strings.Contains(string(raw), "THE HARD-LINKED BYTES") {
				t.Errorf("%s holds the hard-linked file's bytes", p)
			}
		}
		return nil
	})
	if got, _ := os.ReadFile(filepath.Join(b, "sources", "files", "real.txt")); string(got) != "inside\n" {
		t.Fatalf("real.txt not copied: %q", got)
	}
	checkPy(t, b, 0)
}

// --dir given through a symlink, and an absolute pointer naming the REAL path (what an agent sees
// after `pwd -P`): it is inside, so the view shows it and the bundle copies it.
func TestRealPathPointerUnderASymlinkedDir(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlinks need privileges on Windows")
	}
	home := filepath.Join(t.TempDir(), "valor")
	t.Setenv("VALOR_HOME", home)
	t.Setenv("VALOR_CHECKPOINT", "off")
	base := t.TempDir()
	realDir := filepath.Join(base, "real-repo")
	os.MkdirAll(realDir, 0o700)
	os.WriteFile(filepath.Join(realDir, "notes.txt"), []byte("alpha\n"), 0o600)
	linkDir := filepath.Join(base, "repo-link")
	os.Symlink(realDir, linkDir)
	realPath, _ := filepath.EvalSymlinks(filepath.Join(realDir, "notes.txt"))
	block := `{"id":"C-001","text":"notes.txt says alpha","kind":"process","evidence":[{"file":"` + realPath + `","line":1}]}`
	cliHook(t, "SessionStart", map[string]any{"source": "startup"})
	cliHook(t, "Stop", map[string]any{"last_assistant_message": "Done.\n```onedroid-claims\n" + block + "\n```"})
	_, view, _ := witnessRun(t, "", "--dir", linkDir)
	if !strings.Contains(view, "notes.txt:1: alpha") {
		t.Fatalf("the view refused a real-path pointer inside a symlinked --dir:\n%s", view)
	}
	k := sshKeyFor(t)
	dec := filepath.Join(t.TempDir(), "d.jsonl")
	os.WriteFile(dec, []byte(`{"id":"C-001","verdict":"EVIDENCED","confidence":"high","on":{"proofs":[0]},"note":"alpha"}`+"\n"), 0o600)
	if code, out, errs := witnessRun(t, "", "--dir", linkDir, "--name", "alice", "--decisions", dec, "--key", k, "--identity", "alice@example.com"); code != 0 {
		t.Fatalf("witness: %s %s", out, errs)
	}
	outDir := t.TempDir()
	if code, out, errs := bundleRun(t, "--dir", linkDir, "--out", outDir); code != 0 || strings.Contains(errs, "not a path inside") {
		t.Fatalf("bundle: %d\n%s%s", code, out, errs)
	}
	b := onlyBundle(t, outDir)
	if got, _ := os.ReadFile(filepath.Join(b, "sources", "files", "notes.txt")); string(got) != "alpha\n" {
		t.Fatalf("notes.txt not copied: %q", got)
	}
	checkPy(t, b, 0)
}

// A block with a `{…}}` line is refused for what it is (the format check's problem), not as a claim
// left undecided.
func TestBundleRefusesABlockWithTextAfterAnObject(t *testing.T) {
	home := filepath.Join(t.TempDir(), "valor")
	t.Setenv("VALOR_HOME", home)
	t.Setenv("VALOR_CHECKPOINT", "off")
	bad := `{"id":"C-001","text":"t","kind":"process","evidence":[{"file":"a","line":1}]}}`
	cliHook(t, "SessionStart", map[string]any{"source": "startup"})
	cliHook(t, "Stop", map[string]any{"last_assistant_message": "Done.\n```onedroid-claims\n" + bad + "\n```"})
	code, _, errs := bundleRun(t, "--out", t.TempDir())
	if code != 1 || !strings.Contains(errs, "text after the claim object") || strings.Contains(errs, "undecided") {
		t.Fatalf("%d %s", code, errs)
	}
}
