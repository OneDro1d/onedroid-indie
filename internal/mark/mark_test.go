package mark

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/OneDro1d/onedroid-indie/internal/transcript"
	"github.com/OneDro1d/onedroid-indie/internal/valorline"
)

func TestSetIfNoneAtEndOfEveryFile(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "valor")
	root := t.TempDir()
	p := filepath.Join(root, "proj", "s1.jsonl")
	os.MkdirAll(filepath.Dir(p), 0o755)
	os.WriteFile(p, []byte("0123456789\n"), 0o644)
	if _, err := Read(dir); !errors.Is(err, ErrNone) {
		t.Fatalf("err = %v", err)
	}
	t0 := time.Date(2026, 10, 22, 12, 0, 0, 500, time.UTC)
	m, set, err := SetIfNone(dir, "init", t0, []string{root})
	if err != nil || !set || !m.At.Equal(t0.Truncate(time.Second)) || !m.Origin.Equal(m.At) {
		t.Fatalf("%+v %v %v", m, set, err)
	}
	// init sets each offset to the current end of file.
	if fs := m.Store.Files[p]; fs == nil || fs.Offset != 11 {
		t.Fatalf("offset = %+v", m.Store.Files)
	}
	m2, set, _ := SetIfNone(dir, "init", t0.Add(time.Hour), []string{root})
	if set || !m2.At.Equal(m.At) {
		t.Error("an existing mark is kept")
	}
	os.WriteFile(filepath.Join(dir, markName), []byte("{"), 0o600)
	if _, err := Read(dir); err == nil || errors.Is(err, ErrNone) {
		t.Errorf("unreadable mark: %v", err)
	}
	// A step-1a mark (a time, no reading state) gets one at the end of every file.
	os.WriteFile(filepath.Join(dir, markName), []byte(`{"version":1,"at":"2026-10-21T00:00:00Z","set_by":"init"}`), 0o600)
	m3, set, err := SetIfNone(dir, "init", t0, []string{root})
	if err != nil || set || m3.Store.Files[p] == nil || m3.Origin.IsZero() {
		t.Errorf("step-1a mark: %+v %v %v", m3, set, err)
	}
}

func TestPendingStartsScanBehindLost(t *testing.T) {
	dir := t.TempDir()
	if ReadPending(dir) != nil {
		t.Fatal("no pending yet")
	}
	st := transcript.NewStore()
	st.Files["f"] = &transcript.FileState{Offset: 5}
	p := &Pending{ID: "I", Store: st, Lines: []valorline.Line{{ID: "I", Model: "m"}}}
	if WritePending(dir, p) != nil || ReadPending(dir).Store.Files["f"].Offset != 5 {
		t.Fatal("pending round trip")
	}
	ClearPending(dir)
	if ReadPending(dir) != nil {
		t.Fatal("cleared")
	}

	for i := 0; i < keptCommits+5; i++ {
		WriteStart(dir, "sha"+string(rune('a'+i%26))+string(rune('a'+i/26)), Start{ID: "x", Store: st})
	}
	ents, _ := os.ReadDir(filepath.Join(dir, commitsDir))
	if len(ents) != keptCommits {
		t.Errorf("kept %d starts", len(ents))
	}
	if _, ok := ReadStart(dir, "nope"); ok {
		t.Error("unknown start")
	}

	key := BaseKey(st)
	if ReadScan(dir, key) != nil {
		t.Fatal("no scan yet")
	}
	WriteScan(dir, &Scan{Base: key, Store: Clone(st), Tally: NewTally(), Partial: true})
	if s := ReadScan(dir, key); s == nil || !s.Partial || ReadScan(dir, "other") != nil {
		t.Error("a scan belongs to its base")
	}
	st.Files["f"].Offset = 6
	if BaseKey(st) == key {
		t.Error("another base, another key")
	}

	SetBehind(dir, Behind{At: time.Now(), Hook: "prepare-commit-msg"})
	if ReadBehind(dir) == nil {
		t.Error("behind")
	}
	ClearBehind(dir)
	if ReadBehind(dir) != nil {
		t.Error("behind cleared")
	}

	l := valorline.Line{ID: "A", Model: "m"}
	AddLost(dir, []Lost{{Line: l, Commit: "c1"}, {Line: l, Commit: "c1"}})
	AddLost(dir, []Lost{{Line: l, Commit: "c1"}, {Line: l, Commit: "c2"}})
	if n := len(ReadLost(dir)); n != 2 {
		t.Errorf("lost = %d", n)
	}
}

func TestTally(t *testing.T) {
	ta := NewTally()
	ta.Add("m", "2026-10-22", "cwd", "s1", transcript.Tokens{Input: 10}, true)
	ta.Add("m", "2026-10-22", "paths", "s2", transcript.Tokens{Input: 30}, true)
	ta.Add("m:fast", "2026-10-21", "paths", "s2", transcript.Tokens{Output: 5}, false)
	if ta.Total() != 45 || ta.Messages != 2 || ta.TopSession() != "s2" || ta.ByDay["2026-10-21"]["m:fast"].Output != 5 || ta.ByRule["paths"] != 35 {
		t.Errorf("%+v", ta)
	}
}
