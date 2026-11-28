package cli

// The cost lines' acceptance checks, as real git scenarios: the hooks are installed by
// `onedroid init` and call the built binary, sessions are generated transcripts.

import (
	"encoding/json"
	"os"
	osexec "os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/OneDro1d/onedroid-indie/internal/mark"
	"github.com/OneDro1d/onedroid-indie/internal/post/posttest"
	"github.com/OneDro1d/onedroid-indie/internal/valorline"
)

// A git -C edit from a notepad session lands on the edited repository.
func TestScenarioGitCFromNotepad(t *testing.T) {
	w := newWorld(t)
	a := w.repo("repo-a")
	notepad := w.repo("notepad")
	s := w.session(notepad)
	s.prompt("placeholder: change repo a")
	s.say(opus, tok(1000, 200, 5000, 300, 700), edit(filepath.Join(a, "f.go")))
	s.say(opus, tok(10, 20, 30, 0, 0), bash("git -C "+slash(a)+" add -A && git -C "+slash(a)+" commit -m x"))
	// The commit itself is made with git -C from the notepad, as the session would.
	os.WriteFile(filepath.Join(a, "f.go"), []byte("package f\n"), 0o644)
	w.git(notepad, "-C", a, "add", "-A")
	w.git(notepad, "-C", a, "commit", "-q", "-m", "CAT-1: change")
	msg := w.git(a, "log", "-1", "--format=%B")
	ls := lines(msg)
	if len(ls) != 1 || ls[0].Tokens != tok(1010, 220, 5030, 300, 700) || ls[0].Ticket != "CAT-1" || ls[0].Model != opus {
		t.Fatalf("repo a: %q", msg)
	}
	if got := lines(w.commit(notepad, "notes")); len(got) != 0 {
		t.Errorf("the notepad (the session's cwd) got %v", got)
	}
}

// A turn touching two repositories counts once in total, split evenly.
func TestScenarioTwoReposSplitEvenly(t *testing.T) {
	w := newWorld(t)
	a, b := w.repo("repo-a"), w.repo("repo-b")
	s := w.session(w.base)
	s.prompt("placeholder")
	s.say(opus, tok(101, 51, 1001, 3, 0), edit(filepath.Join(a, "x")), edit(filepath.Join(b, "y")))
	la, lb := lines(w.commit(a, "a")), lines(w.commit(b, "b"))
	if len(la) != 1 || len(lb) != 1 {
		t.Fatalf("a %v b %v", la, lb)
	}
	total := sum(append(la, lb...))
	if total != tok(101, 51, 1001, 3, 0) {
		t.Errorf("together %+v, want the turn once", total)
	}
	if d := la[0].Tokens.Input - lb[0].Tokens.Input; d < -1 || d > 1 {
		t.Errorf("not even: %d vs %d", la[0].Tokens.Input, lb[0].Tokens.Input)
	}
}

// Edits beat reads: a turn reading A and editing B belongs to B alone; a turn only reading
// both is split.
func TestScenarioEditBeatsRead(t *testing.T) {
	w := newWorld(t)
	a, b := w.repo("repo-a"), w.repo("repo-b")
	s := w.session(a) // even its cwd is A
	s.prompt("placeholder")
	s.say(opus, tok(100, 10, 0, 0, 0), read(filepath.Join(a, "README.md")), edit(filepath.Join(b, "y")))
	s.prompt("placeholder 2")
	s.say(opus, tok(40, 0, 0, 0, 0), read(filepath.Join(a, "README.md")), read(filepath.Join(b, "README.md")))
	la, lb := lines(w.commit(a, "a")), lines(w.commit(b, "b"))
	if sum(lb) != tok(120, 10, 0, 0, 0) || sum(la) != tok(20, 0, 0, 0, 0) {
		t.Errorf("a %+v, b %+v", sum(la), sum(lb))
	}
}

