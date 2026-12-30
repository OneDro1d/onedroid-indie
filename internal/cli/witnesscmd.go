// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"bufio"
	"crypto/ed25519"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/OneDro1d/onedroid-indie/claimrecord"
	"github.com/OneDro1d/onedroid-indie/internal/claims"
	"github.com/OneDro1d/onedroid-indie/internal/passlist"
	"github.com/OneDro1d/onedroid-indie/internal/recorder"
	"github.com/OneDro1d/onedroid-indie/internal/witness"
	"github.com/OneDro1d/onedroid-indie/record"
)

// witnessIn is where the interactive witness reads its answers; a test swaps it.
var witnessIn io.Reader = os.Stdin

// witnessCmd is the witness step of the OneDroid claims process (VR-I11,
// VR-I13; claims-standard SPEC.md 4b, 3a):
//
//	onedroid witness [session] [--seq N] [--dir D]       each claim of a turn end's block, with its evidence
//	onedroid witness [session] [--seq N] --name NAME [--model human] [--method TEXT]
//	                 [--decisions FILE|-] [--key ~/.ssh/id_ed25519 --identity you@example.com]
//
// Without --decisions it asks, claim by claim, on stdin. The witness file goes beside the block
// (recorder.WitnessDir). With --key it is signed (ssh-keygen -Y sign -n claims-snapshot, the format's
// line); without, it is unsigned and shown everywhere as a claim, not a decision. The key must not be
// this machine's pass-list key, the agent's enrolled key (VR-I11).
func witnessCmd(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("witness", flag.ContinueOnError)
	fs.SetOutput(stderr)
	seq := fs.Int64("seq", -1, "the turn end (its Stop sequence, from `onedroid claims`; default the newest block)")
	dir := fs.String("dir", ".", "the folder file pointers are read from")
	name := fs.String("name", "", "the witness's name: lowercase letters, digits, hyphens (e.g. alice, reviewer-agent)")
	model := fs.String("model", "human", "\"human\", or the model a witnessing agent runs")
	method := fs.String("method", "", "how the evidence was read (default: says the kit showed each pointer)")
	decisions := fs.String("decisions", "", "decisions as JSON lines ({id, verdict, confidence, on:{proofs:[0-based]}, note}), or - for stdin")
	key := fs.String("key", "", "an SSH private key to sign with (its .pub beside it), e.g. the one GitHub shows for you")
	identity := fs.String("identity", "", "the signer's identity in allowed_signers: an email address or a hyphenated name")
	var rest []string
	for len(args) > 0 {
		if err := fs.Parse(args); err != nil {
			return 2
		}
		args = fs.Args()
		if len(args) > 0 {
			rest = append(rest, args[0])
			args = args[1:]
		}
	}
	if len(rest) > 1 || (*key == "") != (*identity == "") {
		fmt.Fprintln(stderr, "usage: onedroid witness [session] [--seq N] [--dir D] [--name NAME [--model M] [--method TEXT] [--decisions FILE|-] [--key PATH --identity ID]]")
		return 2
	}
	s := recorder.Store{Dir: recorder.Home()}
	session, line, err := findBlock(s, rest, *seq, stderr)
	if err != nil {
		fmt.Fprintln(stderr, "onedroid witness:", err)
		return 1
	}
	if witness.SHA256([]byte(*line.Block)) != line.SHA256 {
		fmt.Fprintln(stderr, "onedroid witness: the stored block no longer matches the sha256 recorded with it: refused (onedroid claims shows it)")
		return 1
	}
	cs := claims.Rows(*line.Block)
	if len(cs) == 0 {
		fmt.Fprintln(stderr, "onedroid witness: the block holds no claim with an id")
		return 1
	}
	entries, unsigned, recordWhy := recorder.SplitEntries(s, session)
	for _, e := range unsigned {
		if e.Kind == record.KindToolFailure { // against the call, never for it
			entries = append(entries, e)
		}
	}
	fmt.Fprintf(stdout, "Session %s, turn end #%d: %d claim(s); the auditor's part is sha256 %s.\n", session, line.Sequence, len(cs), line.SHA256)
	// what the format check found in the auditor's part, before anyone decides
	fmt.Fprintf(stdout, "The block as written: %d row(s), %d valid.\n", line.Rows, line.Valid)
	for _, p := range line.Problems {
		fmt.Fprintln(stdout, "  problem: "+p)
	}
	if recordWhy != "" {
		fmt.Fprintf(stdout, "Warning: %s. %d entries are not covered by a signature that verifies and are not taken as evidence. Others may be missing.\n", recordWhy, len(unsigned))
	}
	if *name == "" {
		for _, c := range cs {
			showClaim(stdout, c, *dir, entries, unsigned, line.Sequence)
		}
		fmt.Fprintln(stdout, "\nDecide with: onedroid witness --seq", line.Sequence, "--name <you> [--key ~/.ssh/id_ed25519 --identity <you@example.com>]")
		return 0
	}
	started := time.Now().UTC()
	var rows []witness.Row
	if *decisions != "" {
		rows, err = readDecisions(*decisions)
	} else {
		rows, err = askDecisions(cs, *dir, entries, unsigned, stdout, line.Sequence)
	}
	if err != nil {
		fmt.Fprintln(stderr, "onedroid witness:", err)
		return 1
	}
	viaTranscript := noteTranscriptEvidence(rows, cs, entries, line.Sequence)
	if len(viaTranscript) > 0 {
		fmt.Fprintf(stdout, "\nNote: the decision for %s rests on a command read from Claude Code's transcript on this machine, not the signed record; the witness note says so.\n", strings.Join(viaTranscript, ", "))
	}
	unmatched := noteUnmatchedCommands(rows, cs, entries, line.Sequence)
	if len(unmatched) > 0 {
		fmt.Fprintf(stdout, "\nWarning: the decision for %s rests on a command the kit found no matching record entry for; the witness note says so.\n", strings.Join(unmatched, ", "))
	}
	caveated := noteCaveatCommands(rows, cs, entries, line.Sequence)
	for _, c := range caveated {
		fmt.Fprintf(stdout, "\nWarning: the decision for %s rests on a command the record does not prove ran as claimed; the witness note says so.\n", c)
	}
	noteRecordState(rows, cs, recordWhy)
	if *method == "" {
		if len(viaTranscript) == 0 {
			*method = "the kit showed each claim with its evidence pointers (file lines from the folder given with --dir, the session record's rows, and for a command pointer the tool calls it matched in the record, saying where it found none); the witness decided"
		} else {
			*method = "the kit showed each claim with its evidence pointers (file lines from the folder given with --dir; session record entries, saying where it found none, except that for " +
				strings.Join(viaTranscript, ", ") + " the command evidence came from Claude Code's transcript on this machine, not the signed record); the witness decided"
		}
	}
	h := witness.Header{Witness: *name, Model: *model, Method: *method, Over: witness.Over{File: "audit.jsonl", SHA256: line.SHA256},
		StartedAt: started, FinishedAt: time.Now().UTC()}
	want := make([]witness.Claim, len(cs))
	for i, c := range cs {
		want[i] = witness.Claim{ID: c.ID, Evidence: len(c.Evidence)}
	}
	if p := witness.Check(h, rows, line.SHA256, want); len(p) > 0 {
		fmt.Fprintln(stderr, "onedroid witness: the decisions do not hold:\n  "+strings.Join(p, "\n  "))
		return 1
	}
	raw, err := witness.Build(h, rows)
	if err != nil {
		fmt.Fprintln(stderr, "onedroid witness:", err)
		return 1
	}
	wd := recorder.WitnessDir(s, session, line.Sequence)
	file := filepath.Join(wd, *name+".jsonl")
	if _, err := os.Stat(file); err == nil {
		fmt.Fprintf(stderr, "onedroid witness: %s already decided this block; a witness file is never replaced (use another --name)\n", *name)
		return 1
	}
	var sig []byte
	var signer witness.Signer
	signedLine := witness.SignedLine(*name, witness.SHA256(raw), line.SHA256)
	if *key != "" {
		if passlist.IsKeyFile(s.Dir, *key) { // the key file itself: no .pub beside it (Argus I-2)
			fmt.Fprintln(stderr, "onedroid witness: that key is this machine's pass-list key, the agent's enrolled key: the witness is never the auditor (VR-I11)")
			return 1
		}
		signer, err = witness.ReadSigner(*key, *identity)
		if err != nil {
			fmt.Fprintln(stderr, "onedroid witness:", err)
			return 1
		}
		if k, _, kerr := passlist.LoadOrCreateKey(s.Dir); kerr == nil {
			if pub, herr := hex.DecodeString(k.Public()); herr == nil && signer.SameKey(ed25519.PublicKey(pub)) {
				fmt.Fprintln(stderr, "onedroid witness: that key is this machine's pass-list key, the agent's enrolled key: the witness is never the auditor (VR-I11)")
				return 1
			}
		}
		if sig, err = witness.Sign(*key, signedLine); err != nil {
			fmt.Fprintln(stderr, "onedroid witness:", err)
			return 1
		}
	}
	if err := os.MkdirAll(wd, 0o700); err != nil {
		fmt.Fprintln(stderr, "onedroid witness:", err)
		return 1
	}
	if err := writeNewFile(file, raw); err != nil {
		fmt.Fprintln(stderr, "onedroid witness:", err)
		return 1
	}
	counts := map[string]int{}
	for _, r := range rows {
		counts[r.Verdict]++
	}
	fmt.Fprintf(stdout, "\nWitness file: %s (sha256 %s)\n  %d evidenced, %d contradicted, %d no evidence, %d on request, %d withdrawn, %d missing claim(s)\n",
		file, witness.SHA256(raw), counts[witness.Evidenced], counts[witness.Contradicted], counts[witness.NoEvidence], counts[witness.OnRequest],
		counts[witness.Withdrawn], counts[witness.Missing])
	if sig == nil {
		fmt.Fprintln(stdout, "  UNSIGNED: until signed this file is a claim, not a decision (sign with --key and --identity under a new --name).")
		return 0
	}
	if err := saveSignature(wd, *name, raw, signedLine, signer, sig); err != nil {
		fmt.Fprintln(stderr, "onedroid witness: the signature could not be saved:", err)
		return 1
	}
	fmt.Fprintf(stdout, "  Signed as %s (%s) over: %s\n", signer.Identity, signer.KeyID, signedLine)
	return 0
}

