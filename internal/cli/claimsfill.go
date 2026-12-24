// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"fmt"
	"io"
	"strings"

	"github.com/OneDro1d/onedroid-indie/internal/claims"
	"github.com/OneDro1d/onedroid-indie/internal/recorder"
)

// filledRows is a submit's rows with the hashes the agent left out put in from the record. A cited command needs no
// output_sha256: Indie takes the hash `onedroid claims hash` gives, of the newest run, and the audit checks the row as
// if the agent had written it. A hash the agent did write is never touched: it can name an older run, and a wrong one
// stays wrong.
type filledRows struct {
	rows    string              // the rows, with the hashes
	hashes  []recorder.HashFill // what was put in, kept beside the rows
	said    []string            // one line per hash, for the submit's answer
	missing []string            // one line per pointer that gets none, and why
}

func fillHashes(rows string) filledRows {
	var f filledRows
	var h *outputHasher // read once, and only when a hash is missing
	noSession := ""
	f.rows = claims.FillHashes(rows, func(p claims.NoHash) (string, bool) {
		if h == nil && noSession == "" {
			h, noSession = newOutputHasher()
		}
		name := p.ID
		if name == "" {
			name = fmt.Sprintf("line %d", p.Line)
		}
		a := outputHash{why: noSession}
		if h != nil {
			a = h.of(trimEnds(p.Text))
		}
		if a.newer != "" { // the rows say "the newest run": an older one is never put in for it
			a.why = fmt.Sprintf("%s, and it is newer than record #%d, the last run whose folder is known: run it again in a message with no other call; if you mean record #%d, write the output_sha256 that `onedroid claims hash` prints", a.newer, a.seq, a.seq)
		}
		if a.why != "" {
			f.missing = append(f.missing, name+": "+a.why)
			return "", false
		}
		f.hashes = append(f.hashes, recorder.HashFill{Line: p.Line, Evidence: p.Evidence, Record: a.seq})
		said := fmt.Sprintf("%s: `%s`, record #%d, output_sha256 %s", name, a.show, a.seq, a.sum)
		if a.later != "" {
			said += " " + a.later
		}
		f.said = append(f.said, said)
		return a.sum, true
	})
	return f
}

// say names each hash that was put in and the run it is of, so the agent sees which run its claim now cites.
func (f filledRows) say(w io.Writer) {
	if len(f.said) > 0 {
		fmt.Fprintf(w, "Indie filled in the output_sha256 you left out, from the newest run of each command:\n  %s\n", strings.Join(f.said, "\n  "))
	}
}

// why is the answer when a pointer gets no hash: none of the rows is received, so the agent submits once more, whole.
func (f filledRows) why(file string) string {
	then := "submit all the rows again."
	if file != "" {
		then = "run this command again as its own Bash call. To change a row, Write the whole file anew with the Write tool, not Edit."
	}
	return "Indie cannot fill in the output_sha256 of these claims, so none of the rows is taken:\n  " +
		strings.Join(f.missing, "\n  ") + "\nDo what the line says, then " + then
}
