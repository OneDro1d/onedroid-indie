// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/OneDro1d/onedroid-indie/internal/claims"
	"github.com/OneDro1d/onedroid-indie/internal/recorder"
)

// claimsSubmit: `onedroid claims submit <<'EOF' … EOF`, the agent's claims block handed over in a tool call instead of
// written into its reply (recorder/claimsubmit.go keeps the rows when it sees the call; the turn's Stop checks them).
// This command only reads the rows and says, in one line, whether the format holds: what it prints is what the agent
// sees, so a problem is named there and can be fixed before the turn ends.
//
// `onedroid claims submit onedroid-claims.jsonl` reads the rows from a file the agent Wrote instead (Claude Code refuses
// a heredoc of JSON rows before it runs: recorder/claimsubmit.go). The rows count only as that Write put them; a received
// file is removed, so it never stays in the person's folder.
func claimsSubmit(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	const usage = "usage: Write the rows to onedroid-claims.jsonl, then: onedroid claims submit onedroid-claims.jsonl\n" +
		"   or: onedroid claims submit <<'EOF'\n{\"id\":\"C-001\",…}\nEOF"
	file := ""
	var read os.FileInfo // the file read, so only that file is removed (the second check of #25, N5)
	var src io.Reader = stdin
	var opened *os.File
	switch {
	case len(args) == 1 && recorder.ClaimsFile(args[0]):
		// Only a regular file: not a link (its target is not the file the Write made) and not a FIFO or device, which
		// could block the command or hand it other bytes.
		if fi, err := os.Lstat(args[0]); err != nil {
			fmt.Fprintln(stderr, "onedroid claims submit:", err)
			return 1
		} else if !fi.Mode().IsRegular() {
			fmt.Fprintln(stderr, "onedroid claims submit: NOT received: "+args[0]+" is not a regular file. Write the rows to it "+
				"with the Write tool, then run this command again as its own Bash call.")
			return 1
		}
		f, err := os.Open(args[0])
		if err != nil {
			fmt.Fprintln(stderr, "onedroid claims submit:", err)
			return 1
		}
		defer f.Close()
		if read, err = f.Stat(); err != nil || !read.Mode().IsRegular() {
			fmt.Fprintln(stderr, "onedroid claims submit: NOT received: "+args[0]+" is not a regular file")
			return 1
		}
		file, src, opened = args[0], f, f
	case len(args) > 0:
		fmt.Fprintln(stderr, "onedroid claims submit: the file must be named onedroid-claims*.jsonl\n"+usage)
		return 2
	case stdin == nil:
		fmt.Fprintln(stderr, "onedroid claims submit: no rows on standard input\n"+usage)
		return 2
	}
	const maxRows = 1 << 20
	raw, err := io.ReadAll(io.LimitReader(src, maxRows+1))
	if err != nil {
		fmt.Fprintln(stderr, "onedroid claims submit:", err)
		return 1
	}
	if len(raw) > maxRows {
		fmt.Fprintln(stderr, "onedroid claims submit: NOT received: the rows are over 1 MiB; keep each claim's text short and its evidence a pointer")
		return 1
	}
	rows := strings.TrimSuffix(string(raw), "\n")
	fill := fillHashes(rows) // claimsfill.go
	b := claims.Find("```" + claims.Info + "\n" + fill.rows + "\n```")
	if b.Rows == 0 {
		fmt.Fprintln(stderr, "onedroid claims submit: no rows: one JSON object per line, as the onedroid-claims skill shows")
		return 1
	}
	if len(fill.missing) > 0 {
		fmt.Fprintln(stderr, "onedroid claims submit: NOT received: "+fill.why(file))
		return 1
	}
	// The rows count only when the recorder kept exactly these, from exactly this file, at this call's PreToolUse: then
	// they are handed over here, through the record store's claims folder held open, the one the turn's Stop takes them
	// from. A claims folder the Stop would not take them from (a link, or not a folder) is NOT received, and nothing is
	// written through it. So what this command says and what the record holds never differ, and on NOT received the
	// file stays.
	st := recorder.Store{Dir: recorder.Home()}
	r := recorder.ReceiveFilled(st, os.Getenv("CLAUDE_CODE_SESSION_ID"), rows, file, 2*time.Minute, fill.rows, fill.hashes)
	if r.OK && file != "" {
		if runtime.GOOS == "windows" {
			opened.Close() // Windows removes no file that is open this way
		} // elsewhere it stays open until after the removal: an open file's inode is not reused, so the same-file check holds
		removeRead(file, read) // received: the file never stays in the person's folder, problems or not (N3)
	}
	if r.Why == recorder.NotFolder { // nothing can be received until the folder is fixed: say so before the rows' problems
		fmt.Fprintln(stderr, "onedroid claims submit: NOT received: "+notReceived(r, file, st.Dir))
		return 1
	}
	if len(b.Problems) > 0 {
		if r.OK {
			fmt.Fprintf(stdout, "onedroid: %d claim(s) received, %d valid. Fix and submit again (the file is removed: Write it anew with the Write tool, not Edit): %s\n", b.Rows, b.Valid, strings.Join(b.Problems, "; "))
			fill.say(stdout)
			return 0
		}
		fmt.Fprintf(stdout, "onedroid: %d claim(s) NOT received, %d valid. Fix and submit again: %s\n", b.Rows, b.Valid, strings.Join(b.Problems, "; "))
		return 1
	}
	if !r.OK {
		fmt.Fprintln(stderr, "onedroid claims submit: NOT received: "+notReceived(r, file, st.Dir))
		return 1
	}
	fmt.Fprintf(stdout, "onedroid: %d claim(s) received; they are checked against the session record when this turn ends.\n", b.Rows)
	fill.say(stdout)
	return 0
}

