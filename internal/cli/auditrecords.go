// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/OneDro1d/onedroid-indie/internal/claimcheck"
	"github.com/OneDro1d/onedroid-indie/internal/recorder"
)

// An answered line of witness.jsonl counts for what the signed record kept beside it says (RUN/records/<id>.json), as at the
// turn end (readRemoteCache): the file is text that anything here can write. Both the witness step and the report read it so.
//
// Not signed, and taken from the line: what the call cost, the share link, the notes, and what the question was asked over: the
// evidence of a judgement (the line's fingerprint is of the run's own bytes, the record has the sha256 of what was sent), the
// text a quote was looked for in, and the saved text a page was compared with.

// notCounted stands in the report where the outcome of an answer would, when the answer does not count.
const notCounted = "NOT COUNTED"

// knownWitnesses are the key lists of every witness known here: OneDroid's own, and those a person took. A run does not say
// which one answered it; its records do.
func knownWitnesses(s recorder.Store) []*claimcheck.KeyList {
	var out []*claimcheck.KeyList
	own := map[string]bool{}
	for _, host := range claimcheck.BuiltinHosts() {
		addr := "https://" + host + "/mcp"
		out = append(out, witnessKeys(s, addr))
		own[filepath.Base(witnessKeysPath(s, addr))] = true
	}
	files, _ := os.ReadDir(filepath.Join(remoteDir(s), "keys"))
	for _, f := range files {
		if own[f.Name()] || filepath.Ext(f.Name()) != ".json" {
			continue
		}
		// a private witness cannot answer in the name of one of OneDroid's (acceptWitness)
		if l := readWitnessChain(filepath.Join(remoteDir(s), "keys", f.Name()), nil); l != nil && !claimcheck.IsBuiltinWitness(l.Witness) {
			out = append(out, l)
		}
	}
	return out
}

// readRunRecord is the run's copy of a signed record.
func readRunRecord(runDir, id string) ([]byte, error) {
	if !reRecordID.MatchString(id) {
		return nil, errors.New("it names no signed record")
	}
	f, err := openRunFile(runDir, "records", id+".json", maxRecordCopy)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, errors.New("the run has no copy of its signed record")
	}
	if err != nil {
		return nil, fmt.Errorf("the run's copy of its signed record cannot be read: %v", err)
	}
	defer f.Close()
	return io.ReadAll(io.LimitReader(f, maxRecordCopy))
}

// signedLine is an answered line with everything the witness signed read from the signed record, or why it does not count.
func signedLine(runDir string, l witnessLine, known []*claimcheck.KeyList) (witnessLine, error) {
	kept, err := readRunRecord(runDir, l.RecordID)
	if err != nil {
		return l, err
	}
	who := claimcheck.WitnessOf(kept)
	err = fmt.Errorf("its signed record is of a witness whose keys are not known here (%q)", cutRunes(who, 80))
	var r claimcheck.Result
	var c claimcheck.JudgedClaim
	for _, keys := range known {
		if keys.Witness != who {
			continue
		}
		if r, c, err = keys.ReadRecord(kept); err == nil {
			break
		}
	}
	if err != nil {
		return l, err
	}
	switch {
	case r.RecordID != l.RecordID:
		return l, errors.New("the run's copy of its signed record is another record")
	case c.Method != l.Method:
		return l, fmt.Errorf("its signed record is of a %q check", cutRunes(c.Method, 40))
	case l.Page != "" && !slices.Contains(c.URLs, l.Page):
		return l, errors.New("its signed record is about another page")
	case l.Page != "" && !c.Assertion: // a page is only ever asked whether it is as saved, or live
		return l, errors.New("its signed record answers the opposite question")
	}
	l.Outcome, l.Finding, l.Statement = r.Outcome, firstNonEmpty(r.Finding, r.Reason), r.Statement
	l.Assertion, l.MethodVersion, l.ObservationIDs = c.Assertion, r.MethodVersion, r.Observations
	if l.ObservationIDs == nil {
		l.ObservationIDs = []string{}
	}
	switch c.Method { // the words that were asked, so an answer about others is not taken for this claim's
	case "judge.supports":
		l.Text = c.Statement
	case "quote.in-source":
		l.Text, _ = c.Params["quote"].(string)
	}
	return l, nil
}

// signedLines reads every answer from its signed record, for the report. One that does not count keeps its place and says why,
// what was paid for it and the link to the record; nothing of what it said is shown.
func signedLines(runDir string, lines []witnessLine, known []*claimcheck.KeyList) []witnessLine {
	out := slices.Clone(lines)
	for i, l := range out {
		if !l.answered() {
			continue
		}
		n, err := signedLine(runDir, l, known)
		if err != nil {
			n.Outcome, n.Finding, n.Note = notCounted, "", ""
			n.Statement = strings.TrimPrefix(err.Error(), "the claim witness's answer was not taken: ") + "; run onedroid audit witness again"
		}
		out[i] = n
	}
	return out
}
