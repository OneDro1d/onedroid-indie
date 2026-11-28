// Package install puts Valor's git hook in place without ever breaking a commit.
//
// Rules:
//   - Valor's own part of a hook always ends with status 0, even when the valor binary is
//     missing or fails: a commit is never blocked by Valor.
//   - A hook that was there before is kept and run first, unchanged; its exit status is
//     its own (a failing pre-existing hook still blocks, as it did before Valor).
//   - husky and lefthook own their hooks: Valor does not write into them and prints the
//     line to add instead.
//   - --global sets core.hooksPath to Valor's folder, whose wrappers chain to each
//     repository's own .git/hooks and to a previous global core.hooksPath, for every
//     client hook git knows (setting core.hooksPath otherwise silences them).
//
// Valor's part runs in prepare-commit-msg (writes the lines), commit-msg (writes them after
// the editor when the message was empty before it), post-commit (moves the mark) and
// post-rewrite (notes lines a rewrite dropped); see internal/hook.
package install

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/OneDro1d/onedroid-indie/internal/gitx"
	"github.com/OneDro1d/onedroid-indie/internal/safefile"
)

// Marker identifies a hook file Valor wrote.
const Marker = "# valor-hook:"

// ValorHooks are the hooks that carry Valor's part.
var ValorHooks = []string{"prepare-commit-msg", "commit-msg", "post-commit", "post-rewrite"}

// ClientHooks are the hooks a global wrapper folder must pass through, so that setting
// core.hooksPath does not silence a repository's own hooks.
var ClientHooks = []string{
	"applypatch-msg", "pre-applypatch", "post-applypatch",
	"pre-commit", "pre-merge-commit", "prepare-commit-msg", "commit-msg", "post-commit",
	"pre-rebase", "post-checkout", "post-merge", "pre-push", "post-rewrite",
	"pre-auto-gc", "push-to-checkout", "reference-transaction", "sendemail-validate",
	"post-index-change",
}

// stdinHooks read standard input; a chain hands each hook its own copy.
var stdinHooks = map[string]bool{"pre-push": true, "post-rewrite": true, "reference-transaction": true}

// ChainedSuffix names a pre-existing hook kept beside Valor's.
const ChainedSuffix = ".valor-chained"

// ErrManaged: another hook manager owns the hooks; Report.Notes says what to add.
var ErrManaged = errors.New("hooks are managed by another tool")

// ErrOwnHooksPath: core.hooksPath points git at a folder Valor does not install into (the
// repository's own, or a global one that is not Valor's); Report.Notes names each file and
// the line for it.
var ErrOwnHooksPath = errors.New("core.hooksPath points at another hooks folder")

// Options steer an install.
type Options struct {
	// Binary is the valor binary the hook calls (its absolute path, so a GUI git client
	// with another PATH finds it); the hook falls back to `valor` on PATH.
	Binary string
	// GlobalDir is the folder for --global hooks (default: <user config>/onedroid-valor/hooks).
	GlobalDir string
}

// Report says what an install did.
type Report struct {
	HooksDir string
	Written  []string
	Chained  []string // pre-existing hooks kept and run first
	Previous string   // --global: the core.hooksPath before Valor's
	Notes    []string
}

func (o Options) binary() (string, error) {
	b := o.Binary
	if b == "" {
		if exe, err := os.Executable(); err == nil {
			b = exe
		}
	}
	b = filepath.ToSlash(b)
	if strings.ContainsAny(b, "'\n") {
		return "", fmt.Errorf("the valor binary's path %q holds a quote or a line break", b)
	}
	return b, nil
}

// DefaultGlobalDir is <user config dir>/onedroid-valor/hooks.
func DefaultGlobalDir() (string, error) {
	d, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(d, "onedroid-valor", "hooks"), nil
}

// IsValorHook says whether a hook file is one Valor wrote.
func IsValorHook(path string) bool {
	b, err := os.ReadFile(path)
	return err == nil && strings.Contains(string(b), Marker)
}

// ---------- detection ----------

// Manager is a hook manager found in a repository.
type Manager string

const (
	ManagerNone     Manager = ""
	ManagerHusky    Manager = "husky"
	ManagerLefthook Manager = "lefthook"
)

