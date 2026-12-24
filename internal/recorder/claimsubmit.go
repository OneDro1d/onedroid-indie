// SPDX-License-Identifier: Apache-2.0

package recorder

// Claims out of the reply (product decision, 19 Nov 2026: "right now, I see a wall of text that doesn't tell me anything"). The agent
// can hand its claims block to `onedroid claims submit` in one Bash call, the rows in a heredoc. Claude Code shows that
// call folded ("Ran 1 shell command"), so the reply the person reads stays prose, and the turn audit shows the claims
// one per line with their marks. The recorder keeps the rows when it sees the call (PreToolUse: the whole command is
// in the payload), and they count once the command itself has received them (ReceiveSubmitted): a call that was
// refused or never ran hands over nothing. The Stop that ends the turn uses them when the reply holds no block. A fence
// in the reply still works, and wins: it is the agent's last word.

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"time"

	"github.com/OneDro1d/onedroid-indie/internal/safefile"
	"github.com/OneDro1d/onedroid-indie/internal/shellcmd"
)

// reSubmit is a Bash command that runs `onedroid claims submit` (the binary by name or by path) with a heredoc.
var reSubmit = regexp.MustCompile(`^\s*(?:\S*/)?onedroid\s+claims\s+submit\b[^\n]*<<(-?)\s*['"]?([A-Za-z_][A-Za-z0-9_]*)['"]?[^\n]*\n`)

// submittedRows returns the rows a `onedroid claims submit <<'EOF'` command carries (the heredoc's body as the command
// reads it: `<<-` takes the leading tabs off each line), and whether the command is one.
func submittedRows(command string) (string, bool) {
	m := reSubmit.FindStringSubmatchIndex(command)
	if m == nil {
		return "", false
	}
	tabs := m[3] > m[2]
	delim := command[m[4]:m[5]]
	body := command[m[1]:]
	lines := strings.SplitAfter(body, "\n")
	var out []string
	for _, l := range lines {
		if tabs {
			l = strings.TrimLeft(l, "\t")
		}
		if strings.TrimSpace(l) == delim {
			break
		}
		out = append(out, l)
	}
	return strings.TrimSuffix(strings.Join(out, ""), "\n"), true // no closing delimiter: the rest is the body
}

func submittedPath(s Store, session string) string {
	return filepath.Join(s.Dir, "claims", fileKey(session)+".submitted")
}

func pendingPath(s Store, session string) string {
	return filepath.Join(s.Dir, "claims", fileKey(session)+".pending")
}

// pendingSubmit is what a submit call hands over, kept at its PreToolUse: the rows, and the claims file they came from
// ("" for a heredoc). It counts only once the command itself received the rows (ReceiveSubmitted): a call that was
// refused or never ran, or that the command answered "NOT received", hands over nothing (the first check of #25).
type pendingSubmit struct {
	Rows      string `json:"rows"`
	Path      string `json:"path,omitempty"`
	ToolUseID string `json:"tool_use_id,omitempty"`
}

// Every reader and writer of the claims calls' files (a pending call, received rows, a claims Write's content) works
// through the store and its claims folder held open (openClaims), never by a path: by path, a claims/ that is a link,
// to a folder outside the store or to one inside it, had the hooks and the submit command write, read and remove
// through it while the Stop refused it, so the command said "received" and the record said nothing was submitted (the
// eighth check of #28, F1). A claims/ that is a link, a FIFO or anything but a folder is never followed: nothing is
// written, read or removed through it, and a submit is NOT received (NotFolder).

// errClaimsNotFolder: claims/ is in the store, but not as a folder of it.
var errClaimsNotFolder = errors.New("the claims folder is not a folder of the store: it is a link, or not a folder")