// noteTranscriptEvidence adds a statement to the note of every decision that rests on a command pointer matched only in
// Claude Code's transcript (the part of a command after the record's cut), which is not the signed record. The note is
// the claims standard's free-text field of the witness entry; the statement is signed with the rest of the witness
// part. It returns the ids of the claims it marked.
func noteTranscriptEvidence(rows []witness.Row, cs []claims.Claim, entries []recordEntry, upTo int64) []string {
	byID := map[string]claims.Claim{}
	for _, c := range cs {
		byID[c.ID] = c
	}
	var marked []string
	for i := range rows {
		c, ok := byID[rows[i].ID]
		if !ok || rows[i].On == nil {
			continue
		}
		var ptrs []string
		for _, ix := range append(append([]int{}, rows[i].On.Proofs...), rows[i].On.Counter...) {
			if ix < 0 || ix >= len(c.Evidence) {
				continue
			}
			var p struct {
				Command string `json:"command"`
			}
			json.Unmarshal(c.Evidence[ix], &p)
			if transcriptOnly(entries, p.Command, upTo) {
				ptrs = append(ptrs, strconv.Itoa(ix+1))
			}
		}
		if len(ptrs) == 0 {
			continue
		}
		stmt := fmt.Sprintf("[evidence pointer %s rests on a command read from Claude Code's transcript on this machine, not the signed record: the record keeps only the first %d characters of a command]",
			strings.Join(ptrs, ", "), recordCut)
		rows[i].Note = strings.TrimSpace(rows[i].Note + " " + stmt)
		marked = append(marked, rows[i].ID)
	}
	return marked
}

