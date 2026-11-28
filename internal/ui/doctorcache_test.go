// SPDX-License-Identifier: Apache-2.0

package ui

import (
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/OneDro1d/onedroid-indie/internal/recorder"
)

// waitCheck waits until no check runs.
func waitCheck(t *testing.T, sv *Server) {
	t.Helper()
	sv.dmu.Lock()
	done := sv.ddone
	sv.dmu.Unlock()
	if done == nil {
		return
	}
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("the background check never finished")
	}
}

// The sessions page checks the doctor findings on its first request, shows that check until it is
// doctorEvery old, then shows it once more while the next one runs in the background, and after that
// the new check. With doctorEvery 0 every request checks.
func TestDoctorFindingsRefreshInTheBackground(t *testing.T) {
	s := newStore(t)
	session(t, s)
	sv := server(t, s)
	sv.roots = func() []string { return nil }
	var mu sync.Mutex
	clock := time.Date(2026, 11, 23, 10, 0, 0, 0, time.UTC)
	sv.now = func() time.Time { mu.Lock(); defer mu.Unlock(); return clock }
	advance := func(d time.Duration) { mu.Lock(); clock = clock.Add(d); mu.Unlock() }
	checks := 0
	sv.inspect = func(s recorder.Store, settings, only string, now time.Time) recorder.Report {
		mu.Lock()
		checks++
		mu.Unlock()
		return recorder.Inspect(s, settings, only, now)
	}
	count := func() int { mu.Lock(); defer mu.Unlock(); return checks }

	_, at1, ok := sv.findings()
	if !ok || !at1.Equal(clock) || count() != 1 {
		t.Fatalf("first check: ok %v at %v (now %v), %d checks", ok, at1, clock, count())
	}
	advance(10 * time.Second)
	if _, at, _ := sv.findings(); !at.Equal(at1) || count() != 1 {
		t.Fatalf("within doctorEvery: at %v, %d checks", at, count())
	}
	advance(DoctorEvery)
	if _, at, _ := sv.findings(); !at.Equal(at1) {
		t.Fatalf("a stale check must be shown while the next runs, got %v", at)
	}
	waitCheck(t, sv)
	if _, at, _ := sv.findings(); !at.After(at1) || count() != 2 {
		t.Fatalf("the new check is not shown: at %v, %d checks", at, count())
	}
	if body := get(t, sv, "/"); !strings.Contains(body, "checked at ") || !strings.Contains(body, "again at most every 30 seconds") {
		t.Errorf("the page does not say when it checked")
	}

	sv.doctorEvery = 0
	advance(time.Second)
	if _, at, _ := sv.findings(); !at.Equal(sv.now()) {
		t.Fatalf("doctorEvery 0 must check on every request")
	}
}

// A first check slower than doctorWait does not hold the page: it says it is checking, and the next
// request after the check ends shows the findings. Only one check runs at a time.
func TestSlowFirstCheckDoesNotHoldThePage(t *testing.T) {
	s := newStore(t)
	session(t, s)
	sv := server(t, s)
	sv.roots = func() []string { return nil }
	sv.doctorWait = 20 * time.Millisecond
	release := make(chan struct{})
	var mu sync.Mutex
	running := 0
	sv.inspect = func(s recorder.Store, settings, only string, now time.Time) recorder.Report {
		mu.Lock()
		running++
		if running > 1 {
			t.Errorf("%d checks at once", running)
		}
		mu.Unlock()
		<-release
		mu.Lock()
		running--
		mu.Unlock()
		return recorder.Report{Findings: []recorder.Finding{{Severity: "problem", Text: "found by the slow check"}}}
	}
	t0 := time.Now()
	body := get(t, sv, "/")
	if d := time.Since(t0); d > 5*time.Second {
		t.Fatalf("the page waited %v for the check", d)
	}
	if !strings.Contains(body, "Checking: the hooks") || strings.Contains(body, "found by the slow check") || strings.Contains(body, `class="ok">OK`) {
		t.Fatalf("while checking, the page must say so and claim nothing")
	}
	get(t, sv, "/") // a second request while it runs starts no second check
	close(release)
	waitCheck(t, sv)
	if body := get(t, sv, "/"); !strings.Contains(body, "found by the slow check") {
		t.Fatalf("the finished check is not shown")
	}
}

// Warm starts the first check before any request.
func TestWarmStartsTheFirstCheck(t *testing.T) {
	s := newStore(t)
	session(t, s)
	sv := server(t, s)
	sv.roots = func() []string { return nil }
	done := make(chan struct{})
	sv.inspect = func(s recorder.Store, settings, only string, now time.Time) recorder.Report {
		defer close(done)
		return recorder.Inspect(s, settings, only, now)
	}
	sv.Warm()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("Warm started no check")
	}
	waitCheck(t, sv)
	if _, _, ok := sv.findings(); !ok {
		t.Fatal("the warmed check is not kept")
	}
}