// openClaims opens the store's claims folder, held open: the store (openStore), then claims/ in it (openDirIn). create
// makes claims/ when it is not there, with Mkdir in the store held open (and the store folder itself when it is
// missing), never MkdirAll by its path. A claims/ that is a link, a FIFO or anything but a folder is
// errClaimsNotFolder.
func openClaims(s Store, create bool) (*os.Root, error) {
	if create {
		if err := os.MkdirAll(s.Dir, 0o700); err != nil {
			return nil, err
		}
	}
	store, err := openStore(s.Dir)
	if err != nil {
		return nil, err
	}
	defer store.Close() // the claims folder's Root holds its own handle
	open := openDirIn
	if create {
		open = makeDirIn
	}
	claims, err := open(store, "claims")
	if errors.Is(err, errNotFolder) {
		return nil, errClaimsNotFolder
	}
	return claims, err
}

// makeDirIn opens the folder name in r as openDirIn does, after making it (Mkdir in r, 0700) when it is not there.
func makeDirIn(r *os.Root, name string) (*os.Root, error) {
	d, err := openDirIn(r, name)
	if errors.Is(err, fs.ErrNotExist) {
		if err = r.Mkdir(name, 0o700); err == nil || errors.Is(err, fs.ErrExist) {
			d, err = openDirIn(r, name)
		}
	}
	return d, err
}

// keepPending keeps the rows of a submit call until the command says whether it received them.
func keepPending(s Store, session, rows, path, toolUseID string) {
	claims, err := openClaims(s, true)
	if err != nil {
		return // claims/ a link or not a folder: nothing is kept, and the command says NOT received
	}
	defer claims.Close()
	b, err := json.Marshal(pendingSubmit{Rows: rows, Path: path, ToolUseID: toolUseID})
	if err != nil {
		return
	}
	_ = writeKeptIn(claims, fileKey(session)+".pending", b)
}

// dropPendingCall drops the kept submit of the call toolUseID: the person refused it, or it failed, so it hands over
// nothing, and no later command can complete it (the second check of #25, N1).
func dropPendingCall(s Store, session, toolUseID string) {
	if toolUseID == "" {
		return
	}
	claims, err := openClaims(s, false)
	if err != nil {
		return
	}
	defer claims.Close()
	name := fileKey(session) + ".pending"
	b, _, err := readKeptIn(claims, name) // never a FIFO: this runs at every failed or refused tool call (the third check of #28, F1)
	if err != nil {
		return
	}
	var k pendingSubmit
	if json.Unmarshal(b, &k) == nil && k.ToolUseID == toolUseID {
		removeFileIn(claims, name)
	}
}

// Why a submit was not received (the second check of #25, N4: "NOT received" blamed the file whatever the cause).
const (
	NotSeen   = "not-seen"   // no submit call of this session kept rows for this file (or heredoc)
	NotSame   = "not-same"   // a call was kept, with other rows or from another file
	TooOld    = "too-old"    // the session is unknown, and the only matching call is older than the window
	NotSaved  = "not-saved"  // the rows matched, but the store could not be written
	NotFolder = "not-folder" // claims/ is not a folder of the store (a link, or not a folder): nothing goes through it
)

// Receipt is what ReceiveSubmitted found: OK, or why not (one of NotSeen, NotSame, TooOld, NotSaved, NotFolder; Err
// for NotSaved and NotFolder).
type Receipt struct {
	OK  bool
	Why string
	Err error
}

// ReceiveSubmitted is the command's side of a submit: when the recorder kept exactly these rows, from exactly this
// file ("" for a heredoc), for the calling session, they become the turn's submitted rows. Otherwise nothing is handed
// over, and the command says "NOT received" and why. session is the calling session (Claude Code tells its Bash calls,
// CLAUDE_CODE_SESSION_ID). A known session's kept call is dropped when its turn ends, so its age does not matter (a
// permission prompt may wait). When the session is unknown (""), any session's call counts, but only one kept in the
// last `within`.
//
// It works through claims/ held open, as the Stop that takes the rows does (takeSubmitted): a claims/ that is not a
// folder of the store (a link, to a folder outside it or inside it, or not a folder) is NotFolder, and nothing is
// read or written through it, so the command says NOT received exactly when the Stop would not take the rows.
func ReceiveSubmitted(s Store, session, rows, file string, within time.Duration) Receipt {
	return ReceiveFilled(s, session, rows, file, within, "", nil)
}

