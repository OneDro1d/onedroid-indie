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
	session := os.Getenv("CLAUDE_CODE_SESSION_ID")
	if session == "" {
		fmt.Fprintln(stderr, "onedroid claims hash: run it from inside the Claude Code session that ran the command (CLAUDE_CODE_SESSION_ID is not set)")
		return 1
	}
	s := recorder.Store{Dir: recorder.Home()}
	entries, err := recorder.SessionEntries(s, session)
	if err != nil {
		fmt.Fprintln(stderr, "onedroid claims hash: this session has no record:", err)
		return 1
	}
	dir, err := os.Getwd() // the folder the cited command means: where Claude Code's shell is now
	if err != nil {
		fmt.Fprintln(stderr, "onedroid claims hash: cannot tell which folder this is (", err, "): cd into a folder that exists, then ask again")
		return 1
	}
	clean := scrubber(s) // the person's own keys too, and before anything is cut short: a cut secret no longer matches
	show := shorten(clean(cited), 120)
	// the same decision as the turn audit's (matchRuns): the newest run of exactly this text, in this folder
	rs := matchRuns(entries, transcriptOutputs(session), cited, dir, 0)
	if len(rs.runs) == 0 {
		if rs.elseDir != "" && rs.folderHidden(clean) {
			fmt.Fprintf(stderr, "onedroid claims hash: `%s` (record #%d) ran %s: run it in this folder as its own call, then ask again\n", show, rs.elseSeq, notShown)
			return 1
		}
		if rs.elseDir != "" {
			fmt.Fprintf(stderr, "onedroid claims hash: `%s` ran in %s, not in %s (a cd in an earlier call moved it): ask for it, and cite it, as `%s`\n", show, clean(rs.elseDir), clean(dir), clean(rs.elseCite))
			return 1
		}
		if rs.unknownSeq > 0 {
			ran := rs.unknown(func(c string) string { return shorten(clean(c), 120) })
			fmt.Fprintf(stderr, "onedroid claims hash: %s: run what you cite in a message with no other call, then ask again\n", ran)
			return 1
		}
		fmt.Fprintf(stderr, "onedroid claims hash: no call in this session ran exactly `%s` as its own call, in this folder: run it so first (no pipe, no other command in the same call), then ask again\n", show)
		return 1
	}
	r := rs.runs[len(rs.runs)-1]
	switch {
	case r.refused:
		fmt.Fprintf(stderr, "onedroid claims hash: `%s` (record #%d) was refused by the kit: it never ran, so there is no output to cite\n", show, r.en.Sequence)
		return 1
	case !r.haveOut:
		fmt.Fprintf(stderr, "onedroid claims hash: `%s` (record #%d) ran, but its result is not in Claude Code's transcript: there is no output to cite\n", show, r.en.Sequence)
		return 1
	case r.out == "":
		fmt.Fprintf(stderr, "onedroid claims hash: `%s` (record #%d) printed nothing: there is no output to cite; point to a file line instead\n", show, r.en.Sequence)
		return 1
	}
	sum := sha256.Sum256([]byte(r.out))
	fmt.Fprintf(stdout, "%s\n(the sha256 of what `%s` printed at record #%d, as Claude Code recorded it: cite it as its output_sha256)\n",
		hex.EncodeToString(sum[:]), show, r.en.Sequence)
	if rs.elseSeq > r.en.Sequence { // a newer run of the same text, after a cd: this hash is not of that one
		if rs.folderHidden(clean) {
			fmt.Fprintf(stdout, "(a later run of it, record #%d, ran %s: this hash is not of that one)\n", rs.elseSeq, notShown)
			return 0
		}
		fmt.Fprintf(stdout, "(a later run of it, record #%d, ran in %s: for that one, ask for and cite `%s`)\n", rs.elseSeq, clean(rs.elseDir), clean(rs.elseCite))
	}
	return 0
}