// decidingPointers are the evidence pointers a decision rests on: the proofs of an EVIDENCED one, the counter pointers
// of a CONTRADICTED one. A signed note must not read as if the record proved a command ran as cited whichever way the
// decision went.
func decidingPointers(r witness.Row) []int {
	switch r.Verdict {
	case witness.Evidenced:
		return r.On.Proofs
	case witness.Contradicted:
		return r.On.Counter
	}
	return nil
}

// noteUnmatchedCommands adds a statement to the note of every EVIDENCED or CONTRADICTED decision that rests on a command pointer the kit
// matched to no entry of the session record (not even with a caveat). The witness may know better than the kit, but the
// signed note must not read as if the kit had found the command. It returns the ids of the claims it marked, with the
// numbers of the pointers.
func noteUnmatchedCommands(rows []witness.Row, cs []claims.Claim, entries []recordEntry, upTo int64) []string {
	byID := map[string]claims.Claim{}
	for _, c := range cs {
		byID[c.ID] = c
	}
	var marked []string
	for i := range rows {
		c, ok := byID[rows[i].ID]
		if !ok || rows[i].On == nil {
			continue
		}
		var ptrs, why []string
		for _, ix := range decidingPointers(rows[i]) {
			if ix < 0 || ix >= len(c.Evidence) {
				continue
			}
			var p struct {
				Command string `json:"command"`
			}
			json.Unmarshal(c.Evidence[ix], &p)
			if p.Command == "" {
				continue
			}
			if ev := gatherCommandEvidence(entries, p.Command, upTo); len(ev.hits) == 0 {
				ptrs = append(ptrs, strconv.Itoa(ix+1))
				if len(ev.refused) > 0 {
					why = append(why, fmt.Sprintf("pointer %d: the only match, record #%d, was a call the kit refused: it was refused and did not run", ix+1, ev.refused[0].Sequence))
				}
				if len(ev.later) > 0 {
					why = append(why, fmt.Sprintf("pointer %d: the only match, record #%d, %s", ix+1, ev.later[0].Sequence, laterNote))
				}
			}
		}
		if len(ptrs) == 0 {
			continue
		}
		stmt := fmt.Sprintf("[evidence pointer %s is a command: the kit found no matching record entry for it (the witness decided without one)]", strings.Join(ptrs, ", "))
		if len(why) > 0 {
			stmt += " [" + strings.Join(why, "; ") + "]"
		}
		rows[i].Note = strings.TrimSpace(rows[i].Note + " " + stmt)
		shownPtrs := "pointer " + strings.Join(ptrs, ", ")
		if len(why) > 0 {
			shownPtrs += ": " + strings.Join(why, "; ")
		}
		marked = append(marked, fmt.Sprintf("%s (%s)", rows[i].ID, shownPtrs))
	}
	return marked
}

