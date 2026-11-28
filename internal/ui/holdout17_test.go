// SPDX-License-Identifier: Apache-2.0

package ui

// Cases held back from PR #17's independent checks and run only by the author, now kept as regression
// tests: many requests during the first check, and the alerts page cap.

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/OneDro1d/onedroid-indie/internal/recorder"
)

// Many requests at once while the first check runs: one check, every page drawn, race-clean (-race).
func TestHoldout17_ConcurrentRequests(t *testing.T) {
	s := newStore(t)
	session(t, s)
	sv := server(t, s)
	sv.roots = func() []string { return nil }
	sv.doctorWait = time.Millisecond
	var mu sync.Mutex
	n := 0
	sv.inspect = func(s recorder.Store, settings, only string, now time.Time) recorder.Report {
		mu.Lock()
		n++
		mu.Unlock()
		time.Sleep(50 * time.Millisecond)
		return recorder.Inspect(s, settings, only, now)
	}
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			path := []string{"/", "/alerts", "/session?id=" + sid}[i%3]
			if rec := do(sv, http.MethodGet, path, nil, nil); rec.Code != 200 {
				t.Errorf("%s: %d", path, rec.Code)
			}
		}(i)
	}
	wg.Wait()
	waitCheck(t, sv)
	mu.Lock()
	defer mu.Unlock()
	if n != 1 {
		t.Fatalf("%d checks, want 1", n)
	}
}

// More alert groups than MaxAlertRows: the page lists the newest MaxAlertRows and says how many it left out.
func TestHoldout17_AlertsPageCap(t *testing.T) {
	s := newStore(t)
	os.MkdirAll(s.Dir, 0o700)
	var b []byte
	at := time.Date(2026, 11, 23, 9, 0, 0, 0, time.UTC)
	for i := 0; i < MaxAlertRows+37; i++ {
		a := recorder.Alert{AlertID: fmt.Sprintf("id-%04d", i), SessionID: sid, Sequence: int64(i + 1), RuleID: "r",
			ExcerptRedacted: fmt.Sprintf("x%d [REDACTED:r]", i), Status: "open", OpenedAt: at.Add(time.Duration(i) * time.Second)}
		line, _ := json.Marshal(a)
		b = append(append(b, line...), '\n')
	}
	os.WriteFile(filepath.Join(s.Dir, "alerts.jsonl"), b, 0o600)
	sv := server(t, s)
	sv.roots = func() []string { return nil }
	body := get(t, sv, "/alerts")
	if n := strings.Count(body, `<td class="mono">id-`); n != MaxAlertRows {
		t.Fatalf("%d rows, want %d", n, MaxAlertRows)
	}
	if !strings.Contains(body, "id-0536") || strings.Contains(body, "<td class=\"mono\">id-0036</td>") {
		t.Fatalf("not the newest listed")
	}
	if !strings.Contains(body, "The 37 alerts seen longest ago are not listed") || !strings.Contains(body, fmt.Sprintf("(%d open)", MaxAlertRows+37)) {
		t.Fatalf("the cut or the open count is not said")
	}
}
