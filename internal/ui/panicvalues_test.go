// SPDX-License-Identifier: Apache-2.0

package ui

// Unprintable panic values (String, Error, both, a pointer receiver, a wrapped error, at depths 1, 2
// and 5) never end the dashboard, in the background path and the request path. Written by the
// independent checker of #18 (round 3) and kept as regression tests.

import (
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/OneDro1d/onedroid-indie/internal/recorder"
)

// r3Str's String panics with an r3Str one level shallower; at level 0 it panics with a plain string,
// which fmt can print. So a value at level >= 1 cannot be printed ("panic while printing panic value").
type r3Str struct {
	level int
	msg   string
}

func (v r3Str) String() string {
	if v.level > 0 {
		panic(r3Str{v.level - 1, v.msg})
	}
	panic("inner " + v.msg)
}

// r3Err is the same through Error, each panic value an error.
type r3Err struct{ level int }

func (v r3Err) Error() string {
	if v.level > 0 {
		panic(r3Err{v.level - 1})
	}
	panic(fmt.Errorf("inner error"))
}

// r3Mixed alternates String and Error panics: a Stringer that panics with an error that panics with a Stringer...
type r3Mixed struct{ level int }
type r3MixedErr struct{ level int }

func (v r3Mixed) String() string {
	if v.level > 0 {
		panic(r3MixedErr{v.level - 1})
	}
	panic("inner mixed")
}
func (v r3MixedErr) Error() string {
	if v.level > 0 {
		panic(r3Mixed{v.level - 1})
	}
	panic("inner mixed err")
}

// r3Wrap wraps an error (fmt.Errorf would print the inner one at construction).
type r3Wrap struct{ inner error }

func (w r3Wrap) Error() string { return "wrapped: " + w.inner.Error() }
func (w r3Wrap) Unwrap() error { return w.inner }

const r3Unprintable = "the recording check stopped with an error: (its value could not be printed)"

func r3Clock() (func() time.Time, func(time.Duration)) {
	var mu sync.Mutex
	clock := time.Date(2026, 11, 23, 12, 0, 0, 0, time.UTC)
	now := func() time.Time { mu.Lock(); defer mu.Unlock(); return clock }
	adv := func(d time.Duration) { mu.Lock(); clock = clock.Add(d); mu.Unlock() }
	return now, adv
}

func r3Values() map[string]any {
	m := map[string]any{}
	for _, d := range []int{1, 2, 5} {
		m[fmt.Sprintf("String_depth%d", d)] = r3Str{level: d}
		m[fmt.Sprintf("Error_depth%d", d)] = r3Err{level: d}
		m[fmt.Sprintf("Mixed_depth%d", d)] = r3Mixed{level: d}
		m[fmt.Sprintf("PtrString_depth%d", d)] = &r3Str{level: d}
		m[fmt.Sprintf("Wrapped_depth%d", d)] = r3Wrap{r3Err{level: d}}
	}
	return m
}

// Background path: the unprintable panic is a finding, the page keeps serving, and the check after
// doctorEvery, now good, shows OK.
func TestPanicText_UnprintableBackground(t *testing.T) {
	for name, val := range r3Values() {
		val := val
		t.Run(name, func(t *testing.T) {
			s := newStore(t)
			session(t, s)
			sv := server(t, s)
			sv.roots = func() []string { return nil }
			now, adv := r3Clock()
			sv.now = now
			sv.inspect = func(recorder.Store, string, string, time.Time) recorder.Report { panic(val) }
			get(t, sv, "/")
			waitCheck(t, sv)
			body := get(t, sv, "/")
			if !strings.Contains(body, r3Unprintable) || strings.Contains(body, `class="ok">OK`) {
				t.Fatalf("not a finding: %q", r3Snip(body))
			}
			// Still serving other pages.
			for _, p := range []string{"/", "/alerts", "/session?id=" + sid} {
				get(t, sv, p)
			}
			// A later good check shows OK.
			sv.inspect = func(recorder.Store, string, string, time.Time) recorder.Report {
				return recorder.Report{Settings: sv.settings}
			}
			adv(DoctorEvery + time.Second)
			get(t, sv, "/") // shows the stale finding, starts the recheck
			waitCheck(t, sv)
			body = get(t, sv, "/")
			if !strings.Contains(body, `class="ok">OK`) || strings.Contains(body, "could not be printed") {
				t.Fatalf("later good check is not OK: %q", r3Snip(body))
			}
		})
	}
}

// Request path (doctorEvery <= 0): the same, on every request.
func TestPanicText_UnprintableRequestPath(t *testing.T) {
	for name, val := range r3Values() {
		val := val
		t.Run(name, func(t *testing.T) {
			s := newStore(t)
			session(t, s)
			sv := server(t, s)
			sv.roots = func() []string { return nil }
			sv.doctorEvery = 0
			sv.inspect = func(recorder.Store, string, string, time.Time) recorder.Report { panic(val) }
			for i := 0; i < 3; i++ {
				body := get(t, sv, "/")
				if !strings.Contains(body, r3Unprintable) || strings.Contains(body, `class="ok">OK`) {
					t.Fatalf("request %d: not a finding: %q", i, r3Snip(body))
				}
			}
			get(t, sv, "/alerts")
			sv.inspect = func(recorder.Store, string, string, time.Time) recorder.Report {
				return recorder.Report{Settings: sv.settings}
			}
			if body := get(t, sv, "/"); !strings.Contains(body, `class="ok">OK`) {
				t.Fatalf("later good check is not OK: %q", r3Snip(body))
			}
		})
	}
}

// Many concurrent requests in the request path, each panicking with an unprintable value: all answer.
func TestPanicText_UnprintableConcurrentRequestPath(t *testing.T) {
	s := newStore(t)
	session(t, s)
	sv := server(t, s)
	sv.roots = func() []string { return nil }
	sv.doctorEvery = 0
	sv.inspect = func(recorder.Store, string, string, time.Time) recorder.Report { panic(r3Str{level: 3}) }
	var wg sync.WaitGroup
	errs := make(chan string, 40)
	for i := 0; i < 40; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			rec := do(sv, "GET", "/", nil, nil)
			if rec.Code != 200 || !strings.Contains(rec.Body.String(), r3Unprintable) {
				errs <- fmt.Sprintf("code %d", rec.Code)
			}
		}()
	}
	wg.Wait()
	close(errs)
	for e := range errs {
		t.Fatal(e)
	}
}

// A level-0 value IS printable (fmt prints "%!v(PANIC=String method: ...)"), and a credential in the
// inner panic's text is redacted: the recover does not swallow printable values.
func TestPanicText_PrintableInnerPanicCredentialRedacted(t *testing.T) {
	s := newStore(t)
	session(t, s)
	sv := server(t, s)
	sv.roots = func() []string { return nil }
	sv.inspect = func(recorder.Store, string, string, time.Time) recorder.Report {
		panic(r3Str{level: 0, msg: "key " + awsKey + " end"})
	}
	get(t, sv, "/")
	waitCheck(t, sv)
	body := get(t, sv, "/")
	if !strings.Contains(body, "PANIC=String method: inner key [REDACTED:") || strings.Contains(body, "could not be printed") {
		t.Fatalf("printable inner panic not shown: %q", r3Snip(body))
	}
	if strings.Contains(body, awsTail) {
		t.Fatal("credential on the page")
	}
}

func r3Snip(body string) string {
	i := strings.Index(body, "Is it recording")
	if i < 0 {
		i = 0
	}
	j := i + 1500
	if j > len(body) {
		j = len(body)
	}
	return body[i:j]
}
