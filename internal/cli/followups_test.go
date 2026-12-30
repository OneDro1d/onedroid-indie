// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// init --claude names the record folder where it says the settings copy was saved, and says so only
// when THIS run made the copy.
func TestInitClaudeNamesTheBackupFolderOnlyWhenThisRunMadeOne(t *testing.T) {
	vhome, cfg := uninstallEnv(t)
	// No settings file yet: nothing to copy, nothing said; a stale copy from an earlier run is not this run's.
	os.MkdirAll(vhome, 0o700)
	stale := filepath.Join(vhome, "claude-settings.backup-20200101T000000Z.json")
	os.WriteFile(stale, []byte("{}"), 0o600)
	code, out, errs := initRun(t, "init", "--claude")
	if code != 0 {
		t.Fatalf("init: %d %s", code, errs)
	}
	if strings.Contains(out, "full copy of your Claude Code settings") {
		t.Errorf("a stale backup was reported as this run's:\n%s", out)
	}
	initRun(t, "uninstall", "--claude")
	os.Remove(filepath.Join(vhome, "claude-install.json"))

	// A settings file: this run copies it, and the sentence names the folder.
	os.WriteFile(filepath.Join(cfg, "settings.json"), []byte(`{"model":"x"}`+"\n"), 0o600)
	code, out, errs = initRun(t, "init", "--claude")
	if code != 0 {
		t.Fatalf("init: %d %s", code, errs)
	}
	made, _ := filepath.Glob(filepath.Join(vhome, "claude-settings.backup-*.json"))
	var file string
	for _, m := range made {
		if m != stale {
			file = m
		}
	}
	if file == "" {
		t.Fatalf("this run made no backup file in %s: %v", vhome, made)
	}
	if !strings.Contains(out, "settings file, secrets included, was saved as "+file+" for uninstall") {
		t.Errorf("the backup sentence does not name the backup file %s:\n%s", file, out)
	}
}

// Purge counts a session once, however many files it has (.jsonl, .manifests.jsonl, .seq, .ended, .sigs).
func TestPurgeCountsSessionsByIDNotByFile(t *testing.T) {
	vhome, _ := uninstallEnv(t)
	sd := filepath.Join(vhome, "sessions")
	os.MkdirAll(sd, 0o700)
	for _, id := range []string{"aaa", "bbb", "ccc"} {
		for _, suf := range []string{".jsonl", ".manifests.jsonl", ".seq", ".ended", ".sigs"} {
			os.WriteFile(filepath.Join(sd, id+suf), []byte("{}\n"), 0o600)
		}
	}
	code, out, errs := initRun(t, "uninstall", "--purge", "--yes")
	if code != 0 {
		t.Fatalf("purge: %d %s", code, errs)
	}
	// and the home's key and machine id, which the line about the purge is signed with
	if !strings.Contains(out, "3 session(s), 17 file(s)") {
		t.Errorf("want 3 sessions in 17 files:\n%s", out)
	}
}

