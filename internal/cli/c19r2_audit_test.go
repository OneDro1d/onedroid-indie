// SPDX-License-Identifier: Apache-2.0

package cli

// Independent check, round 2, of PR #19: the audit's scrubber (auditstop.go), which still hides the
// own keys and then redacts the generic rules again. Synthetic credentials, built by concatenation.

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/OneDro1d/onedroid-indie/internal/recorder"
)

func TestC19r2AuditScrubberOnePass(t *testing.T) {
	s := recorder.Store{Dir: filepath.Join(t.TempDir(), "valor")}
	own := "pww_" + strings.Join([]string{"q8Lz2WkT", "v5Nd7RxY", "3mHc9JpB"}, "")
	tail := strings.Join([]string{"Hx7Lq2Wv", "9Rt4Mz6K"}, "")
	aws := "AKIA" + strings.Join([]string{"QX7Z3R9K", "2M4P6T8V"}, "")
	if err := recorder.AddKey(s, "work-token", own, time.Now()); err != nil {
		t.Fatal(err)
	}
	clean := scrubber(s)
	if got := clean("Authorization: Bearer " + own + "." + tail); strings.Contains(got, tail) || strings.Contains(got, own[4:12]) {
		t.Errorf("bearer around an own key: %q", got)
	}
	alone := clean("AWS_ACCESS_KEY_ID=" + aws)
	got := clean("key " + own + " and AWS_ACCESS_KEY_ID=" + aws)
	t.Logf("alone %q, beside an own key %q", alone, got)
	if got != "key [REDACTED:own-key] and "+alone {
		t.Errorf("beside an own key the audit reads %q, alone %q", got, alone)
	}
}
