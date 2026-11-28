// SPDX-License-Identifier: Apache-2.0

package verdict

import (
	"regexp"
	"strings"
)

// ReadOnly says whether a Bash command plainly cannot change a file: the claims ask (recorder/worktools.go) does not
// count it as work. Like ChangesFolder it is an allowlist, never a list of tricks, and anything it cannot read is
// not read-only:
//   - the command is in the plainly safe grammar (see ChangesFolder): no expansion, glob, subshell, heredoc;
//   - every redirection with a file goes to /dev/null (`2>/dev/null`), or is a copy of a descriptor (`2>&1`);
//   - every simple command is `cd <dir>`, a builtin that prints (echo, printf, pwd, true, false, type, which), or a
//     program of readOnlyPrograms, with none of the options that make that program write or run another one;
//     git only with a subcommand that reads, and with no signature field in a format, modifiers included (%+GS,
//     %(*signature)): git runs gpg for those.
//     Network tools are not on the list (they reach another machine, and only internal/post and internal/plane may
//     name them: internal/egress), so they count. No go command is on it: even `go version` and `go env` download
//     and run a newer toolchain when go.mod asks for one (GOTOOLCHAIN=auto; the fourth check of #22).
//
// A false "may write" costs one claims ask the turn did not need; a false "read-only" would skip one, so every doubt
// is "may write".
func ReadOnly(command string) bool {
	if strings.TrimSpace(command) == "" {
		return false
	}
	segs, ok := plainSegments(command)
	if !ok {
		return false
	}
	for _, seg := range segs {
		var words []string
		for i, w := range seg {
			switch {
			case w.redir:
				if i+1 < len(seg) && seg[i+1].target && seg[i+1].text != "/dev/null" {
					return false
				}
			case w.target:
			default:
				words = append(words, w.text)
			}
		}
		if len(words) == 0 || !readOnlyCommand(words) {
			return false
		}
	}
	return true
}

// The options are an ALLOWLIST, never a list of the ones that write (the check of #22 got through a list of writing
// options with options nobody listed, `sort --compress-program`, `go list -mod=mod`, and with abbreviations git, sort
// and Go accept, `git grep --open=rm`, `sort --out=x`, `go env --w`). An option is read-only only when it is one of a
// program's known reading options, exactly, or with its value after `=`, or a short option with its value glued on
// (`-k2,2`, `-n5`); any other option counts as work.
//
// `--` does NOT end the check (the second check of #22): it may be the VALUE of a reading option (`rg -e --`,
// `find . -name --`, `go list -f --`), and the program then reads every later word as an option (`-o -delete`,
// `--pre=./x.sh`). So every word that looks like an option is checked, wherever it is; a real `--` before a path
// that starts with `-` costs one extra ask. And a glued value is only allowed where the program cannot read the word
// as bundled flags: a prefix ending in `#` takes digits only (`git grep -nOrm` is -n -O rm: -n takes no value there),
// and tree has none (tree takes -L's value from the next word and reads `-Lo` as -L -o).

// optSet is a program's reading options: exact names, short options that take a glued value (a `#` suffix: digits
// only), and whether a bare number (`-5`) is a count.
type optSet struct {
	exact   map[string]bool
	glued   []string
	numbers bool
}

func opts(glued []string, numbers bool, names ...string) optSet {
	m := map[string]bool{}
	for _, n := range names {
		m[n] = true
	}
	return optSet{exact: m, glued: glued, numbers: numbers}
}

func (s optSet) allows(args []string) bool {
	for _, a := range args {
		if a == "-" || a == "--" || !strings.HasPrefix(a, "-") {
			continue
		}
		if s.exact[a] {
			continue
		}
		if j := strings.IndexByte(a, '='); j > 0 && s.exact[a[:j]] {
			continue
		}
		if s.numbers && isCount(a[1:]) {
			continue
		}
		glued := false
		for _, g := range s.glued {
			if p, digits := strings.CutSuffix(g, "#"); digits {
				glued = glued || strings.HasPrefix(a, p) && isCount(a[len(p):])
			} else {
				glued = glued || strings.HasPrefix(a, g) && len(a) > len(g)
			}
		}
		if !glued {
			return false
		}
	}
	return true
}