// noteRecordState adds what is wrong with the record as a whole to the note of every EVIDENCED or CONTRADICTED decision
// that rests on a pointer into it (a command, a test or a record row): the witness file is signed and read without the
// warning the witness saw.
func noteRecordState(rows []witness.Row, cs []claims.Claim, why string) {
	if why == "" {
		return
	}
	byID := map[string]claims.Claim{}
	for _, c := range cs {
		byID[c.ID] = c
	}
	for i := range rows {
		c, ok := byID[rows[i].ID]
		if !ok || rows[i].On == nil {
			continue
		}
		for _, ix := range decidingPointers(rows[i]) {
			if ix < 0 || ix >= len(c.Evidence) {
				continue
			}
			var p pointer
			json.Unmarshal(c.Evidence[ix], &p)
			if p.File == "" && (p.Command != "" || p.Test != "" || p.Record != "") {
				rows[i].Note = strings.TrimSpace(rows[i].Note + " [the session's record: " + why + "]")
				break
			}
		}
	}
}

// noteCaveatCommands adds a statement to the note of every EVIDENCED or CONTRADICTED decision that rests on a command pointer whose best
// match in the record is a caveat (it may not have run, or not as cited): the record does not prove it ran as claimed,
// and the signed note says so, naming the caveat. It returns the ids of the claims it marked, with the pointer numbers
// and the caveats.
func noteCaveatCommands(rows []witness.Row, cs []claims.Claim, entries []recordEntry, upTo int64) []string {
	byID := map[string]claims.Claim{}
	for _, c := range cs {
		byID[c.ID] = c
	}
	var marked []string
	for i := range rows {
		c, ok := byID[rows[i].ID]
		if !ok || rows[i].On == nil {
			continue
		}
		var stmts, shown []string
		for _, ix := range decidingPointers(rows[i]) {
			if ix < 0 || ix >= len(c.Evidence) {
				continue
			}
			var p struct {
				Command string `json:"command"`
			}
			json.Unmarshal(c.Evidence[ix], &p)
			if p.Command == "" {
				continue
			}
			ev := gatherCommandEvidence(entries, p.Command, upTo)
			if len(ev.hits) == 0 {
				continue
			}
			best := ev.hits[0].m.Notes
			for _, h := range ev.hits[1:] {
				if len(h.m.Notes) < len(best) {
					best = h.m.Notes
				}
			}
			if len(best) == 0 {
				continue
			}
			why := strings.Join(best, "; ")
			stmts = append(stmts, fmt.Sprintf("[evidence pointer %d is a command: the record does not prove it ran as claimed: %s]", ix+1, why))
			shown = append(shown, fmt.Sprintf("pointer %d: %s", ix+1, why))
		}
		if len(stmts) == 0 {
			continue
		}
		rows[i].Note = strings.TrimSpace(rows[i].Note + " " + strings.Join(stmts, " "))
		marked = append(marked, fmt.Sprintf("%s (%s)", rows[i].ID, strings.Join(shown, " | ")))
	}
	return marked
}

