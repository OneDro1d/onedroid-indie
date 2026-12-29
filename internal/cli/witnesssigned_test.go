// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/OneDro1d/onedroid-indie/record"
)

// recordFile is the one session's file in the test's home that ends in suffix.
func recordFile(t *testing.T, suffix string) string {
	t.Helper()
	files, _ := filepath.Glob(filepath.Join(os.Getenv("VALOR_HOME"), "sessions", "*"+suffix))
	for _, f := range files {
		if suffix != ".jsonl" || !strings.HasSuffix(f, ".manifests.jsonl") {
			return f
		}
	}
	t.Fatalf("no %s file", suffix)
	return ""
}

// appendUnsigned adds an entry to the record without a signature line, as a program other than the kit would.
func appendUnsigned(t *testing.T, change func(e *record.Entry)) int64 {
	t.Helper()
	p := recordFile(t, ".jsonl")
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	var call, last record.Entry
	for _, l := range bytes.Split(bytes.TrimSpace(b), []byte("\n")) {
		if err := json.Unmarshal(l, &last); err != nil {
			t.Fatal(err)
		}
		if last.Kind == record.KindToolCall {
			call = last
		}
	}
	call.Sequence = last.Sequence + 1
	change(&call)
	out, _ := json.Marshal(call)
	if err := os.WriteFile(p, append(b, append(out, '\n')...), 0o600); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(recordFile(t, ".seq"), []byte(strconv.FormatInt(call.Sequence+1, 10)), 0o600)
	return call.Sequence
}

// changeRecord replaces old by new in the record, once.
func changeRecord(t *testing.T, old, new string) {
	t.Helper()
	p := recordFile(t, ".jsonl")
	b, err := os.ReadFile(p)
	if err != nil || bytes.Count(b, []byte(old)) != 1 {
		t.Fatalf("%q is in the record %d time(s), %v", old, bytes.Count(b, []byte(old)), err)
	}
	if err := os.WriteFile(p, bytes.Replace(b, []byte(old), []byte(new), 1), 0o600); err != nil {
		t.Fatal(err)
	}
}

// Text that no signature covers is not shown as what the record holds, and no signed decision rests on it unsaid.
func TestWitnessTakesNoUnsignedEntryAsEvidence(t *testing.T) {
	const cited = "go test ./..."
	for name, change := range map[string]func(t *testing.T){
		"another command written over it": func(t *testing.T) { changeRecord(t, "Bash: go vet ./...", "Bash: "+cited) },
		"the signatures gone": func(t *testing.T) {
			changeRecord(t, "Bash: go vet ./...", "Bash: "+cited)
			if err := os.Remove(recordFile(t, ".sigs")); err != nil {
				t.Fatal(err)
			}
		},
	} {
		chainSetup(t, []string{"go vet ./..."}, []string{cited}, false)
		change(t)
		_, out, _ := witnessRun(t, "", "--dir", t.TempDir())
		sec := claimSection(out, "C-001")
		if strings.Contains(sec, "    record #1: Bash") || !strings.Contains(sec, "no tool call in this session's record names it") {
			t.Errorf("%s: shown as the record's:\n%s", name, sec)
		}
		if !strings.Contains(sec, "record #1 has it, but no signature that verifies covers that entry") {
			t.Errorf("%s: it does not say which entry is not signed:\n%s", name, sec)
		}
		if !strings.Contains(out, "onedroid sessions verify") {
			t.Errorf("%s: no word about the record's signatures:\n%s", name, out)
		}
		code, out, errs := decide(t, evidencedRow)
		if code != 0 {
			t.Fatalf("%s: %d %s %s", name, code, errs, out)
		}
		w := witnessFile(t)
		if !strings.Contains(w, "the kit found no matching record entry") || !strings.Contains(w, "the session's record: ") {
			t.Errorf("%s: the signed note reads as if the record showed it:\n%s", name, w)
		}
	}
}

// A signed entry stays evidence when something unsigned follows it, and the witness hears that the end is open.
func TestWitnessSaysThatTheRecordsEndIsNotSigned(t *testing.T) {
	chainSetup(t, []string{"go vet ./..."}, []string{"go vet ./..."}, false)
	seq := appendUnsigned(t, func(e *record.Entry) { e.ToolUseID = "toolu_9" })
	_, out, _ := witnessRun(t, "", "--dir", t.TempDir())
	if sec := claimSection(out, "C-001"); !strings.Contains(sec, "    record #1: Bash: go vet ./...") || strings.Contains(sec, "    record #"+strconv.FormatInt(seq, 10)+": Bash") {
		t.Errorf("the signed entry, and only that one, is evidence:\n%s", sec)
	}
	if !strings.Contains(out, "is not signed without a break up to its end") {
		t.Errorf("no word about the open end:\n%s", out)
	}
	if code, out, errs := decide(t, evidencedRow); code != 0 {
		t.Fatalf("%d %s %s", code, errs, out)
	}
	if w := witnessFile(t); !strings.Contains(w, "is not signed without a break up to its end") {
		t.Errorf("the signed note does not say so:\n%s", w)
	}
}

