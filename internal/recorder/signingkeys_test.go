// SPDX-License-Identifier: Apache-2.0

package recorder

import (
	"bytes"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/OneDro1d/onedroid-indie/claimrecord"
	"github.com/OneDro1d/onedroid-indie/internal/passlist"
	"github.com/OneDro1d/onedroid-indie/record"
)

func rotate(t *testing.T, s Store) KeyChange {
	t.Helper()
	c, err := RotateKey(s, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func sessionOK(t *testing.T, s Store, id string) Verification {
	t.Helper()
	ss, err := Find(s, id)
	if err != nil {
		t.Fatal(err)
	}
	v, err := VerifySession(s, ss, "")
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func note(t *testing.T, s Store, session, text string) {
	t.Helper()
	e := record.Entry{Agent: Agent, SessionID: session, Kind: record.KindCollectionGap, TSAgent: time.Now().UTC(), Summary: text}
	if err := s.Append(session, []record.Entry{e}, nil); err != nil {
		t.Fatal(err)
	}
}

func TestWhatAnEarlierKeySignedStillVerifies(t *testing.T) {
	s := store(t)
	signedSession(t, s)
	if err := LogChange(s, "", "a setting", false); err != nil {
		t.Fatal(err)
	}
	first, _ := homeKey(t, s)
	c := rotate(t, s)
	second, _ := homeKey(t, s)
	if c.Old != first || c.New != second || first == second {
		t.Fatalf("the change says %+v, the keys were %s and %s", c, first, second)
	}
	if _, err := os.Lstat(filepath.Join(s.Dir, passlist.NextKeyFile)); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the next key is still there: %v", err)
	}
	keys := func(want ...string) {
		t.Helper()
		v := sessionOK(t, s, signSession)
		if !v.OK() || fmt.Sprint(v.Keys) != fmt.Sprint(want) || v.SignedRecord != v.RecordBytes {
			t.Errorf("verify: %+v, want the keys %v", v, want)
		}
		if signed, unsigned, why := SplitEntries(s, signSession); why != "" || len(unsigned) > 0 || len(signed) == 0 {
			t.Errorf("entries: %d signed, %d not, %q", len(signed), len(unsigned), why)
		}
		if r := SignedCalls(s, signSession); r.Why != "" || r.Calls["t1"].Unsigned != "" || !r.Calls["t1"].Answered {
			t.Errorf("the verdict's view: %q, %+v", r.Why, r.Calls["t1"])
		}
		if v, err := VerifyChanges(s); err != nil || !v.OK() {
			t.Errorf("the log of changes: %+v, %v", v, err)
		}
	}
	keys(first)
	note(t, s, signSession, "one more") // the session goes on
	if err := LogChange(s, "", "another setting", false); err != nil {
		t.Fatal(err)
	}
	keys(first, second)
	rotate(t, s)
	rotate(t, s) // a key that signed nothing
	third, _ := homeKey(t, s)
	keys(first, second)
	note(t, s, signSession, "and one")
	keys(first, second, third)
	if cs, problem, err := KeyChanges(s); len(cs) != 3 || problem != "" || err != nil {
		t.Errorf("the changes: %d, %q, %v", len(cs), problem, err)
	}
	// the key given by name is held to as before
	if ss, _ := Find(s, signSession); ss.File != "" {
		if v, err := VerifySession(s, ss, first); err != nil || v.OK() {
			t.Errorf("--key with the first key: %+v, %v", v, err)
		}
	}
}

// signedBy adds text to a session and signs it with priv, as a program with a copy of the key would.
func signedBy(t *testing.T, s Store, session string, priv ed25519.PrivateKey, text string) {
	t.Helper()
	if err := s.ensure(); err != nil {
		t.Fatal(err)
	}
	base := filepath.Join(s.sessions(), fileKey(session))
	size, _ := fileSize(base + ".jsonl")
	mSize, _ := fileSize(base + ".manifests.jsonl")
	seq, _ := readSeq(base + ".seq")
	prev, err := lastSigPrev(base + ".sigs")
	if err != nil {
		t.Fatal(err)
	}
	e, _ := json.Marshal(record.Entry{Agent: Agent, SessionID: session, Sequence: seq, Kind: record.KindCollectionGap, TSAgent: time.Now().UTC(), Summary: text})
	e = append(e, '\n')
	line := sigText(fileKey(session), seq, seq+1, size, e, mSize, nil, prev)
	b, _ := json.Marshal(SigLine{Line: line, Key: claimrecord.AuthorizedKey(priv.Public().(ed25519.PublicKey)),
		Signature: string(claimrecord.SignSSH(priv, SigNamespace, []byte(line)))})
	for _, err := range []error{appendFile(base+".jsonl", e), appendFile(base+".sigs", append(b, '\n')), writeAtomic(base+".seq", fmt.Appendf(nil, "%d\n", seq+1))} {
		if err != nil {
			t.Fatal(err)
		}
	}
}

func TestACopyOfAnEarlierKeySignsNothingMore(t *testing.T) {
	const other = "5a1e5a1e-0000-4000-8000-000000000002"
	cut := func(t *testing.T, s Store, lines int) { // the session as it was after its first lines, by the bytes they cover
		base := filepath.Join(s.sessions(), signSession)
		ss, _ := Find(s, signSession)
		var sigs []byte
		var rec, man int64
		var seq string
		for _, l := range sigLines(t, ss)[:lines] {
			b, _ := json.Marshal(l)
			sigs = append(append(sigs, b...), '\n')
			m := reSigText.FindStringSubmatch(l.Line)
			var a, n int64
			fmt.Sscan(m[4]+" "+m[5], &a, &n)
			rec = a + n
			fmt.Sscan(m[7]+" "+m[8], &a, &n)
			man, seq = a+n, m[3]
		}
		if err := errors.Join(os.WriteFile(base+".sigs", sigs, 0o600), os.Truncate(base+".jsonl", rec), os.Truncate(base+".manifests.jsonl", man),
			os.WriteFile(base+".seq", []byte(seq+"\n"), 0o600)); err != nil {
			t.Fatal(err)
		}
	}
	for name, forge := range map[string]func(t *testing.T, s Store, old ed25519.PrivateKey) (session string){
		"one more line in an old session": func(t *testing.T, s Store, old ed25519.PrivateKey) string {
			signedBy(t, s, signSession, old, "forged")
			return signSession
		},
		"a new session": func(t *testing.T, s Store, old ed25519.PrivateKey) string {
			signedBy(t, s, other, old, "forged")
			return other
		},
		"another end of an old session": func(t *testing.T, s Store, old ed25519.PrivateKey) string {
			cut(t, s, 3)
			signedBy(t, s, signSession, old, "forged")
			return signSession
		},
		"an old session without its end": func(t *testing.T, s Store, _ ed25519.PrivateKey) string {
			cut(t, s, 3)
			return signSession
		},
		"after a line of the new key": func(t *testing.T, s Store, old ed25519.PrivateKey) string {
			note(t, s, signSession, "the new key")
			signedBy(t, s, signSession, old, "forged")
			return signSession
		},
	} {
		t.Run(name, func(t *testing.T) {
			s := store(t)
			signedSession(t, s)
			oldKey, old := homeKey(t, s)
			rotate(t, s)
			session := forge(t, s, old)
			v := sessionOK(t, s, session)
			if v.OK() || !strings.Contains(strings.Join(v.Problems, "\n"), "signed by "+oldKey+", which this home replaced on ") {
				t.Errorf("verify: %+v", v)
			}
			signed, _, why := SplitEntries(s, session)
			if why == "" {
				t.Error("the entries count without a word")
			}
			for _, e := range signed {
				if e.Summary == "forged" {
					t.Error("the forged entry counts")
				}
			}
		})
	}
}

func TestATouchedListOfKeysVouchesForNothing(t *testing.T) {
	lines := func(b []byte) [][]byte { return bytes.Split(bytes.TrimSpace(b), []byte("\n")) }
	join := func(ls ...[]byte) []byte { return append(bytes.Join(ls, []byte("\n")), '\n') }
	for name, c := range map[string]struct {
		touch func(t *testing.T, list []byte) []byte
		says  string
	}{
		"another last line": {func(t *testing.T, list []byte) []byte {
			ls := lines(list)
			var l keyChangeLine
			if err := json.Unmarshal(ls[0], &l); err != nil {
				t.Fatal(err)
			}
			l.Last[signSession] = strings.Repeat("ab", 32)
			ls[0], _ = json.Marshal(l)
			return join(ls...)
		}, "names other last lines"},
		"without the first":   {func(_ *testing.T, list []byte) []byte { return join(lines(list)[1]) }, "does not follow"},
		"without the last":    {func(_ *testing.T, list []byte) []byte { return join(lines(list)[0]) }, "ends with another key"},
		"the other way round": {func(_ *testing.T, list []byte) []byte { ls := lines(list); return join(ls[1], ls[0]) }, "does not follow"},
		"the first one twice": {func(_ *testing.T, list []byte) []byte { ls := lines(list); return join(ls[0], ls[0], ls[1]) }, "replaces another key"},
		"another time": {func(_ *testing.T, list []byte) []byte {
			return bytes.Replace(list, []byte(" at=2"), []byte(" at=3"), 1)
		}, "not signed with the earlier key"},
		"no list": {func(_ *testing.T, list []byte) []byte { return []byte("nothing\n") }, "no change of a key"},
		"signed by the new key only": {func(t *testing.T, list []byte) []byte {
			ls := lines(list)
			var l keyChangeLine
			json.Unmarshal(ls[0], &l)
			l.Old = l.New
			ls[0], _ = json.Marshal(l)
			return join(ls...)
		}, "not signed with the earlier key"},
		"signed by the old key only": {func(t *testing.T, list []byte) []byte {
			ls := lines(list)
			var l keyChangeLine
			json.Unmarshal(ls[0], &l)
			l.New = l.Old
			ls[0], _ = json.Marshal(l)
			return join(ls...)
		}, "not signed with the new key"},
	} {
		t.Run(name, func(t *testing.T) {
			s := store(t)
			signedSession(t, s)
			rotate(t, s)
			rotate(t, s)
			p := filepath.Join(s.Dir, SigningKeysName)
			list, err := os.ReadFile(p)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(p, c.touch(t, list), 0o600); err != nil {
				t.Fatal(err)
			}
			if _, problem, err := KeyChanges(s); err != nil || !strings.Contains(problem, c.says) {
				t.Errorf("the list: %q, %v", problem, err)
			}
			if v := sessionOK(t, s, signSession); v.OK() || !strings.Contains(strings.Join(v.Problems, "\n"), c.says) {
				t.Errorf("verify: %+v", v)
			}
			if _, _, why := SplitEntries(s, signSession); why == "" {
				t.Error("the entries count without a word")
			}
			const fresh = "5a1e5a1e-0000-4000-8000-000000000003"
			note(t, s, fresh, "a session of the present key")
			if v := sessionOK(t, s, fresh); !v.OK() {
				t.Errorf("a session of the present key: %+v", v)
			}
			if _, err := RotateKey(s, time.Now()); err == nil || !strings.Contains(err.Error(), "nothing was changed") {
				t.Errorf("another change on top of it: %v", err)
			}
			if s.keyChanging() {
				t.Error("the refused change left its key behind")
			}
		})
	}
}

// changeLine is a line of the list, signed with both keys.
func changeLine(old, next ed25519.PrivateKey, last map[string]string, prev string) []byte {
	pub := func(k ed25519.PrivateKey) string { return claimrecord.AuthorizedKey(k.Public().(ed25519.PublicKey)) }
	text := keyChangeText(time.Now(), pub(old), pub(next), last, prev)
	b, _ := json.Marshal(keyChangeLine{Line: text, Last: last, Old: string(claimrecord.SignSSH(old, keyChangeNamespace, []byte(text))),
		New: string(claimrecord.SignSSH(next, keyChangeNamespace, []byte(text)))})
	return append(b, '\n')
}

// stoppedChange leaves the home as a change does that was stopped, long ago, before the next key took the present one's place.
func stoppedChange(t *testing.T, s Store, listed bool) (old string) {
	t.Helper()
	old, priv := homeKey(t, s)
	next, err := passlist.MakeNext(s.Dir)
	if err != nil {
		t.Fatal(err)
	}
	if listed {
		last, err := s.lastLines(map[string]lastSigned{})
		if err != nil {
			t.Fatal(err)
		}
		prev := zeroPrev
		if cs, _, err := KeyChanges(s); err != nil {
			t.Fatal(err)
		} else if len(cs) > 0 {
			prev = cs[len(cs)-1].textHash
		}
		if err := appendFile(filepath.Join(s.Dir, SigningKeysName), changeLine(priv, next.Private(), last, prev)); err != nil {
			t.Fatal(err)
		}
	}
	long := time.Now().Add(-time.Hour)
	if err := os.Chtimes(filepath.Join(s.Dir, passlist.NextKeyFile), long, long); err != nil {
		t.Fatal(err)
	}
	return old
}

func TestAChangeOfTheKeyThatWasStoppedHalfway(t *testing.T) {
	for _, c := range []struct {
		name   string
		listed bool
		gone   bool // the next key was lost too
		second bool // the key had been changed before
	}{{"before its line", false, false, false}, {"after its line", true, false, false}, {"after its line, and the next key is lost", true, true, false},
		{"a second one before its line", false, false, true}, {"a second one after its line", true, false, true}, {"a second one, and the next key is lost", true, true, true}} {
		t.Run(c.name, func(t *testing.T) {
			s := store(t)
			signedSession(t, s)
			if c.second {
				rotate(t, s)
				note(t, s, signSession, "the second key")
			}
			old := stoppedChange(t, s, c.listed)
			if c.gone {
				os.Remove(filepath.Join(s.Dir, passlist.NextKeyFile))
			}
			if v := sessionOK(t, s, signSession); !v.OK() { // nobody has to finish it first
				t.Errorf("before the next append: %+v", v)
			}
			note(t, s, signSession, "the next append")
			now, _ := homeKey(t, s)
			if taken := c.listed && !c.gone; taken != (now != old) {
				t.Errorf("the key changed: %t", now != old)
			}
			if s.keyChanging() {
				t.Error("the next key is still there")
			}
			if v := sessionOK(t, s, signSession); !v.OK() {
				t.Errorf("after the next append: %+v", v)
			}
			rotate(t, s)
			note(t, s, signSession, "and after a whole change")
			if v := sessionOK(t, s, signSession); !v.OK() {
				t.Errorf("after a whole change: %+v", v)
			}
		})
	}
}

// The new key is listed and could not take its place: it is kept, and the next append finishes the change.
func TestAChangeOfTheKeyThatCouldNotEnd(t *testing.T) {
	stale := keyChangeStale
	defer func() { takeNext, keyChangeStale = passlist.TakeNext, stale }()
	s := store(t)
	signedSession(t, s)
	old, _ := homeKey(t, s)
	takeNext = func(string) error { return errors.New("the file is open") }
	if _, err := RotateKey(s, time.Now()); err == nil || !strings.Contains(err.Error(), "the file is open") {
		t.Fatalf("%v", err)
	}
	if now, _ := homeKey(t, s); now != old || !s.keyChanging() {
		t.Fatal("the key changed, or the new one is lost")
	}
	takeNext, keyChangeStale = passlist.TakeNext, 0
	note(t, s, signSession, "the next append")
	if now, _ := homeKey(t, s); now == old || s.keyChanging() {
		t.Error("the change was not finished")
	}
	if v := sessionOK(t, s, signSession); !v.OK() || len(v.Keys) != 2 {
		t.Errorf("%+v", v)
	}
}

// A key that was replaced does not come back, by its own signature either.
func TestAReplacedKeyDoesNotComeBack(t *testing.T) {
	s := store(t)
	signedSession(t, s)
	_, first := homeKey(t, s)
	rotate(t, s)
	_, second := homeKey(t, s)
	cs, _, err := KeyChanges(s)
	if err != nil {
		t.Fatal(err)
	}
	if err := appendFile(filepath.Join(s.Dir, SigningKeysName), changeLine(second, first, map[string]string{}, cs[0].textHash)); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(s.Dir, "passlist.key"), fmt.Appendf(nil, "%x\n", first.Seed()), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, problem, err := KeyChanges(s); err != nil || problem == "" {
		t.Errorf("the list: %q, %v", problem, err)
	}
	if cs, problem, err := s.readKeyChanges(); len(cs) != 1 || !strings.Contains(problem, "brings a key back") || err != nil {
		t.Errorf("read: %d, %q, %v", len(cs), problem, err)
	}
}

// An earlier line does not count with another signature, the present key's either.
func TestTheNewKeySignsNoEarlierLine(t *testing.T) {
	s := store(t)
	ss := signedSession(t, s)
	rotate(t, s)
	key, priv := homeKey(t, s)
	var sigs []byte
	for i, l := range sigLines(t, ss) {
		if i == 1 {
			l.Key, l.Signature = key, string(claimrecord.SignSSH(priv, SigNamespace, []byte(l.Line)))
		}
		b, _ := json.Marshal(l)
		sigs = append(append(sigs, b...), '\n')
	}
	if err := os.WriteFile(strings.TrimSuffix(ss.File, ".jsonl")+".sigs", sigs, 0o600); err != nil {
		t.Fatal(err)
	}
	if v := sessionOK(t, s, signSession); len(v.Problems) != 1 || !strings.Contains(v.Problems[0], "a key that this home got only after this line") {
		t.Errorf("%+v", v)
	}
}

func TestOneChangeOfTheKeyAtATime(t *testing.T) {
	s := store(t)
	signedSession(t, s)
	old, _ := homeKey(t, s)
	if _, err := passlist.MakeNext(s.Dir); err != nil {
		t.Fatal(err)
	}
	if _, err := RotateKey(s, time.Now()); err == nil || !strings.Contains(err.Error(), "another command is changing the key") {
		t.Errorf("beside another change: %v", err)
	}
	if now, _ := homeKey(t, s); now != old || !s.keyChanging() {
		t.Errorf("the other change's key is gone, or the key changed")
	}
}

func TestAChangeOfTheKeyWaitsForAnAppend(t *testing.T) {
	hold := keyChangeHold
	keyChangeHold = 100 * time.Millisecond
	defer func() { keyChangeHold = hold }()
	s := store(t)
	signedSession(t, s)
	old, _ := homeKey(t, s)
	for _, base := range []string{filepath.Join(s.sessions(), signSession), s.changesBase()} {
		if err := os.WriteFile(base+".lock", nil, 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := RotateKey(s, time.Now()); err == nil || !strings.Contains(err.Error(), "nothing was changed") {
			t.Errorf("while %s is written: %v", filepath.Base(base), err)
		}
		if now, _ := homeKey(t, s); now != old || s.keyChanging() {
			t.Error("the refused change left something")
		}
		os.Remove(base + ".lock")
	}
	rotate(t, s)
}

// Hooks of several sessions sign while the key changes again and again: no line is lost, and each session verifies.
func TestHooksSignWhileTheKeyChanges(t *testing.T) {
	s := store(t)
	signedSession(t, s)
	const sessions, notes = 4, 25
	id := func(i int) string { return fmt.Sprintf("5a1e5a1e-0000-4000-8000-0000000001%02d", i) }
	var wg sync.WaitGroup
	errs := make(chan error, sessions*notes)
	for i := range sessions {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for n := range notes {
				e := record.Entry{Agent: Agent, SessionID: id(i), Kind: record.KindCollectionGap, TSAgent: time.Now().UTC(), Summary: fmt.Sprint("note ", n)}
				if err := s.Append(id(i), []record.Entry{e}, nil); err != nil {
					errs <- err
				}
			}
		}()
	}
	done := make(chan struct{})
	go func() { wg.Wait(); close(done) }()
	changed := 0
	for over := false; !over; {
		select {
		case <-done:
			over = true
		default:
			if _, err := RotateKey(s, time.Now()); err == nil {
				changed++
			} else if !strings.Contains(err.Error(), "nothing was changed") {
				t.Fatal(err)
			}
			time.Sleep(3 * time.Millisecond)
		}
	}
	close(errs)
	for err := range errs {
		t.Error(err)
	}
	if changed < 2 {
		t.Fatalf("the key changed %d time(s) meanwhile: this shows nothing", changed)
	}
	for i := range sessions {
		signed, unsigned, why := SplitEntries(s, id(i))
		if v := sessionOK(t, s, id(i)); !v.OK() || len(signed) != notes || len(unsigned) != 0 || why != "" {
			t.Errorf("session %d after %d changes: %d signed, %d not, %q, %+v", i, changed, len(signed), len(unsigned), why, v.Problems)
		}
	}
}

// A torn last line does not take the lines before it along.
func TestATornSignatureFileKeepsItsEarlierLines(t *testing.T) {
	s := store(t)
	ss := signedSession(t, s)
	n := len(sigLines(t, ss))
	if err := appendFile(strings.TrimSuffix(ss.File, ".jsonl")+".sigs", []byte(`{"line":"onedroid-ses`)); err != nil {
		t.Fatal(err)
	}
	before := sessionOK(t, s, signSession).Problems
	rotate(t, s)
	after := sessionOK(t, s, signSession)
	if len(before) != 1 || fmt.Sprint(after.Problems) != fmt.Sprint(before) || after.Lines != n+1 {
		t.Errorf("before the change: %q, after it: %q", before, after.Problems)
	}
}

// putNext leaves something where the next key stands while the key changes.
func putNext(t *testing.T, s Store, what string, at time.Time) string {
	t.Helper()
	p := filepath.Join(s.Dir, passlist.NextKeyFile)
	var err error
	switch what {
	case "a key":
		_, err = passlist.MakeNext(s.Dir)
	case "a folder":
		err = os.MkdirAll(filepath.Join(p, "something"), 0o700)
	case "an empty folder":
		err = os.Mkdir(p, 0o700)
	case "a link":
		err = os.Symlink(filepath.Join(s.Dir, "passlist.key"), p)
	}
	if err != nil {
		t.Fatal(err)
	}
	if what != "a link" { // Chtimes follows one
		if err := os.Chtimes(p, at, at); err != nil {
			t.Fatal(err)
		}
	}
	return p
}

func nextKeySays(s Store) string {
	var out []string
	checkNextKey(s, func(sev, _, text string) { out = append(out, sev+": "+text) })
	return strings.Join(out, "\n")
}

// Whatever stands where the next key does, a session is recorded, and soon.
func TestNothingInTheNextKeysPlaceHoldsUpARecord(t *testing.T) {
	now := time.Now()
	for _, c := range []struct {
		name, what string
		at         time.Time
		stays      bool // a hook leaves it alone
		says       string
	}{
		{"a key from the future", "a key", now.Add(24 * time.Hour), false, "note: a change of the signing key was stopped halfway"},
		{"a key from long ago", "a key", now.Add(-24 * time.Hour), false, "note: a change of the signing key was stopped halfway"},
		{"a folder with something in it", "a folder", now, true, "problem: "},
		{"an old folder with something in it", "a folder", now.Add(-24 * time.Hour), true, "problem: "},
		{"an empty folder", "an empty folder", now, true, "problem: "},
		{"a link", "a link", now, true, "problem: "},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := store(t)
			signedSession(t, s)
			old, _ := homeKey(t, s)
			p := putNext(t, s, c.what, c.at)
			if says := nextKeySays(s); !strings.HasPrefix(says, c.says) || !strings.Contains(says, p) {
				t.Errorf("doctor: %q", says)
			}
			start := time.Now()
			note(t, s, signSession, "one more")
			if took := time.Since(start); took > settleWait+3*time.Second {
				t.Errorf("the append took %s", took)
			}
			if v := sessionOK(t, s, signSession); !v.OK() || v.SignedRecord != v.RecordBytes {
				t.Errorf("verify: %+v", v)
			}
			if _, err := os.Lstat(p); (err == nil) != c.stays {
				t.Errorf("it is there after a hook: %t", err == nil)
			}
			if !c.stays {
				if says := nextKeySays(s); says != "" {
					t.Errorf("doctor after the hook: %q", says)
				}
				rotate(t, s)
				return
			}
			if _, err := RotateKey(s, time.Now()); err == nil || !strings.Contains(err.Error(), "nothing was changed") || !strings.Contains(err.Error(), "Move it away") {
				t.Errorf("a change of the key: %v", err)
			}
			if now, _ := homeKey(t, s); now != old {
				t.Error("the key changed")
			}
			if err := os.RemoveAll(p); err != nil {
				t.Fatal(err)
			}
			rotate(t, s)
		})
	}
}

