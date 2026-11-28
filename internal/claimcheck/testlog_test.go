// SPDX-License-Identifier: Apache-2.0

package claimcheck

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"
)

// TestLogFormat is a port of the recognition in the witness's tests.pass 1.0.0 (claim_witness/methods/tests_pass.py at
// b159895): which of the four parsers, tried in order, accepts the text. These cases are that file's accept and reject
// rules; the counts are not ported.

const (
	goOK = `{"Time":"2026-11-26T10:00:00Z","Action":"run","Package":"p","Test":"TestA"}
{"Time":"2026-11-26T10:00:00Z","Action":"pass","Package":"p","Test":"TestA","Elapsed":0}
{"Time":"2026-11-26T10:00:00Z","Action":"pass","Package":"p","Elapsed":0.01}
`
	jestOK   = `{"numTotalTests":2,"numPassedTests":2,"numFailedTests":0,"numPendingTests":0,"testResults":[{"assertionResults":[{"status":"passed","title":"a","fullName":"a"}]}]}`
	junitOK  = `<?xml version="1.0" encoding="utf-8"?><testsuites><testsuite name="s" tests="1"><testcase classname="c" name="a"/></testsuite></testsuites>`
	pytestOK = `============================= test session starts ==============================
PASSED tests/test_a.py::test_a
PASSED tests/test_a.py::test_b
============================== 2 passed in 0.03s ===============================
`
)

func TestTestLogFormatRecognises(t *testing.T) {
	for _, c := range []struct {
		name, text, format string
	}{
		{"go test -json", goOK, "go"},
		{"go with blank lines and CRLF", strings.ReplaceAll(goOK, "\n", "\r\n\r\n"), "go"},
		{"go, one event", `{"Action":"pass"}`, "go"},
		{"go with a BOM", "\ufeff" + goOK, "go"},
		{"jest --json", jestOK, "jest"},
		{"jest, no results", `{"numTotalTests":0,"testResults":[]}`, "jest"},
		{"jest, numbers as strings", `{"numTotalTests":1,"numPassedTests":"1","numFailedTests":"0","testResults":[]}`, "jest"},
		{"junit testsuites", junitOK, "junit"},
		{"junit testsuite root", `<testsuite name="s"><testcase name="a"><failure message="x"/></testcase></testsuite>`, "junit"},
		{"junit in a BOM", "\ufeff" + junitOK, "junit"},
		{"junit with an unknown encoding declared", `<?xml version="1.0" encoding="ISO-8859-1"?><testsuite/>`, "junit"},
		{"junit with trailing whitespace and a comment", junitOK + "\n<!-- done -->\n", "junit"},
		{"pytest -rA summary", pytestOK, "pytest"},
		{"pytest with a duration in brackets", "=== 1 failed, 2 passed in 1.20s (0:00:01) ===\n", "pytest"},
		{"pytest, errors", "== 1 error in 0.10s ==\n", "pytest"},
		{"pytest, indented final line", "   ===== 3 passed in 0.5s =====   \n", "pytest"},
	} {
		if got := TestLogFormat(c.text); got != c.format {
			t.Errorf("%s: format %q, want %q", c.name, got, c.format)
		}
	}
}