// findBlock picks a session (named, or the newest) and a turn end with a kept block (--seq, or the newest). What it
// skipped on the way (a newer block that was withheld) it says on notes.
func findBlock(s recorder.Store, rest []string, seq int64, notes io.Writer) (string, recorder.ClaimsLine, error) {
	var session string
	if len(rest) == 1 {
		ss, err := recorder.Find(s, rest[0])
		if err != nil {
			return "", recorder.ClaimsLine{}, err
		}
		session = ss.ID
	} else {
		list, err := recorder.Sessions(s)
		if err != nil || len(list) == 0 {
			return "", recorder.ClaimsLine{}, errors.New("no recorded sessions")
		}
		sort.Slice(list, func(i, j int) bool { return list[i].Last.After(list[j].Last) })
		session = list[0].ID
	}
	ls, err := recorder.Claims(s, session)
	if err != nil {
		return "", recorder.ClaimsLine{}, err
	}
	var withheld *recorder.ClaimsLine
	for i := len(ls) - 1; i >= 0; i-- {
		if seq >= 0 && ls[i].Sequence != seq {
			continue
		}
		if ls[i].Block != nil {
			if withheld != nil {
				// the newest block was withheld: never show an older one as if it were the newest
				fmt.Fprintf(notes, "note: turn end #%d (newer) wrote a claims block (sha256 %s) that was withheld: %s; showing turn end #%d, the newest kept block\n",
					withheld.Sequence, withheld.SHA256, withheld.Withheld, ls[i].Sequence)
			}
			return session, ls[i], nil
		}
		if ls[i].Found && ls[i].Withheld != "" && withheld == nil {
			withheld = &ls[i]
		}
	}
	// a block the agent wrote but the kit kept as a hash only (it held a credential) cannot be witnessed: say so
	if withheld != nil {
		return "", recorder.ClaimsLine{}, fmt.Errorf("turn end #%d of session %s wrote a claims block (sha256 %s), but it was withheld: %s; there are no bytes to witness",
			withheld.Sequence, session, withheld.SHA256, withheld.Withheld)
	}
	if seq >= 0 {
		return "", recorder.ClaimsLine{}, fmt.Errorf("turn end #%d of session %s holds no kept claims block", seq, session)
	}
	return "", recorder.ClaimsLine{}, fmt.Errorf("session %s holds no kept claims block (onedroid claims). Claims are asked for only while the ask is on (`onedroid init --claude` turns it on; `onedroid claims ask off` turns it off), so an agent may end a session without one: turn asking on with `onedroid claims ask on` (every session) or `onedroid claims ask on --session` (one session), then work again", session)
}

var reCount = regexp.MustCompile(`^\s*$`)

