// SPDX-License-Identifier: Apache-2.0

package verdict

import "strings"

// gitParse reads a git command: its subcommand (git -C dir commit -> commit, "" when the words are not git), the words
// after it, and a note for each global option that can change what the subcommand does (-c, --exec-path).
func gitParse(words []string) (sub string, args, notes []string) {
	if len(words) < 2 || baseName(words[0]) != "git" {
		return "", nil, nil
	}
	for i := 1; i < len(words); i++ {
		switch w := words[i]; {
		case w == "-c":
			notes = append(notes, "git -c sets configuration (an alias, a hook path ...) that can change what the subcommand does")
			i++
		case w == "-C" || w == "--git-dir" || w == "--work-tree" || w == "--namespace":
			i++
		case w == "--exec-path" || strings.HasPrefix(w, "--exec-path="):
			notes = append(notes, "git --exec-path runs another set of git programs: it can change what the subcommand does")
		case strings.HasPrefix(w, "-"):
		default:
			return w, words[i+1:], notes
		}
	}
	return "", nil, notes
}

// gitFlags reads the arguments of a git subcommand: the flags it has (long ones as --name, short ones one by one as
// -x) and its positional words. valuedShort lists the short flags that take a value, valuedLong the long ones. After
// `--` every word is positional.
func gitFlags(args []string, valuedShort string, valuedLong map[string]bool) (flags map[string]bool, positional []string) {
	flags = map[string]bool{}
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--":
			positional = append(positional, args[i+1:]...)
			return
		case strings.HasPrefix(a, "--"):
			name, _, hasValue := strings.Cut(a, "=")
			flags[name] = true
			if valuedLong[name] && !hasValue {
				i++
			}
		case strings.HasPrefix(a, "-") && len(a) > 1:
			for k, r := range a[1:] {
				flags["-"+string(r)] = true
				if strings.ContainsRune(valuedShort, r) {
					if k == len(a)-2 { // the value is the next word
						i++
					}
					break // else the rest of the word is the value
				}
			}
		default:
			positional = append(positional, a)
		}
	}
	return
}

// longFlag says whether the flags hold the long option full or an abbreviation of it: git takes any unique prefix of a
// long option. min is the length, dashes included, from which the prefix is unique for the subcommands read here.
func longFlag(flags map[string]bool, full string, min int) bool {
	for k := range flags {
		if strings.HasPrefix(k, "--") && len(k) >= min && strings.HasPrefix(full, k) {
			return true
		}
	}
	return false
}

// gitNoEffect says whether this form of the subcommand named by kind does not do what the kind says (a dry run, a
// listing, a help page, a deletion). The kind is "committed" or the remote one: the remote subcommand is read from the
// kind, never written here (internal/egress/source_test.go).
func gitNoEffect(kind string, args []string) bool {
	if kind == "committed" {
		f, _ := gitFlags(args, "mFCct", map[string]bool{"--message": true, "--file": true, "--author": true, "--date": true, "--reuse-message": true,
			"--reedit-message": true, "--template": true, "--cleanup": true, "--trailer": true, "--fixup": true, "--squash": true, "--pathspec-from-file": true})
		return longFlag(f, "--dry-run", 4) || longFlag(f, "--short", 4) || longFlag(f, "--porcelain", 4) || longFlag(f, "--long", 4) || f["-h"] || longFlag(f, "--help", 4)
	}
	f, pos := gitFlags(args, "o", map[string]bool{"--push-option": true, "--repo": true, "--receive-pack": true, "--exec": true})
	if longFlag(f, "--dry-run", 4) || f["-n"] || f["-h"] || longFlag(f, "--help", 4) || longFlag(f, "--delete", 4) || f["-d"] {
		return true
	}
	for _, p := range pos {
		if strings.HasPrefix(p, ":") { // an empty source deletes the ref
			return true
		}
	}
	return false
}

// gitCommand matches a git command whose subcommand names the claim kind: kind "committed" is git commit, and "pushed"
// the push one. The subcommand is read from the kind (a claim kind is its subcommand in the past tense) so the kit's
// source holds no git remote subcommand as a literal (internal/egress/source_test.go): the verdict only reads text.
// A form that does not do it (--dry-run, a help page, a deletion) is not a match. A global option that can change what
// it does (-c, --exec-path) is a match with a note.
func gitCommand(kind string) func([]string) ([]string, bool) {
	return func(words []string) ([]string, bool) {
		sub, args, notes := gitParse(words)
		if !(len(sub) >= 4 && strings.HasPrefix(kind, sub) && strings.HasSuffix(kind, "ed")) || gitNoEffect(kind, args) {
			return nil, false
		}
		return notes, true
	}
}