// ReceiveFilled is ReceiveSubmitted for rows the command put hashes into: the kept call is matched by the rows as the
// agent handed them over (rows), and the turn's submitted rows are filled, with the list of the hashes put in (hashes).
// With no hashes the rows are kept as the call carried them.
func ReceiveFilled(s Store, session, rows, file string, within time.Duration, filled string, hashes []HashFill) Receipt {
	claims, err := openClaims(s, false)
	switch {
	case errors.Is(err, errClaimsNotFolder):
		return Receipt{Why: NotFolder, Err: err}
	case errors.Is(err, fs.ErrNotExist):
		return Receipt{Why: NotSeen} // no store or no claims folder: no call was kept
	case err != nil:
		return Receipt{Why: NotSaved, Err: err}
	}
	defer claims.Close()
	name, k, why := findPending(claims, session, rows, file, within)
	if why != "" {
		return Receipt{Why: why}
	}
	// the rows as the call carried them (what the Stop reads), then the kept call is gone: it is received once
	got := receivedRows{Rows: &k.Rows}
	if len(hashes) > 0 {
		got = receivedRows{Rows: &filled, Filled: hashes}
	}
	kept, err := json.Marshal(got)
	if err != nil {
		return Receipt{Why: NotSaved, Err: err}
	}
	if err := writeKeptIn(claims, strings.TrimSuffix(name, ".pending")+".submitted", kept); err != nil {
		return Receipt{Why: NotSaved, Err: err}
	}
	removeFileIn(claims, name)
	return Receipt{OK: true}
}

// findPending returns the name (in claims, the claims folder held open) of the kept submit call that matches, and the
// call, or why none does.
func findPending(claims *os.Root, session, rows, file string, within time.Duration) (string, pendingSubmit, string) {
	want := strings.TrimSpace(rows)
	if file != "" {
		if a, err := filepath.Abs(file); err == nil {
			file = onePath(a)
		}
	}
	ms := []string{fileKey(session) + ".pending"}
	if session == "" {
		ms = nil
		for _, n := range namesIn(claims) {
			if strings.HasSuffix(n, ".pending") {
				ms = append(ms, n)
			}
		}
		sort.Strings(ms)
	}
	why := NotSeen
	for _, p := range ms {
		b, fi, err := readKeptIn(claims, p)
		if err != nil {
			continue
		}
		var k pendingSubmit
		if json.Unmarshal(b, &k) != nil {
			continue
		}
		same := onePath(k.Path) == file
		if strings.TrimSpace(k.Rows) != want || !same {
			if same {
				why = NotSame
			}
			continue
		}
		if session == "" && time.Since(fi.ModTime()) > within {
			why = TooOld
			continue
		}
		return p, k, ""
	}
	return "", pendingSubmit{}, why
}

// takeSubmitted returns and forgets the rows submitted since the last prompt ("" and false: none). The Stop calls it.
// It reads and removes <session>.submitted only through the store and its claims folder held open (openStore,
// openDirIn), as forgetIn and the sweep do, never by its path: by path, a claims/ that is a link to an outside folder,
// or one exchanged with such a link during the Stop, made the Stop read and remove the outside entry at that name, a
// file, an empty folder or a FIFO (the seventh check of #28, F1). A claims/ that is a link, a FIFO or anything but a
// folder: nothing is read, nothing is removed, and nothing was submitted.
func takeSubmitted(s Store, session string) (string, bool) {
	rows, _, ok := takeReceived(s, session)
	return rows, ok
}

