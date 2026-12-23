// SPDX-License-Identifier: Apache-2.0

package shellcmd

import "regexp"

// reWrite is a redirection that writes standard output, or both outputs, to a file: `>f`, `>>f`, `1>f`, `&>f`, `>|f`. A
// copy of a descriptor (`2>&1`) and a file for the errors alone (`2>f`) are not one.
var reWrite = regexp.MustCompile(`^(?:1|&)?>>?\|?([^&>].*)?$`)

// WritesTo returns the files the redirections of a command line write its output to, as written (quotes kept). A `>`
// inside quotes or in a heredoc's body is not a redirection.
func WritesTo(line string) []string {
	var out []string
	toks := Tokens(prepare(line))
	for i, t := range toks {
		m := reWrite.FindStringSubmatch(t)
		if m == nil {
			continue
		}
		switch {
		case m[1] != "":
			out = append(out, m[1])
		case i+1 < len(toks) && !cmdOps[toks[i+1]]:
			out = append(out, toks[i+1])
		}
	}
	return out
}