// Amend replaces the lines, from the commit's own start, and does not double.
func TestScenarioAmend(t *testing.T) {
	w := newWorld(t)
	a := w.repo("repo-a")
	s := w.session(a)
	s.prompt("placeholder")
	s.say(opus, tok(100, 10, 0, 0, 0))
	first := lines(w.commit(a, "CAT-5: first"))
	if len(first) != 1 || first[0].Tokens.Input != 100 {
		t.Fatalf("first: %v", first)
	}
	s.say(opus, tok(50, 5, 0, 0, 0))
	w.git(a, "commit", "-q", "--amend", "--no-edit")
	am := lines(w.git(a, "log", "-1", "--format=%B"))
	if len(am) != 1 || am[0].ID != first[0].ID || am[0].Tokens.Input != 150 {
		t.Fatalf("amend --no-edit: %v", am)
	}
	// Amend with a new message (-m): git gives the hook the same arguments as a plain commit.
	s.say("claude-haiku-5-5", tok(7, 1, 0, 0, 0))
	w.git(a, "commit", "-q", "--amend", "-m", "CAT-5: first, reworded")
	am = lines(w.git(a, "log", "-1", "--format=%B"))
	if len(am) != 2 || am[0].ID != first[0].ID || sum(am) != tok(157, 16, 0, 0, 0) {
		t.Fatalf("amend -m: %v", am)
	}
	// Nothing is pending and nothing lost: the next commit starts from zero.
	if next := lines(w.commit(a, "CAT-5: next")); len(next) != 0 {
		t.Errorf("next commit counted again: %v", next)
	}
	if st := statusJSON(w, a); len(st.Lost) != 0 || st.Attempt != nil {
		t.Errorf("status: %+v", st)
	}
	var rep struct {
		Total struct{ Tokens struct{ In int64 } }
	}
	json.Unmarshal([]byte(w.valor(a, "report", "--json")), &rep)
	if rep.Total.Tokens.In != 157 {
		t.Errorf("report total in = %d", rep.Total.Tokens.In)
	}
}

// A failed commit moves no mark: a failing commit-msg hook, then an editor emptying the
// message (git aborts); the spend stays pending and lands on the next commit.
func TestScenarioFailedCommit(t *testing.T) {
	w := newWorld(t)
	a := w.repo("repo-a")
	dir := valorDir(t, a)
	before, _ := os.ReadFile(filepath.Join(dir, "mark.json"))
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
	after, _ := os.ReadFile(filepath.Join(dir, "mark.json"))
	if string(before) != string(after) {
		t.Fatal("a failed commit moved the mark")
	}
	if p := mark.ReadPending(dir); p == nil || len(p.Lines) != 1 {
		t.Fatalf("pending = %+v", p)
	}
	if out := w.valor(a, "status"); !strings.Contains(out, "no commit came of it") {
		t.Errorf("status does not say so:\n%s", out)
	}
	os.Remove(failing)

	// The editor empties the message: git aborts, Valor never made it non-empty.
	editor := filepath.Join(w.base, "empty-editor.sh")
	os.WriteFile(editor, []byte("#!/bin/sh\n: > \"$1\"\n"), 0o755)
	t.Setenv("GIT_EDITOR", slash(editor))
	if out, err := w.gitErr(a, "commit"); err == nil || !strings.Contains(out, "empty") {
		t.Fatalf("an emptied message must abort: %v %s", err, out)
	}
	after, _ = os.ReadFile(filepath.Join(dir, "mark.json"))
	if string(before) != string(after) {
		t.Fatal("an aborted commit moved the mark")
	}
	// An editor that writes a message: commit-msg puts the lines in after it.
	os.WriteFile(editor, []byte("#!/bin/sh\nprintf 'CAT-9: from the editor\\n' > \"$1\"\n"), 0o755)
	w.git(a, "commit", "-q")
	got := lines(w.git(a, "log", "-1", "--format=%B"))
	if len(got) != 1 || got[0].Tokens.Input != 300 || got[0].Ticket != "CAT-9" {
		t.Fatalf("after the failures: %v", got)
	}
}

