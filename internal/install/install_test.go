package install

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/OneDro1d/onedroid-indie/internal/ticket"
)

// isolate keeps every git call of a test away from the person's own configuration.
func isolate(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	t.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(t.TempDir(), "gitconfig"))
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_AUTHOR_NAME", "t")
	t.Setenv("GIT_AUTHOR_EMAIL", "t@example.com")
	t.Setenv("GIT_COMMITTER_NAME", "t")
	t.Setenv("GIT_COMMITTER_EMAIL", "t@example.com")
}

// realPath is p with its symbolic links resolved, as git prints a folder it runs hooks from.
func realPath(t *testing.T, p string) string {
	t.Helper()
	r, err := filepath.EvalSymlinks(p)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// linkedDir makes <tmp>/real and a symbolic link <tmp>/link to it; the test is skipped where
// links cannot be made.
func linkedDir(t *testing.T) (realDir, linkDir string) {
	t.Helper()
	base := t.TempDir()
	realDir, linkDir = filepath.Join(base, "real"), filepath.Join(base, "link")
	os.MkdirAll(realDir, 0o755)
	if err := os.Symlink(realDir, linkDir); err != nil {
		t.Skip("no symbolic links here: " + err.Error())
	}
	return
}

func run(t *testing.T, dir string, args ...string) (string, error) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	return strings.TrimSpace(string(out)), err
}

func must(t *testing.T, dir string, args ...string) string {
	t.Helper()
	out, err := run(t, dir, args...)
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return out
}

func newRepo(t *testing.T) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "repo")
	os.MkdirAll(dir, 0o755)
	must(t, dir, "init", "-q", "-b", "main")
	return dir
}

func commit(t *testing.T, dir, msg string) error {
	t.Helper()
	f := filepath.Join(dir, "f.txt")
	b, _ := os.ReadFile(f)
	os.WriteFile(f, append(b, 'x'), 0o644)
	must(t, dir, "add", ".")
	out, err := run(t, dir, "commit", "-q", "-m", msg)
	if err != nil {
		t.Logf("git commit: %s", out)
	}
	return err
}

func lastMessage(t *testing.T, dir string) string { return must(t, dir, "log", "-1", "--format=%B") }

// script writes an executable shell script.
func script(t *testing.T, path, body string) {
	t.Helper()
	os.MkdirAll(filepath.Dir(path), 0o755)
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
}

// fakeValor is a valor binary that records its call and fails.
func fakeValor(t *testing.T) (bin, log string) {
	d := t.TempDir()
	log = filepath.ToSlash(filepath.Join(d, "calls.log"))
	bin = filepath.Join(d, "fakevalor")
	script(t, bin, `echo "$1 $2" >> '`+log+`'`+"\nexit 7")
	return bin, log
}

func read(p string) string { b, _ := os.ReadFile(p); return string(b) }

func TestLocalInstallNeverBlocks(t *testing.T) {
	isolate(t)
	for _, c := range []struct {
		name string
		bin  func(t *testing.T) string
	}{
		{"binary missing", func(t *testing.T) string { return filepath.Join(t.TempDir(), "no-such-valor") }},
		{"binary fails", func(t *testing.T) string { b, _ := fakeValor(t); return b }},
	} {
		t.Run(c.name, func(t *testing.T) {
			repo := newRepo(t)
			withoutValorOnPath(t) // no valor on PATH either
			rep, err := Local(repo, Options{Binary: c.bin(t)})
			if err != nil {
				t.Fatal(err)
			}
			if len(rep.Written) != len(ValorHooks) || len(rep.Chained) != 0 {
				t.Errorf("report %+v", rep)
			}
			if err := commit(t, repo, "CAT-1: a change"); err != nil {
				t.Fatalf("the commit was blocked: %v", err)
			}
			if lastMessage(t, repo) != "CAT-1: a change" {
				t.Errorf("message changed: %q", lastMessage(t, repo))
			}
		})
	}
}

