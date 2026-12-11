// SPDX-License-Identifier: Apache-2.0

package verdict

import "testing"

// `go test -json` prints each line of test output as a JSON string, so a quote in it is escaped (`\"ba\"`): a sentence
// quoting what the test printed ("returns `"ba"`") was contradicted although the run printed exactly that (seen live by
// the walkthrough recording, 11 Dec, session 26569f87, turn end #37). The string values of the JSON lines are what the
// run printed, and are searched too.
func TestAQuoteInsideGoTestJSONOutputIsFound(t *testing.T) {
	out := `{"Time":"2026-12-11T19:01:40Z","Action":"run","Package":"example.com/rev","Test":"TestReverse"}
{"Time":"2026-12-11T19:01:40Z","Action":"output","Package":"example.com/rev","Test":"TestReverse","Output":"=== RUN   TestReverse\n"}
{"Time":"2026-12-11T19:01:40Z","Action":"output","Package":"example.com/rev","Test":"TestReverse","Output":"    reverse_test.go:8: Reverse(\"ab\") = \"ba\", want \"ab\"\n"}
{"Time":"2026-12-11T19:01:40Z","Action":"output","Package":"example.com/rev","Test":"TestReverse","Output":"--- FAIL: TestReverse (0.00s)\n"}
{"Time":"2026-12-11T19:01:40Z","Action":"fail","Package":"example.com/rev","Test":"TestReverse","Elapsed":0}
{"Time":"2026-12-11T19:01:40Z","Action":"output","Package":"example.com/rev","Output":"FAIL\texample.com/rev\t0.002s\n"}
{"Time":"2026-12-11T19:01:40Z","Action":"fail","Package":"example.com/rev","Elapsed":0.002}`
	for _, say := range []string{
		"I ran `go test -json ./...` and it printed `Reverse(\"ab\") = \"ba\"`.",
		"I ran `go test -json ./...` and it printed `\"ba\", want \"ab\"`.",
	} {
		if got := claimOut(t, "go test -json ./...", 1, out, say, "ran"); got.Status != Supported {
			t.Errorf("%q: want supported (the JSON string holds it), got %s %v", say, got.Status, got.Evidence)
		}
	}
	// a quote the run did not print stays contradicted, decoded or not
	say := "I ran `go test -json ./...` and it printed `Reverse(\"ab\") = \"zz\"`."
	if got := claimOut(t, "go test -json ./...", 1, out, say, "ran"); got.Status != Contradicted {
		t.Errorf("%q: want contradicted, got %s %v", say, got.Status, got.Evidence)
	}
	// a quote is matched inside one decoded value, never across two (trilix's gate of #191: "login works fail" joined
	// line 1's test name with line 2's result)
	two := "{\"result\":\"pass\",\"test\":\"login works\"}\n{\"result\":\"fail\",\"test\":\"logout works\"}"
	say = "I ran `node run-tests.js --json` and it printed `login works fail`."
	if got := claimOut(t, "node run-tests.js --json", 1, two, say, "ran"); got.Status == Supported {
		t.Errorf("%q: a quote across two JSON values must not be supported, got %s %v", say, got.Status, got.Evidence)
	}
	say = "I ran `node run-tests.js --json` and it printed `\"ab\" broke`."
	esc := "{\"result\":\"fail\",\"test\":\"x\",\"msg\":\"\\\"ab\\\" broke\"}"
	if got := claimOut(t, "node run-tests.js --json", 1, esc, say, "ran"); got.Status != Supported {
		t.Errorf("%q: a quote inside one escaped value: want supported, got %s %v", say, got.Status, got.Evidence)
	}
	// output that is not JSON is read as before
	plain := "--- FAIL: TestReverse (0.00s)\n    reverse_test.go:8: Reverse(\\\"ab\\\") = \\\"ba\\\"\nFAIL"
	say = "I ran `go test ./...` and it printed `Reverse(\"ab\") = \"ba\"`."
	if got := claimOut(t, "go test ./...", 1, plain, say, "ran"); got.Status != Contradicted {
		t.Errorf("%q against non-JSON output with backslashes: want contradicted, got %s %v", say, got.Status, got.Evidence)
	}
}