// DetectManager looks for husky (core.hooksPath into .husky, or a hook written by it) and
// lefthook (its config file, or a hook written by it).
func DetectManager(top, hooksPath, hooksDir string) Manager {
	hp := filepath.ToSlash(hooksPath)
	if strings.Contains(hp, ".husky") {
		return ManagerHusky
	}
	for _, f := range []string{"lefthook.yml", "lefthook.yaml", ".lefthook.yml", ".lefthook.yaml", "lefthook-local.yml"} {
		if _, err := os.Stat(filepath.Join(top, f)); err == nil {
			return ManagerLefthook
		}
	}
	for _, h := range ValorHooks {
		b, err := os.ReadFile(filepath.Join(hooksDir, h))
		if err != nil {
			continue
		}
		s := string(b)
		switch {
		case strings.Contains(s, "lefthook"):
			return ManagerLefthook
		case strings.Contains(s, "husky"):
			return ManagerHusky
		}
	}
	return ManagerNone
}

// ManagerNote is the lines to add for a hook manager.
func ManagerNote(m Manager) string {
	switch m {
	case ManagerHusky:
		var b strings.Builder
		b.WriteString("husky manages this repository's hooks. Add one line to each of these files in .husky/ (create them if needed):")
		for _, h := range ValorHooks {
			if stdinHooks[h] {
				b.WriteString("\n  " + h + ":  onedroid hook " + h + " \"$@\" || true   (it reads the rewritten commits on standard input)")
			} else {
				b.WriteString("\n  " + h + ":  onedroid hook " + h + " \"$@\" || true")
			}
		}
		return b.String()
	case ManagerLefthook:
		var b strings.Builder
		b.WriteString("lefthook manages this repository's hooks. Add this to lefthook.yml, then run `lefthook install`:")
		for _, h := range ValorHooks {
			args := " {0}"
			if h == "post-commit" {
				args = ""
			}
			b.WriteString("\n  " + h + ":\n    commands:\n      valor:\n        run: onedroid hook " + h + args + " || true")
			if stdinHooks[h] {
				b.WriteString("\n        use_stdin: true")
			}
		}
		return b.String()
	}
	return ""
}

// ---------- the local install ----------

// Local installs Valor's hook in one repository (all its worktrees share it).
func Local(dir string, o Options) (Report, error) {
	var rep Report
	bin, err := o.binary()
	if err != nil {
		return rep, err
	}
	top, err := gitx.Run(dir, "rev-parse", "--show-toplevel")
	if err != nil {
		return rep, fmt.Errorf("%s is not in a git repository", dir)
	}
	common, err := gitx.Run(dir, "rev-parse", "--path-format=absolute", "--git-common-dir")
	if err != nil {
		return rep, err
	}
	hooksDir := filepath.Join(common, "hooks")
	rep.HooksDir = hooksDir
	hooksPath, _ := gitx.Run(dir, "config", "core.hooksPath")
	localPath, _ := gitx.Run(dir, "config", "--local", "core.hooksPath")
	if m := DetectManager(top, localPath, hooksDir); m != ManagerNone {
		rep.Notes = append(rep.Notes, ManagerNote(m))
		return rep, ErrManaged
	}
	if hooksPath != "" {
		if gd, _ := o.globalDir(); gd != "" && gitx.SamePath(hooksPath, gd) {
			rep.Notes = append(rep.Notes, "onedroid's global hooks already serve this repository (core.hooksPath = "+hooksPath+"); nothing to add.")
			return rep, nil
		}
		folder, err := gitx.Run(dir, "rev-parse", "--path-format=absolute", "--git-path", "hooks")
		if err != nil {
			return rep, err
		}
		folder = filepath.FromSlash(folder)
		rep.HooksDir = folder
		var b strings.Builder
		if localPath != "" {
			// The repository's own setting beats a global one, so --global cannot serve it.
			fmt.Fprintf(&b, "This repository sets core.hooksPath = %s, so git runs the hooks in %s, not %s. onedroid does not write into that folder: add one line to each of these files yourself.", localPath, folder, hooksDir)
		} else {
			fmt.Fprintf(&b, "core.hooksPath (global) = %s, which is not onedroid's, so git ignores %s. Run `onedroid init --global` (it chains that folder's hooks), or add one line to each of these files yourself.", hooksPath, hooksDir)
		}
		b.WriteString(OwnFolderLines(folder, bin))
		rep.Notes = append(rep.Notes, b.String())
		return rep, ErrOwnHooksPath
	}
	if err := os.MkdirAll(hooksDir, 0o755); err != nil {
		return rep, err
	}
	for _, h := range ValorHooks {
		p := filepath.Join(hooksDir, h)
		if _, err := os.Stat(p); err == nil && !IsValorHook(p) {
			kept := p + ChainedSuffix
			if _, err := os.Stat(kept); err == nil {
				return rep, fmt.Errorf("%s and %s are both there: move one away by hand", p, kept)
			}
			if err := os.Rename(p, kept); err != nil {
				return rep, err
			}
			rep.Chained = append(rep.Chained, kept)
		}
		if err := writeHook(p, localScript(h, bin)); err != nil {
			return rep, err
		}
		rep.Written = append(rep.Written, p)
	}
	return rep, nil
}