// takeReceived is takeSubmitted with the hashes the submit command put into the rows.
func takeReceived(s Store, session string) (string, []HashFill, bool) {
	claims, err := openClaims(s, false)
	if err != nil {
		return "", nil, false
	}
	defer claims.Close()
	name := fileKey(session) + ".submitted"
	b, _, err := readKeptIn(claims, name)
	if errors.Is(err, errNotRegular) {
		removeFileIn(claims, name) // not rows the command wrote: gone, unopened (a folder at the name is not the store's: it stays)
	}
	if err != nil {
		return "", nil, false
	}
	removeFileIn(claims, name)
	k, ok := receivedIn(b)
	if !ok {
		return "", nil, false // cut short by a write killed in the middle, or not the command's: no rows were received
	}
	return *k.Rows, k.Filled, true
}

// receivedRows is what <session>.submitted holds: the received rows in a JSON object. On darwin and windows a kept
// file is not replaced in one step (claimsreplace_other.go), so a submit command killed in the middle of its write
// leaves it short. Raw rows cut at a line's end were rows too, and the Stop took them as what the turn submitted
// though the command never said "received" (the eighth check of #28, its final report, G3). No strict prefix of a JSON
// object parses (it ends only at its closing brace), and the name "received_rows" is in no other file the claims calls keep (a pending call's is "rows").
type receivedRows struct {
	Rows   *string    `json:"received_rows"`
	Filled []HashFill `json:"hash_filled,omitempty"`
}

// HashFill is one output_sha256 the agent left out of a submitted row and Indie put in: the evidence pointer (line and
// place in the row, from 1) and the record number of the run the hash is of.
type HashFill struct {
	Line     int   `json:"line"`
	Evidence int   `json:"evidence"`
	Record   int64 `json:"record"`
}

// receivedRowsIn returns the rows a kept <session>.submitted holds, and false when b is not one whole kept file: cut
// short, empty, or anything but the object ReceiveSubmitted writes.
func receivedRowsIn(b []byte) (string, bool) {
	k, ok := receivedIn(b)
	if !ok {
		return "", false
	}
	return *k.Rows, true
}

func receivedIn(b []byte) (receivedRows, bool) {
	var k receivedRows
	if json.Unmarshal(b, &k) != nil || k.Rows == nil {
		return receivedRows{}, false
	}
	return k, true
}

// SubmittedKept says whether the recorder kept exactly these heredoc rows from a submit call of the session in the last
// `within` (the submit command runs just after its PreToolUse kept them), without handing them over. It does not when
// the submit was not the call's first command, or the shell changed the rows after the recorder read them
// ($variables, $(…)).
func SubmittedKept(s Store, session, rows string, within time.Duration) bool {
	claims, err := openClaims(s, false)
	if err != nil {
		return false
	}
	defer claims.Close()
	_, _, why := findPending(claims, session, rows, "", within)
	return why == ""
}

// forgetSubmitted drops rows a turn submitted but did not end with (a new prompt starts a new turn), a submit call the
// command never received, and the claims files it Wrote.
func forgetSubmitted(s Store, session string) {
	forgetIn(s, session, ".submitted", ".pending")
}

// forgetClaimsCalls drops what the turn's claims calls left once the turn has ended: a claims file's content (it may
// hold what the rows hold, a credential too: the claims line keeps only a hash then) and a submit not received.
// It works through the claims folder held open, as the sweep does, and removes only what the store itself makes (the
// sixth check of #28, N1 and N3): a claims/ that is a link is not followed, and a folder the agent moved in at the
// .written name loses nothing of its own.
func forgetClaimsCalls(s Store, session string) {
	forgetIn(s, session, ".pending")
}

// forgetIn removes the session's leftovers with the given extensions (".pending", ".submitted") and its .written
// folder, through the claims folder held open.
func forgetIn(s Store, session string, exts ...string) {
	claims, err := openClaims(s, false)
	if err != nil {
		return // no claims folder, or one that is a link or anything but a folder: nothing is removed through it
	}
	defer claims.Close()
	k := fileKey(session)
	for _, ext := range exts {
		removeFileIn(claims, k+ext)
	}
	removeWrittenIn(claims, k+".written")
}