// Cherry-pick and a concatenated squash do not double; the hook does nothing while git
// replays, and new spend waits for the next ordinary commit.
func TestScenarioCherryPickAndSquash(t *testing.T) {
	w := newWorld(t)
	a := w.repo("repo-a")
	s := w.session(a)
	w.git(a, "checkout", "-q", "-b", "feat/CAT-3")
	s.prompt("placeholder")
	s.say(opus, tok(10, 1, 0, 0, 0))
	l1 := lines(w.commit(a, "one"))
	s.say(opus, tok(20, 2, 0, 0, 0))
	l2 := lines(w.commit(a, "two"))
	if len(l1) != 1 || len(l2) != 1 || l1[0].Ticket != "CAT-3" {
		t.Fatalf("%v %v", l1, l2)
	}
	w.git(a, "checkout", "-q", "main")
	s.say(opus, tok(4, 0, 0, 0, 0)) // pending spend while git replays
	w.git(a, "cherry-pick", "feat/CAT-3~1")
	picked := lines(w.git(a, "log", "-1", "--format=%B"))
	if len(picked) != 1 || picked[0] != l1[0] {
		t.Fatalf("cherry-pick changed the lines: %v", picked)
	}
	// A squash merge concatenates both messages, lines and all.
	w.git(a, "merge", "--squash", "-q", "feat/CAT-3")
	w.git(a, "commit", "-q", "--no-edit")
	sq := w.git(a, "log", "-1", "--format=%B")
	ls := lines(sq)
	// l2, the pending 4 tokens as a new line, and l1 again when git lists the
	// cherry-picked commit too (git 2.52 on Windows does, 2.54 on Linux leaves it out).
	has := map[string]bool{}
	for _, l := range ls {
		has[l.ID] = true
	}
	if !has[l2[0].ID] || len(valorline.Dedupe(ls)) < 2 || (len(valorline.Dedupe(ls)) == 3) != has[l1[0].ID] {
		t.Fatalf("squash: %q", sq)
	}
	var rep struct {
		Total      struct{ Tokens struct{ In int64 } }
		Duplicates int `json:"duplicate_lines_dropped"`
	}
	json.Unmarshal([]byte(w.valor(a, "report", "--json", "--", "--all")), &rep)
	if rep.Total.Tokens.In != 34 || rep.Duplicates < 1 {
		t.Errorf("report over every branch: in=%d duplicates=%d", rep.Total.Tokens.In, rep.Duplicates)
	}
}

// Rebase with squash keeps both lines; a fixup drops its commit's lines, and post-rewrite
// lists them as lost in onedroid status.
func TestScenarioRebaseSquashAndFixupLost(t *testing.T) {
	w := newWorld(t)
	a := w.repo("repo-a")
	s := w.session(a)
	w.git(a, "checkout", "-q", "-b", "feat/CAT-4")
	s.prompt("placeholder")
	s.say(opus, tok(10, 0, 0, 0, 0))
	w.commit(a, "base change")
	s.say(opus, tok(20, 0, 0, 0, 0))
	w.commit(a, "squash! base change")
	s.say(opus, tok(40, 0, 0, 0, 0))
	fix := lines(w.commit(a, "fixup! base change"))
	t.Setenv("GIT_SEQUENCE_EDITOR", "true")
	w.git(a, "rebase", "-q", "-i", "--autosquash", "main")
	got := lines(w.git(a, "log", "-1", "--format=%B"))
	if sum(got).Input != 30 {
		t.Fatalf("after rebase: %v", got)
	}
	st := statusJSON(w, a)
	if len(st.Lost) != 1 || st.Lost[0].Line.ID != fix[0].ID || st.LostTokens != 40 {
		t.Fatalf("lost = %+v", st.Lost)
	}
	if out := w.valor(a, "status"); !strings.Contains(out, "LOST: 1") {
		t.Errorf("status:\n%s", out)
	}
	if n := w.git(a, "rev-list", "--count", "main..HEAD"); n != "1" {
		t.Errorf("commits after rebase: %s", n)
	}
}