// showClaim prints a claim and what each evidence pointer leads to on this machine. unsigned are the record's entries that
// no signature covers: named, never shown as evidence.
func showClaim(w io.Writer, c claims.Claim, dir string, entries, unsigned []recordEntry, upTo int64) {
	fmt.Fprintf(w, "\n%s [%s] %s\n", c.ID, c.Kind, c.Text)
	for i, e := range c.Evidence {
		fmt.Fprintf(w, "  evidence %d: %s\n", i+1, string(e))
		var p struct {
			File    string `json:"file"`
			Line    int    `json:"line"`
			Test    string `json:"test"`
			Command string `json:"command"`
			Record  string `json:"record"`
		}
		json.Unmarshal(e, &p)
		switch {
		case p.File != "":
			fmt.Fprintf(w, "    %s\n", fileLine(dir, p.File, p.Line))
		case p.Record != "":
			fmt.Fprintf(w, "    %s\n", recordRow(entries, unsigned, p.Record))
		case p.Command != "" || p.Test != "":
			showCommandEvidence(w, entries, p.Command, p.Test, upTo)
			for _, e := range unsigned {
				if e.Kind == record.KindToolCall && namesPointer(e, p.Command, p.Test) {
					fmt.Fprintf(w, "    record #%d has it, but no signature that verifies covers that entry: it is no evidence\n", e.Sequence)
				}
			}
		}
	}
}

type recordEntry = record.Entry

// cutPrefixMin is the least command text a cut summary must keep before its start may match a claimed command.
const cutPrefixMin = 40

// namesCommand says whether a tool call's summary names a claimed command. The recorder folds runs of white space
// to one space and keeps at most 200 characters of a command, ending a longer one with "…" (recorder.oneLine), so
// the command is folded the same way, and a cut summary matches a command that starts with the text it kept
// (a pilot run: a `git hash-object <two paths> | sha256sum` was cut and never matched). cut reports that case.
// In full text mode (`onedroid text full`) a command is not cut (unless past recorder.FullTextRunes), so the first
// test, the whole folded command inside the summary, finds it and cut stays false. In hash mode the summary holds
// no command text, so none is found.
func namesCommand(summary, command string) (found, cut bool) {
	c := strings.Join(strings.Fields(command), " ")
	if c == "" {
		return false, false
	}
	if strings.Contains(summary, c) {
		return true, false
	}
	kept, ok := strings.CutSuffix(summary, "…")
	if !ok {
		return false, false
	}
	// the command text starts after a "<tool>: " (or "refused: <tool>: "): try each
	for i := strings.Index(kept, ": "); i >= 0; {
		start := kept[i+2:]
		if utf8.RuneCountInString(start) >= cutPrefixMin && strings.HasPrefix(c, start) {
			return true, true
		}
		j := strings.Index(start, ": ")
		if j < 0 {
			break
		}
		i += 2 + j
	}
	return false, false
}

// fileLine shows line n of a file pointer, read exactly as the bundle reads it: a path inside dir (relative, or
// absolute and inside), symlinks followed only while they stay inside. Anything else is never read, so a witnessing
// agent's transcript cannot carry what a pointer names outside the repository.
func fileLine(dir, p string, n int) string {
	rel, ok := claimrecord.Resolve(dir, p)
	if !ok {
		return "not read: " + p + " is not a path inside " + dir
	}
	path := filepath.Join(dir, filepath.FromSlash(rel))
	b, err := claimrecord.ReadInside(dir, rel)
	switch {
	case errors.Is(err, os.ErrNotExist):
		return "file not found here: " + path
	case err != nil:
		return "not read: " + p + ": " + err.Error()
	}
	lines := strings.Split(string(b), "\n")
	if n < 1 || n > len(lines) {
		return fmt.Sprintf("%s has %d line(s), no line %d", path, len(lines), n)
	}
	return fmt.Sprintf("%s:%d: %s", path, n, lines[n-1])
}

// namesPointer says whether a tool call is one that a command or test pointer means.
func namesPointer(e recordEntry, command, test string) bool {
	if command != "" {
		return matchCommandDetail(e.Summary, command, false).Found
	}
	found, _ := namesCommand(e.Summary, test)
	return found
}

