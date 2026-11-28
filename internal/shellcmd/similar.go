// SPDX-License-Identifier: Apache-2.0

package shellcmd

import "strings"

// normalRun reads a command's words the way a person would name the program: the program by its base name, a launcher
// (python -m X, uv run X, poetry run X, pipenv run X, npx X, pnpm exec X, bunx X) dropped, and the package managers'
// script spellings (npm run test, npm run-script test, yarn test, pnpm test) read as `npm test`.
func normalRun(words []string) []string {
	if len(words) == 0 {
		return nil
	}
	w := append([]string(nil), words...)
	w[0] = base(w[0])
	skipFlags := func(i int) int {
		for i < len(w) && strings.HasPrefix(w[i], "-") {
			i++
		}
		return i
	}
	for n := 0; n < 3; n++ { // a launcher may wrap a launcher
		switch {
		case (w[0] == "python" || w[0] == "python3" || strings.HasPrefix(w[0], "python3.")) && len(w) > 2 && w[1] == "-m":
			w = w[2:]
		case (w[0] == "uv" || w[0] == "poetry" || w[0] == "pipenv") && len(w) > 2 && w[1] == "run":
			w = w[skipFlags(2):]
		case w[0] == "pnpm" && len(w) > 2 && (w[1] == "exec" || w[1] == "dlx"):
			w = w[skipFlags(2):]
		case w[0] == "npx" || w[0] == "bunx":
			w = w[skipFlags(1):]
		default:
			n = 3
		}
		if len(w) == 0 {
			return nil
		}
		w[0] = base(w[0])
	}
	switch {
	case (w[0] == "npm" || w[0] == "pnpm" || w[0] == "yarn" || w[0] == "bun") && len(w) > 2 && (w[1] == "run" || w[1] == "run-script"):
		w = append([]string{"npm"}, w[2:]...)
	case w[0] == "yarn" || w[0] == "pnpm":
		w = append([]string{"npm"}, w[1:]...)
	}
	return w
}

// subsequence: every word of a is in b, in order (b may hold others between them).
func subsequence(a, b []string) bool {
	j := 0
	for _, x := range a {
		for j < len(b) && b[j] != x {
			j++
		}
		if j == len(b) {
			return false
		}
		j++
	}
	return true
}

// SimilarRun finds a recorded command that plausibly runs the same program as the cited single command: the same
// program once launchers and script spellings are read through, with the cited words among its words in order (a flag
// may sit between). It is the answer to "was this perhaps run in another form?": it proves nothing, so it is used to
// keep a claim unproven rather than contradicted. A command that cannot have run is not one. closest is the whole
// recorded line's matching command, as words joined.
func SimilarRun(line, cited string) (closest string, ok bool) {
	segs := claimSegs(cited)
	if len(segs) == 0 {
		return "", false
	}
	for _, s := range segs {
		cw := normalRun(s.words)
		found := false
		for _, c := range Parse(line) {
			if c.Never != "" {
				continue
			}
			rw := normalRun(c.Words)
			if len(rw) == 0 || len(cw) == 0 || !sameProgram(cw[0], rw[0]) || !subsequence(cw[1:], rw[1:]) {
				continue
			}
			found = true
			closest = strings.Join(c.Words, " ")
			break
		}
		if !found {
			return "", false
		}
	}
	return closest, true
}
