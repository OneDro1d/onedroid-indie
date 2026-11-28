// SPDX-License-Identifier: Apache-2.0

package recorder

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// doctor reports a store file that is a link or not a regular file (a lock, a record, errors.log), as a
// problem naming it; a store with none reports none.
func TestDoctorReportsNonRegularStoreFiles(t *testing.T) {
	s, settings, _ := doctorEnv(t)
	fire(t, s, "SessionStart", map[string]any{"source": "startup"})
	if r := Doctor(s, settings, "", time.Now()); r.Problems() {
		t.Fatalf("a clean store has problems:\n%s", texts(r))
	}
	outside := filepath.Join(t.TempDir(), "outside")
	os.WriteFile(outside, []byte("untouched\n"), 0o600)
	other := "99999999-2222-3333-4444-555555555555"
	if err := os.Symlink(outside, filepath.Join(s.sessions(), other+".jsonl")); err != nil {
		t.Skipf("no symlinks here: %v", err)
	}
	os.Mkdir(filepath.Join(s.sessions(), hbSession+".lock"), 0o700)
	r := Doctor(s, settings, "", time.Now())
	if !r.Problems() {
		t.Fatalf("doctor found nothing:\n%s", texts(r))
	}
	out := texts(r)
	for _, want := range []string{other + ".jsonl", hbSession + ".lock", "not a regular file"} {
		if !strings.Contains(out, want) {
			t.Errorf("doctor does not name %q:\n%s", want, out)
		}
	}
	if b, _ := os.ReadFile(outside); string(b) != "untouched\n" {
		t.Errorf("the file behind the link was written: %q", b)
	}
}