// Worktrees: each checkout counts its own turns; a commit in one does not take another's.
func TestScenarioWorktrees(t *testing.T) {
	w := newWorld(t)
	a := w.repo("repo-a")
	wt := filepath.Join(w.base, "repo-a-wt")
	w.git(a, "worktree", "add", "-q", "-b", "feat/CAT-8", wt)
	w.valor(wt, "init", "--binary", valorBin)
	s := w.session(wt)
	s.prompt("placeholder")
	s.say(opus, tok(70, 7, 0, 0, 0), edit(filepath.Join(wt, "x")))
	if got := lines(w.commit(a, "in main")); len(got) != 0 {
		t.Errorf("the main checkout took the worktree's turn: %v", got)
	}
	got := lines(w.commit(wt, "in the worktree"))
	if len(got) != 1 || got[0].Tokens.Input != 70 || got[0].Ticket != "CAT-8" {
		t.Errorf("worktree: %v", got)
	}
}

// A missing binary never blocks a commit.
func TestScenarioMissingBinary(t *testing.T) {
	w := newWorld(t)
	dir := filepath.Join(w.base, "repo")
	os.MkdirAll(dir, 0o755)
	w.git(dir, "init", "-q")
	w.git(dir, "commit", "-q", "--allow-empty", "-m", "init")
	gone := filepath.Join(w.base, "nowhere", "valor")
	// A dogfooding machine has valor on PATH; hide it so the hook really finds nothing.
	t.Setenv("PATH", pathWithoutValor())
	if _, err := lookValor(); err == nil {
		t.Fatal("a valor binary is still on PATH")
	}
	w.valor(dir, "init", "--opt-in", "--binary", gone)
	w.git(dir, "add", ".")
	msg := w.commit(dir, "opted in, binary gone")
	if msg != "opted in, binary gone" {
		t.Errorf("message changed: %q", msg)
	}
}

// An existing hook is chained; husky and lefthook are detected and told what to add.
func TestScenarioExistingHooks(t *testing.T) {
	w := newWorld(t)
	dir := filepath.Join(w.base, "repo")
	os.MkdirAll(filepath.Join(dir, ".git"), 0o755)
	w.git(dir, "init", "-q")
	w.git(dir, "commit", "-q", "--allow-empty", "-m", "init")
	mine := filepath.Join(dir, ".git", "hooks", "prepare-commit-msg")
	os.MkdirAll(filepath.Dir(mine), 0o755)
	os.WriteFile(mine, []byte("#!/bin/sh\necho 'Signed-off-by: Dev <dev@example.com>' >> \"$1\"\n"), 0o755)
	out := w.valor(dir, "init", "--opt-in", "--binary", valorBin)
	if !strings.Contains(out, "Kept the earlier hook") {
		t.Fatalf("init: %s", out)
	}
	w.git(dir, "add", ".")
	w.git(dir, "commit", "-q", "-m", "opt in")
	s := w.session(dir)
	s.prompt("placeholder")
	s.say(opus, tok(9, 9, 0, 0, 0))
	msg := w.commit(dir, "CAT-2: with a chained hook")
	if !strings.Contains(msg, "Signed-off-by: Dev") || len(lines(msg)) != 1 {
		t.Errorf("both hooks must run: %q", msg)
	}
	// The Valor line goes before the trailer block, so the trailer stays last.
	if !strings.HasSuffix(strings.TrimSpace(msg), "Signed-off-by: Dev <dev@example.com>") {
		t.Errorf("trailer not last: %q", msg)
	}

	// husky: core.hooksPath into .husky; init writes nothing and says what to add.
	h := filepath.Join(w.base, "husky-repo")
	os.MkdirAll(filepath.Join(h, ".husky"), 0o755)
	w.git(h, "init", "-q")
	w.git(h, "config", "core.hooksPath", ".husky")
	c := valorOut(h, "init")
	if !strings.Contains(c, "husky manages") || !strings.Contains(c, "post-rewrite") {
		t.Errorf("husky: %s", c)
	}
	// Following the note: the lines added to husky's hooks make Valor run.
	w.git(h, "commit", "-q", "--allow-empty", "-m", "init")
	for _, hk := range []string{"prepare-commit-msg", "commit-msg", "post-commit", "post-rewrite"} {
		os.WriteFile(filepath.Join(h, ".husky", hk), []byte("#!/bin/sh\n'"+slash(valorBin)+"' hook "+hk+" \"$@\" || true\n"), 0o755)
	}
	valorOut(h, "init", "--opt-in")
	w.git(h, "add", ".")
	w.git(h, "commit", "-q", "-m", "opt in")
	s2 := w.session(h)
	s2.prompt("placeholder")
	s2.say(opus, tok(5, 5, 0, 0, 0))
	if got := lines(w.commit(h, "via husky")); len(got) != 1 || got[0].Tokens.Input != 5 {
		t.Errorf("husky lines: %v", got)
	}

	// lefthook: its config file.
	l := filepath.Join(w.base, "lefthook-repo")
	os.MkdirAll(l, 0o755)
	w.git(l, "init", "-q")
	os.WriteFile(filepath.Join(l, "lefthook.yml"), []byte("pre-commit:\n  commands: {}\n"), 0o644)
	if c := valorOut(l, "init"); !strings.Contains(c, "lefthook manages") || !strings.Contains(c, "use_stdin") {
		t.Errorf("lefthook: %s", c)
	}
}

