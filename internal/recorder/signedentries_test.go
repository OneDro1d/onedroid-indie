// SPDX-License-Identifier: Apache-2.0

package recorder

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/OneDro1d/onedroid-indie/record"
)

// sequences names the entries, for a comparison.
func sequences(es []record.Entry) string {
	var ns []int64
	for _, e := range es {
		ns = append(ns, e.Sequence)
	}
	return fmt.Sprint(ns)
}

func TestSplitEntriesPartsTheRecordByItsSignatures(t *testing.T) {
	for name, c := range map[string]struct {
		change                func(t *testing.T, s Store, base string)
		signed, unsigned, why string
	}{
		"as written": {func(*testing.T, Store, string) {}, "[0 1 2 3]", "[]", ""},
		"an entry added": {func(t *testing.T, _ Store, base string) {
			addUnsigned(t, base, "toolu_2", func(e map[string]any) { e["sequence"] = 4 })
		}, "[0 1 2 3]", "[4]", whyOpenEnd},
		"an entry changed": {func(t *testing.T, _ Store, base string) {
			b, _ := os.ReadFile(base + ".jsonl")
			os.WriteFile(base+".jsonl", bytes.Replace(b, []byte("Bash: true"), []byte("Bash: trux"), 1), 0o600)
		}, "[1 2 3]", "[0]", whyBrokenBefore},
		"the last entry cut off, with its signature": {func(t *testing.T, _ Store, base string) {
			dropLastLine(t, base+".jsonl")
			dropLastLine(t, base+".sigs")
			dropLastLine(t, base+".manifests.jsonl")
		}, "[0 1 2]", "[]", whyCutOff},
		"the last entry cut off, the first one with a high number": {func(t *testing.T, _ Store, base string) {
			for _, x := range []string{".jsonl", ".sigs", ".manifests.jsonl"} {
				dropLastLine(t, base+x)
			}
			b, _ := os.ReadFile(base + ".jsonl") // of the same length, so what follows still verifies
			b = bytes.Replace(b, []byte(`"sequence":0,`), []byte(`"sequence":99,`), 1)
			os.WriteFile(base+".jsonl", bytes.Replace(b, []byte("Bash: true"), []byte("Bash: tru"), 1), 0o600)
		}, "[1 2]", "[99]", whyCutOff},
		"no signatures": {func(t *testing.T, _ Store, base string) { os.Remove(base + ".sigs") }, "[]", "[0 1 2 3]", whyNoSignatures},
		"no key":        {func(t *testing.T, s Store, _ string) { os.Remove(filepath.Join(s.Dir, "passlist.key")) }, "[]", "[0 1 2 3]", whyNoKey},
		"no record":     {func(t *testing.T, _ Store, base string) { os.Remove(base + ".jsonl") }, "[]", "[]", whyNoSignatures},
	} {
		s := store(t)
		okRun("toolu_1", "true", "a").record(t, s)
		okRun("toolu_2", "ls", "b").record(t, s)
		base := filepath.Join(s.sessions(), hbSession)
		c.change(t, s, base)
		signed, unsigned, why := SplitEntries(s, hbSession)
		if sequences(signed) != c.signed || sequences(unsigned) != c.unsigned || why != c.why {
			t.Errorf("%s: signed %s, unsigned %s, %q", name, sequences(signed), sequences(unsigned), why)
		}
	}
}

// As SignedCalls, it reads the record again when a hook was appending to it, and does not wait for ever.
func TestSplitEntriesWaitsForAnAppendToEnd(t *testing.T) {
	s := store(t)
	okRun("toolu_1", "ls", "a").record(t, s)
	base := filepath.Join(s.sessions(), hbSession)
	sigs, _ := os.ReadFile(base + ".sigs")
	dropLastLine(t, base+".sigs")
	os.WriteFile(base+".lock", nil, 0o600)
	go func() {
		time.Sleep(150 * time.Millisecond)
		os.WriteFile(base+".sigs", sigs, 0o600)
		os.Remove(base + ".lock")
	}()
	if signed, unsigned, why := SplitEntries(s, hbSession); why != "" || len(unsigned) != 0 || len(signed) != 2 {
		t.Errorf("after the append: %d signed, %d unsigned, %q", len(signed), len(unsigned), why)
	}
	// one append after the other
	stop, done := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(done)
		for i := 0; ; i++ {
			select {
			case <-stop:
				return
			default:
				okRun(fmt.Sprintf("toolu_w%d", i), "ls", "a").record(t, s)
			}
		}
	}()
	for i := 0; i < 40; i++ {
		if _, unsigned, why := SplitEntries(s, hbSession); why != "" || len(unsigned) != 0 {
			t.Errorf("read %d, while calls are recorded: %d unsigned, %q", i, len(unsigned), why)
			break
		}
	}
	close(stop)
	<-done
	dropLastLine(t, base+".sigs")
	os.WriteFile(base+".lock", nil, 0o600)
	appendWait = 100 * time.Millisecond
	defer func() { appendWait = 3 * time.Second }()
	if _, unsigned, why := SplitEntries(s, hbSession); why != whyOpenEnd || len(unsigned) != 1 {
		t.Errorf("a lock left behind: %d unsigned, %q", len(unsigned), why)
	}
}