// An unsigned failure counts against the call it names.
func TestWitnessAnUnsignedFailureStillCounts(t *testing.T) {
	chainSetup(t, []string{"true && go vet ./..."}, []string{"go vet ./..."}, false)
	cliHook(t, "PostToolUse", map[string]any{"tool_name": "Bash", "tool_use_id": "toolu_1",
		"tool_input": map[string]any{"command": "true && go vet ./..."}, "tool_response": map[string]any{"stdout": "", "stderr": ""}})
	_, before, _ := witnessRun(t, "", "--dir", t.TempDir())
	appendUnsigned(t, func(e *record.Entry) { e.Kind, e.Summary, e.EvidenceRef = record.KindToolFailure, "Bash failed", "" })
	_, after, _ := witnessRun(t, "", "--dir", t.TempDir())
	b, a := claimSection(before, "C-001"), claimSection(after, "C-001")
	if strings.Contains(b, "note: ") || !strings.Contains(a, "note: ") {
		t.Errorf("a call that succeeded proves both sides of &&, one with a failure does not:\nbefore:\n%s\nafter:\n%s", b, a)
	}
}

// A pointer to a record row says when that row is not signed.
func TestWitnessARecordPointerToAnUnsignedRow(t *testing.T) {
	entries := []recordEntry{{SessionID: chainSession, Sequence: 1, Kind: record.KindToolCall, Summary: "Bash: true"}}
	if got := recordRow(entries, nil, chainSession+"#1"); got != "record #1 (tool_call): Bash: true" {
		t.Error(got)
	}
	got := recordRow(nil, entries, chainSession+"#1")
	if strings.Contains(got, "Bash: true") || !strings.Contains(got, "record #1: no signature that verifies covers it") {
		t.Error(got)
	}
	if got := recordRow(entries, entries, chainSession+"#1"); !strings.Contains(got, "no signature that verifies covers it") {
		t.Error(got)
	}
	for _, ref := range []string{"1", "", "#", "x#", "x"} {
		if got := recordRow(entries, entries, ref); got != "not a <session>#<sequence> pointer" {
			t.Errorf("%q: %s", ref, got)
		}
	}
}

// An untouched record gives the witness no such line.
func TestWitnessAnHonestRecordGetsNoWarning(t *testing.T) {
	chainSetup(t, []string{"go vet ./..."}, []string{"go vet ./..."}, false)
	_, out, _ := witnessRun(t, "", "--dir", t.TempDir())
	if strings.Contains(out, "sessions verify") || !strings.Contains(out, "    record #1: Bash: go vet ./...") {
		t.Error(out)
	}
	if code, out, errs := decide(t, evidencedRow); code != 0 {
		t.Fatalf("%d %s %s", code, errs, out)
	}
	if w := witnessFile(t); strings.Contains(w, "the session's record: ") {
		t.Error(w)
	}
}

// A claims folder holds the hash of the record up to the turn end: when signatures do not cover that part, it says so.
func TestBundleSaysWhenTheRecordIsNotSigned(t *testing.T) {
	const word = "warning: the record up to this turn end is not covered by signatures that verify"
	start := func(change func(b []byte) []byte) func(t *testing.T) {
		return func(t *testing.T) {
			p := recordFile(t, ".jsonl")
			b, err := os.ReadFile(p)
			if err == nil {
				err = os.WriteFile(p, change(b), 0o600)
			}
			if err != nil {
				t.Fatal(err)
			}
		}
	}
	for name, c := range map[string]struct {
		change func(t *testing.T)
		warns  bool
	}{
		"as written":                  {func(*testing.T) {}, false},
		"an entry after the turn end": {func(t *testing.T) { appendUnsigned(t, func(*record.Entry) {}) }, false},
		"an entry changed":            {func(t *testing.T) { changeRecord(t, "Bash: go test ./...", "Bash: go vet ./...") }, true},
		// what cannot be read, or says it is a later entry, is in the folder's hash like any other bytes
		"the first entry is no JSON":     {start(func(b []byte) []byte { return append([]byte("["), b[1:]...) }), true},
		"the first with a higher number": {func(t *testing.T) { changeRecord(t, `"sequence":0,`, `"sequence":9,`) }, true},
		"a line before them all":         {start(func(b []byte) []byte { return append([]byte("not an entry\n"), b...) }), true},
		"an empty line before them all":  {start(func(b []byte) []byte { return append([]byte("\n"), b...) }), true},
	} {
		_, dir := witnessSetup(t)
		signedWitness(t, dir)
		c.change(t)
		code, out, errs := bundleRun(t, "--dir", dir, "--out", t.TempDir())
		if code != 0 || strings.Contains(errs, word) != c.warns {
			t.Errorf("bundle, %s: %d\n%s\n%s", name, code, out, errs)
		}
		code, out, errs = snapshotRun(t, "--dir", dir, "--out", t.TempDir(), "--skip-check")
		if code != 0 || strings.Contains(errs, word) != c.warns {
			t.Errorf("snapshot, %s: %d\n%s\n%s", name, code, out, errs)
		}
	}
}
