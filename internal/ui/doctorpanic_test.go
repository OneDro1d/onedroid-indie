// SPDX-License-Identifier: Apache-2.0

package ui

import (
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/OneDro1d/onedroid-indie/internal/recorder"
)

// A check that panics in the background does not end the dashboard (round 2 of the #17 check, nit N4):
// the page says the check failed, as a finding, and the next check runs when this one is old.
func TestDoctorCheckPanicIsAFinding(t *testing.T) {
	s := newStore(t)
	session(t, s)
	sv := server(t, s)
	sv.roots = func() []string { return nil }
	calls := 0
	sv.inspect = func(recorder.Store, string, string, time.Time) recorder.Report {
		calls++
		panic("boom")
	}
	body := get(t, sv, "/")
	waitCheck(t, sv)
	body = get(t, sv, "/")
	if !strings.Contains(body, "the recording check stopped with an error: boom") {
		t.Fatalf("the panic is not shown as a finding")
	}
	if strings.Contains(body, `class="ok">OK`) {
		t.Fatal("OK shown after a failed check")
	}
	sv.doctorEvery = 0
	if body := get(t, sv, "/"); !strings.Contains(body, "stopped with an error: boom") {
		t.Fatal("the request path does not report a panicking check either")
	}
}

// A panic's text is redacted like the rest of the page (the #18 check): a credential in it is never shown.
func TestDoctorCheckPanicTextIsRedacted(t *testing.T) {
	s := newStore(t)
	session(t, s)
	sv := server(t, s)
	sv.roots = func() []string { return nil }
	sv.inspect = func(recorder.Store, string, string, time.Time) recorder.Report {
		panic("bad key " + awsKey)
	}
	get(t, sv, "/")
	waitCheck(t, sv)
	body := get(t, sv, "/")
	if !strings.Contains(body, "the recording check stopped with an error: bad key") {
		t.Fatal("the panic is not shown as a finding")
	}
	if strings.Contains(body, awsTail) {
		t.Fatal("the credential in the panic's text is on the page")
	}
	sv.doctorEvery = 0
	if body := get(t, sv, "/"); strings.Contains(body, awsTail) {
		t.Fatal("the credential in the panic's text is on the page (request path)")
	}
}

// A registered own key with a generic credential inside it is hidden whole (round 2 of the #18 check, N3):
// own keys go first, so the generic rule cannot take the inner part and leave the rest of the own key.
func TestDoctorCheckPanicOwnKeyAroundGenericHiddenWhole(t *testing.T) {
	s := newStore(t)
	session(t, s)
	own := "pre." + awsKey + ".post"
	if err := recorder.AddKey(s, "mine", own, time.Now()); err != nil {
		t.Fatal(err)
	}
	sv := server(t, s)
	sv.roots = func() []string { return nil }
	sv.inspect = func(recorder.Store, string, string, time.Time) recorder.Report {
		panic("login with " + own + " failed")
	}
	get(t, sv, "/")
	waitCheck(t, sv)
	body := get(t, sv, "/")
	if !strings.Contains(body, "stopped with an error: login with [REDACTED:"+recorder.OwnKeyRule+"] failed") {
		t.Fatal("the own key is not hidden whole")
	}
	for _, part := range []string{awsTail, "pre.", ".post"} {
		if strings.Contains(body, part) {
			t.Fatalf("part %q of the own key is on the page", part)
		}
	}
}

// nestedPanic's String panics with a value whose String panics too: fmt recovers the first panic, then
// re-panics while printing the second ("panic while printing panic value").
type nestedPanic struct{ depth int }

func (n nestedPanic) String() string {
	if n.depth > 0 {
		panic(nestedPanic{n.depth - 1})
	}
	panic("inner")
}

// A panic value that cannot be printed does not end the dashboard (round 2 of the #18 check, D1): the
// check is a finding, the page answers, and the next check still runs.
func TestDoctorCheckUnprintablePanicIsAFinding(t *testing.T) {
	s := newStore(t)
	session(t, s)
	sv := server(t, s)
	sv.roots = func() []string { return nil }
	sv.inspect = func(recorder.Store, string, string, time.Time) recorder.Report {
		panic(nestedPanic{1})
	}
	get(t, sv, "/")
	waitCheck(t, sv)
	body := get(t, sv, "/")
	if !strings.Contains(body, "the recording check stopped with an error: (its value could not be printed)") ||
		strings.Contains(body, `class="ok">OK`) {
		t.Fatal("an unprintable panic is not shown as a finding")
	}
	sv.doctorEvery = 0
	if body := get(t, sv, "/"); !strings.Contains(body, "(its value could not be printed)") {
		t.Fatal("the request path does not report an unprintable panic")
	}
}

// A long panic text is cut after it is redacted (round 2 of the #18 check, N1), as the recorder cuts its
// summaries: it is not a page-sized finding on every refresh, and no part of a credential survives the cut.
func TestDoctorCheckLongPanicTextIsCut(t *testing.T) {
	s := newStore(t)
	session(t, s)
	sv := server(t, s)
	sv.roots = func() []string { return nil }
	long := strings.Repeat("x", PanicTextMax-10) + " " + awsKey + " " + strings.Repeat("y", 1<<20)
	sv.inspect = func(recorder.Store, string, string, time.Time) recorder.Report {
		panic(long)
	}
	get(t, sv, "/")
	waitCheck(t, sv)
	body := get(t, sv, "/")
	if !strings.Contains(body, "stopped with an error: xxxx") {
		t.Fatal("no finding")
	}
	if strings.Contains(body, strings.Repeat("y", 100)) {
		t.Fatal("the panic text is not cut")
	}
	for _, part := range []string{awsKey, awsTail, "AKIA" + awsTail[:4]} {
		if strings.Contains(body, part) {
			t.Fatalf("part %q of the credential survived the cut", part)
		}
	}
}

// A check that ends with runtime.Goexit, not a panic, is a finding too, and the next check still runs
// (the #18 check): before, the page said "checking" until the dashboard was restarted.
func TestDoctorCheckGoexitIsAFinding(t *testing.T) {
	s := newStore(t)
	session(t, s)
	sv := server(t, s)
	sv.roots = func() []string { return nil }
	sv.inspect = func(recorder.Store, string, string, time.Time) recorder.Report {
		runtime.Goexit()
		return recorder.Report{}
	}
	get(t, sv, "/")
	waitCheck(t, sv)
	sv.dmu.Lock()
	stuck := sv.ddone != nil
	sv.dmu.Unlock()
	if stuck {
		t.Fatal("a check that ended with Goexit is still marked as running")
	}
	body := get(t, sv, "/")
	if !strings.Contains(body, "the recording check stopped before it finished") || strings.Contains(body, `class="ok">OK`) {
		t.Fatal("a check that ended with Goexit is not shown as a finding")
	}
}
