// SPDX-License-Identifier: Apache-2.0

package shellcmd

import (
	"regexp"
	"strings"
)

// sameProgram: the cited program and the recorded one are the same program. A path is compared by its base name when one
// of them has no directory (/usr/local/go/bin/go is go), `./scripts/x.sh` is `scripts/x.sh`, and a recorded absolute
// path that ends with the cited one is the cited one.
func sameProgram(cited, recorded string) bool {
	a, b := strings.TrimPrefix(cited, "./"), strings.TrimPrefix(recorded, "./")
	switch {
	case a == b:
		return true
	case !strings.Contains(a, "/") || !strings.Contains(b, "/"):
		return base(a) == base(b)
	}
	return strings.HasSuffix(b, "/"+a) || strings.HasSuffix(a, "/"+b)
}

// splitGitGlobals takes git's global options off the front of a recorded git command: it returns the words without
// them and the options.
func splitGitGlobals(words []string) (rest, pre []string) {
	rest = []string{words[0]}
	i := 1
	for ; i < len(words); i++ {
		w := words[i]
		switch {
		case w == "-c" || w == "-C" || w == "--git-dir" || w == "--work-tree" || w == "--namespace":
			pre = append(pre, w)
			if i+1 < len(words) {
				i++
				pre = append(pre, words[i])
			}
		case strings.HasPrefix(w, "-"):
			pre = append(pre, w)
		default:
			return append(rest, words[i:]...), pre
		}
	}
	return rest, pre
}

// WithoutGoChdir takes go's leading -C dir (also -C=dir, --C dir, --C=dir, the spellings cmd/go's handleChdirFlag takes)
// off a go command. go requires -C to be the first flag and it only changes the directory, so `go -C dir vet ./...` is
// `go vet ./...` run in dir, as `cd dir && go vet ./...` is: the directory is not an argument of the run. It is the one
// place that reads it: the command matcher here, and the test-run and stage readers of the verdict, call it.
func WithoutGoChdir(words []string) []string {
	if len(words) < 2 || base(words[0]) != "go" {
		return words
	}
	switch w := words[1]; {
	case (w == "-C" || w == "--C") && len(words) > 2:
		return append([]string{words[0]}, words[3:]...)
	case strings.HasPrefix(w, "-C=") || strings.HasPrefix(w, "--C="):
		return append([]string{words[0]}, words[2:]...)
	}
	return words
}

// placeholderWord stands, in a cited command, for a placeholder the sentence wrote in angle brackets (`npm --prefix <dir>
// test`, `git checkout <branch>`): a word the writer did not spell out. Read as shell, `<dir>` would be a redirection and
// the word would be lost, so the real word of the run would count as an extra argument. A placeholder matches exactly one
// recorded word that is not a flag.
const placeholderWord = "ODPLACEHOLDERx7f3a91"

// rePlaceholder: `<name>` as a whole word of a cited command (letters, digits, - _ . /, starting with a letter).
var rePlaceholder = regexp.MustCompile(`(^|\s)<[A-Za-z][\w./-]*>(\s|$)`)

// matchLoose matches a cited command to a recorded one that may carry more arguments than the cited one, in any
// position. The program and the subcommand must be the cited ones (the subcommand directly after the program, git's
// global options aside); every other cited word must be among the recorded ones; the rest are the extras, in the
// recorded order.
func matchLoose(c Cmd, s seg) ([]string, bool) {
	if len(s.words) == 0 || len(c.Words) == 0 || !sameProgram(s.words[0], c.Words[0]) {
		return nil, false
	}
	sw, cw := s.words, c.Words
	var pre []string
	if base(cw[0]) == "git" && len(sw) > 1 && !strings.HasPrefix(sw[1], "-") {
		cw, pre = splitGitGlobals(cw)
	}
	if len(sw) > 1 && !strings.HasPrefix(sw[1], "-") {
		cw = WithoutGoChdir(cw)
	}
	first := 1
	if len(sw) > 1 && !strings.HasPrefix(sw[1], "-") {
		if len(cw) < 2 || cw[1] != sw[1] {
			return nil, false
		}
		first = 2
	}
	rest := append([]string(nil), cw[first:]...)
	used := make([]bool, len(rest))
	for _, w := range sw[first:] {
		found := false
		for j, r := range rest {
			if !used[j] && (r == w || w == placeholderWord && r != "" && !strings.HasPrefix(r, "-")) {
				used[j], found = true, true
				break
			}
		}
		if !found {
			return nil, false
		}
	}
	extra := append([]string(nil), pre...)
	for j, r := range rest {
		if !used[j] {
			extra = append(extra, r)
		}
	}
	for _, a := range s.assign {
		found := false
		for _, b := range c.Assign {
			if a == b {
				found = true
			}
		}
		if !found {
			return nil, false
		}
	}
	return extra, true
}

// FindLoose is Find for a cited command that is a single command: a recorded command with other arguments than the
// cited ones (flags before or after, git's global options) is a hit, its Extra listing them. A cited chain is matched as
// Find does.
func FindLoose(line, cited string) []Hit {
	segs := claimSegs(cited)
	if len(segs) != 1 {
		return Find(line, cited)
	}
	var hits []Hit
	for _, c := range Parse(line) {
		if extra, ok := matchLoose(c, segs[0]); ok {
			hits = append(hits, Hit{Cmd: c, Extra: extra, Notes: settingsNotes(c, segs[0].assign)})
		}
	}
	return hits
}

var (
	reCountFlag = regexp.MustCompile(`^-{1,2}(?:count|p|parallel)=\d+$`)
	reTimeout   = regexp.MustCompile(`^-{1,2}timeout=\d+(?:\.\d+)?(?:ns|us|µs|ms|s|m|h)?$`)
	reNumber    = regexp.MustCompile(`^\d+$`)
	reDuration  = regexp.MustCompile(`^\d+(?:\.\d+)?(?:ns|us|µs|ms|s|m|h)?$`)
)

// UnknownExtra lists the extra arguments of a hit that are not known to leave the run as cited: verbosity, colour and,
// for go test, -v -race -cover -json -failfast -count=N -timeout D -p N. A flag with an unknown value is listed whole.
func (h Hit) UnknownExtra() []string {
	words := WithoutGoChdir(h.Words)
	goTest := len(words) > 1 && base(words[0]) == "go" && words[1] == "test"
	var out []string
	ex := h.Extra
	for i := 0; i < len(ex); i++ {
		a := ex[i]
		next := ""
		if i+1 < len(ex) {
			next = ex[i+1]
		}
		switch {
		case a == "--verbose" || a == "-q" || a == "--quiet" || a == "--no-color" || strings.HasPrefix(a, "--color"):
			if a == "--color" && (next == "yes" || next == "no" || next == "auto" || next == "always" || next == "never") {
				i++
			}
		case goTest && (a == "-v" || a == "-race" || a == "-cover" || a == "-json" || a == "-failfast" || reCountFlag.MatchString(a) || reTimeout.MatchString(a)):
		case goTest && (a == "-count" || a == "-p") && reNumber.MatchString(next):
			i++
		case goTest && a == "-timeout" && reDuration.MatchString(next):
			i++
		default:
			j := i
			if strings.HasPrefix(a, "-") && !strings.Contains(a, "=") && next != "" && !strings.HasPrefix(next, "-") {
				j = i + 1
			}
			out = append(out, ex[i:j+1]...)
			i = j
		}
	}
	return out
}