// A repository with its own core.hooksPath (a pilot install, 11 Nov): `onedroid init --opt-in`
// cannot install there, so it names each file and its line, still writes .github/valor.yml and
// still sets the mark, and exits 1. Following the note, the first commit after the opt-in
// commit carries the line.
func TestScenarioOwnHooksPath(t *testing.T) {
	w := newWorld(t)
	dir := filepath.Join(w.base, "own-hooks")
	own := filepath.Join(dir, ".claude", "hooks")
	os.MkdirAll(own, 0o755)
	w.git(dir, "init", "-q")
	w.git(dir, "commit", "-q", "--allow-empty", "-m", "init")
	w.git(dir, "config", "core.hooksPath", ".claude/hooks")
	pcm := filepath.Join(own, "prepare-commit-msg")
	os.WriteFile(pcm, []byte("#!/bin/sh\necho 'Signed-off-by: Dev <dev@example.com>' >> \"$1\"\n"), 0o755)

	// git names the hooks folder with its links resolved (a macOS TMPDIR is one), and the note
	// quotes git: the files to edit are the same ones under either name.
	if r, err := filepath.EvalSymlinks(own); err == nil {
		own = r
	}
	cmd := osexec.Command(valorBin, "init", "--opt-in", "--binary", valorBin)
	cmd.Dir = dir
	b, err := cmd.CombinedOutput()
	out := string(b)
	if ee, ok := err.(*osexec.ExitError); !ok || ee.ExitCode() != 1 {
		t.Fatalf("exit: %v\n%s", err, out)
	}
	if strings.Contains(out, "--global") {
		t.Errorf("points at --global: %s", out)
	}
	if _, err := os.Stat(filepath.Join(dir, ".github", "valor.yml")); err != nil {
		t.Fatalf("--opt-in wrote no .github/valor.yml: %s", out)
	}
	if !strings.Contains(out, "Mark set at") {
		t.Errorf("no mark: %s", out)
	}
	// Follow the note, line by line, as printed.
	for _, h := range []string{"prepare-commit-msg", "commit-msg", "post-commit", "post-rewrite"} {
		p := filepath.Join(own, h)
		line := "'" + slash(valorBin) + "' hook " + h + ` "$@" || true`
		if !strings.Contains(out, p) || !strings.Contains(out, line) {
			t.Fatalf("no %s / %q in: %s", p, line, out)
		}
		prev, _ := os.ReadFile(p)
		if len(prev) == 0 {
			prev = []byte("#!/bin/sh\n")
		}
		os.WriteFile(p, append(prev, []byte(line+"\n")...), 0o755)
	}
	w.git(dir, "add", ".")
	w.git(dir, "commit", "-q", "-m", "opt in")
	s := w.session(dir)
	s.prompt("placeholder")
	s.say(opus, tok(7, 7, 0, 0, 0))
	msg := w.commit(dir, "first after the opt-in")
	if got := lines(msg); len(got) != 1 || got[0].Tokens.Input != 7 {
		t.Errorf("first commit after the opt-in: %q", msg)
	}
	if !strings.Contains(msg, "Signed-off-by: Dev") {
		t.Errorf("the folder's own hook did not run: %q", msg)
	}
	if st := w.valor(dir, "status"); strings.Contains(st, "HOOKS MISSING") {
		t.Errorf("all four wired, yet: %s", st)
	}
	// Take the post-commit line out: status says the mark will not move and spend repeats.
	os.WriteFile(filepath.Join(own, "post-commit"), []byte("#!/bin/sh\n"), 0o755)
	st := w.valor(dir, "status")
	if !strings.Contains(st, "HOOKS MISSING") || !strings.Contains(st, filepath.Join(own, "post-commit")) || !strings.Contains(st, "repeats the spend") {
		t.Errorf("status with post-commit unwired: %s", st)
	}
}