func TestTestLogFormatRefuses(t *testing.T) {
	for _, c := range []struct{ name, text string }{
		{"empty", ""},
		{"blank", "\n  \n"},
		{"plain go test", "ok  \texample.com/rev\t0.001s\n"},
		{"npm text log", "> jest\nPASS src/a.test.js\nTests: 1 passed, 1 total\n"},
		{"go with a stray text line", goOK + "FAIL\texample.com/rev [build failed]\n"},
		{"go with a stray line first", "=== RUN TestA\n" + goOK},
		{"go, a line that is JSON without Action", goOK + `{"Time":"x"}` + "\n"},
		{"go, a line that is a JSON array", goOK + "[1]\n"},
		{"go, a truncated last line", goOK + `{"Action":"pa`},
		{"jest, a JSON object without testResults", `{"numTotalTests":1}`},
		{"jest, without numTotalTests", `{"testResults":[]}`},
		{"jest, numFailedTests not a number", `{"numTotalTests":1,"numFailedTests":"many","testResults":[]}`},
		{"jest, numPassedTests a list", `{"numTotalTests":1,"numPassedTests":[1],"testResults":[]}`},
		{"jest, a result that is not an object", `{"numTotalTests":1,"testResults":["x"]}`},
		{"jest, an assertion that is not an object", `{"numTotalTests":1,"testResults":[{"assertionResults":[3]}]}`},
		{"jest, testResults a number", `{"numTotalTests":1,"testResults":5}`},
		{"junit with a DOCTYPE", `<!DOCTYPE x><testsuite/>`},
		{"junit with a lower case doctype", `<!doctype x><testsuite/>`},
		{"junit with an ENTITY", `<?xml version="1.0"?><!ENTITY a "b"><testsuite/>`},
		{"junit, another root", `<report><testsuite/></report>`},
		{"junit, a namespaced root", `<testsuite xmlns="urn:x"/>`},
		{"junit, not well formed", `<testsuite><testcase></testsuite>`},
		{"junit, two roots", `<testsuite/><testsuite/>`},
		{"junit, text after the root", `<testsuite/> trailing`},
		{"junit, cut short", `<testsuite><testcase name="a"/>`},
		{"junit, an undefined entity", `<testsuite name="&nbsp;"/>`},
		{"junit, a declaration that is not first", ` <?xml version="1.0"?><testsuite/>`},
		{"pytest, no final line", "PASSED a::b\nFAILED a::c\n"},
		{"pytest, final line without a count", "=== no tests ran in 0.01s ===\n"},
		{"pytest, final line without the time", "=== 2 passed ===\n"},
		{"pytest, a short bar", "= 2 passed in 0.01s =x\n"},
		{"not UTF-8", "\xff\xfe" + goOK},
	} {
		if got := TestLogFormat(c.text); got != "" {
			t.Errorf("%s: recognised as %q, want not recognised", c.name, got)
		}
	}
}

// The parsers are tried in order: a one-line go test event is also JSON, but not a jest document.
func TestTestLogFormatOrder(t *testing.T) {
	if got := TestLogFormat(`{"numTotalTests":1,"testResults":[]}`); got != "jest" {
		t.Errorf("jest document: %q", got)
	}
	if got := TestLogFormat(`{"Action":"pass","numTotalTests":1}`); got != "go" {
		t.Errorf("an event without testResults: %q", got)
	}
}

func TestTestLogMediaTypeAndName(t *testing.T) {
	for _, c := range []struct{ format, media, name string }{
		{"go", "application/x-ndjson", "go-test.json"},
		{"jest", "application/json", "jest.json"},
		{"junit", "application/xml", "junit.xml"},
		{"pytest", "text/plain", "pytest.txt"},
	} {
		media, name := TestLogMedia(c.format)
		if media != c.media || name != c.name {
			t.Errorf("%s: %q %q, want %q %q", c.format, media, name, c.media, c.name)
		}
	}
}

// The failing test names travel beside the envelope, never inside it (claim_witness/service.py: answer["failing_tests"]).
func TestCheckReadsTheFailingTestNames(t *testing.T) {
	f := &fakeWitness{t: t, reply: func(map[string]any) map[string]any {
		a := signedAnswer("NOT_SUPPORTED", "tests-failed", "tests-failed", "")
		a["failing_tests"] = []any{"example.com/rev.TestA", "example.com/rev.TestB", 7, ""}
		return okResult(a)
	}}
	srv := httptest.NewServer(f)
	defer srv.Close()
	res, err := newClient(t, srv, t.TempDir()).Check(context.Background(), testsPassClaim())
	if err != nil {
		t.Fatal(err)
	}
	if res.Outcome != NotSupported || res.Finding != "tests-failed" {
		t.Fatalf("got %+v", res)
	}
	if got := strings.Join(res.FailingTests, "|"); got != "example.com/rev.TestA|example.com/rev.TestB" {
		t.Errorf("failing tests %q, want the two names (non-strings and empty names dropped)", got)
	}
}

func TestAnAnswerWithoutFailingTestsHasNone(t *testing.T) {
	f := &fakeWitness{t: t, reply: func(map[string]any) map[string]any {
		return okResult(signedAnswer("SUPPORTED", "tests-passed", "", ""))
	}}
	srv := httptest.NewServer(f)
	defer srv.Close()
	res, err := newClient(t, srv, t.TempDir()).Check(context.Background(), testsPassClaim())
	if err != nil || len(res.FailingTests) != 0 {
		t.Fatalf("%+v %v", res, err)
	}
}