func recordRow(entries, unsigned []recordEntry, ref string) string {
	i := strings.LastIndex(ref, "#")
	n, err := strconv.ParseInt(ref[i+1:], 10, 64)
	if i < 0 || err != nil {
		return "not a <session>#<sequence> pointer"
	}
	for _, e := range unsigned {
		if e.Sequence == n && strings.HasPrefix(e.SessionID, ref[:i]) {
			return fmt.Sprintf("record #%d: no signature that verifies covers it: it is no evidence (onedroid sessions verify)", e.Sequence)
		}
	}
	for _, e := range entries {
		if e.Sequence == n && strings.HasPrefix(e.SessionID, ref[:i]) {
			return fmt.Sprintf("record #%d (%s): %s", e.Sequence, e.Kind, e.Summary)
		}
	}
	return "no such row in this session's record (another session's pointer: onedroid show " + ref[:i] + ")"
}

// readDecisions reads decisions as JSON lines; graded_at is set now when absent.
func readDecisions(path string) ([]witness.Row, error) {
	var r io.Reader = witnessIn
	if path != "-" {
		f, err := os.Open(path)
		if err != nil {
			return nil, err
		}
		defer f.Close()
		r = f
	}
	var rows []witness.Row
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 1<<20), 1<<20)
	for n := 1; sc.Scan(); n++ {
		if reCount.MatchString(sc.Text()) {
			continue
		}
		var row witness.Row
		d := json.NewDecoder(strings.NewReader(sc.Text()))
		d.DisallowUnknownFields()
		if err := d.Decode(&row); err != nil {
			return nil, fmt.Errorf("decisions line %d: %v", n, err)
		}
		if row.GradedAt.IsZero() {
			row.GradedAt = time.Now().UTC()
		}
		if row.On != nil && row.On.Counter == nil {
			row.On.Counter = []int{}
		}
		rows = append(rows, row)
	}
	return rows, sc.Err()
}

// askDecisions asks a person claim by claim on stdin.
func askDecisions(cs []claims.Claim, dir string, entries, unsigned []recordEntry, w io.Writer, upTo int64) ([]witness.Row, error) {
	in := bufio.NewScanner(witnessIn)
	ask := func(q string) (string, error) {
		fmt.Fprint(w, q)
		if !in.Scan() {
			return "", errors.New("stdin ended before every claim was decided: nothing was written")
		}
		return strings.TrimSpace(in.Text()), nil
	}
	verdicts := map[string]string{"e": witness.Evidenced, "c": witness.Contradicted, "n": witness.NoEvidence, "r": witness.OnRequest,
		"w": witness.Withdrawn}
	var rows []witness.Row
	for _, c := range cs {
		showClaim(w, c, dir, entries, unsigned, upTo)
		var v string
		for v == "" {
			a, err := ask("  verdict? [e]videnced [c]ontradicted [n]o evidence [r] on request [w]ithdrawn: ")
			if err != nil {
				return nil, err
			}
			v = verdicts[strings.ToLower(a)]
		}
		on := &witness.On{Proofs: []int{}, Counter: []int{}}
		if v == witness.Evidenced || v == witness.Contradicted {
			q := "  which evidence pointer(s) show it? 1 to %d, comma-separated (Enter: all): "
			if v == witness.Contradicted {
				q = "  which evidence pointer(s) show the opposite? 1 to %d, comma-separated (Enter: all): "
			}
			a, err := ask(fmt.Sprintf(q, len(c.Evidence)))
			if err != nil {
				return nil, err
			}
			var picked []int
			if a == "" {
				for i := range c.Evidence {
					picked = append(picked, i)
				}
			} else {
				for _, f := range strings.Split(a, ",") {
					n, err := strconv.Atoi(strings.TrimSpace(f))
					if err != nil {
						return nil, fmt.Errorf("%s: %q is not a pointer number", c.ID, f)
					}
					picked = append(picked, n-1)
				}
			}
			// SPEC 4b, Indie shape: EVIDENCED rests on on.proofs, CONTRADICTED on on.counter
			if v == witness.Contradicted {
				on.Counter = picked
			} else {
				on.Proofs = picked
			}
		}
		conf := "high"
		a, err := ask("  confidence? [h]igh [l]ow (Enter: high): ")
		if err != nil {
			return nil, err
		}
		if strings.HasPrefix(strings.ToLower(a), "l") {
			conf = "low"
		}
		note, err := ask("  note (what you saw): ")
		if err != nil {
			return nil, err
		}
		rows = append(rows, witness.Row{ID: c.ID, Verdict: v, Confidence: conf, On: on, Note: note, GradedAt: time.Now().UTC()})
	}
	return rows, nil
}

