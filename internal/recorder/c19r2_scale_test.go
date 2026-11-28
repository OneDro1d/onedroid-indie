// SPDX-License-Identifier: Apache-2.0

package recorder

// Independent check, round 2, of PR #19: how line's time grows with a text that holds an own key
// and a generic credential every 100 bytes (C19R2_PERF=1). Synthetic credentials.

import (
	"os"
	"strings"
	"testing"
	"time"
)

func TestC19r2LineScaling(t *testing.T) {
	if os.Getenv("C19R2_PERF") == "" {
		t.Skip("C19R2_PERF not set")
	}
	s := store(t)
	if err := AddKey(s, "work-token", ownKeyV, time.Now()); err != nil {
		t.Fatal(err)
	}
	g := loadGuard(s)
	unit := "key " + ownKeyV + " and AWS_ACCESS_KEY_ID=" + fakeKey + " then plain words to fill it up ok; "
	bearer := "GET /x HTTP/1.1 Authorization: Bearer " + ownKeyV + ".abcdefghij 200 OK plain words here; "
	for _, mb := range []int{1, 2, 4, 8} {
		for name, u := range map[string]string{"own+aws": unit, "bearer(own)": bearer} {
			x := strings.Repeat(u, (mb<<20)/len(u))
			best := time.Duration(1 << 62)
			for i := 0; i < 2; i++ {
				t0 := time.Now()
				g.line(x)
				if d := time.Since(t0); d < best {
					best = d
				}
			}
			t.Logf("SCALE line %dMB %s best=%v", mb, name, best.Round(time.Millisecond))
		}
	}
}