// withoutValorOnPath drops from PATH every folder holding a valor binary.
func withoutValorOnPath(t *testing.T) {
	var keep []string
	for _, d := range filepath.SplitList(os.Getenv("PATH")) {
		if _, err := os.Stat(filepath.Join(d, "valor")); err == nil {
			continue
		}
		if _, err := os.Stat(filepath.Join(d, "valor.exe")); err == nil {
			continue
		}
		keep = append(keep, d)
	}
	t.Setenv("PATH", strings.Join(keep, string(os.PathListSeparator)))
}

func TestLocalCallsValorAndChains(t *testing.T) {
	isolate(t)
	repo := newRepo(t)
	bin, log := fakeValor(t)
	hooks := filepath.Join(repo, ".git", "hooks")
	// A hook that was here before: it appends a line, and runs before Valor.
	script(t, filepath.Join(hooks, "prepare-commit-msg"), `echo "chained-was-here" >> "$1"`)
	rep, err := Local(repo, Options{Binary: bin})
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Chained) != 1 || !strings.HasSuffix(rep.Chained[0], ChainedSuffix) {
		t.Fatalf("chained = %v", rep.Chained)
	}
	if err := commit(t, repo, "x"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(lastMessage(t, repo), "chained-was-here") {
		t.Error("the chained hook did not run")
	}
	if !strings.Contains(read(log), "prepare-commit-msg") {
		t.Errorf("valor was not called: %q", read(log))
	}
	// Installing again neither chains Valor to itself nor loses the old hook.
	rep, err = Local(repo, Options{Binary: bin})
	if err != nil || len(rep.Chained) != 0 {
		t.Fatalf("re-install: %+v %v", rep, err)
	}
	if IsValorHook(filepath.Join(hooks, "prepare-commit-msg"+ChainedSuffix)) {
		t.Fatal("Valor chained to itself")
	}
	// A failing pre-existing hook keeps blocking, as it did before Valor.
	script(t, filepath.Join(hooks, "prepare-commit-msg"+ChainedSuffix), "exit 3")
	if err := commit(t, repo, "y"); err == nil {
		t.Error("a failing pre-existing hook must keep its exit status")
	}
	// Uninstall puts the old hook back.
	rep, err = UninstallLocal(repo)
	if err != nil || len(rep.Chained) != 1 {
		t.Fatalf("uninstall: %+v %v", rep, err)
	}
	if IsValorHook(filepath.Join(hooks, "prepare-commit-msg")) || !strings.Contains(read(filepath.Join(hooks, "prepare-commit-msg")), "exit 3") {
		t.Error("the old hook is not back")
	}
}

func TestLocalWorktreesShareTheHook(t *testing.T) {
	isolate(t)
	repo := newRepo(t)
	if err := commit(t, repo, "init"); err != nil {
		t.Fatal(err)
	}
	wt := filepath.Join(filepath.Dir(repo), "wt")
	must(t, repo, "worktree", "add", "-q", "-b", "feat/x", wt)
	bin, log := fakeValor(t)
	rep, err := Local(wt, Options{Binary: bin})
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Base(filepath.Dir(rep.HooksDir)) != ".git" {
		t.Errorf("hooks dir %s: must be the common one", rep.HooksDir)
	}
	if err := commit(t, repo, "in main"); err != nil {
		t.Fatal(err)
	}
	if err := commit(t, wt, "in worktree"); err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(read(log), "prepare-commit-msg"); n != 2 {
		t.Errorf("valor ran %d times, want 2", n)
	}
}