// staleClaimsCalls is how long a session must have been silent before another session's start removes what its
// claims calls left.
const staleClaimsCalls = time.Hour

// sweepClaimsCalls removes what claims calls of a SILENT session left: a session killed with no Stop and no SessionEnd
// keeps its pending submit, its received rows and its claims Writes' raw content, which may hold a credential (the
// second check of #25, N6). Only those: the claims lines (<session>.jsonl) and the session record stay.
//
// A session is silent when its record had no event for staleClaimsCalls: every hook event of a session appends to its
// record, so a session still running is never swept, however old its leftovers' own times are (the check of #28, F1:
// a turn past an hour lost its received rows, and a claims folder kept the time of its first Write). With no record,
// the newest time among the leftovers counts. The session that is starting (starting) keeps its own: a compaction or
// resume of it. A time more than the bound in the future counts as stale too (N5). Received rows have the longer bound,
// StaleAfter: a live session can be silent for an hour inside its turn (a dialog left open), and its Stop still needs
// them (the second check of #28, F2).
//
// Nothing is opened but a folder, and nothing outside claims/ is swept, even while the agent's own process swaps a
// name under the sweep (the fifth check of #28, F1-F3: claims/ or a .written folder exchanged with a link to an outside
// folder made the sweep remove files there; exchanged with a FIFO, it hung the SessionStart). Every look, listing and
// removal is relative to a folder the sweep holds open (os.Root, openDirIn), never by its path: a name swapped after the
// sweep opened its folder changes nothing it holds, and a folder swapped before is refused.
func sweepClaimsCalls(s Store, now time.Time, starting string) {
	store, err := openStore(s.Dir)
	if err != nil {
		return
	}
	defer store.Close()
	claims, err := openDirIn(store, "claims")
	if err != nil {
		return // no claims folder, or one that is a link, a FIFO or anything but a folder: nothing is swept
	}
	defer claims.Close()
	names := namesIn(claims)
	// A hook killed inside writeAtomic leaves its temp file, holding the raw rows (the fourth check of #28, N1).
	sweepTemps(claims, names, now)
	keys := map[string]bool{}
	for _, n := range names {
		for _, ext := range []string{".pending", ".submitted", ".written"} {
			if strings.HasSuffix(n, ext) {
				keys[strings.TrimSuffix(n, ext)] = true
			}
		}
	}
	// The temps in each .written go after every session's silence is judged: removing one sets the folder's time to
	// now, and a killed session's folder would then look fresh for another hour (found writing the sixth check's N1
	// test).
	defer func() {
		for _, n := range namesIn(claims) {
			if strings.HasSuffix(n, ".written") {
				if w, err := openDirIn(claims, n); err == nil {
					sweepTemps(w, namesIn(w), now)
					w.Close()
				}
			}
		}
	}()
	delete(keys, fileKey(starting))
	for k := range keys {
		left := []string{k + ".pending", k + ".submitted", k + ".written"}
		var last time.Time
		if fi, err := store.Lstat(filepath.Join("sessions", k+".jsonl")); err == nil {
			last = fi.ModTime()
		} else if !errors.Is(err, fs.ErrNotExist) {
			// The record cannot be looked at (sessions/ is a link out of the store, a FIFO, or anything but a folder):
			// whether the session is silent is unknown, so its leftovers are kept. Only a record that is not there lets
			// the leftovers' own times decide (the sixth check of #28, N2: a live session's claims Write was swept).
			continue
		} else {
			for _, n := range left {
				if t, ok := newest(claims, n); ok && t.After(last) {
					last = t
				}
			}
		}
		for _, n := range left {
			// Received rows wait for the session's Stop, which may come after a dialog left open for an hour: they go
			// only after StaleAfter of silence (the second check of #28, F2). A pending call or a claims Write's
			// content fails safe when swept (the submit says NOT received and the agent writes again), so an hour.
			bound := staleClaimsCalls
			if strings.HasSuffix(n, ".submitted") {
				bound = StaleAfter
			}
			if d := now.Sub(last); d > bound || d < -bound {
				if strings.HasSuffix(n, ".written") {
					removeWrittenIn(claims, n)
				} else {
					removeFileIn(claims, n)
				}
			}
		}
	}
}