// The opt-in commit itself carries no Valor lines (HEAD does not have .github/valor.yml
// while it is made); init and status say "not opted in" until it is committed, and the
// commit after it takes the spend since the mark.
func TestScenarioOptInCommitWritesNothing(t *testing.T) {
	w := newWorld(t)
	dir := filepath.Join(w.base, "repo-o")
	os.MkdirAll(dir, 0o755)
	w.git(dir, "init", "-q")
	os.WriteFile(filepath.Join(dir, "README.md"), []byte("o\n"), 0o644)
	w.git(dir, "add", ".")
	w.git(dir, "commit", "-q", "-m", "init")
	out := w.valor(dir, "init", "--opt-in", "--binary", valorBin)
	if !strings.Contains(out, "Commit it to opt this repository in") {
		t.Errorf("init: %s", out)
	}
	s := w.session(dir)
	s.prompt("placeholder")
	s.say(opus, tok(40, 4, 0, 0, 0))
	w.git(dir, "add", ".github/valor.yml")
	if st := statusJSON(w, dir); st.OptedIn {
		t.Fatalf("a staged opt-in file counts as opted in: %+v", st)
	}
	if o := w.valor(dir, "status"); !strings.Contains(o, "NOT opted in") || !strings.Contains(o, "staged") {
		t.Errorf("status with a staged opt-in file: %s", o)
	}
	w.git(dir, "commit", "-q", "-m", "CAT-3: opt in to Valor")
	if got := lines(w.git(dir, "log", "-1", "--format=%B")); len(got) != 0 {
		t.Fatalf("the opt-in commit got Valor lines: %v", got)
	}
	if st := statusJSON(w, dir); !st.OptedIn || st.TotalTokens != 44 {
		t.Fatalf("after the opt-in commit: %+v", st)
	}
	if got := lines(w.commit(dir, "CAT-3: first")); len(got) != 1 || got[0].Tokens != tok(40, 4, 0, 0, 0) {
		t.Fatalf("the first commit after opting in: %v", got)
	}
	// One budget per commit: post-commit reports the whole commit's time and clears the clock.
	vd := valorDir(t, dir)
	if lg, _ := os.ReadFile(filepath.Join(vd, "hook.log")); !strings.Contains(string(lg), "commit hooks took") {
		t.Errorf("hook.log: %s", lg)
	}
	if _, err := os.Stat(filepath.Join(vd, "clock.json")); err == nil {
		t.Error("clock.json left after the commit")
	}
}