func TestManagersDetected(t *testing.T) {
	isolate(t)
	for _, c := range []struct {
		name  string
		setup func(t *testing.T, repo string)
		want  Manager
	}{
		{"husky hooksPath", func(t *testing.T, repo string) { must(t, repo, "config", "core.hooksPath", ".husky/_") }, ManagerHusky},
		{"husky hook body", func(t *testing.T, repo string) {
			script(t, filepath.Join(repo, ".git", "hooks", "prepare-commit-msg"), `. "$(dirname "$0")/_/husky.sh"`)
		}, ManagerHusky},
		{"lefthook config", func(t *testing.T, repo string) {
			os.WriteFile(filepath.Join(repo, "lefthook.yml"), []byte("pre-commit:\n"), 0o644)
		}, ManagerLefthook},
		{"lefthook hook body", func(t *testing.T, repo string) {
			script(t, filepath.Join(repo, ".git", "hooks", "prepare-commit-msg"), `lefthook run "prepare-commit-msg" "$@"`)
		}, ManagerLefthook},
	} {
		t.Run(c.name, func(t *testing.T) {
			repo := newRepo(t)
			c.setup(t, repo)
			rep, err := Local(repo, Options{Binary: "/x/valor"})
			if !errors.Is(err, ErrManaged) {
				t.Fatalf("err = %v", err)
			}
			if len(rep.Notes) != 1 || !strings.Contains(rep.Notes[0], string(c.want)) || !strings.Contains(rep.Notes[0], "|| true") {
				t.Errorf("notes = %v", rep.Notes)
			}
			if len(rep.Written) != 0 {
				t.Error("wrote into a managed hooks folder")
			}
		})
	}
}

// A global core.hooksPath that is not Valor's: --global chains it, or the lines go in by hand.
func TestLocalRefusesUnderForeignGlobalHooksPath(t *testing.T) {
	isolate(t)
	repo := newRepo(t)
	foreign := t.TempDir()
	must(t, repo, "config", "--global", "core.hooksPath", filepath.ToSlash(foreign))
	rep, err := Local(repo, Options{Binary: "/x/valor", GlobalDir: filepath.Join(t.TempDir(), "valor-hooks")})
	if !errors.Is(err, ErrOwnHooksPath) {
		t.Fatalf("err = %v", err)
	}
	note := strings.Join(rep.Notes, "\n")
	if !strings.Contains(note, "onedroid init --global") || !strings.Contains(note, filepath.Join(realPath(t, foreign), "prepare-commit-msg")) {
		t.Errorf("notes = %v", rep.Notes)
	}
	if len(rep.Written) != 0 {
		t.Error("wrote hooks git ignores")
	}
}

// Which of the kit's hooks git will not run (a pilot install, 11 Nov: with only prepare-commit-msg
// wired, post-commit never ran, the mark never moved, and every commit repeated the spend).
func TestMissingHooks(t *testing.T) {
	isolate(t)
	repo := newRepo(t)
	if _, err := Local(repo, Options{Binary: "/x/valor"}); err != nil {
		t.Fatal(err)
	}
	if m, err := MissingHooks(repo); err != nil || len(m) != 0 {
		t.Errorf("installed: missing %v %v", m, err)
	}
	own := newRepo(t)
	must(t, own, "config", "core.hooksPath", ".claude/hooks")
	dir := filepath.Join(own, ".claude", "hooks")
	script(t, filepath.Join(dir, "prepare-commit-msg"), `'/x/onedroid' hook prepare-commit-msg "$@" || true`)
	script(t, filepath.Join(dir, "commit-msg"), `echo not the kit`)
	m, err := MissingHooks(own)
	// git names the folder it runs the hooks from with its links resolved (a macOS TMPDIR is one).
	dir = realPath(t, dir)
	if err != nil || len(m) != 3 {
		t.Fatalf("own folder: missing %v %v", m, err)
	}
	if !strings.Contains(strings.Join(m, " "), filepath.Join(dir, "post-commit")) || strings.Contains(strings.Join(m, " "), "prepare-commit-msg") {
		t.Errorf("missing = %v", m)
	}
	// init says a line that is already there is there, instead of asking to add it again.
	script(t, filepath.Join(dir, "prepare-commit-msg"), `'/x/valor' hook prepare-commit-msg "$@" || true`)
	rep, _ := Local(own, Options{Binary: "/x/valor"})
	note := strings.Join(rep.Notes, "\n")
	if !strings.Contains(note, "already in "+filepath.Join(dir, "prepare-commit-msg")) || strings.Contains(note, "add this line to "+filepath.Join(dir, "prepare-commit-msg")) {
		t.Errorf("a present line asked for again: %s", note)
	}
}