// A stopped change that no hook can finish or drop: the list cannot be read. Sessions go on being recorded with the key there is.
func TestAStoppedChangeThatCannotBeSettledHoldsUpNoRecord(t *testing.T) {
	was := settleWait
	settleWait = 50 * time.Millisecond
	defer func() { settleWait = was }()
	s := store(t)
	signedSession(t, s)
	p := putNext(t, s, "a key", time.Now().Add(-time.Hour))
	if err := os.Mkdir(filepath.Join(s.Dir, SigningKeysName), 0o700); err != nil { // no file, so nobody can read it
		t.Fatal(err)
	}
	start := time.Now()
	note(t, s, signSession, "one more")
	if took := time.Since(start); took < settleWait || took > 3*time.Second {
		t.Errorf("the append took %s", took)
	}
	if _, err := os.Lstat(p); err != nil {
		t.Errorf("the next key, perhaps the only copy of one that the list names, is gone: %v", err)
	}
	if says := nextKeySays(s); !strings.HasPrefix(says, "note: ") {
		t.Errorf("doctor: %q", says)
	}
	if err := os.Remove(filepath.Join(s.Dir, SigningKeysName)); err != nil {
		t.Fatal(err)
	}
	if v := sessionOK(t, s, signSession); !v.OK() || v.SignedRecord != v.RecordBytes {
		t.Errorf("verify: %+v", v)
	}
}