// sweepTemps removes from the folder r (names: what is in it) the temp files writeAtomic makes (".<name>.<digits>.tmp")
// that are regular files more than safefile.StaleTempAge old, or more than that in the future (the fifth check of #28,
// N3; the per-key rule treats the future the same): a live write's temp lives for milliseconds, a killed hook's for
// ever.
func sweepTemps(r *os.Root, names []string, now time.Time) {
	for _, name := range names {
		if !tempName(name) {
			continue
		}
		if fi, err := r.Lstat(name); err == nil && fi.Mode().IsRegular() {
			if d := now.Sub(fi.ModTime()); d > safefile.StaleTempAge || d < -safefile.StaleTempAge {
				r.Remove(name)
			}
		}
	}
}

// tempName says whether name is one writeAtomic gives its temp files: ".<name>.<digits>.tmp".
func tempName(name string) bool {
	if !strings.HasPrefix(name, ".") || !strings.HasSuffix(name, ".tmp") {
		return false
	}
	mid := strings.TrimSuffix(name, ".tmp")
	digits := mid[strings.LastIndex(mid, ".")+1:]
	return digits != "" && strings.Trim(digits, "0123456789") == ""
}

// newest: the latest modification time of name in r and, for a folder (not a link to one), of what is directly in it.
// Nothing else is opened: opening a FIFO with no writer blocks, and the sweep runs in every session's start (the second
// check of #28, F1).
func newest(r *os.Root, name string) (time.Time, bool) {
	fi, err := r.Lstat(name)
	if err != nil {
		return time.Time{}, false
	}
	t := fi.ModTime()
	d, err := openDirIn(r, name)
	if err != nil {
		return t, true // not a folder (or no longer the one looked at): its own time
	}
	defer d.Close()
	for _, n := range namesIn(d) {
		if et, err := d.Lstat(n); err == nil && et.ModTime().After(t) {
			t = et.ModTime()
		}
	}
	return t, true
}

// removeFileIn removes name from the folder r unless it is a folder: a file, a link (never what it points to) or a
// FIFO, by its name, unopened. A folder at a file's name is not the store's: it is left as it is.
func removeFileIn(r *os.Root, name string) {
	if fi, err := r.Lstat(name); err == nil && !fi.IsDir() {
		r.Remove(name)
	}
}

// removeWrittenIn removes a .written folder of r and, through it held open, only the entries the store makes there:
// a Write's content (named by the 64-hex SHA-256 of its path, writtenPath) and writeAtomic's temps, never a folder.
// Anything else stays, and with it the folder, which is then not empty (the sixth check of #28, N1: a folder the agent
// moved in at the .written name was emptied). A link or anything but a folder at the name is removed by its name.
func removeWrittenIn(r *os.Root, name string) {
	if d, err := openDirIn(r, name); err == nil {
		for _, n := range namesIn(d) {
			if !storeEntry(n) {
				continue
			}
			if fi, err := d.Lstat(n); err == nil && !fi.IsDir() {
				d.Remove(n)
			}
		}
		d.Close() // before the folder goes: Windows removes no folder that is open
	} else if fi, err := r.Lstat(name); err == nil && fi.IsDir() {
		return // a folder that could not be opened as the one looked at: left
	}
	r.Remove(name) // an empty folder, a link or a file: never what a link points to; a folder not empty stays
}

// storeEntry says whether name is one the store gives an entry of a .written folder: 64 lowercase hex characters, or
// a writeAtomic temp.
func storeEntry(name string) bool {
	if tempName(name) {
		return true
	}
	if len(name) != 2*sha256.Size {
		return false
	}
	return strings.Trim(name, "0123456789abcdef") == ""
}