// A repository's own core.hooksPath (a pilot install, 11 Nov): --global cannot serve it, so
// init names each file in that folder and the one line for it, and never points at --global.
func TestLocalUnderOwnHooksPath(t *testing.T) {
	isolate(t)
	repo := newRepo(t)
	must(t, repo, "config", "core.hooksPath", ".claude/hooks")
	own := filepath.Join(repo, ".claude", "hooks")
	script(t, filepath.Join(own, "prepare-commit-msg"), `true`)
	own = realPath(t, own) // git names the folder with its links resolved
	rep, err := Local(repo, Options{Binary: "/x/valor"})
	if !errors.Is(err, ErrOwnHooksPath) {
		t.Fatalf("err = %v", err)
	}
	note := strings.Join(rep.Notes, "\n")
	if strings.Contains(note, "--global") {
		t.Errorf("points at --global, which a repository's own core.hooksPath overrides: %s", note)
	}
	for _, h := range ValorHooks {
		want := filepath.Join(own, h)
		line := "'/x/valor' hook " + h + ` "$@" || true`
		if !strings.Contains(note, want) || !strings.Contains(note, line) {
			t.Errorf("no %s with %q in: %s", want, line, note)
		}
	}
	if !strings.Contains(note, "add this line to "+filepath.Join(own, "prepare-commit-msg")) || !strings.Contains(note, "create "+filepath.Join(own, "commit-msg")) {
		t.Errorf("must say which files exist (add) and which do not (create): %s", note)
	}
	if len(rep.Written) != 0 {
		t.Error("wrote into the repository's own hooks folder")
	}
}

func TestGlobalChainsRepoAndPreviousHooks(t *testing.T) {
	isolate(t)
	repo := newRepo(t)
	bin, log := fakeValor(t)
	marks := filepath.ToSlash(filepath.Join(t.TempDir(), "marks.log"))
	// The previous global hooks folder, and the repository's own hooks.
	prev := filepath.ToSlash(filepath.Join(t.TempDir(), "prev-hooks"))
	script(t, filepath.Join(prev, "pre-commit"), `echo prev-pre-commit >> '`+marks+`'`)
	must(t, repo, "config", "--global", "core.hooksPath", prev)
	script(t, filepath.Join(repo, ".git", "hooks", "commit-msg"), `echo repo-commit-msg >> '`+marks+`'`)
	script(t, filepath.Join(repo, ".git", "hooks", "pre-push"), `cat > /dev/null; echo repo-pre-push >> '`+marks+`'`)

	dir := filepath.Join(t.TempDir(), "valor-hooks")
	rep, err := Global(Options{Binary: bin, GlobalDir: dir})
	if err != nil {
		t.Fatal(err)
	}
	if m, err := MissingHooks(repo); err != nil || len(m) != 0 {
		t.Errorf("served by the global folder, yet missing %v %v", m, err)
	}
	if rep.Previous != prev || len(rep.Written) != len(ClientHooks) {
		t.Fatalf("report %+v", rep)
	}
	if got := must(t, repo, "config", "--global", "core.hooksPath"); got != filepath.ToSlash(dir) {
		t.Fatalf("core.hooksPath = %q", got)
	}
	if err := commit(t, repo, "x"); err != nil {
		t.Fatalf("commit: %v", err)
	}
	m := read(marks)
	if !strings.Contains(m, "prev-pre-commit") || !strings.Contains(m, "repo-commit-msg") {
		t.Errorf("chained hooks did not run: %q", m)
	}
	if !strings.Contains(read(log), "prepare-commit-msg") {
		t.Error("valor not called")
	}
	// A failing repository hook still blocks.
	script(t, filepath.Join(repo, ".git", "hooks", "commit-msg"), "exit 1")
	if err := commit(t, repo, "y"); err == nil {
		t.Error("a failing repository hook must block, as without Valor")
	}
	// Installing again keeps the previous folder (not Valor's own).
	rep, err = Global(Options{Binary: bin, GlobalDir: dir})
	if err != nil || rep.Previous != prev {
		t.Fatalf("again: %+v %v", rep, err)
	}
	// A repository with Valor's local hook too: Valor runs once.
	os.Remove(filepath.Join(repo, ".git", "hooks", "commit-msg"))
	os.WriteFile(filepath.Join(repo, ".git", "hooks", "prepare-commit-msg"), []byte(localScript("prepare-commit-msg", filepath.ToSlash(bin))), 0o755)
	before := strings.Count(read(log), "prepare-commit-msg")
	if err := commit(t, repo, "z"); err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(read(log), "prepare-commit-msg") - before; n != 1 {
		t.Errorf("valor ran %d times", n)
	}
	// Uninstall puts the previous folder back.
	if _, err := UninstallGlobal(Options{GlobalDir: dir}); err != nil {
		t.Fatal(err)
	}
	if got := must(t, repo, "config", "--global", "core.hooksPath"); got != prev {
		t.Errorf("after uninstall: %q", got)
	}
	if IsValorHook(filepath.Join(dir, "prepare-commit-msg")) {
		t.Error("wrappers left behind")
	}
}

