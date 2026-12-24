// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/OneDro1d/onedroid-indie/internal/recorder"
)

// claimsHash: `onedroid claims hash '<command>'` prints the sha256 of what the session's last run of exactly that
// command printed, as Claude Code recorded it: the hash a command claim cites. Indie computes it from its own record,
// so the hash is evidence; a hash the agent computed (`<command> | shasum -a 256`) is only text the command printed,
// and the turn audit does not take it (a shell line can print any hash it likes). Run inside the Claude Code session
// that ran the command: Claude Code tells its Bash calls the session (CLAUDE_CODE_SESSION_ID).
// A command holding a single quote can come on standard input instead: `onedroid claims hash <<'EOF'` … `EOF`.
func claimsHash(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	// the command exactly as cited: only ASCII spaces, tabs and line breaks at its ends go, as the audit takes it
	cited := trimEnds(strings.Join(args, " "))
	if cited == "" && stdin != nil {
		// the length is the command's, as the audit keeps it: the heredoc's line break at the end is not part of it
		b, _ := io.ReadAll(io.LimitReader(stdin, 1<<20))
		cited = trimEnds(string(b))
		if len(cited) > 64<<10 {
			fmt.Fprintln(stderr, "onedroid claims hash: the command is longer than 64 KiB: Indie keeps no longer command whole, so it cannot be cited; point to a file line instead")
			return 1
		}
	}
	if cited == "" {
		fmt.Fprintln(stderr, "usage: onedroid claims hash '<command>'   (the command exactly as you ran it, in an earlier call; one with a ' in it on standard input, in a quoted heredoc)")
		return 2
	}
	h, why := newOutputHasher()
	if why != "" {
		fmt.Fprintln(stderr, "onedroid claims hash: "+why)
		return 1
	}
	a := h.of(cited)
	if a.why != "" {
		fmt.Fprintln(stderr, "onedroid claims hash: "+a.why)
		return 1
	}
	fmt.Fprintf(stdout, "%s\n(the sha256 of what `%s` printed at record #%d, as Claude Code recorded it: cite it as its output_sha256)\n",
		a.sum, a.show, a.seq)
	if a.later != "" {
		fmt.Fprintln(stdout, a.later)
	}
	if a.newer != "" {
		fmt.Fprintf(stdout, "(a later run of it: %s; this hash is not of that one. To cite what it printed, run it again in a message with no other call)\n", a.newer)
	}
	return 0
}

// outputHasher gives the hash of what a command of the calling session printed. `claims hash` prints it and `claims
// submit` fills it in, so both take the same run and refuse with the same words. Only submit also refuses when a newer
// run is in a folder that is not known: `claims hash` names that run beside the hash, and the agent decides.
type outputHasher struct {
	entries []recordEntry
	outs    map[string]string
	dir     string
	clean   func(string) string
}

// newOutputHasher reads the calling session, or says why it cannot.
func newOutputHasher() (*outputHasher, string) {
	session := os.Getenv("CLAUDE_CODE_SESSION_ID")
	if session == "" {
		return nil, "run it from inside the Claude Code session that ran the command (CLAUDE_CODE_SESSION_ID is not set)"
	}
	s := recorder.Store{Dir: recorder.Home()}
	entries, err := recorder.SessionEntries(s, session)
	if err != nil {
		return nil, "this session has no record: " + err.Error()
	}
	dir, err := os.Getwd() // the folder the cited command means: where Claude Code's shell is now
	if err != nil {
		return nil, fmt.Sprintf("cannot tell which folder this is (%v): cd into a folder that exists, then ask again", err)
	}
	// clean: the person's own keys too, and before anything is cut short: a cut secret no longer matches
	return &outputHasher{entries: entries, outs: transcriptOutputs(session), dir: dir, clean: scrubber(s)}, ""
}

// outputHash is the hash of a command's newest run, or why there is none.
type outputHash struct {
	sum   string
	seq   int64  // the run's record number
	show  string // the command as a message may show it
	later string // a newer run of the same text in another folder, "" when there is none
	why   string // why there is no hash; the rest but show is empty then
	newer string // a newer run of the same text in a folder that is not known, "" when there is none: what to say of it
}

func (h *outputHasher) of(cited string) outputHash {
	clean, dir := h.clean, h.dir
	show := shorten(clean(cited), 120)
	no := func(format string, args ...any) outputHash {
		return outputHash{show: show, why: fmt.Sprintf(format, args...)}
	}
	// the same decision as the turn audit's (matchRuns): the newest run of exactly this text, in this folder
	rs := matchRuns(h.entries, h.outs, cited, dir, 0)
	ran := func() string { return rs.unknown(func(c string) string { return shorten(clean(c), 120) }) }
	if len(rs.runs) == 0 {
		if rs.elseDir != "" && rs.folderHidden(clean) {
			return no("`%s` (record #%d) ran %s: run it in this folder as its own call, then ask again", show, rs.elseSeq, notShown)
		}
		if rs.elseDir != "" {
			return no("`%s` ran in %s, not in %s (a cd in an earlier call moved it): ask for it, and cite it, as `%s`", show, clean(rs.elseDir), clean(dir), clean(rs.elseCite))
		}
		if rs.unknownSeq > 0 {
			return no("%s: run what you cite in a message with no other call, then ask again", ran())
		}
		return no("no call in this session ran exactly `%s` as its own call, in this folder: run it so first (no pipe, no other command in the same call), then ask again", show)
	}
	r := rs.runs[len(rs.runs)-1]
	newer := rs.unknownSeq > r.en.Sequence // it ran again, but where is not known: r is not said to be the newest run
	switch {
	case newer && (r.refused || r.out == ""):
		return no("%s: run what you cite in a message with no other call, then ask again", ran())
	case r.refused:
		return no("`%s` (record #%d) was refused by the kit: it never ran, so there is no output to cite", show, r.en.Sequence)
	case !r.haveOut:
		return no("`%s` (record #%d) ran, but its result is not in Claude Code's transcript: there is no output to cite", show, r.en.Sequence)
	case r.out == "":
		return no("`%s` (record #%d) printed nothing: there is no output to cite; point to a file line instead", show, r.en.Sequence)
	}
	sum := sha256.Sum256([]byte(r.out))
	a := outputHash{sum: hex.EncodeToString(sum[:]), seq: r.en.Sequence, show: show}
	if rs.elseSeq > r.en.Sequence { // a newer run of the same text, after a cd: this hash is not of that one
		if rs.folderHidden(clean) {
			a.later = fmt.Sprintf("(a later run of it, record #%d, ran %s: this hash is not of that one)", rs.elseSeq, notShown)
		} else {
			a.later = fmt.Sprintf("(a later run of it, record #%d, ran in %s: for that one, ask for and cite `%s`)", rs.elseSeq, clean(rs.elseDir), clean(rs.elseCite))
		}
	}
	if newer {
		a.newer = ran()
	}
	return a
}
