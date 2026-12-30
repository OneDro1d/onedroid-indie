// SPDX-License-Identifier: Apache-2.0

package plane

import (
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"testing"
	"time"

	"github.com/OneDro1d/onedroid-indie/runset"
)

var takenAt = time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)

func mustTake(t *testing.T, home, id string, expires, now time.Time) {
	t.Helper()
	if first, err := Take(home, id, expires, now); err != nil || !first {
		t.Fatalf("Take %s: first %v, %v", id, first, err)
	}
}

func wasTaken(t *testing.T, home, id string) (Taken, bool) {
	t.Helper()
	tk, ok, err := WasTaken(home, id)
	if err != nil {
		t.Fatalf("WasTaken %s: %v", id, err)
	}
	return tk, ok
}

func TestTakeOnce(t *testing.T) {
	home := filepath.Join(t.TempDir(), "valor")
	if _, ok := wasTaken(t, home, "run_a"); ok {
		t.Fatal("taken in a home that is not there")
	}
	mustTake(t, home, "run_a", takenAt.Add(time.Hour), takenAt)
	tk, ok := wasTaken(t, home, "run_a")
	if !ok || !tk.TakenAt.Equal(takenAt) || tk.RequestID != "run_a" {
		t.Fatalf("not remembered: %v %+v", ok, tk)
	}
	if first, err := Take(home, "run_a", takenAt.Add(time.Hour), takenAt); err != nil || first {
		t.Fatalf("taken twice: first %v, %v", first, err)
	}
	// ids that differ only in case are two requests, on every file system
	if _, ok := wasTaken(t, home, "run_A"); ok {
		t.Fatal("run_A counts as taken after run_a")
	}
	mustTake(t, home, "run_A", takenAt.Add(time.Hour), takenAt)
}

func TestTakeByManyAtOnce(t *testing.T) {
	home := t.TempDir()
	var wg sync.WaitGroup
	var mu sync.Mutex
	firsts := 0
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			first, err := Take(home, "run_a", takenAt.Add(time.Hour), takenAt)
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				t.Error(err)
			}
			if first {
				firsts++
			}
		}()
	}
	wg.Wait()
	if firsts != 1 {
		t.Fatalf("%d took it", firsts)
	}
}

func TestMarksStayOverADisconnect(t *testing.T) {
	home := t.TempDir()
	mustTake(t, home, "run_a", takenAt.Add(time.Hour), takenAt)
	if err := os.RemoveAll(Dir(home)); err != nil {
		t.Fatal(err)
	}
	if _, ok := wasTaken(t, home, "run_a"); !ok {
		t.Fatal("the mark went with plane/")
	}
}

func TestMarksGoADayAfterTheRequestExpired(t *testing.T) {
	home := t.TempDir()
	expires := takenAt.Add(time.Hour)
	mustTake(t, home, "run_a", expires, takenAt)
	mustTake(t, home, "run_b", expires.Add(72*time.Hour), expires.Add(23*time.Hour))
	if _, ok := wasTaken(t, home, "run_a"); !ok {
		t.Fatal("forgotten within the day")
	}
	mustTake(t, home, "run_c", expires.Add(72*time.Hour), expires.Add(25*time.Hour))
	if _, ok := wasTaken(t, home, "run_a"); ok {
		t.Fatal("still there after the day")
	}
	if _, ok := wasTaken(t, home, "run_b"); !ok {
		t.Fatal("an unexpired one went")
	}
}

func TestDamagedMarkStillCounts(t *testing.T) {
	home := t.TempDir()
	mustTake(t, home, "run_a", takenAt.Add(time.Hour), takenAt)
	p := takenPath(home, "run_a")
	if err := os.WriteFile(p, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(p, takenAt, takenAt); err != nil {
		t.Fatal(err)
	}
	if tk, ok := wasTaken(t, home, "run_a"); !ok || !tk.TakenAt.IsZero() {
		t.Fatalf("a damaged mark: %v %+v", ok, tk)
	}
	// it goes only when no request made at that time can still be valid
	mustTake(t, home, "run_b", takenAt.Add(48*time.Hour), takenAt.Add(47*time.Hour))
	if _, ok := wasTaken(t, home, "run_a"); !ok {
		t.Fatal("forgotten while its request may be valid")
	}
	late := takenAt.Add(runset.MaxLifetime + runset.MaxAhead + takenKeep + time.Minute)
	mustTake(t, home, "run_c", late.Add(time.Hour), late)
	if _, ok := wasTaken(t, home, "run_a"); ok {
		t.Fatal("kept for ever")
	}
}

func TestMarksLeaveOtherFilesAlone(t *testing.T) {
	home := t.TempDir()
	mustTake(t, home, "run_a", takenAt.Add(time.Hour), takenAt)
	other := filepath.Join(TakenDir(home), "notes.txt")
	if err := os.WriteFile(other, []byte("mine"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(other, takenAt, takenAt); err != nil {
		t.Fatal(err)
	}
	late := takenAt.Add(90 * 24 * time.Hour)
	mustTake(t, home, "run_b", late.Add(time.Hour), late)
	if _, err := os.Stat(other); err != nil {
		t.Fatal(err)
	}
}

func TestTakeSaysWhenItCannotTell(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("a path below a file is \"not found\" on Windows")
	}
	home := t.TempDir()
	// the folder's place is a file: nothing can be asked or marked
	if err := os.WriteFile(TakenDir(home), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := WasTaken(home, "run_a"); err == nil || ok {
		t.Errorf("WasTaken: %v %v, want an error", ok, err)
	}
	if first, err := Take(home, "run_a", takenAt.Add(time.Hour), takenAt); err == nil || first {
		t.Errorf("Take: %v %v, want an error", first, err)
	}
}