func TestGlobalWithoutPreviousUnsets(t *testing.T) {
	isolate(t)
	bin, _ := fakeValor(t)
	dir := filepath.Join(t.TempDir(), "valor-hooks")
	if _, err := Global(Options{Binary: bin, GlobalDir: dir}); err != nil {
		t.Fatal(err)
	}
	repo := newRepo(t)
	if err := commit(t, repo, "x"); err != nil {
		t.Fatal(err)
	}
	if _, err := UninstallGlobal(Options{GlobalDir: dir}); err != nil {
		t.Fatal(err)
	}
	if out, err := run(t, repo, "config", "--global", "core.hooksPath"); err == nil {
		t.Errorf("core.hooksPath still set: %q", out)
	}
	// Local install under Valor's own global folder: nothing to add.
	Global(Options{Binary: bin, GlobalDir: dir})
	rep, err := Local(repo, Options{Binary: bin, GlobalDir: dir})
	if err != nil || len(rep.Written) != 0 || len(rep.Notes) != 1 {
		t.Errorf("local under valor global: %+v %v", rep, err)
	}
}

func TestBinaryPathChecked(t *testing.T) {
	if _, err := (Options{Binary: "/x/it's/valor"}).binary(); err == nil {
		t.Error("a quote in the path must be refused")
	}
	// On Windows the path is written with forward slashes for sh; elsewhere a backslash is
	// an ordinary character and stays.
	want := `C:\Tools\valor.exe`
	if filepath.Separator == '\\' {
		want = "C:/Tools/valor.exe"
	}
	if b, err := (Options{Binary: `C:\Tools\valor.exe`}).binary(); err != nil || b != want {
		t.Errorf("got %q %v", b, err)
	}
}

func TestParseOptIn(t *testing.T) {
	for _, c := range []struct {
		name string
		src  string
		want Config
	}{
		{"template", OptInTemplate, Config{Present: true, Enabled: true}},
		{"empty file opts in", "", Config{Present: true, Enabled: true}},
		{"disabled", "enabled: false\n", Config{Present: true, Enabled: false}},
		{"ticket options", "enabled: yes\nticket:\n  pattern: '\\b[A-Z]+-D?\\d+\\b'  # ours\n  hash_numbers: true\n",
			Config{Present: true, Enabled: true, TicketPattern: `\b[A-Z]+-D?\d+\b`, HashNumbers: true}},
		{"double quoted", "ticket:\n  pattern: \"#\\\\d+\"\n", Config{Present: true, Enabled: true, TicketPattern: `#\d+`}},
		{"unknown keys said", "colour: red\nticket:\n  size: 3\n", Config{Present: true, Enabled: true, Unknown: []string{"colour", "ticket.size"}}},
	} {
		got := ParseOptIn(c.src)
		if got.Present != c.want.Present || got.Enabled != c.want.Enabled || got.TicketPattern != c.want.TicketPattern || got.HashNumbers != c.want.HashNumbers || strings.Join(got.Unknown, ",") != strings.Join(c.want.Unknown, ",") {
			t.Errorf("%s: got %+v, want %+v", c.name, got, c.want)
		}
	}
}