// notReceived says why a submit was not received, and what helps (the second check of #25, N4).
func notReceived(r recorder.Receipt, file, store string) string {
	const again = "Write the rows to the file again with the Write tool, change nothing in it, then run this command again as its own Bash call."
	switch {
	case r.Why == recorder.NotFolder:
		claims := filepath.Join(store, "claims")
		then := "run this command again as its own Bash call."
		if file != "" {
			then = again
		}
		return "onedroid's claims folder " + claims + " is not a folder of its record store (it is a link, or not a folder), " +
			"so the rows would be lost: onedroid writes, reads and removes nothing through it. Tell the person; once " +
			claims + " is a plain folder or gone (onedroid makes it anew), " + then
	case r.Why == recorder.NotSaved:
		return "onedroid cannot write its record store (" + filepath.Join(store, "claims") + ": " + r.Err.Error() + "), so the rows " +
			"would be lost. The file is as the Write put it; this command must be allowed to write there (a sandbox that " +
			"allows writes only in the project blocks it)."
	case r.Why == recorder.TooOld:
		return "the session is unknown (CLAUDE_CODE_SESSION_ID is not set) and the submit call is over 2 minutes old. Run this command again as its own Bash call."
	case file != "" && r.Why == recorder.NotSame:
		return "these rows are not what the Write tool put in " + file + ": the file was changed after it, so they would be lost. " + again
	case file != "":
		return "no Write of this session to " + file + " was kept for this call (no Write made the file, the Write or this call " +
			"was refused, or the call was not its own Bash call), so the rows would be lost. " + again
	}
	// The recorder reads the call before it runs: only a call that IS the submit, with the rows written out, is kept.
	return "the recorder did not see these rows, so they would be lost. " +
		"Submit them in its own Bash call that starts with the command, the rows written out literally in a quoted heredoc " +
		"(no $variables or $(…); run what you cite in an earlier call):\n" +
		"onedroid claims submit <<'EOF'\n{\"id\":\"C-001\",…}\nEOF"
}

// removeRead removes path only while it is still the very file the command read (N5: removing whatever is at the path
// later could delete another file renamed into place).
func removeRead(path string, read os.FileInfo) {
	if read == nil {
		return
	}
	if fi, err := os.Lstat(path); err == nil && os.SameFile(fi, read) {
		os.Remove(path)
	}
}
