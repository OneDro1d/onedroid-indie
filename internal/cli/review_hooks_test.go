package cli

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Fixes from the review of 26 Oct, "Fix before trusting the numbers",
// bugs 4 to 8, 10 and 11. Each scenario failed on dev before its fix.

// Bug 4: the word --amend inside a message is not an amend.
func TestScenarioAmendWordInMessage(t *testing.T) {
	w := newWorld(t)
	a := w.repo("repo-a")
	s := w.session(a)
	s.prompt("placeholder")
	s.say(opus, tok(100, 10, 0, 0, 0))
	first := lines(w.commit(a, "CAT-1: first"))
	s.say(opus, tok(50, 5, 0, 0, 0))
	second := lines(w.commit(a, "docs: mention --amend in the guide"))
	if len(first) != 1 || len(second) != 1 {
		t.Fatalf("first %v, second %v", first, second)
	}
	if second[0].ID == first[0].ID || second[0].Tokens.Input != 50 {
		t.Fatalf("a message mentioning --amend was taken for an amend: first %v, second %v", first, second)
	}
	if next := lines(w.commit(a, "CAT-1: next")); len(next) != 0 {
		t.Errorf("the mark did not move: the next commit counted again: %v", next)
	}
}

// Bug 5: `git commit -v` with an editor keeps the lines (they go above git's scissors).
func TestScenarioVerboseEditor(t *testing.T) {
	w := newWorld(t)
	a := w.repo("repo-a")
	s := w.session(a)
	s.prompt("placeholder")
	s.say(opus, tok(100, 10, 0, 0, 0))
	editor := filepath.Join(w.base, "subject-editor.sh")
	os.WriteFile(editor, []byte("#!/bin/sh\n{ printf 'CAT-2: verbose\\n'; cat \"$1\"; } > \"$1.new\"\nmv \"$1.new\" \"$1\"\n"), 0o755)
	t.Setenv("GIT_EDITOR", slash(editor))
	os.WriteFile(filepath.Join(a, "v.txt"), []byte("v\n"), 0o644)
	w.git(a, "add", ".")
	w.git(a, "commit", "-q", "-v")
	got := lines(w.git(a, "log", "-1", "--format=%B"))
	if len(got) != 1 || got[0].Tokens.Input != 100 {
		t.Fatalf("commit -v lost the line: %v", got)
	}
	if st := statusJSON(w, a); len(st.Lost) != 0 {
		t.Errorf("lost = %+v", st.Lost)
	}
}

// Bug 6: a rejected commit's message reused with -F does not count the span twice.
func TestScenarioRejectedMessageReused(t *testing.T) {
	w := newWorld(t)
	a := w.repo("repo-a")
	s := w.session(a)
	s.prompt("placeholder")
	s.say(opus, tok(300, 30, 0, 0, 0))
	failing := filepath.Join(a, ".git", "hooks", "commit-msg.valor-chained")
	os.WriteFile(failing, []byte("#!/bin/sh\nexit 1\n"), 0o755)
	os.WriteFile(filepath.Join(a, "g.txt"), []byte("g\n"), 0o644)
	w.git(a, "add", ".")
	if _, err := w.gitErr(a, "commit", "-q", "-m", "CAT-9: rejected"); err == nil {
		t.Fatal("the chained commit-msg hook should have failed the commit")
	}
	os.Remove(failing)
	reuse := filepath.Join(w.base, "rejected-msg.txt")
	b, _ := os.ReadFile(filepath.Join(a, ".git", "COMMIT_EDITMSG"))
	if len(lines(string(b))) != 1 {
		t.Fatalf("the rejected message should carry its line: %q", b)
	}
	os.WriteFile(reuse, b, 0o644)
	w.git(a, "commit", "-q", "-F", reuse)
	got := lines(w.git(a, "log", "-1", "--format=%B"))
	if len(got) != 1 || sum(got).Input != 300 {
		t.Fatalf("reused message: %v (in=%d, want one line, 300)", got, sum(got).Input)
	}
}

// Bug 7: amending a squash commit keeps the squashed commits' lines.
func TestScenarioAmendSquashKeepsLines(t *testing.T) {
	w := newWorld(t)
	a := w.repo("repo-a")
	s := w.session(a)
	w.git(a, "checkout", "-q", "-b", "feat/CAT-3")
	s.prompt("placeholder")
	s.say(opus, tok(10, 1, 0, 0, 0))
	l1 := lines(w.commit(a, "one"))
	s.say(opus, tok(20, 2, 0, 0, 0))
	l2 := lines(w.commit(a, "two"))
	w.git(a, "checkout", "-q", "main")
	w.git(a, "merge", "--squash", "-q", "feat/CAT-3")
	s.say(opus, tok(5, 0, 0, 0, 0))
	w.git(a, "commit", "-q", "--no-edit")
	sq := lines(w.git(a, "log", "-1", "--format=%B"))
	s.say(opus, tok(7, 0, 0, 0, 0))
	w.git(a, "commit", "-q", "--amend", "--no-edit")
	am := lines(w.git(a, "log", "-1", "--format=%B"))
	has := map[string]bool{}
	for _, l := range am {
		has[l.ID] = true
	}
	if len(l1) == 0 || len(l2) == 0 { // a panic here would end the whole package's tests
		t.Fatalf("the commits before the squash have no line: %v, %v", l1, l2)
	}
	if !has[l1[0].ID] || !has[l2[0].ID] {
		t.Fatalf("the amend dropped the squashed commits' lines:\nsquash %v\namend  %v", sq, am)
	}
	if sum(am).Input != 10+20+5+7 {
		t.Errorf("amend total in = %d, want 42: %v", sum(am).Input, am)
	}
}