// OwnFolderLines lists, for each of Valor's hooks, the file in folder and the one line it
// needs: "add" when the file is there, "create" (with a #!/bin/sh first line, executable)
// when it is not. The line names the binary by its absolute path, so it runs without valor
// on PATH; its `|| true` keeps Valor from ever blocking a commit.
func OwnFolderLines(folder, bin string) string {
	var b strings.Builder
	for _, h := range ValorHooks {
		p := filepath.Join(folder, h)
		line := "'" + bin + "' hook " + h + ` "$@" || true`
		if have, err := os.ReadFile(p); err == nil && strings.Contains(string(have), line) {
			fmt.Fprintf(&b, "\n  already in %s:\n    %s", p, line)
			continue
		}
		if _, err := os.Stat(p); err == nil {
			fmt.Fprintf(&b, "\n  add this line to %s:\n    %s", p, line)
		} else {
			fmt.Fprintf(&b, "\n  create %s (first line #!/bin/sh, then chmod +x) with:\n    %s", p, line)
		}
		if stdinHooks[h] {
			b.WriteString("\n    (" + h + " hands the rewritten commits on standard input: put this line before anything else in the file that reads it)")
		}
	}
	b.WriteString("\nWith these lines in place and .github/valor.yml committed, the next commit carries the 'Valor:' line.")
	return b.String()
}

// MissingHooks lists the files of the kit's hooks that git will not run for the repository at
// dir: absent, or without a `hook <name>` call (every script the kit writes has one).
// It reads the folder git uses (core.hooksPath or .git/hooks); under husky, the .husky folder;
// under lefthook it answers nothing, since lefthook.yml decides. Without post-commit the mark
// never moves and every commit repeats the spend since the mark.
func MissingHooks(dir string) ([]string, error) {
	top, err := gitx.Run(dir, "rev-parse", "--show-toplevel")
	if err != nil {
		return nil, fmt.Errorf("%s is not in a git repository", dir)
	}
	common, err := gitx.Run(dir, "rev-parse", "--path-format=absolute", "--git-common-dir")
	if err != nil {
		return nil, err
	}
	folder, err := gitx.Run(dir, "rev-parse", "--path-format=absolute", "--git-path", "hooks")
	if err != nil {
		return nil, err
	}
	folder = filepath.FromSlash(folder)
	localPath, _ := gitx.Run(dir, "config", "--local", "core.hooksPath")
	switch DetectManager(top, localPath, filepath.Join(common, "hooks")) {
	case ManagerHusky:
		folder = filepath.Join(top, ".husky")
	case ManagerLefthook:
		return nil, nil
	}
	var missing []string
	for _, h := range ValorHooks {
		p := filepath.Join(folder, h)
		b, err := os.ReadFile(p)
		// The kit's own scripts (local and global) carry the same `hook <name>` call.
		if err != nil || !strings.Contains(string(b), "hook "+h) {
			missing = append(missing, p)
		}
	}
	return missing, nil
}

// UninstallLocal removes Valor's hook and puts a chained hook back.
func UninstallLocal(dir string) (Report, error) {
	var rep Report
	common, err := gitx.Run(dir, "rev-parse", "--path-format=absolute", "--git-common-dir")
	if err != nil {
		return rep, fmt.Errorf("%s is not in a git repository", dir)
	}
	hooksDir := filepath.Join(common, "hooks")
	rep.HooksDir = hooksDir
	for _, h := range ValorHooks {
		p := filepath.Join(hooksDir, h)
		if !IsValorHook(p) {
			continue
		}
		if err := os.Remove(p); err != nil {
			return rep, err
		}
		rep.Written = append(rep.Written, p)
		if _, err := os.Stat(p + ChainedSuffix); err == nil {
			if err := os.Rename(p+ChainedSuffix, p); err != nil {
				return rep, err
			}
			rep.Chained = append(rep.Chained, p)
		}
	}
	return rep, nil
}

