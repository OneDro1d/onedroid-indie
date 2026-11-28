// SPDX-License-Identifier: Apache-2.0

package passlist

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Keep stores a copy of a signed list in the record home, readable by its owner only, under a name
// that sorts by time and does not depend on where --out pointed.
func TestKeepStoresACopyAndIsIdempotent(t *testing.T) {
	home := t.TempDir()
	raw := signed(t, key(t), sample())
	p, err := Keep(home, raw)
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Dir(p) != filepath.Join(home, "passlists") || !strings.HasPrefix(filepath.Base(p), "20261110T210000Z-") || !strings.HasSuffix(p, ".json") {
		t.Errorf("path %s", p)
	}
	got, err := os.ReadFile(p)
	if err != nil || string(got) != string(raw) {
		t.Errorf("the copy is the list, byte for byte: %v", err)
	}
	p2, err := Keep(home, raw)
	if err != nil || p2 != p {
		t.Errorf("the same list is kept once: %s %v", p2, err)
	}
	if es, _ := os.ReadDir(filepath.Join(home, "passlists")); len(es) != 1 {
		t.Errorf("%d files", len(es))
	}
}

func TestKeepRefusesWhatIsNotAList(t *testing.T) {
	if _, err := Keep(t.TempDir(), []byte("not json")); err == nil {
		t.Error("a file that is no pass list is not kept")
	}
}

// Saved lists what the home holds, newest first, each with whether its signature verifies and
// whether this machine's key signed it; a changed or foreign list is shown, flagged, never hidden.
func TestSavedVerifiesEachListAndFlagsTheOnesItCannotTrust(t *testing.T) {
	home := t.TempDir()
	k, _, err := LoadOrCreateKey(home)
	if err != nil {
		t.Fatal(err)
	}
	older, newer := sample(), sample()
	older.CreatedAt = time.Date(2026, 11, 9, 8, 0, 0, 0, time.UTC)
	good := signed(t, k, newer)
	if _, err := Keep(home, signed(t, k, older)); err != nil {
		t.Fatal(err)
	}
	if _, err := Keep(home, good); err != nil {
		t.Fatal(err)
	}
	// a list another machine signed
	foreign := sample()
	foreign.CreatedAt = time.Date(2026, 11, 8, 8, 0, 0, 0, time.UTC)
	if _, err := Keep(home, signed(t, key(t), foreign)); err != nil {
		t.Fatal(err)
	}
	// a list changed after signing, put in the folder by hand
	changed := strings.Replace(string(good), `"verdict": "fail"`, `"verdict": "pass"`, 1)
	if changed == string(good) {
		t.Fatal("fixture: nothing changed")
	}
	if err := os.WriteFile(filepath.Join(home, "passlists", "20261107T000000Z-hand.json"), []byte(changed), 0o600); err != nil {
		t.Fatal(err)
	}
	// a runner's list
	if err := os.MkdirAll(filepath.Join(home, "plane", "runs"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, "plane", "runs", "req-1.passlist.json"), signed(t, k, sample()), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, "passlists", "junk.json"), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}

	got := Saved(home, PublicOf(home))
	if len(got) != 6 {
		t.Fatalf("%d lists: %+v", len(got), got)
	}
	by := map[string]SavedList{}
	for _, s := range got {
		by[filepath.Base(s.Path)] = s
	}
	if !got[0].Report.OK || got[0].Source == "" {
		t.Errorf("newest first: %+v", got[0])
	}
	for i := 1; i < len(got); i++ {
		if got[i].Created.After(got[i-1].Created) {
			t.Errorf("not newest first at %d", i)
		}
	}
	if s := by["20261107T000000Z-hand.json"]; s.Report.OK || len(s.Report.Problems) == 0 {
		t.Errorf("a changed list does not verify: %+v", s.Report)
	}
	if s := by["junk.json"]; s.Report.OK || len(s.Report.Problems) == 0 {
		t.Errorf("junk is shown with its problem: %+v", s)
	}
	var runner, foreignSeen, own int
	for _, s := range got {
		switch {
		case s.Source == "runner":
			runner++
		case s.Report.OK && !s.OwnKey:
			foreignSeen++
		case s.Report.OK && s.OwnKey:
			own++
		}
	}
	if runner != 1 || foreignSeen != 1 || own != 2 {
		t.Errorf("runner %d, other key %d, this machine's %d", runner, foreignSeen, own)
	}
}

// PublicOf reads the key's public half without ever making a key: a read-only page must not.
func TestPublicOfNeverCreatesAKey(t *testing.T) {
	home := t.TempDir()
	if got := PublicOf(home); got != "" {
		t.Errorf("no key yet: %q", got)
	}
	if _, err := os.Stat(filepath.Join(home, "passlist.key")); err == nil {
		t.Error("PublicOf made a key")
	}
	k, _, _ := LoadOrCreateKey(home)
	if got := PublicOf(home); got != k.Public() {
		t.Errorf("%q != %q", got, k.Public())
	}
}