// witnessInfo is what `onedroid claims` says of one witness file (VR-I13: unsigned is a claim).
type witnessInfo struct {
	Name     string         `json:"name"`
	SHA256   string         `json:"sha256"`
	Verdicts map[string]int `json:"verdicts"`
	Status   string         `json:"status"` // "signed, verifies" | "UNSIGNED: a claim, not a decision" | "SIGNATURE FAILS: …" | "NOT OVER THIS BLOCK"
	Signer   string         `json:"signer,omitempty"`
}

// witnesses reads the witness files of one block and checks each signature against allowed_signers.
func witnesses(wd, auditSHA string) []witnessInfo {
	files, _ := filepath.Glob(filepath.Join(wd, "*.jsonl"))
	sort.Strings(files)
	var sigs []witness.Signature
	if b, err := os.ReadFile(filepath.Join(wd, "signatures.json")); err == nil {
		json.Unmarshal(b, &sigs)
	}
	allowed, _ := os.ReadFile(filepath.Join(wd, "allowed_signers"))
	var out []witnessInfo
	for _, f := range files {
		raw, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		name := strings.TrimSuffix(filepath.Base(f), ".jsonl")
		wi := witnessInfo{Name: name, SHA256: witness.SHA256(raw), Verdicts: map[string]int{}, Status: "UNSIGNED: a claim, not a decision"}
		h, rows, err := witness.Parse(raw)
		if err != nil {
			wi.Status = "UNREADABLE: " + err.Error()
			out = append(out, wi)
			continue
		}
		for _, r := range rows {
			wi.Verdicts[r.Verdict]++
		}
		if h.Over.SHA256 != auditSHA {
			wi.Status = "NOT OVER THIS BLOCK: it names audit.jsonl sha256 " + h.Over.SHA256
			out = append(out, wi)
			continue
		}
		for _, s := range sigs {
			if s.File != "witness/"+name+".jsonl" {
				continue
			}
			wi.Signer = s.Signer.Identity + " (" + s.Signer.KeyID + ")"
			line := witness.SignedLine(name, wi.SHA256, auditSHA)
			sig, rerr := os.ReadFile(filepath.Join(wd, name+".jsonl.sig"))
			switch {
			case s.SHA256 != wi.SHA256 || s.Line != line:
				wi.Status = "SIGNATURE FAILS: the file changed after it was signed"
			case rerr != nil:
				wi.Status = "SIGNATURE FAILS: no signature file"
			default:
				if err := witness.Verify(string(allowed), s.Signer.Identity, line, sig); err != nil {
					wi.Status = "SIGNATURE FAILS: " + err.Error()
				} else {
					wi.Status = "signed, verifies"
				}
			}
		}
		out = append(out, wi)
	}
	return out
}

func writeNewFile(path string, b []byte) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	if _, err := f.Write(b); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

// saveSignature writes <name>.jsonl.sig, adds the signer to allowed_signers and appends signatures.json.
func saveSignature(wd, name string, raw []byte, line string, signer witness.Signer, sig []byte) error {
	if err := writeNewFile(filepath.Join(wd, name+".jsonl.sig"), sig); err != nil {
		return err
	}
	as := filepath.Join(wd, "allowed_signers")
	have, _ := os.ReadFile(as)
	if !strings.Contains(string(have), signer.AllowedSigners()) {
		if err := os.WriteFile(as, append(have, []byte(signer.AllowedSigners())...), 0o600); err != nil {
			return err
		}
	}
	sp := filepath.Join(wd, "signatures.json")
	var sigs []witness.Signature
	if b, err := os.ReadFile(sp); err == nil {
		json.Unmarshal(b, &sigs)
	}
	sigs = append(sigs, witness.Signature{Role: "witness", File: "witness/" + name + ".jsonl", SHA256: witness.SHA256(raw), Line: line,
		Signer: signer, SignedAt: time.Now().UTC().Truncate(time.Second), Signature: "witness/" + name + ".jsonl.sig"})
	b, _ := json.MarshalIndent(sigs, "", " ")
	return os.WriteFile(sp, append(b, '\n'), 0o600)
}