// ---------- the global install ----------

func (o Options) globalDir() (string, error) {
	if o.GlobalDir != "" {
		return o.GlobalDir, nil
	}
	return DefaultGlobalDir()
}

// previousFile keeps the core.hooksPath that was set before Valor's global one.
const previousFile = "previous-hooks-path"

// Global sets core.hooksPath (global) to Valor's folder of chaining wrappers.
func Global(o Options) (Report, error) {
	var rep Report
	bin, err := o.binary()
	if err != nil {
		return rep, err
	}
	dir, err := o.globalDir()
	if err != nil {
		return rep, err
	}
	rep.HooksDir = dir
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return rep, err
	}
	prevFile := filepath.Join(dir, previousFile)
	cur, _ := gitx.Run("", "config", "--global", "core.hooksPath")
	prev := ""
	if cur != "" && !gitx.SamePath(cur, dir) {
		prev = cur
		if err := os.WriteFile(prevFile, []byte(prev+"\n"), 0o644); err != nil {
			return rep, err
		}
	} else if b, err := os.ReadFile(prevFile); err == nil {
		prev = strings.TrimSpace(string(b))
	}
	if strings.ContainsAny(prev, "'\n") {
		return rep, fmt.Errorf("the previous core.hooksPath %q holds a quote or a line break", prev)
	}
	rep.Previous = prev
	for _, h := range ClientHooks {
		p := filepath.Join(dir, h)
		if err := writeHook(p, globalScript(h, bin, filepath.ToSlash(prev), filepath.ToSlash(dir))); err != nil {
			return rep, err
		}
		rep.Written = append(rep.Written, p)
	}
	if _, err := gitx.Run("", "config", "--global", "core.hooksPath", filepath.ToSlash(dir)); err != nil {
		return rep, err
	}
	rep.Notes = append(rep.Notes, "A repository with its own core.hooksPath (husky, for one) does not use global hooks: run `onedroid init` there for the lines to add.")
	return rep, nil
}

// UninstallGlobal puts the previous core.hooksPath back (or unsets it) and removes the
// wrappers.
func UninstallGlobal(o Options) (Report, error) {
	var rep Report
	dir, err := o.globalDir()
	if err != nil {
		return rep, err
	}
	rep.HooksDir = dir
	prev := ""
	if b, err := os.ReadFile(filepath.Join(dir, previousFile)); err == nil {
		prev = strings.TrimSpace(string(b))
	}
	cur, _ := gitx.Run("", "config", "--global", "core.hooksPath")
	if cur != "" && gitx.SamePath(cur, dir) {
		if prev != "" {
			_, err = gitx.Run("", "config", "--global", "core.hooksPath", prev)
		} else {
			_, err = gitx.Run("", "config", "--global", "--unset", "core.hooksPath")
		}
		if err != nil {
			return rep, err
		}
	}
	rep.Previous = prev
	for _, h := range ClientHooks {
		p := filepath.Join(dir, h)
		if IsValorHook(p) {
			if err := os.Remove(p); err == nil {
				rep.Written = append(rep.Written, p)
			}
		}
	}
	_ = os.Remove(filepath.Join(dir, previousFile))
	return rep, nil
}

func writeHook(p, body string) error {
	// A random temp file, exactly 0755: a link planted at a fixed "<hook>.valor-tmp" is never followed.
	return safefile.WriteAtomic(p, []byte(body), 0o755)
}

// ---------- the scripts ----------

// valorPart calls Valor and always ends with status 0. A missing binary, a binary that
// fails or hangs on a signal: the hook still exits 0. Valor's stderr reaches the person
// committing: a hook writes there only to warn (an unreadable mark that was reset).
func valorPart(hook, bin string) string {
	run := `"$valor_bin" hook ` + hook + ` "$@" </dev/null >/dev/null || :`
	if stdinHooks[hook] {
		run = `valor_feed | "$valor_bin" hook ` + hook + ` "$@" >/dev/null || :`
	}
	return `valor_bin='` + bin + `'
[ -x "$valor_bin" ] || valor_bin=$(command -v onedroid 2>/dev/null) || valor_bin=$(command -v valor 2>/dev/null) || valor_bin=
if [ -n "$valor_bin" ]; then
  ` + run + `
fi
exit 0
`
}