// A time-budget overrun writes nothing partial: the spend stays pending, status says Valor
// is behind, and the next commit within budget carries it.
func TestScenarioBudgetOverrun(t *testing.T) {
	w := newWorld(t)
	a := w.repo("repo-a")
	s := w.session(a)
	s.prompt("placeholder")
	s.say(opus, tok(11, 1, 0, 0, 0))
	t.Setenv("VALOR_BUDGET", "1ns")
	if got := lines(w.commit(a, "too slow")); len(got) != 0 {
		t.Fatalf("a partial line was written: %v", got)
	}
	st := statusJSON(w, a) // status itself has its own budget
	if !st.Behind || !strings.Contains(st.BehindWhy, "ran out") {
		t.Fatalf("status must say behind: %+v", st)
	}
	if st.TotalTokens != 12 {
		t.Errorf("pending = %d", st.TotalTokens)
	}
	t.Setenv("VALOR_BUDGET", "")
	got := lines(w.commit(a, "in time"))
	if len(got) != 1 || got[0].Tokens.Input != 11 {
		t.Fatalf("the pending spend: %v", got)
	}
	if st := statusJSON(w, a); st.Behind {
		t.Errorf("still behind: %s", st.BehindWhy)
	}
}

// Truncated and broken transcript lines never block a commit; a line finished later counts
// on the next commit.
func TestScenarioBrokenTranscript(t *testing.T) {
	w := newWorld(t)
	a := w.repo("repo-a")
	s := w.session(a)
	s.prompt("placeholder")
	s.say(opus, tok(5, 0, 0, 0, 0))
	s.raw("{\"type\":\"assistant\",\"message\":{ broken json\n")
	s.raw("\x00\x01 not json at all\n")
	// A line still being written: no line break yet.
	s.raw(`{"type":"assistant","sessionId":"` + s.id + `","cwd":"` + jsonEsc(a) + `","timestamp":"2099-01-01T00:00:00Z","message":{"id":"late","model":"` + opus + `","usage":{"input_tokens":7,"output_tokens":0}`)
	got := lines(w.commit(a, "with broken lines"))
	if len(got) != 1 || got[0].Tokens.Input != 5 {
		t.Fatalf("first: %v", got)
	}
	s.raw("}}\n")
	got = lines(w.commit(a, "finished line"))
	if len(got) != 1 || got[0].Tokens.Input != 7 {
		t.Fatalf("the finished line: %v", got)
	}
}

// The ticket falls back to the session's first prompt (only the key is kept); the opt-in
// file adds patterns.
func TestScenarioTicketFromFirstPromptAndExtraPattern(t *testing.T) {
	w := newWorld(t)
	a := w.repo("repo-a")
	s := w.session(a)
	s.prompt("placeholder for PROJ-B28 work")
	s.say(opus, tok(3, 0, 0, 0, 0))
	got := lines(w.commit(a, "no key here"))
	if len(got) != 1 || got[0].Ticket != "-" {
		t.Fatalf("without the extra pattern PROJ-B28 is no key: %v", got)
	}
	os.WriteFile(filepath.Join(a, ".github", "valor.yml"), []byte("enabled: true\nticket:\n  patterns: ['PROJ-B[0-9]+']\n"), 0o644)
	w.git(a, "add", ".")
	s.say(opus, tok(4, 0, 0, 0, 0))
	// The settings are HEAD's: the commit that changes them still uses the old ones.
	got = lines(w.commit(a, "settings change, no key in the message"))
	if len(got) != 1 || got[0].Ticket != "-" {
		t.Fatalf("the settings commit used its own staged settings: %v", got)
	}
	s.say(opus, tok(4, 0, 0, 0, 0))
	got = lines(w.commit(a, "still no key in the message"))
	if len(got) != 1 || got[0].Ticket != "PROJ-B28" {
		t.Fatalf("first prompt: %v", got)
	}
	if b, _ := os.ReadFile(filepath.Join(valorDir(t, a), "mark.json")); strings.Contains(string(b), "placeholder for") {
		t.Error("prompt text was kept")
	}
}