// namesIn returns the names in the folder r, read from an open handle of it, not by its path.
func namesIn(r *os.Root) []string {
	f, err := r.Open(".")
	if err != nil {
		return nil
	}
	defer f.Close()
	names, _ := f.Readdirnames(-1)
	return names
}

var errNotFolder = errors.New("not a folder")

// openStore opens the store folder as a Root. The store itself may be a link (a dotfile manager's): that is the
// person's choice and is followed. dir+"/." makes the open fail at once when dir is not a folder (a FIFO would wait).
func openStore(dir string) (*os.Root, error) {
	return os.OpenRoot(dir + string(filepath.Separator) + ".")
}

// openDirIn opens the folder name in r as a Root of its own, when it is a folder: not a link (even to a folder in r), a
// FIFO or anything else. The open can neither wait nor follow a link out of r: Root.OpenRoot(name) would open a FIFO
// without O_NONBLOCK and wait for a writer, so name is opened as a middle element (name+"/."), which os.Root opens
// O_DIRECTORY|O_NOFOLLOW and the kernel refuses at once for anything but a folder; a link is followed only while it
// stays in r. The folder opened must then be the one the Lstat look saw, so a link to a folder inside r swapped in
// after the look is refused too (rootprobe_test.go shows each of these).
func openDirIn(r *os.Root, name string) (*os.Root, error) {
	pre, err := r.Lstat(name)
	if err != nil {
		return nil, err
	}
	if !pre.IsDir() {
		return nil, errNotFolder
	}
	d, err := r.OpenRoot(name + string(filepath.Separator) + ".")
	if err != nil {
		return nil, err
	}
	if st, err := d.Lstat("."); err != nil || !os.SameFile(pre, st) {
		d.Close()
		return nil, errNotFolder
	}
	return d, nil
}

// The rows in a file (seen live, 23 Nov: Claude Code refuses `onedroid claims submit <<'EOF'` with JSON rows before it
// runs, "Contains brace with quote character (expansion obfuscation)"). The agent Writes the rows to a file named
// onedroid-claims*.jsonl, then runs `onedroid claims submit <that file>` as its own Bash call. No shell reads the rows,
// so nothing can fill them in. The recorder keeps what the Write put in the file once the Write ran (PostToolUse: the
// content is in the payload; a refused or failed Write has none) and, at the submit, takes those rows: never the file
// as it is on disk later, so a file changed in between (by a shell call, say) does not match, the submit says "NOT
// received", and nothing is handed over. Both are dropped once the turn ends.

// ClaimsFile says whether path names a claims file: onedroid-claims*.jsonl. Only these Writes are kept.
func ClaimsFile(path string) bool {
	b := filepath.Base(path)
	return strings.HasPrefix(b, "onedroid-claims") && strings.HasSuffix(b, ".jsonl")
}

// reSubmitFile is a Bash command that is only `onedroid claims submit <file>`, on one line: the file plain, or quoted
// with nothing the shell fills in.
var reSubmitFile = regexp.MustCompile(`^\s*(?:\S*/)?onedroid\s+claims\s+submit\s+('[^'\n]+'|"[^"$` + "`" + `\\\n]+"|[^\s'"$` + "`" + `\\;&|<>()*?\[\]{}~]+)\s*$`)

// submittedFile returns the absolute path of the claims file a `onedroid claims submit <file>` command names (a relative
// one is taken from cwd, the call's folder), and whether the command is one.
func submittedFile(command, cwd string) (string, bool) {
	m := reSubmitFile.FindStringSubmatch(command)
	if m == nil {
		return "", false
	}
	p := m[1]
	if p[0] == '\'' || p[0] == '"' {
		p = p[1 : len(p)-1]
	}
	abs := filepath.IsAbs(p)
	if runtime.GOOS == "windows" { // /c/x is C:\x to Git Bash, which runs the command: never a path inside cwd
		if b, ok := shellcmd.BashAbs(p); ok {
			p, abs = b, true
		}
	}
	if !abs {
		if cwd == "" {
			return "", false
		}
		p = filepath.Join(cwd, p)
	}
	p = filepath.Clean(p)
	if !ClaimsFile(p) {
		return "", false
	}
	return p, true
}