func put(t *testing.T, p, body string) {
	t.Helper()
	os.MkdirAll(filepath.Dir(p), 0o700)
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

// Purge deletes the witness folder the kit writes (witness/<session>-<seq>/<name>.jsonl and its signature
// files), keeps and names anything else in it, and never follows a link.
func TestPurgeDeletesTheKitsWitnessFolder(t *testing.T) {
	vhome, _ := uninstallEnv(t)
	w := filepath.Join(vhome, "witness")
	for _, f := range []string{"v1.jsonl", "v1.jsonl.sig", "signatures.json", "allowed_signers"} {
		put(t, filepath.Join(w, "sess-1-4", f), "x")
	}
	put(t, filepath.Join(w, "sess-2-1", "v2.jsonl"), "x")
	put(t, filepath.Join(w, "sess-1-4", "mine.txt"), "not the kit's")
	put(t, filepath.Join(w, "stray.txt"), "not the kit's")
	outside := t.TempDir()
	put(t, filepath.Join(outside, "precious.jsonl"), "keep")
	if err := os.Symlink(outside, filepath.Join(w, "sess-3-1")); err != nil {
		t.Skip("no symlinks:", err)
	}
	code, out, errs := initRun(t, "uninstall", "--purge", "--yes")
	if code != 0 {
		t.Fatalf("purge: %d %s", code, errs)
	}
	for _, gone := range []string{"sess-1-4/v1.jsonl", "sess-1-4/v1.jsonl.sig", "sess-1-4/signatures.json", "sess-1-4/allowed_signers", "sess-2-1"} {
		if _, err := os.Lstat(filepath.Join(w, gone)); err == nil {
			t.Errorf("witness/%s survived the purge:\n%s", gone, out)
		}
	}
	for _, kept := range []string{"sess-1-4/mine.txt", "stray.txt", "sess-3-1"} {
		if _, err := os.Lstat(filepath.Join(w, kept)); err != nil {
			t.Errorf("witness/%s was deleted: %v", kept, err)
		}
		if !strings.Contains(out, filepath.Join(w, kept)) || !strings.Contains(out, "not onedroid's") {
			t.Errorf("the kept witness/%s is not named:\n%s", kept, out)
		}
	}
	if b, err := os.ReadFile(filepath.Join(outside, "precious.jsonl")); err != nil || string(b) != "keep" {
		t.Errorf("the purge followed a link out of the folder: %q %v", b, err)
	}
}

// With only the kit's own files in witness/, the whole folder goes, and the record folder keeps the line about the purge alone.
func TestPurgeLeavesNoWitnessFolderBehind(t *testing.T) {
	vhome, _ := uninstallEnv(t)
	put(t, filepath.Join(vhome, "witness", "sess-1-4", "v1.jsonl"), "x")
	put(t, filepath.Join(vhome, "witness", "sess-1-4", "v1.jsonl.sig"), "x")
	code, out, errs := initRun(t, "uninstall", "--purge", "--yes")
	if code != 0 {
		t.Fatalf("purge: %d %s", code, errs)
	}
	if left := names(t, vhome); left != "purges.jsonl" {
		t.Errorf("the record folder still holds %s:\n%s", left, out)
	}
	if !strings.Contains(out, "witness/") || !strings.Contains(out, "4 file(s)") {
		t.Errorf("the purge did not say it removed witness/:\n%s", out)
	}
}

// The witness folder itself unreadable: kept and named, the rest of the record removed and reported.
func TestPurgeGoesOnPastAnUnreadableWitnessRoot(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root reads a mode-000 folder")
	}
	vhome, _ := uninstallEnv(t)
	put(t, filepath.Join(vhome, "witness", "sess-1-4", "v1.jsonl"), "x")
	put(t, filepath.Join(vhome, "sessions", "s1.jsonl"), "x")
	w := filepath.Join(vhome, "witness")
	if err := os.Chmod(w, 0); err != nil {
		t.Skip("cannot change folder mode:", err)
	}
	t.Cleanup(func() { os.Chmod(w, 0o700) })
	code, out, errs := initRun(t, "uninstall", "--purge", "--yes")
	if !strings.Contains(out, w) || !strings.Contains(out, "sessions/") {
		t.Errorf("exit %d: the unreadable witness folder or the removed record is not reported:\nstdout: %s\nstderr: %s", code, out, errs)
	}
	if _, err := os.Stat(filepath.Join(vhome, "sessions")); err == nil {
		t.Errorf("the purge stopped before the rest of the record:\n%s%s", out, errs)
	}
}

// A folder in witness/ the purge cannot read does not stop it: the rest of the record is removed, the
// folder is kept and named with the reason, and the report says what was removed.
func TestPurgeGoesOnPastAnUnreadableWitnessFolder(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root reads a mode-000 folder")
	}
	vhome, _ := uninstallEnv(t)
	put(t, filepath.Join(vhome, "witness", "sess-1-4", "v1.jsonl"), "x")
	put(t, filepath.Join(vhome, "witness", "sess-2-9", "v2.jsonl"), "x")
	put(t, filepath.Join(vhome, "sessions", "s1.jsonl"), "x")
	locked := filepath.Join(vhome, "witness", "sess-2-9")
	if err := os.Chmod(locked, 0); err != nil {
		t.Skip("cannot change folder mode:", err)
	}
	t.Cleanup(func() { os.Chmod(locked, 0o700) })
	code, out, errs := initRun(t, "uninstall", "--purge", "--yes")
	all := out + errs
	if !strings.Contains(all, locked) {
		t.Errorf("the unreadable folder is not named:\nstdout: %s\nstderr: %s", out, errs)
	}
	if !strings.Contains(out, "sessions/") {
		t.Errorf("the report does not say what was removed (exit %d):\nstdout: %s\nstderr: %s", code, out, errs)
	}
	if _, err := os.Stat(filepath.Join(vhome, "sessions")); err == nil {
		t.Errorf("the purge stopped before the rest of the record:\n%s", all)
	}
	if _, err := os.Stat(filepath.Join(vhome, "witness", "sess-1-4", "v1.jsonl")); err == nil {
		t.Errorf("a readable witness file survived:\n%s", all)
	}
}