// The report reads the commits' lines: per ticket, per model, CSV.
func TestScenarioReportCSV(t *testing.T) {
	w := newWorld(t)
	a := w.repo("repo-a")
	s := w.session(a)
	s.prompt("placeholder")
	s.say(opus, tok(1000000, 0, 0, 0, 0))
	w.commit(a, "CAT-1: a")
	s.say("claude-opus-5-5-20261001", tok(0, 1000000, 0, 0, 0))
	s.say(opus, tok(1000000, 0, 0, 0, 0))
	w.commit(a, "CAT-2: b")
	out := w.valor(a, "report")
	if !strings.Contains(out, "CAT-1") || !strings.Contains(out, "CAT-2") || !strings.Contains(out, "$28.00") {
		t.Errorf("report:\n%s", out)
	}
	csv := w.valor(a, "report", "--csv", "-")
	if !strings.HasPrefix(csv, "commit,date,author,id,ticket") || strings.Count(csv, "\n") != 3 {
		t.Errorf("csv:\n%s", csv)
	}
}

func jsonEsc(s string) string {
	b, _ := json.Marshal(s)
	return strings.Trim(string(b), `"`)
}

func valorOut(dir string, args ...string) string {
	cmd := osexec.Command(valorBin, args...)
	cmd.Dir = dir
	out, _ := cmd.CombinedOutput()
	return string(out)
}

func lookValor() (string, error) {
	if p, err := osexec.LookPath("onedroid"); err == nil {
		return p, nil
	}
	return osexec.LookPath("valor")
}

// pathWithoutValor is PATH minus every directory that holds an onedroid or valor binary.
func pathWithoutValor() string {
	var keep []string
	for _, d := range filepath.SplitList(os.Getenv("PATH")) {
		if _, err := os.Stat(filepath.Join(d, "onedroid")); err == nil {
			continue
		}
		if _, err := os.Stat(filepath.Join(d, "valor")); err == nil {
			continue
		}
		if _, err := os.Stat(filepath.Join(d, "valor.exe")); err == nil {
			continue
		}
		keep = append(keep, d)
	}
	return strings.Join(keep, string(os.PathListSeparator))
}

// onedroid post builds the comment from the PR's commits, with the PR title as the last
// ticket fallback, and writes it once, then updates it.
func TestScenarioPost(t *testing.T) {
	w := newWorld(t)
	a := w.repo("repo-a")
	w.git(a, "remote", "add", "origin", "git@github.com:o/r.git")
	w.git(a, "checkout", "-q", "-b", "feat/x")
	f := &posttest.Fake{}
	var out, errb strings.Builder
	if code := postWith(f, "fake", a, "", 0, true, filepath.Join(w.base, "pr.csv"), &out, &errb); code != 0 {
		t.Fatalf("dry run: %d %s", code, errb.String())
	}
	if !strings.Contains(out.String(), "not written, --dry-run") || !strings.Contains(out.String(), "CAT-7") || len(f.Comments) != 0 {
		t.Fatalf("dry run:\n%s", out.String())
	}
	if b, _ := os.ReadFile(filepath.Join(w.base, "pr.csv")); !strings.Contains(string(b), "c1,") || !strings.Contains(string(b), "PR title") {
		t.Errorf("csv: %s", b)
	}
	for i := 0; i < 2; i++ {
		out.Reset()
		if code := postWith(f, "fake", a, "", 7, false, "", &out, &errb); code != 0 {
			t.Fatalf("post: %s", errb.String())
		}
	}
	if len(f.Comments) != 1 || !strings.Contains(out.String(), "Updated") || !strings.Contains(f.Comments[1], "$4.00") || !strings.Contains(f.Comments[1], "scenario tests: failure (Argus / dev)") {
		t.Errorf("comments %v\n%s", f.Comments, out.String())
	}
}
