// SPDX-License-Identifier: Apache-2.0

package recorder

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// A test run on 17 Nov: a gateway restart stopped the microVM and the open session's record came back as
// 0-byte files, while `onedroid sessions` and `doctor` said nothing. Doctor now names it, and so does verify.
func TestDoctorNamesALostRecord(t *testing.T) {
	for _, c := range []struct {
		name string
		cut  func(b []byte) []byte
		want string
	}{
		{"emptied, as the stopped VM left it", func(b []byte) []byte { return nil }, "holds 0 of the 6 entries"},
		{"the last lines missing", func(b []byte) []byte {
			ls := strings.SplitAfter(string(b), "\n")
			return []byte(strings.Join(ls[:3], ""))
		}, "holds 3 of the 6 entries"},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := store(t)
			ss := signedSession(t, s)
			b, _ := os.ReadFile(ss.File)
			os.WriteFile(ss.File, c.cut(b), 0o600)
			got := ""
			for _, l := range LostRecords(s) {
				got += l.Text
			}
			if !strings.Contains(got, c.want) {
				t.Fatalf("LostRecords = %q, want %q", got, c.want)
			}
			r := Doctor(s, filepath.Join(t.TempDir(), "settings.json"), "", time.Now())
			found := false
			for _, f := range r.Findings {
				if f.Severity == "problem" && strings.Contains(f.Text, c.want) {
					found = true
				}
			}
			if !found || !r.Problems() {
				t.Errorf("doctor does not name the lost record: %+v", r.Findings)
			}
		})
	}
	// an intact record is not named
	s := store(t)
	ss := signedSession(t, s)
	if l := LostRecords(s); len(l) != 0 {
		t.Errorf("an intact session is named lost: %+v", l)
	}
	// `doctor <prefix>` names only the sessions it was asked about, and does name the one asked about
	os.WriteFile(ss.File, nil, 0o600)
	for _, f := range Doctor(s, filepath.Join(t.TempDir(), "settings.json"), "zzzz", time.Now()).Findings {
		if strings.Contains(f.Text, "entries recorded") {
			t.Errorf("doctor zzzz names another session's lost record: %+v", f)
		}
	}
	named := false
	for _, f := range Doctor(s, filepath.Join(t.TempDir(), "settings.json"), ss.ID[:8], time.Now()).Findings {
		named = named || strings.Contains(f.Text, "entries recorded")
	}
	if !named {
		t.Errorf("doctor %s does not name its own lost record", ss.ID[:8])
	}
}

// A session id that is not file-safe is kept under a hashed key: asking for it by its id still finds it.
func TestLostRecordMatchesAHashedID(t *testing.T) {
	id := "team/agent one"
	l := LostRecord{Key: fileKey(id)}
	if l.Key == id {
		t.Fatalf("fileKey(%q) is not hashed", id)
	}
	if !l.Matches(id) {
		t.Errorf("LostRecord{%s} does not match its id %q", l.Key, id)
	}
	if l.Matches("team/agent two") {
		t.Error("matches another id")
	}
}

// writeAtomic leaves no .tmp beside the file, and appendFile still appends (both now fsync).
func TestSyncedWritesLeaveNothingBehind(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "x.seq")
	if err := writeAtomic(p, []byte("1\n")); err != nil {
		t.Fatal(err)
	}
	if err := writeAtomic(p, []byte("2\n")); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(p); string(b) != "2\n" {
		t.Errorf("x.seq = %q", b)
	}
	if left, _ := filepath.Glob(filepath.Join(dir, "*tmp*")); len(left) != 0 {
		t.Errorf("writeAtomic left %v", left)
	}
	a := filepath.Join(dir, "a.jsonl")
	appendFile(a, []byte("one\n"))
	appendFile(a, []byte("two\n"))
	if b, _ := os.ReadFile(a); string(b) != "one\ntwo\n" {
		t.Errorf("a.jsonl = %q", b)
	}
}

// A writer that stopped after its entries reached the record but before .seq did (or a .seq lost or emptied) must
// not make the next append number its entries again: sequences stay unique and the signed chain still verifies.
func TestSequenceCarriesOnFromTheRecord(t *testing.T) {
	for _, seq := range []string{"2\n", "", "junk"} {
		s := store(t)
		ss := signedSession(t, s)
		base := strings.TrimSuffix(ss.File, ".jsonl")
		os.WriteFile(base+".seq", []byte(seq), 0o600)
		fire(t, s, "SessionStart", map[string]any{"session_id": signSession, "source": "resume"})
		es, err := Entries(ss)
		if err != nil {
			t.Fatal(err)
		}
		seen := map[int64]bool{}
		for i, e := range es {
			if seen[e.Sequence] || e.Sequence != int64(i) {
				t.Fatalf(".seq %q: entry %d has sequence %d (duplicate or out of order)", seq, i, e.Sequence)
			}
			seen[e.Sequence] = true
		}
		if b, _ := os.ReadFile(base + ".seq"); strings.TrimSpace(string(b)) != strconv.Itoa(len(es)) {
			t.Errorf(".seq %q: now %q, want %d", seq, b, len(es))
		}
		if v, _ := VerifySession(s, ss, ""); !v.OK() {
			t.Errorf(".seq %q: verify after the append: %+v", seq, v)
		}
	}
}

// A loss the owner knows of can be accepted: doctor names it in a note and exits 0, until more entries are lost.
func TestAcceptLoss(t *testing.T) {
	s := store(t)
	settings := filepath.Join(t.TempDir(), "settings.json")
	if _, err := AcceptLoss(s, "5a1e"); err == nil {
		t.Fatal("accepted a loss where there is none")
	}
	ss := signedSession(t, s)
	os.WriteFile(ss.File, nil, 0o600)
	lostFinding := func() (sev string) {
		for _, f := range Doctor(s, settings, ss.ID[:8], time.Now()).Findings {
			if strings.Contains(f.Text, "entries recorded") {
				sev = f.Severity
			}
		}
		return sev
	}
	if sev := lostFinding(); sev != "problem" {
		t.Fatalf("before accepting: lost record is %q, want problem", sev)
	}
	l, err := AcceptLoss(s, ss.ID[:8])
	if err != nil || l.Lost != 6 || !l.Accepted {
		t.Fatalf("AcceptLoss = %+v, %v", l, err)
	}
	if sev := lostFinding(); sev != "note" {
		t.Fatalf("after accepting: lost record is %q, want note", sev)
	}
	// entries recorded after the loss leave the number lost as it is: still accepted
	base := filepath.Join(s.sessions(), fileKey(ss.ID))
	os.WriteFile(base+".seq", []byte("7\n"), 0o600)
	os.WriteFile(ss.File, []byte("{}\n"), 0o600)
	if sev := lostFinding(); sev != "note" {
		t.Fatalf("an entry recorded after the accepted loss made it %q, want note", sev)
	}
	// a further loss is a problem again
	os.WriteFile(base+".seq", []byte("9\n"), 0o600)
	if sev := lostFinding(); sev != "problem" {
		t.Fatalf("a further loss is %q, want problem", sev)
	}
}
