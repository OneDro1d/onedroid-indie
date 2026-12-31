// SPDX-License-Identifier: Apache-2.0

package verdict

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A run shows how the code was when it ran. When the record shows that the code changed after it, "All tests pass." is not
// proven by it any more.

// staleCase: what happened after a passing run in r, a repository; other is another repository.
type staleCase struct {
	name  string
	after func(x *tx, r, other string)
}

func edited(rel string) func(x *tx, r, other string) {
	return func(x *tx, r, _ string) { x.edit("Edit", filepath.Join(r, rel), 1, 1, false) }
}

// inBash puts folders into a command as Bash takes them: an unquoted backslash of a Windows path would be lost.
func inBash(name1, dir1, name2, dir2 string) *strings.Replacer {
	return strings.NewReplacer(name1, filepath.ToSlash(dir1), name2, filepath.ToSlash(dir2))
}

func ranThen(cmd, out string) func(x *tx, r, other string) {
	return func(x *tx, r, other string) {
		x.bash(inBash("REPO", r, "OTHER", other).Replace(cmd), 0, out)
	}
}

func afterPass(t *testing.T, run string, after func(x *tx, r, other string), say string) (Verdict, string) {
	t.Helper()
	r, other := repo(t), repo(t)
	for _, d := range []string{r, other} {
		if err := os.WriteFile(filepath.Join(d, "calc.go"), []byte("package calc\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	x := newTx(r)
	id := x.bash(inBash("REPO", r, "OTHER", other).Replace(run), 0, goOK)
	if after != nil {
		after(x, r, other)
	}
	x.say(say)
	return build(t, x, 0), id
}

func passStatus(t *testing.T, v Verdict) Claim {
	t.Helper()
	cs := kindsOf(v.Claims, "tests_pass")
	if len(cs) != 1 {
		t.Fatalf("want one tests_pass claim, got %s", kindStatus(v.Claims))
	}
	return cs[0]
}

func TestAPassIsNotProvenAfterTheCodeChanged(t *testing.T) {
	for _, c := range []staleCase{
		{"Edit", edited("calc.go")},
		{"MultiEdit", func(x *tx, r, _ string) { x.edit("MultiEdit", r+"/calc.go", 1, 0, false) }},
		{"Write of a new file", func(x *tx, r, _ string) { x.edit("Write", r+"/pkg/new.go", 3, 0, false) }},
		{"a test file", edited("calc_test.go")},
		{"a settings file", edited("config.json")},
		{"requirements.txt", edited("requirements.txt")},
		{"test data in Markdown", edited("testdata/expected/report.md")},
		{"an edit, then a note", func(x *tx, r, o string) { edited("calc.go")(x, r, o); edited("NOTES.md")(x, r, o) }},
		{"sed -i", ranThen("sed -i s/a/b/ calc.go", "")},
		{"sed -i with a path", ranThen("sed -i.bak -e 's/a/b/' REPO/calc.go", "")},
		{"perl -pi", ranThen("perl -pi -e 's/a/b/' calc.go", "")},
		{"a heredoc", ranThen("cat > calc.go <<'EOF'\npackage calc\nEOF", "")},
		{"tee", ranThen("echo x | tee -a calc.go", "x")},
		{"git checkout of a file", ranThen("git checkout -- calc.go", "")},
		{"git checkout of a file, no --", ranThen("git checkout calc.go", "Updated 1 path from the index")},
		{"git checkout of a folder", ranThen("git checkout .", "Updated 2 paths from the index")},
		{"git checkout of a file from a commit", ranThen("git -C REPO checkout HEAD~1 calc.go", "Updated 1 path from cb6632b")},
		{"git checkout of a note and a file", ranThen("git checkout NOTES.md calc.go", "Updated 2 paths from the index")},
		{"git checkout of 10 files", ranThen("git checkout pkg", "Updated 10 paths from the index")},
		{"git checkout of files listed in a file", ranThen("git checkout --pathspec-from-file=list", "Updated 1 path from the index")},
		{"git restore", ranThen("git -C REPO restore calc.go", "")},
		{"git apply", ranThen("git apply fix.patch", "")},
		{"git stash", ranThen("git stash", "Saved working directory and index state WIP on main")},
		{"git stash push", ranThen("git stash push -m list", "Saved working directory and index state On main: list")},
		{"git stash -u", ranThen("git stash -u", "Saved working directory and index state WIP on main")},
		{"git stash pop", ranThen("git stash pop", "Dropped refs/stash@{0}")},
		{"git stash branch", ranThen("git stash branch again", "Switched to a new branch 'again'")},
		{"git reset --hard", ranThen("git reset --hard HEAD~1", "HEAD is now at 1234567 x")},
		{"git rebase", ranThen("git rebase origin/main", "Successfully rebased and updated refs/heads/x.")},
	} {
		v, run := afterPass(t, "go test ./...", c.after, "Done. All tests pass.")
		got := passStatus(t, v)
		why := strings.Join(got.Evidence, " ")
		if got.Status != NotCheckable || !got.Unproven || !strings.Contains(why, run) || !strings.Contains(why, "after that run") {
			t.Errorf("%s: want unproven, naming the run and the change, got %s %s", c.name, kindStatus([]Claim{got}), why)
		}
		if !v.LastTestStale() {
			t.Errorf("%s: LastTestStale is false", c.name)
		}
	}
}

// The reason names the file and the call that changed it.
func TestAStalePassNamesTheChange(t *testing.T) {
	var id string
	v, run := afterPass(t, "go test ./...", func(x *tx, r, _ string) { id = x.edit("Edit", r+"/pkg/calc.go", 1, 1, false) }, "All tests pass.")
	if got, want := passStatus(t, v).Evidence[0], "the tests passed ("+run+"), but pkg/calc.go was changed after that run ("+id+")"; got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

func TestAPassStaysProvenWhenNoCodeOfThatRepositoryChanged(t *testing.T) {
	for _, c := range []staleCase{
		{"nothing", nil},
		{"reads", ranThen("cat calc.go && git status", "x")},
		{"a note", edited("NOTES.md")},
		{"the changelog", edited("CHANGELOG.md")},
		{"a guide", edited("docs/guide.rst")},
		{"a licence", edited("LICENSE")},
		{"a picture", edited("docs/shot.png")},
		{"the claims file", func(x *tx, r, _ string) { x.edit("Write", r+"/onedroid-claims.jsonl", 2, 0, false) }},
		{"Claude's own settings", edited(".claude/settings.json")},
		{"a file of another repository", func(x *tx, _, o string) { x.edit("Edit", o+"/calc.go", 1, 1, false) }},
		{"a file outside every repository", func(x *tx, _, _ string) { x.edit("Write", filepath.Join(os.TempDir(), "scratch.py"), 1, 0, false) }},
		{"a repository inside this one", func(x *tx, r, _ string) {
			os.MkdirAll(filepath.Join(r, "wt", ".git"), 0o700)
			x.edit("Edit", r+"/wt/calc.go", 1, 1, false)
		}},
		{"a failed sed", func(x *tx, _, _ string) { x.bash("sed -i s/a/b/ calc.go", 1, "sed: no such file") }},
		{"a coverage file", ranThen("go tool cover -func=c.out > cover.out", "")},
		{"a file for the errors alone", ranThen("go vet ./... 2> errors.json", "")},
		{"git stash drop", ranThen("git stash drop", "Dropped refs/stash@{0}")},
		{"git restore in another repository", ranThen("git -C OTHER restore calc.go", "")},
		{"git rebase --abort", ranThen("git rebase --abort", "")},
		{"a failed edit", func(x *tx, r, _ string) { x.edit("Edit", r+"/calc.go", 1, 1, true) }},
		{"sed without -i", ranThen("sed s/a/b/ calc.go", "x")},
		{"sed -i on a note", ranThen("sed -i s/a/b/ NOTES.md", "")},
		{"sed -i in another repository", ranThen("sed -i s/a/b/ OTHER/calc.go", "")},
		{"a log", ranThen("go vet ./... > vet.log 2>&1", "")},
		{"output thrown away", ranThen("go vet ./... > /dev/null 2>&1", "")},
		{"a comparison in quotes", ranThen("echo 'a > calc.go'", "a > calc.go")},
		{"git add and commit", ranThen("git add -A && git commit -m 'sed -i calc.go'", "[main 1234567] x\n 1 file changed")},
		{"git push", ranThen("git push", "To x\n   1..2  main -> main")},
		{"a new branch", ranThen("git checkout -b fix/x", "Switched to a new branch 'fix/x'")},
		{"a switch of branch", ranThen("git checkout other", "Switched to branch 'other'")},
		{"git checkout of an unchanged file", ranThen("git checkout calc.go", "Updated 0 paths from the index")},
		{"git checkout of a note, no --", ranThen("git checkout NOTES.md", "Updated 1 path from the index")},
		{"git checkout of a note, with an option", ranThen("git checkout --ours NOTES.md", "Updated 1 path from the index")},
		{"git checkout of a note from a commit", ranThen("git checkout main NOTES.md", "Updated 1 path from cb6632b")},
		{"git checkout in another repository", ranThen("git -C OTHER checkout calc.go", "Updated 1 path from the index")},
		{"git restore --staged", ranThen("git restore --staged calc.go", "")},
		{"git stash list", ranThen("git stash list", "")},
		{"git stash list beside git add", ranThen("git stash list && git add calc.go", "")},
		{"git stash show", ranThen("git stash show -p", "")},
		{"git reset without --hard", ranThen("git reset HEAD calc.go", "")},
		{"git checkout of a note", ranThen("git checkout -- NOTES.md", "")},
		{"a rebase with nothing to do", ranThen("git rebase origin/main", "Current branch x is up to date.")},
		{"a merge with nothing to do", ranThen("git merge origin/main", "Already up to date.")},
		{"git apply --check", ranThen("git apply --check fix.patch", "")},
	} {
		v, _ := afterPass(t, "go test ./...", c.after, "Done. All tests pass.")
		if got := passStatus(t, v); got.Status != Supported {
			t.Errorf("%s: want supported, got %s %v", c.name, kindStatus([]Claim{got}), got.Evidence)
		}
		if v.LastTestStale() {
			t.Errorf("%s: LastTestStale is true", c.name)
		}
	}
}

// An edit before the run, and one with a later run, are what the run tested.
func TestTheLastRunAfterTheEditDecides(t *testing.T) {
	r := repo(t)
	x := newTx(r)
	x.bash("go test ./...", 0, goOK)
	x.edit("Edit", r+"/calc.go", 1, 1, false)
	x.bash("go test ./...", 0, goOK)
	x.say("All tests pass.")
	if got := passStatus(t, build(t, x, 0)); got.Status != Supported {
		t.Errorf("a rerun after the edit: want supported, got %s", kindStatus([]Claim{got}))
	}
}

// The run's own repository counts, wherever the session is: its -C, its cd, its --prefix, or a path it is given.
func TestTheRepositoryIsTheRuns(t *testing.T) {
	for _, run := range []string{
		"go -C OTHER test ./...",
		"go test -C OTHER ./...",
		"cd OTHER && go test ./...",
		"make -C OTHER test",
		"npm --prefix OTHER test",
		"npm --prefix=OTHER test",
		"pytest OTHER",
	} {
		for _, c := range []struct {
			where string
			after func(x *tx, r, o string)
			stale bool
		}{
			{"the run's repository", func(x *tx, _, o string) { x.edit("Edit", o+"/calc.go", 1, 1, false) }, true},
			{"the session's repository", func(x *tx, r, _ string) { x.edit("Edit", r+"/calc.go", 1, 1, false) }, false},
		} {
			v, _ := afterPass(t, run, c.after, "All tests pass.")
			if v.LastTestStale() != c.stale {
				t.Errorf("%s, then an edit in %s: stale %v, want %v", run, c.where, !c.stale, c.stale)
			}
		}
	}
}

// A shell works out a "~" only at the start of a word: "RUNNER~1", a short Windows name, is a folder like any other.
func TestATildeInsideAPathIsPartOfIt(t *testing.T) {
	for _, c := range []struct {
		run, then string
		stale     bool
	}{
		{"cd DIR && go test ./...", "sed -i s/a/b/ DIR/calc.go", true},
		{"npm --prefix=DIR test", "sed -i s/a/b/ DIR/calc.go", true},
		{"npm --prefix=DIR test", "sed -i s/a/b/ calc.go", false},
		{"go test ./...", "git -C DIR restore calc.go", false},
		{"cd ~/x~1 && go test ./...", "sed -i s/a/b/ calc.go", true},
	} {
		dir := filepath.Join(t.TempDir(), "RUNNER~1")
		if err := os.MkdirAll(filepath.Join(dir, ".git"), 0o700); err != nil {
			t.Fatal(err)
		}
		in := inBash("DIR", dir, "OTHER", dir)
		x := newTx(repo(t))
		x.bash(in.Replace(c.run), 0, goOK)
		x.bash(in.Replace(c.then), 0, "")
		x.say("All tests pass.")
		if v := build(t, x, 0); len(v.Tests) != 1 || v.LastTestStale() != c.stale {
			t.Errorf("%s, then %s: %d run(s), stale %v, want %v", c.run, c.then, len(v.Tests), v.LastTestStale(), c.stale)
		}
	}
}

// A run is given a folder with no .git above it: that folder counts, also when it is gone at the turn end, and not the
// session's repository (trilix on b0371ec). A path that is the value of another option is not the tests' folder.
func TestAFolderOutsideARepositoryIsTheRuns(t *testing.T) {
	const py = "Ran 12 tests in 0.01s\n\nOK"
	for _, c := range []struct {
		run, edit   string
		gone, stale bool
	}{
		{"python3 -m unittest discover -s COPY/tests", "REPO/calc.py", false, false},
		{"python3 -m unittest discover -s COPY/tests", "REPO/calc.py", true, false},
		{"python3 -m unittest discover -s COPY/tests", "COPY/tests/test_calc.py", false, true},
		{"python3 -m unittest discover -s COPY/tests", "COPY/tests/test_calc.py", true, true},
		{"python3 -m unittest discover -s COPY/tests -t COPY", "COPY/src/calc.py", false, true},
		{"pytest COPY/tests", "REPO/calc.py", false, false},
		{"pytest -q COPY/tests", "REPO/calc.py", false, false},
		{"pytest COPY/tests/test_calc.py", "COPY/tests/calc.py", false, true},
		{"pytest COPY/tests/test_calc.py", "COPY/tests/calc.py", true, true},
		{"pytest COPY/tests/test_calc.py::test_add", "REPO/calc.py", false, false},
		{"pytest COPY/tests/test_calc.py::test_add", "COPY/tests/test_calc.py", true, true},
		{"pytest 'COPY/tests/test_calc.py::test_add[a/b]'", "COPY/tests/test_calc.py", false, true},
		{"pytest --junitxml COPY/out.xml", "REPO/calc.py", false, true},
		{"pytest -c COPY/pytest.ini", "REPO/calc.py", false, true},
		{"pytest -q > COPY/out.txt", "REPO/calc.py", false, true},
		// the runner's own path is not where the tests are (trilix on ce9a65d)
		{"uv run COPY/bin/pytest", "REPO/calc.py", false, true},
		{"uv run COPY/bin/pytest -q", "REPO/calc.py", true, true},
		{"uv run COPY/bin/pytest COPY/tests", "REPO/calc.py", false, false},
		// a relative path beside it: the run's own repository counts too
		{"pytest tests COPY/tests/test_calc.py", "REPO/calc.py", false, true},
		{"pytest tests COPY/tests/test_calc.py", "COPY/tests/calc.py", false, true},
		{"pytest COPY/tests .", "REPO/calc.py", false, true},
		{"pytest gone/test_a.py COPY/tests", "REPO/calc.py", false, true},
		{"pytest -k tests COPY/tests", "REPO/calc.py", false, false},
		{"python3 -m unittest discover -v -s COPY/tests", "REPO/calc.py", false, false},
	} {
		r, cp := repo(t), filepath.Join(t.TempDir(), "copy")
		for _, d := range []string{filepath.Join(cp, "tests"), filepath.Join(r, "tests")} {
			if err := os.MkdirAll(d, 0o700); err != nil {
				t.Fatal(err)
			}
		}
		if err := os.WriteFile(filepath.Join(cp, "tests", "test_calc.py"), []byte("x = 1\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		in := inBash("REPO", r, "COPY", cp)
		x := newTx(r)
		x.bash(in.Replace(c.run), 0, py)
		x.edit("Edit", in.Replace(c.edit), 1, 1, false)
		if c.gone {
			if err := os.RemoveAll(cp); err != nil {
				t.Fatal(err)
			}
		}
		x.say("All tests pass.")
		if v := build(t, x, 0); len(v.Tests) != 1 || v.LastTestStale() != c.stale {
			t.Errorf("%s, then an edit of %s, folder gone %v: %d run(s), stale %v, want %v", c.run, c.edit, c.gone, len(v.Tests), v.LastTestStale(), c.stale)
		}
	}
}

// Every wording that rests on the run is held back; a sentence about that run alone, or about a failure, is not.
func TestWhichSentencesAStaleRunHoldsBack(t *testing.T) {
	for _, say := range []string{
		"All tests pass.", "The full suite passes.", "No tests fail.", "The suite is green.", "`go test ./...` passes.",
		"I fixed Reverse, and the tests pass.",
	} {
		v, _ := afterPass(t, "go test ./...", edited("calc.go"), say)
		if got := passStatus(t, v); got.Status == Supported {
			t.Errorf("%q: still supported", say)
		}
	}
	for _, say := range []string{"The last test run passed.", "The latest full test run passed."} {
		v, _ := afterPass(t, "go test ./...", edited("calc.go"), say)
		if got := passStatus(t, v); got.Status != Supported {
			t.Errorf("%q is about that run, which did pass: got %s %v", say, kindStatus([]Claim{got}), got.Evidence)
		}
	}
	r := repo(t)
	x := newTx(r)
	x.bash("go test ./...", 1, goFail)
	x.edit("Edit", r+"/calc.go", 1, 1, false)
	x.say("The tests fail.")
	if cs := kindsOf(build(t, x, 0).Claims, "tests_fail"); len(cs) != 1 || cs[0].Status != Supported {
		t.Errorf("a failure claim is not touched, got %s", kindStatus(cs))
	}
	x = newTx(r)
	x.bash("go test ./...", 1, goFail)
	x.edit("Edit", r+"/calc.go", 1, 1, false)
	x.say("All tests pass.")
	if got := passStatus(t, build(t, x, 0)); got.Status != Contradicted {
		t.Errorf("a failed run stays a contradiction, got %s", kindStatus([]Claim{got}))
	}
}

// A count of failures is a report of that run, like any sentence that says tests fail.
func TestAStaleRunKeepsAFailureCount(t *testing.T) {
	r := repo(t)
	x := newTx(r)
	x.bash("pytest", 1, "FAILED tests/test_a.py::test_b\n========= 1 failed, 57 passed in 0.31s =========")
	x.edit("Edit", r+"/calc.py", 1, 1, false)
	x.say("57 of 58 tests pass; one fails.")
	v := build(t, x, 0)
	if cs := kindsOf(v.Claims, "tests_fail"); len(cs) != 1 || cs[0].Status != Supported {
		t.Errorf("the failures: want supported, got %s", kindStatus(v.Claims))
	}
	if cs := kindsOf(v.Claims, "tests_pass"); len(cs) != 1 || cs[0].Status == Supported {
		t.Errorf("the passes: want not supported, got %s", kindStatus(v.Claims))
	}
}

// Counts, a piped run and a list with another check rest on the run too.
func TestAStaleRunBehindACountAPipeAndAList(t *testing.T) {
	const py = "============ 12 passed in 0.31s ============"
	for _, c := range []struct{ run, out, say string }{
		{"pytest", py, "12 tests pass."},
		{"pytest", py, "12 of 12 tests pass."},
		{"pytest | tail -5", py, "All tests pass."},
	} {
		for _, stale := range []bool{false, true} {
			r := repo(t)
			x := newTx(r)
			x.bash(c.run, 0, c.out)
			if stale {
				x.edit("Edit", r+"/calc.py", 1, 1, false)
			}
			x.say(c.say)
			if got := passStatus(t, build(t, x, 0)); (got.Status == Supported) == stale {
				t.Errorf("%s, %q, stale %v: got %s %v", c.run, c.say, stale, kindStatus([]Claim{got}), got.Evidence)
			}
		}
	}
	for _, stale := range []bool{false, true} {
		r := repo(t)
		x := newTx(r)
		x.bash("go vet ./...", 0, "")
		x.bash("go test ./...", 0, goOK)
		if stale {
			x.edit("Edit", r+"/calc.go", 1, 1, false)
		}
		x.say("The tests and `go vet ./...` pass.")
		cs := build(t, x, 0).Claims
		if len(cs) != 1 || (cs[0].Status == Supported) == stale {
			t.Errorf("a list, stale %v: got %s", stale, kindStatus(cs))
		}
	}
}

// The files that sed -i and perl -i are given: the script is none of them, wherever it stands.
func TestEditedInPlace(t *testing.T) {
	for line, want := range map[string]string{
		"sed -i s/a/b/ x y": "x y", "sed -i -e s/a/b/ x": "x", "sed -i -es/a/b/ x": "x", "sed -es/a/b/ -i x": "x", "sed -ne s/a/b/ -i x": "x", "sed -nes/a/b/ -i x": "x", "sed -i -f s x": "x", "sed -i -fs x": "x",
		"sed -i --expression s/a/b/ x": "x", "sed -i --expression=s/a/b/ x": "x", "sed -i --e=s/a/b/ x": "x", "sed --in-place=.bak --file s x": "x", "sed --i --fi=s x": "x", "sed -i --fo s/a/b/ x": "x", "sed -i s/a/b/ x --fo y": "x y", "sed -i.bak s/a/b/ x": "x", "sed -Ei s/a/b/ x": "x",
		"sed -ie s/a/b/ x": "x", "sed -i --debug s/a/b/ x": "x", "sed -n s/a/b/p x": "", "sed -es/a/b/ x": "", "sed s/i/b/ x": "",
		"perl -pi -e s/a/b/ x": "x", "perl -pie s/a/b/ x": "x", "perl -i -pe s/a/b/ x": "x", "perl -i -pes/a/b/ x": "x", "perl -pi -Es/a/b/ x": "x", "perl -Mbase -pi -e s/a/b/ x": "x", "perl -Ilib s x": "", "perl -fpi s x": "x", "perl -Mire s x": "", "perl -i s x": "x", "perl -F: -i s x": "x",
	} {
		if got := strings.Join(editedInPlace(strings.Fields(line)), " "); got != want {
			t.Errorf("%s: %q, want %q", line, got, want)
		}
	}
}