// Opted in = .github/valor.yml is in HEAD's tree: untracked, staged and an unborn HEAD are
// not; the commit that adds it is not either (HEAD does not have it yet while it is made).
func TestOptInMustBeCommitted(t *testing.T) {
	isolate(t)
	repo := newRepo(t)
	c, err := ReadOptIn(repo)
	if err != nil || c.Present || c.OptedIn() {
		t.Fatalf("no file: %+v %v", c, err)
	}
	p, wrote, err := WriteOptIn(repo)
	if err != nil || !wrote {
		t.Fatal(err)
	}
	if _, again, _ := WriteOptIn(repo); again {
		t.Error("overwrote an existing opt-in file")
	}
	c, _ = ReadOptIn(repo)
	if !c.Present || c.Committed || c.OptedIn() {
		t.Errorf("untracked file must not opt in: %+v", c)
	}
	must(t, repo, "add", p)
	c, _ = ReadOptIn(repo)
	if c.Committed || c.OptedIn() {
		t.Errorf("staged on an unborn HEAD must not opt in: %+v", c)
	}
	must(t, repo, "commit", "-q", "-m", "opt in")
	c, _ = ReadOptIn(repo)
	if !c.Committed || !c.OptedIn() {
		t.Errorf("committed file opts in: %+v", c)
	}
	// The committed copy decides: a staged "enabled: false" opts out only once committed.
	os.WriteFile(p, []byte("enabled: false\n"), 0o644)
	must(t, repo, "add", p)
	if c, _ = ReadOptIn(repo); !c.OptedIn() {
		t.Errorf("a staged opt-out is not committed yet: %+v", c)
	}
	must(t, repo, "commit", "-q", "-m", "opt out")
	if c, _ = ReadOptIn(repo); c.OptedIn() {
		t.Errorf("committed opt-out: %+v", c)
	}
}

func TestParseOptInPatterns(t *testing.T) {
	block := "enabled: true\nticket:\n  patterns:\n    - 'PROJ-B[0-9]+'\n    - \"REQ-[0-9]{6,}\" \n  hash_numbers: yes\n"
	c := ParseOptIn(block)
	if strings.Join(c.TicketPatterns, "|") != "PROJ-B[0-9]+|REQ-[0-9]{6,}" || !c.HashNumbers || len(c.Unknown) != 0 {
		t.Errorf("block list: %+v", c)
	}
	c = ParseOptIn("ticket:\n  patterns: ['PROJ-B[0-9]+', \"X-[0-9]+\"]\n")
	if strings.Join(c.TicketPatterns, "|") != "PROJ-B[0-9]+|X-[0-9]+" {
		t.Errorf("flow list: %+v", c)
	}
	c = ParseOptIn(OptInTemplate)
	if len(c.TicketPatterns) != 0 || len(c.Unknown) != 0 || !c.Enabled {
		t.Errorf("template: %+v", c)
	}
	if !strings.Contains(OptInTemplate, "PER AUTHOR") || !strings.Contains(AuthorWarning, "per author") {
		t.Error("the opt-in file and init must say plainly that git log shows spend per author")
	}
}