func isCount(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// anyOption: programs none of whose options writes a file, runs another program or changes the machine.
var anyOption = map[string]bool{
	"ls": true, "cat": true, "head": true, "tail": true, "wc": true, "grep": true, "egrep": true, "fgrep": true,
	"stat": true, "du": true, "df": true, "diff": true, "cmp": true, "comm": true, "cut": true, "tr": true,
	"nl": true, "basename": true, "dirname": true, "realpath": true, "readlink": true, "md5sum": true,
	"sha1sum": true, "sha256sum": true, "sha512sum": true, "shasum": true, "cksum": true, "od": true,
	"hexdump": true, "strings": true, "column": true, "printenv": true, "whoami": true, "id": true,
	"uname": true, "ps": true, "pgrep": true, "jq": true,
}

// readOnlyPrograms: programs with options that write or run something, each with its reading options only.
var readOnlyPrograms = map[string]optSet{
	// not -z/--search-zip (runs decompressors), --pre, --hostname-bin, --hyperlink-format
	"rg": opts([]string{"-e", "-g", "-t", "-T", "-A", "-B", "-C", "-m", "-d", "-M"}, false,
		"-n", "-N", "-i", "-S", "-s", "-w", "-x", "-l", "-L", "-c", "-F", "-e", "-g", "-t", "-T", "-u", "-uu",
		"-uuu", "-A", "-B", "-C", "-m", "-d", "-M", "-o", "-v", "-U", "-H", "-I", "-0", "-r", "--glob", "--iglob",
		"--type", "--type-not", "--type-list", "--hidden", "--no-ignore", "--no-ignore-vcs", "--files",
		"--files-with-matches", "--files-without-match", "--count", "--count-matches", "--line-number",
		"--no-line-number", "--ignore-case", "--smart-case", "--case-sensitive", "--word-regexp", "--line-regexp",
		"--fixed-strings", "--regexp", "--max-count", "--max-depth", "--max-columns", "--only-matching",
		"--invert-match", "--multiline", "--json", "--color", "--colors", "--no-heading", "--heading",
		"--with-filename", "--no-filename", "--vimgrep", "--follow", "--sort", "--sortr", "--trim", "--replace",
		"--context", "--after-context", "--before-context", "--null", "--stats", "--column", "--byte-offset"),
	// not -C/-m (compiles a magic file), -z/-Z (decompress)
	"file": opts(nil, false, "-b", "--brief", "-i", "--mime", "--mime-type", "--mime-encoding", "-L",
		"--dereference", "-h", "--no-dereference", "-k", "--keep-going", "-s", "--special-files", "-N",
		"--no-pad", "-0", "--print0", "-E", "-r", "--raw"),
	// not -o (output file), -R/-H (writes HTML files); no glued values (tree reads `-Lo` as -L -o)
	"tree": opts(nil, false, "-a", "-d", "-f", "-L", "-I", "-P", "-C", "-n", "-s", "-h",
		"-D", "-F", "-i", "-l", "-x", "-J", "-X", "-p", "-u", "-g", "-t", "-r", "-v", "-U", "-Q", "-N", "-q",
		"--dirsfirst", "--du", "--noreport", "--gitignore", "--charset", "--prune", "--filelimit", "--matchdirs",
		"--ignore-case", "--sort", "--si"),
	// not -o/--output, -T (temporary files), --compress-program, -S, --batch-size, --files0-from? (reads: kept out)
	"sort": opts([]string{"-k", "-t"}, false, "-n", "-r", "-u", "-k", "-t", "-f", "-h", "-V", "-M", "-b", "-d",
		"-i", "-g", "-s", "-c", "-C", "-z", "-R", "--numeric-sort", "--reverse", "--unique", "--key",
		"--field-separator", "--ignore-case", "--human-numeric-sort", "--version-sort", "--month-sort",
		"--ignore-leading-blanks", "--dictionary-order", "--general-numeric-sort", "--stable", "--check",
		"--zero-terminated", "--random-sort"),
	// not -delete, -exec, -execdir, -ok, -okdir, -fprint, -fprint0, -fprintf, -fls
	"find": opts(nil, false, "-name", "-iname", "-path", "-ipath", "-wholename", "-iwholename", "-lname",
		"-ilname", "-type", "-xtype", "-maxdepth", "-mindepth", "-newer", "-size", "-mtime", "-mmin", "-atime",
		"-amin", "-ctime", "-cmin", "-empty", "-perm", "-regex", "-iregex", "-regextype", "-user", "-group",
		"-nouser", "-nogroup", "-print", "-print0", "-printf", "-ls", "-not", "-o", "-a", "-and", "-or", "-L",
		"-H", "-P", "-follow", "-prune", "-readable", "-writable", "-executable", "-links", "-inum", "-samefile",
		"-xdev", "-mount", "-depth", "-noleaf", "-true", "-false", "-quit"),
}

// readOnlyBuiltins print and change nothing; cd changes only the shell's folder.
var readOnlyBuiltins = map[string]bool{"echo": true, "pwd": true, "true": true, "false": true, "type": true,
	"which": true, "cd": true}

// gitReads are git subcommands that only read; every one takes only the options in gitReadOpts (none of which writes
// or runs anything in any of them: not --output, -O/--open-files-in-pager, --ext-diff, --textconv, -o).
var gitReads = map[string]bool{
	"log": true, "show": true, "status": true, "diff": true, "blame": true, "rev-parse": true, "ls-files": true,
	"ls-tree": true, "cat-file": true, "describe": true, "shortlog": true, "merge-base": true, "name-rev": true,
	"for-each-ref": true, "rev-list": true, "count-objects": true, "grep": true, "whatchanged": true,
	"version": true,
}

// The counts glue digits only (`-n5`, `-U3`): in git grep -n takes no value, so `-nOrm` is -n -O rm.
var gitReadOpts = opts([]string{"-n#", "-U#", "-A#", "-B#", "-C#", "-e"}, true,
	"--oneline", "--stat", "--shortstat", "--numstat", "--name-only", "--name-status", "--format", "--pretty",
	"--graph", "--decorate", "--no-decorate", "--all", "-p", "--patch", "-n", "--max-count", "--since",
	"--until", "--after", "--before", "--author", "--committer", "--grep", "--follow", "--reverse",
	"--no-merges", "--merges", "--first-parent", "--abbrev-commit", "--date", "--color", "--no-color", "-s",
	"-sb", "--short", "--summary", "-U", "--unified", "--cached", "--staged", "--word-diff", "-w",
	"--ignore-all-space", "--relative", "-i", "--ignore-case", "-E", "--extended-regexp", "-F",
	"--fixed-strings", "-l", "--files-with-matches", "-c", "--count", "-h", "-H", "-r", "-t", "-z", "--long",
	"--tags", "--always", "--abbrev", "-e", "-L", "--show-toplevel", "--git-dir", "--abbrev-ref", "--verify",
	"--is-inside-work-tree", "--show-prefix", "--porcelain", "-b", "--branch", "-u", "--untracked-files",
	"--ignored", "-A", "-B", "-C", "--no-ext-diff", "--no-textconv", "--exit-code", "--quiet", "-q",
	"--line-number", "--heading", "--break", "--full-name", "--name-rev", "--left-right", "--cherry-pick",
	"--no-pager")

// gpgField matches the parts of a git format that make git verify a signature, which runs gpg: %G? %GS %GK %GG …,
// also with the modifiers git reads between % and a field (%+GS, %-G?, % GK), and %(signature…) or %(*signature…)
// in for-each-ref. It is wide on purpose (any run of modifiers, any non-letters after "%("): a false match costs one
// extra ask, a missed one a missed claims ask (the fourth and fifth checks of #22).
var gpgField = regexp.MustCompile(`%[-+ ]*G|%\(\W*signature`)

func gpgFields(a string) bool {
	return gpgField.MatchString(a)
}

func readOnlyCommand(w []string) bool {
	name, args := w[0], w[1:]
	switch {
	case name == "printf":
		return !anyOpt(args, func(a string) bool { return strings.Contains(a, "v") })
	case readOnlyBuiltins[name]:
		return name != "cd" || len(args) <= 1
	case name == "git":
		return gitReadOnly(args)
	case name == "date":
		// a reading option, or a +FORMAT; anything else may set the clock (`date 010100002020`, `--se=…`)
		for _, a := range args {
			if !strings.HasPrefix(a, "+") && !opts(nil, false, "-u", "--utc", "--universal", "-R", "--rfc-email",
				"-I", "--iso-8601", "-Iseconds", "-Iminutes", "-Ihours", "-Idate", "-Ins").allows([]string{a}) {
				return false
			}
			if !strings.HasPrefix(a, "-") && !strings.HasPrefix(a, "+") {
				return false
			}
		}
		return true
	case name == "hostname":
		// a name sets the host's name; only the reading options, and nothing else
		for _, a := range args {
			if !strings.HasPrefix(a, "-") || !opts(nil, false, "-f", "--fqdn", "-s", "--short", "-d", "--domain",
				"-i", "--ip-address", "-I", "--all-ip-addresses", "-A", "--all-fqdns", "-a", "--alias").allows([]string{a}) {
				return false
			}
		}
		return true
	case anyOption[name]:
		return true
	}
	s, ok := readOnlyPrograms[name]
	return ok && s.allows(args)
}

// gitReadOnly: git [-C dir] [--no-pager] <a reading subcommand>, or a listing form of branch, tag, remote, stash,
// worktree, config.
func gitReadOnly(args []string) bool {
	for len(args) > 0 {
		switch {
		case args[0] == "-C" && len(args) > 1:
			args = args[2:]
			continue
		case args[0] == "--no-pager" || args[0] == "-P":
			args = args[1:]
			continue
		}
		break
	}
	if len(args) == 0 {
		return false
	}
	sub, rest := args[0], args[1:]
	for _, a := range rest {
		if gpgFields(a) {
			return false // git runs gpg to fill a signature field (the fourth check of #22)
		}
	}
	if gitReads[sub] {
		return gitReadOpts.allows(rest)
	}
	onlyOpts := func(allowed ...string) bool {
		for _, a := range rest {
			ok := false
			for _, o := range allowed {
				ok = ok || a == o
			}
			if !ok {
				return false
			}
		}
		return true
	}
	switch sub {
	case "branch":
		return onlyOpts("-a", "-r", "-v", "-vv", "--list", "--show-current", "--all", "--remotes", "--no-color")
	case "tag":
		return onlyOpts("-l", "--list")
	case "remote":
		return onlyOpts("-v", "--verbose")
	case "stash", "worktree":
		return len(rest) == 1 && rest[0] == "list"
	case "config":
		return len(rest) > 0 && (rest[0] == "--get" || rest[0] == "--list" || rest[0] == "-l" || rest[0] == "--get-all")
	}
	return false
}

func anyOpt(args []string, f func(string) bool) bool {
	for _, a := range args {
		if strings.HasPrefix(a, "-") && f(a) {
			return true
		}
	}
	return false
}