// Bug 8: with log.showSignature=true and signed commits, post-commit still finds its commit.
func TestScenarioShowSignature(t *testing.T) {
	if _, err := exec.LookPath("ssh-keygen"); err != nil {
		t.Skip("no ssh-keygen")
	}
	w := newWorld(t)
	a := w.repo("repo-a")
	key := filepath.Join(w.base, "signing-key")
	if out, err := exec.Command("ssh-keygen", "-q", "-t", "ed25519", "-N", "", "-C", "dev@example.com", "-f", key).CombinedOutput(); err != nil {
		t.Fatalf("ssh-keygen: %v %s", err, out)
	}
	pub, _ := os.ReadFile(key + ".pub")
	signers := filepath.Join(w.base, "allowed-signers")
	os.WriteFile(signers, []byte("dev@example.com "+string(pub)), 0o644)
	for _, kv := range [][2]string{{"gpg.format", "ssh"}, {"user.signingkey", key + ".pub"}, {"commit.gpgsign", "true"},
		{"log.showSignature", "true"}, {"gpg.ssh.allowedSignersFile", signers}} {
		w.git(a, "config", kv[0], kv[1])
	}
	s := w.session(a)
	s.prompt("placeholder")
	s.say(opus, tok(100, 10, 0, 0, 0))
	first := lines(w.commit(a, "CAT-4: signed"))
	if len(first) != 1 {
		t.Fatalf("first: %v", first)
	}
	// The setup reproduces the bug: plain `git show` puts the signature check first.
	if out := w.git(a, "show", "-s", "--format=%H", "HEAD"); !strings.Contains(strings.ToLower(out), "signature") {
		t.Fatalf("log.showSignature is not in effect; git show printed %q", out)
	}
	if next := lines(w.commit(a, "CAT-4: next")); len(next) != 0 {
		t.Errorf("post-commit did not move the mark under log.showSignature: the next commit counted again: %v", next)
	}
}

// Bug 10: an editor commit with --no-verify skips commit-msg; its spend stays
// pending for the next commit instead of being recorded as lost.
func TestScenarioNoVerifyKeepsSpendPending(t *testing.T) {
	w := newWorld(t)
	a := w.repo("repo-a")
	s := w.session(a)
	s.prompt("placeholder")
	s.say(opus, tok(300, 30, 0, 0, 0))
	editor := filepath.Join(w.base, "msg-editor.sh")
	os.WriteFile(editor, []byte("#!/bin/sh\nprintf 'CAT-7: from the editor\\n' > \"$1\"\n"), 0o755)
	t.Setenv("GIT_EDITOR", slash(editor))
	os.WriteFile(filepath.Join(a, "n.txt"), []byte("n\n"), 0o644)
	w.git(a, "add", ".")
	w.git(a, "commit", "-q", "--no-verify")
	if got := lines(w.git(a, "log", "-1", "--format=%B")); len(got) != 0 {
		t.Fatalf("--no-verify skips commit-msg: no line expected, got %v", got)
	}
	if st := statusJSON(w, a); len(st.Lost) != 0 || st.TotalTokens == 0 {
		t.Fatalf("the spend must stay pending, not lost: lost=%+v pending=%d", st.Lost, st.TotalTokens)
	}
	next := lines(w.commit(a, "CAT-7: next"))
	if len(next) != 1 || next[0].Tokens.Input != 300 {
		t.Fatalf("the next commit should carry the pending spend: %v", next)
	}
}

// Bug 11: a corrupt mark.json is reset with a warning on standard error and an entry in
// `onedroid status`, never in silence.
func TestScenarioCorruptMarkSaysSo(t *testing.T) {
	w := newWorld(t)
	a := w.repo("repo-a")
	dir := valorDir(t, a)
	os.WriteFile(filepath.Join(dir, "mark.json"), []byte("{not json"), 0o600)
	os.WriteFile(filepath.Join(a, "c.txt"), []byte("c\n"), 0o644)
	w.git(a, "add", ".")
	cmd := exec.Command("git", "commit", "-q", "-m", "CAT-6: after corruption")
	cmd.Dir = a
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("commit: %v %s", err, out)
	}
	if !strings.Contains(string(out), "mark file was unreadable") {
		t.Errorf("no warning on the commit's standard error: %q", out)
	}
	if st := w.valor(a, "status"); !strings.Contains(st, "MARK RESET") {
		t.Errorf("status does not say the mark was reset:\n%s", st)
	}
}
