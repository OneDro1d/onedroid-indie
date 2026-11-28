// SPDX-License-Identifier: Apache-2.0

package plane

import (
	"strings"
	"testing"
	"time"

	"github.com/OneDro1d/onedroid-indie/internal/recorder"
	"github.com/OneDro1d/onedroid-indie/record"
)

// With the recorder's "full" text mode a local summary can be far longer than the wire's 512 characters.
// The plane gets the usual cut (511 characters and the marker); the whole text stays on this machine, and
// the entry is delivered, not skipped.
func TestSyncCutsLongSummaryToTheWireLimit(t *testing.T) {
	f := newFake(t)
	home := t.TempDir()
	if _, err := Connect(home, f.srv.URL, goodCode, opts(f)); err != nil {
		t.Fatal(err)
	}
	long := "prompt: " + strings.Repeat("a", 600) + "END-OF-THE-WHOLE-TEXT"
	e := record.Entry{Agent: "claude-code", SessionID: "s-long", Kind: record.KindPrompt, Summary: long, TSAgent: time.Now()}
	if err := (recorder.Store{Dir: home}).Append("s-long", []record.Entry{e}, nil); err != nil {
		t.Fatal(err)
	}
	r, err := Sync(home, opts(f))
	if err != nil || r.Sent != 1 || r.Skipped != 0 {
		t.Fatalf("sync = %+v %v", r, err)
	}
	for _, body := range f.bodies {
		if strings.Contains(string(body), "END-OF-THE-WHOLE-TEXT") {
			t.Error("the whole text was sent to the plane")
		}
		if !strings.Contains(string(body), strings.Repeat("a", 500)+"…") {
			t.Error("the cut summary (511 characters, then the marker) was not sent")
		}
	}
}