// A hook that is told to wait does wait while a change runs.
func TestAnAppendWaitsForAChangeThatRuns(t *testing.T) {
	s := store(t)
	signedSession(t, s)
	p := putNext(t, s, "a key", time.Now().Add(2*time.Second)) // a clock that is a little ahead is no change from the future
	go func() {
		time.Sleep(300 * time.Millisecond)
		os.Remove(p)
	}()
	start := time.Now()
	note(t, s, signSession, "one more")
	if took := time.Since(start); took < 250*time.Millisecond {
		t.Errorf("it did not wait: %s", took)
	}
}

// The key from before a change is put back, from a backup say, after the new one signed: that is named, and no change writes
// over the only line that names the new one.
func TestAnEarlierKeyThatWasPutBackIsNamed(t *testing.T) {
	for _, where := range []string{"a session", "the log of changes"} {
		t.Run(where, func(t *testing.T) {
			s := store(t)
			signedSession(t, s)
			if err := LogChange(s, "", "a setting", false); err != nil {
				t.Fatal(err)
			}
			_, first := homeKey(t, s)
			c := rotate(t, s)
			back := func() {
				t.Helper()
				if err := os.WriteFile(filepath.Join(s.Dir, "passlist.key"), fmt.Appendf(nil, "%x\n", first.Seed()), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			before, err := os.ReadFile(filepath.Join(s.Dir, "passlist.key"))
			if err != nil {
				t.Fatal(err)
			}
			back()
			if _, problem, err := KeyChanges(s); problem != "" || err != nil {
				t.Errorf("the new key signed nothing, so nothing is lost: %q, %v", problem, err)
			}
			if err := os.WriteFile(filepath.Join(s.Dir, "passlist.key"), before, 0o600); err != nil {
				t.Fatal(err)
			}
			if where == "a session" {
				note(t, s, signSession, "the new key")
			} else if err := LogChange(s, "", KeyReplaced, false); err != nil {
				t.Fatal(err)
			}
			back()
			if cs, problem, err := KeyChanges(s); len(cs) != 0 || !strings.Contains(problem, c.New) || !strings.Contains(problem, "has the earlier one again") || err != nil {
				t.Errorf("%d, %q, %v", len(cs), problem, err)
			}
			list, _ := os.ReadFile(filepath.Join(s.Dir, SigningKeysName))
			if _, err := RotateKey(s, time.Now()); err == nil || !strings.Contains(err.Error(), "nothing was changed: ") {
				t.Errorf("another change: %v", err)
			}
			if now, _ := os.ReadFile(filepath.Join(s.Dir, SigningKeysName)); !bytes.Equal(now, list) {
				t.Error("the list was written over")
			}
			if s.keyChanging() {
				t.Error("the refused change left its key behind")
			}
		})
	}
}

func TestADeletedListOfKeysIsNamed(t *testing.T) {
	s := store(t)
	signedSession(t, s)
	if err := LogChange(s, "", "a setting", false); err != nil {
		t.Fatal(err)
	}
	if _, problem, err := KeyChanges(s); problem != "" || err != nil {
		t.Errorf("a home whose key was never replaced: %q, %v", problem, err)
	}
	rotate(t, s)
	if err := LogChange(s, "", KeyReplaced, false); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(s.Dir, SigningKeysName)); err != nil {
		t.Fatal(err)
	}
	if _, problem, err := KeyChanges(s); !strings.HasPrefix(problem, SigningKeysName+" is gone") || err != nil {
		t.Errorf("%q, %v", problem, err)
	}
	rotate(t, s) // it cannot be had back, so it holds up no later change
	if cs, problem, err := KeyChanges(s); len(cs) != 1 || problem != "" || err != nil {
		t.Errorf("after another change: %d, %q, %v", len(cs), problem, err)
	}
}

// The new key goes away in the middle of a change: the list does not name a key that nobody has.
func TestAChangeWhoseNewKeyWasDroppedChangesNothing(t *testing.T) {
	defer func() { takeNext = passlist.TakeNext }()
	for _, second := range []bool{false, true} {
		s := store(t)
		signedSession(t, s)
		if second {
			rotate(t, s)
		}
		old, _ := homeKey(t, s)
		list, _ := os.ReadFile(filepath.Join(s.Dir, SigningKeysName))
		takeNext = func(dir string) error {
			os.Remove(filepath.Join(dir, passlist.NextKeyFile))
			return passlist.TakeNext(dir)
		}
		if _, err := RotateKey(s, time.Now()); err == nil || !strings.Contains(err.Error(), "nothing was changed") {
			t.Errorf("second %t: %v", second, err)
		}
		takeNext = passlist.TakeNext
		if now, _ := homeKey(t, s); now != old {
			t.Errorf("second %t: the key changed", second)
		}
		if now, err := os.ReadFile(filepath.Join(s.Dir, SigningKeysName)); !bytes.Equal(now, list) || (err == nil) != second {
			t.Errorf("second %t: the list is %q, %v", second, now, err)
		}
		// a hook that finished the change first is no failure
		takeNext = func(dir string) error {
			if err := passlist.TakeNext(dir); err != nil {
				return err
			}
			return os.ErrNotExist
		}
		c, err := RotateKey(s, time.Now())
		if now, _ := homeKey(t, s); err != nil || now != c.New {
			t.Errorf("second %t: finished by a hook: %v", second, err)
		}
		takeNext = passlist.TakeNext
	}
}

func TestEverOwnKey(t *testing.T) {
	s := store(t)
	if EverOwnKey(s, "ssh-ed25519 AAAA") {
		t.Error("a home without a key has one")
	}
	signedSession(t, s)
	first, _ := homeKey(t, s)
	rotate(t, s)
	second, _ := homeKey(t, s) // it signs nothing
	rotate(t, s)
	third, _ := homeKey(t, s)
	other, _, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	check := func(when string, want map[string]bool) {
		t.Helper()
		for key, own := range want {
			if EverOwnKey(s, key) != own {
				t.Errorf("%s: %s is this home's: %t", when, key, !own)
			}
		}
	}
	stranger := claimrecord.AuthorizedKey(other)
	check("two changes", map[string]bool{first: true, second: true, third: true, stranger: false})
	list := filepath.Join(s.Dir, SigningKeysName)
	b, _ := os.ReadFile(list)
	if err := os.WriteFile(list, append([]byte("nothing\n"), bytes.ReplaceAll(b, []byte(" at=2"), []byte(" at=3"))...), 0o600); err != nil {
		t.Fatal(err)
	}
	check("a damaged list", map[string]bool{first: true, second: true, third: true, stranger: false})
	if err := os.Remove(list); err != nil {
		t.Fatal(err)
	}
	check("no list", map[string]bool{first: true, second: false, third: true, stranger: false})
}

// A lock that a clock left in the future is a crashed writer's, for a session and for a change of the key.
func TestALockFromTheFutureIsTakenOver(t *testing.T) {
	s := store(t)
	signedSession(t, s)
	p := filepath.Join(s.sessions(), fileKey(signSession)+".lock")
	put := func(at time.Time) {
		t.Helper()
		if err := os.WriteFile(p, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(p, at, at); err != nil {
			t.Fatal(err)
		}
	}
	put(time.Now().Add(time.Hour))
	start := time.Now()
	note(t, s, signSession, "one more")
	if took := time.Since(start); took > time.Second {
		t.Errorf("the append took %s", took)
	}
	put(time.Now().Add(time.Hour))
	rotate(t, s)
	os.Remove(p)
	put(time.Now().Add(time.Second)) // a clock that is a little ahead: the writer runs
	if _, err := lock(p, 50*time.Millisecond, 5*time.Second); err == nil {
		t.Error("a running writer's lock was taken")
	}
}