// stdinBuffer keeps a hook's standard input, so each chained hook and Valor read all of it
// through valor_feed.
//
// It goes in a file from mktemp (private, unpredictable name), never a fixed name under /tmp
// that another user could plant or watch. With no mktemp it is held in a shell variable, read
// with shell built-ins only: the chained hooks (a user's blocking pre-push guard) must still run
// and keep their exit status, so the hook never skips them for want of a temp file.
const stdinBuffer = `valor_in=$(mktemp 2>/dev/null) || valor_in=
valor_stdin=
if [ -n "$valor_in" ]; then
  trap 'rm -f "$valor_in"' EXIT
  cat > "$valor_in"
else
  while IFS= read -r valor_line || [ -n "$valor_line" ]; do
    valor_stdin="$valor_stdin$valor_line
"
  done
fi
valor_feed() {
  if [ -n "$valor_in" ]; then cat "$valor_in"; else printf '%s' "$valor_stdin"; fi
}
`

func localScript(hook, bin string) string {
	chain := `"$hook_dir/` + hook + ChainedSuffix + `" "$@" || exit $?`
	buf := ""
	if stdinHooks[hook] {
		chain = `valor_feed | "$hook_dir/` + hook + ChainedSuffix + `" "$@" || exit $?`
		buf = stdinBuffer
	}
	return `#!/bin/sh
` + Marker + ` v2 local ` + hook + `
# Written by ` + "`onedroid init`" + ` (OneDroid Indie); ` + "`onedroid init --uninstall`" + ` removes it.
# onedroid never blocks a commit: its own part always ends with status 0. A hook that was
# here before runs first, unchanged, and keeps its own exit status.
` + buf + `hook_dir=$(dirname "$0")
if [ -x "$hook_dir/` + hook + ChainedSuffix + `" ]; then
  ` + chain + `
fi
` + valorPart(hook, bin)
}

func globalScript(hook, bin, prev, self string) string {
	var b strings.Builder
	b.WriteString("#!/bin/sh\n")
	b.WriteString(Marker + " v2 global " + hook + "\n")
	b.WriteString("# Written by `onedroid init --global` (OneDroid Indie); `onedroid init --global --uninstall` removes it.\n")
	b.WriteString("# core.hooksPath points here, so this wrapper runs the repository's own hook and the\n")
	b.WriteString("# previous global one, each with its own exit status.")
	if hookHasValor(hook) {
		b.WriteString(" onedroid's part always ends with status 0.")
	}
	b.WriteString("\n")
	stdin := stdinHooks[hook]
	if stdin {
		b.WriteString(stdinBuffer)
	}
	run := func(path string) string {
		if stdin {
			return `valor_feed | "` + path + `" "$@" || exit $?`
		}
		return `"` + path + `" "$@" || exit $?`
	}
	b.WriteString(`self_dir='` + self + `'
repo_hooks=$(git rev-parse --path-format=absolute --git-common-dir 2>/dev/null)/hooks
repo_hook="$repo_hooks/` + hook + `"
valor_done=
if [ -x "$repo_hook" ] && [ "$repo_hooks" != "$self_dir" ]; then
  ` + run("$repo_hook") + `
  grep -q '` + Marker + `' "$repo_hook" 2>/dev/null && valor_done=1
fi
`)
	if prev != "" {
		b.WriteString(`prev_hook='` + prev + `/` + hook + `'
if [ -x "$prev_hook" ]; then
  ` + run("$prev_hook") + `
fi
`)
	}
	if hookHasValor(hook) {
		// The repository's own hook was Valor's local one: Valor has run already.
		b.WriteString("[ -n \"$valor_done\" ] && exit 0\n")
		b.WriteString(valorPart(hook, bin))
	} else {
		b.WriteString("exit 0\n")
	}
	return b.String()
}

func hookHasValor(h string) bool {
	for _, v := range ValorHooks {
		if v == h {
			return true
		}
	}
	return false
}
