// SPDX-License-Identifier: Apache-2.0

//go:build unix

package recorder

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// The sixth check of #28, N3 (its Stop half), under a swap: the Stop now drops the turn's leftovers through the claims
// folder it holds open. A removal by path (forget_files_by_path, the old os.Remove of claims/<id>.pending) passes the
// planted-link test, because forgetIn opens nothing through a link; only an exchange of claims/ with a link to an
// outside folder between the open and the removals shows it. Every call gets a window: before each, the real claims/
// (held open, wherever the exchange has moved it) gets the session's leftovers back. This calls forgetSubmitted alone
// (the seventh check of #28, F1: named for the Stop, it never ran takeSubmitted, which still removed by path).
// TestRealStopUnderAClaimsExchange (claimstop8_unix_test.go) drives the real Stop.
func TestForgetSubmittedUnderAnExchange(t *testing.T) {
	const d = 2 * time.Second
	s := Store{Dir: t.TempDir()}
	inside := filepath.Join(s.Dir, "claims")
	outside := t.TempDir()
	k := fileKey("zz")
	names := []string{k + ".pending", k + ".submitted"}
	for _, dir := range []string{inside, outside} {
		if err := os.MkdirAll(filepath.Join(dir, k+".written"), 0o700); err != nil {
			t.Fatal(err)
		}
		for _, n := range append(names, filepath.Join(k+".written", storeName(1))) {
			if err := os.WriteFile(filepath.Join(dir, n), []byte("precious\n"), 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}
	link := filepath.Join(s.Dir, "claimslink")
	if err := os.Symlink(outside, link); err != nil {
		t.Fatal(err)
	}
	held, err := os.OpenRoot(inside)
	if err != nil {
		t.Fatal(err)
	}
	defer held.Close()
	removed := 0
	again := func() {
		for _, n := range names {
			if _, err := held.Lstat(n); err != nil {
				removed++
				if f, err := held.Create(n); err == nil {
					f.Close()
				}
			}
		}
		if _, err := held.Lstat(k + ".written"); err != nil {
			held.Mkdir(k+".written", 0o700)
		}
		if f, err := held.Create(filepath.Join(k+".written", storeName(1))); err == nil {
			f.Close()
		}
	}

	stop := exchanging(t, inside, link)
	done := make(chan int, 1)
	go func() {
		n := 0
		for end := time.Now().Add(d); time.Now().Before(end); n++ {
			again()
			forgetSubmitted(s, "zz")
		}
		done <- n
	}()
	select {
	case n := <-done:
		x := stop()
		t.Logf("%d calls, %d exchanges, the real leftovers removed %d times", n, x, removed)
		if n == 0 || x == 0 || removed == 0 {
			t.Fatalf("%d calls, %d exchanges, %d removals: the test proves nothing", n, x, removed)
		}
	case <-time.After(d + 5*time.Second):
		stop()
		t.Fatalf("forgetSubmitted blocked while claims/ was exchanged")
	}
	for _, n := range append(names, filepath.Join(k+".written", storeName(1))) {
		if !exists(filepath.Join(outside, n)) {
			t.Errorf("forgetSubmitted removed the outside %s through the exchanged claims/", n)
		}
	}
}
