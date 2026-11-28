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
func GitAmend(cmdlines []string) (amend, found bool) { return gitAmend(cmdlines, nil) }

// GitAmendMessage is GitAmend for a commit whose message is known (the file git hands
// prepare-commit-msg). On a command line without NULs (macOS reads it from `ps`, which joins
// argv with spaces and drops the quotes), a -m value is the words of one paragraph of that
// message, so `git commit -m docs: mention --amend` is not an amend. A value that is not a
// paragraph of the message is one word, as in GitAmend.
func GitAmendMessage(cmdlines []string, message string) (amend, found bool) {
	return gitAmend(cmdlines, paragraphs(message))
}

// paragraphs are the words of each paragraph of a commit message (git joins -m values with a
// blank line); comment lines are not part of it.
func paragraphs(message string) [][]string {
	var out [][]string
	var cur []string
	for _, line := range strings.Split(message, "\n") {
		if strings.HasPrefix(line, "#") {
			continue
		}
		w := strings.Fields(line)
		if len(w) == 0 {
			if len(cur) > 0 {
				out = append(out, cur)
				cur = nil
			}
			continue
		}
		cur = append(cur, w...)
	}
	if len(cur) > 0 {
		out = append(out, cur)
	}
	return out
}

// messageWords answers whether the words from f[i] on start with the next paragraph not yet
// used, and how many of f's words that paragraph covers. glued is the part of the value glued
// to the option (-mtext, --message=text), or "" when the value starts at f[i].
func messageWords(f []string, i int, glued string, paras [][]string, next *int) (int, bool) {
	if *next >= len(paras) {
		return 0, false
	}
	p := paras[*next]
	words := f[i:]
	if glued != "" {
		words = append([]string{glued}, f[i:]...)
	}
	if len(words) < len(p) {
		return 0, false
	}
	for k, w := range p {
		if words[k] != w {
			return 0, false
		}
	}
	*next++
	if glued != "" {
		return len(p) - 1, true
	}
	return len(p), true
}

// gluedMessage is the value glued to -m or --message (-mtext, --message=text).
func gluedMessage(a string) (string, bool) {
	if v, ok := strings.CutPrefix(a, "--message="); ok && v != "" {
		return v, true
	}
	if strings.HasPrefix(a, "-m") && len(a) > 2 && !strings.HasPrefix(a, "--") {
		return a[2:], true
	}
	return "", false
}

func gitAmend(cmdlines []string, paras [][]string) (amend, found bool) {
	for _, c := range cmdlines {
		var f []string
		joined := false
		if strings.Contains(c, "\x00") {
			f = strings.Split(strings.TrimRight(c, "\x00"), "\x00")
		} else {
			f = fields(c)
			joined = true
		}
		if len(f) == 0 || !isGit(f[0]) {
			continue
		}
		commit, skip, drop, next := false, false, 0, 0
		for i := 1; i < len(f); i++ {
			a := f[i]
			if drop > 0 {
				drop--
				continue
			}
			if skip {
				skip = false
				continue
			}
			if commit && joined && len(paras) > 0 {
				if a == "-m" || a == "--message" {
					if n, ok := messageWords(f, i+1, "", paras, &next); ok {
						drop = n
						continue
					}
				} else if v, ok := gluedMessage(a); ok {
					if n, ok := messageWords(f, i+1, v, paras, &next); ok {
						drop = n
						continue
					}
				}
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
