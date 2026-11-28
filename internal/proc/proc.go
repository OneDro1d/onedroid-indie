// Package proc reads the command lines of the processes above this one, so a hook can tell
// `git commit --amend -m ...` from a plain `git commit -m ...`: git hands prepare-commit-msg
// the same arguments for both (source "message", no commit), and the common way to tell
// them apart is the git process's own command line.
package proc

import "strings"

// Ancestors are the command lines of up to n processes above this one, nearest first. An
// empty slice means they could not be read on this system.
func Ancestors(n int) []string { return ancestors(n) }

// GitAmend answers whether a git process above this one runs `commit --amend`, and whether
// a git commit process was found at all (when not, the caller cannot tell).
//
// A command line holding NULs is argv as Linux keeps it (/proc/<pid>/cmdline) and is split on
// them, so a message is one argument however many words it has: `git commit -m "docs: mention
// --amend"` is not an amend. Without NULs (Windows, the `ps` fallback) it is split on
// spaces outside double quotes. Either way the value of an option that takes one (-m, -F, -c,
// -C and their long forms) is skipped, and nothing after `--` is an option.
func GitAmend(cmdlines []string) (amend, found bool) {
	for _, c := range cmdlines {
		var f []string
		if strings.Contains(c, "\x00") {
			f = strings.Split(strings.TrimRight(c, "\x00"), "\x00")
		} else {
			f = fields(c)
		}
		if len(f) == 0 || !isGit(f[0]) {
			continue
		}
		commit, skip := false, false
		for _, a := range f[1:] {
			if skip {
				skip = false
				continue
			}
			if !commit {
				// git's own options before the subcommand: -c <name=value>, -C <path>, ...
				if gitValueOpts[a] {
					skip = true
					continue
				}
				if a == "commit" {
					commit = true
				}
				if !strings.HasPrefix(a, "-") && a != "commit" {
					break // another subcommand
				}
				continue
			}
			if a == "--" {
				break
			}
			if commitValueOpts[a] {
				skip = true
				continue
			}
			if a == "--amend" || strings.HasPrefix(a, "--amend=") {
				return true, true
			}
		}
		if commit {
			found = true
		}
	}
	return false, found
}

func isGit(a string) bool {
	base := strings.ToLower(a)
	if j := strings.LastIndexAny(base, `/\`); j >= 0 {
		base = base[j+1:]
	}
	base = strings.Trim(base, `"`)
	return base == "git" || base == "git.exe"
}

// gitValueOpts are git's options that take the next argument as their value.
var gitValueOpts = map[string]bool{"-c": true, "-C": true, "--git-dir": true, "--work-tree": true, "--namespace": true, "--exec-path": true, "--config-env": true}

// commitValueOpts are `git commit` options whose value is the next argument (a message, a
// file, a commit): it may be any text, "--amend" included.
var commitValueOpts = map[string]bool{
	"-m": true, "--message": true, "-F": true, "--file": true, "-c": true, "--reedit-message": true,
	"-C": true, "--reuse-message": true, "-t": true, "--template": true, "--author": true,
	"--date": true, "--cleanup": true, "--trailer": true, "--fixup": true, "--squash": true,
	"--pathspec-from-file": true,
}

// fields splits a command line on spaces outside double quotes, dropping the quotes
// (Windows quotes a program path with spaces).
func fields(s string) []string {
	var out []string
	var cur strings.Builder
	in, any := false, false
	for _, r := range s {
		switch {
		case r == '"':
			in = !in
			any = true
		case (r == ' ' || r == '\t') && !in:
			if cur.Len() > 0 || any {
				out = append(out, cur.String())
			}
			cur.Reset()
			any = false
		default:
			cur.WriteRune(r)
		}
	}
	if cur.Len() > 0 || any {
		out = append(out, cur.String())
	}
	return out
}