func writtenDir(s Store, session string) string {
	return filepath.Join(s.Dir, "claims", fileKey(session)+".written")
}

func writtenPath(s Store, session, path string) string {
	return filepath.Join(writtenDir(s, session), writtenName(path))
}

// writtenName is the name of a claims Write's content in the session's .written folder: the SHA-256 of its path.
func writtenName(path string) string {
	h := sha256.Sum256([]byte(onePath(path)))
	return hex.EncodeToString(h[:])
}

// onePath is the one spelling of a claims file's path, with the links in its folder resolved. The Write, the submit call
// and the command each name the file in their own way, and on macOS /tmp and /private/tmp are one folder: compared as text,
// an honest submit was NOT received. The file itself is not resolved: a link is no claims file (claimsSubmit).
func onePath(path string) string {
	if path == "" {
		return ""
	}
	path = filepath.Clean(path)
	if dir, err := filepath.EvalSymlinks(filepath.Dir(path)); err == nil {
		return filepath.Join(dir, filepath.Base(path))
	}
	return path
}

// keepWritten keeps what a Write puts in a claims file, for the submit that names it. It makes claims/ and the
// session's .written folder in it when they are not there, each through the folder above held open, and writes
// nothing when either is a link or not a folder.
func keepWritten(s Store, session, path, content string) {
	claims, err := openClaims(s, true)
	if err != nil {
		return
	}
	defer claims.Close()
	w, err := makeDirIn(claims, fileKey(session)+".written")
	if err != nil {
		return
	}
	defer w.Close()
	_ = writeKeptIn(w, writtenName(path), []byte(content))
}

// written returns what the session's last Write put in the claims file at path ("" and false: no Write seen, or
// claims/ or its .written folder is not a folder of the store).
func written(s Store, session, path string) (string, bool) {
	claims, err := openClaims(s, false)
	if err != nil {
		return "", false
	}
	defer claims.Close()
	w, err := openDirIn(claims, fileKey(session)+".written")
	if err != nil {
		return "", false
	}
	defer w.Close()
	b, _, err := readKeptIn(w, writtenName(path))
	if err != nil {
		return "", false
	}
	return string(b), true
}

// keepClaimsWrite keeps, at a Write's PostToolUse, what it put in a claims file: only a Write that ran (not one the
// person refused or that failed: no PostToolUse then) makes the file the rows come from (the first check of #25).
func keepClaimsWrite(s Store, h payload) {
	if h.ToolName != "Write" {
		return
	}
	var in struct {
		FilePath string `json:"file_path"`
		Content  string `json:"content"`
	}
	if json.Unmarshal(h.ToolInput, &in) != nil || in.FilePath == "" {
		return
	}
	p := in.FilePath
	if !filepath.IsAbs(p) {
		if h.Cwd == "" {
			return
		}
		p = filepath.Join(h.Cwd, p)
	}
	if ClaimsFile(p) {
		keepWritten(s, h.SessionID, filepath.Clean(p), in.Content)
	}
}

// keepClaimsCall keeps, at a submit call's PreToolUse, the rows it hands over (from the heredoc, or from the Write the
// named file came from) until the command says whether it received them.
func keepClaimsCall(s Store, h payload) {
	if h.ToolName != "Bash" {
		return
	}
	var in struct {
		Command string `json:"command"`
	}
	if json.Unmarshal(h.ToolInput, &in) != nil {
		return
	}
	if rows, ok := submittedRows(in.Command); ok {
		keepPending(s, h.SessionID, rows, "", h.ToolUseID)
	} else if p, ok := submittedFile(in.Command, h.Cwd); ok {
		if rows, ok := written(s, h.SessionID, p); ok {
			keepPending(s, h.SessionID, strings.TrimSuffix(rows, "\n"), p, h.ToolUseID)
		}
	}
}