// The examples written into every user's repository are generic: no team's own key
// style, and the example pattern really finds the example key.
func TestOptInTemplateExamplesAreGeneric(t *testing.T) {
	for _, bad := range []string{"AC-D", "MON-", "Monday"} {
		if strings.Contains(OptInTemplate, bad) {
			t.Errorf("the opt-in template names %q, which is one team's own", bad)
		}
	}
	if !strings.Contains(OptInTemplate, "PROJ-B[0-9]+ for keys like PROJ-B28") {
		t.Error("the opt-in template should give PROJ-B[0-9]+ and PROJ-B28 as its example")
	}
	f, err := ticket.New(ticket.Options{Extra: []string{"PROJ-B[0-9]+"}})
	if err != nil || f.Key("fix PROJ-B28") != "PROJ-B28" {
		t.Errorf("the example pattern does not find the example key: %v %q", err, f.Key("fix PROJ-B28"))
	}
	b, err := os.ReadFile(filepath.Join("..", "..", ".github", "valor.yml"))
	if err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"AC-D", "MON-", "Monday"} {
		if strings.Contains(string(b), bad) {
			t.Errorf(".github/valor.yml names %q", bad)
		}
	}
}

func TestPostRewriteStdinReachesBoth(t *testing.T) {
	isolate(t)
	repo := newRepo(t)
	d := t.TempDir()
	vlog := filepath.ToSlash(filepath.Join(d, "valor-stdin.log"))
	bin := filepath.Join(d, "fakevalor")
	script(t, bin, `[ "$2" = post-rewrite ] && cat >> '`+vlog+`'`+"\nexit 0")
	clog := filepath.ToSlash(filepath.Join(d, "chained-stdin.log"))
	script(t, filepath.Join(repo, ".git", "hooks", "post-rewrite"), `cat >> '`+clog+`'`)
	if _, err := Local(repo, Options{Binary: bin}); err != nil {
		t.Fatal(err)
	}
	if err := commit(t, repo, "first"); err != nil {
		t.Fatal(err)
	}
	old := must(t, repo, "rev-parse", "HEAD")
	must(t, repo, "commit", "-q", "--amend", "-m", "first, amended")
	nw := must(t, repo, "rev-parse", "HEAD")
	want := old + " " + nw
	if !strings.Contains(read(clog), want) || !strings.Contains(read(vlog), want) {
		t.Errorf("stdin: chained %q, valor %q, want %q in both", read(clog), read(vlog), want)
	}
}

// git keeps core.hooksPath as it was written; the folder Valor was asked to use may name the
// same folder through a link (macOS /var is /private/var). It is the same folder.
func TestLocalGlobalHooksPathThroughALink(t *testing.T) {
	isolate(t)
	repo := newRepo(t)
	realDir, linkDir := linkedDir(t)
	must(t, repo, "config", "--global", "core.hooksPath", filepath.ToSlash(filepath.Join(realDir, "valor-hooks")))
	rep, err := Local(repo, Options{Binary: "/x/valor", GlobalDir: filepath.Join(linkDir, "valor-hooks")})
	if err != nil {
		t.Fatalf("err = %v, notes %v", err, rep.Notes)
	}
	if note := strings.Join(rep.Notes, "\n"); !strings.Contains(note, "already serve") {
		t.Errorf("notes = %v", rep.Notes)
	}
}

// Installing --global again, the folder git has is Valor's own through a link: not a
// "previous" hooks path to chain (it would chain to itself).
func TestGlobalAgainThroughALink(t *testing.T) {
	isolate(t)
	realDir, linkDir := linkedDir(t)
	bin, _ := fakeValor(t)
	must(t, realDir, "config", "--global", "core.hooksPath", filepath.ToSlash(filepath.Join(realDir, "valor-hooks")))
	rep, err := Global(Options{Binary: bin, GlobalDir: filepath.Join(linkDir, "valor-hooks")})
	if err != nil {
		t.Fatal(err)
	}
	if rep.Previous != "" {
		t.Errorf("Previous = %q: Valor's own folder, named through a link, was taken for another one", rep.Previous)
	}
}
