// SPDX-License-Identifier: Apache-2.0

package claimcheck

import (
	"bufio"
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"
)

// TestLiveTestsPass runs one real tests.pass check against the claim witness. It is skipped unless
// ONEDROID_CLAIMCHECK_LIVE names a file holding ONEDROID_WITNESS_KEY=odk_... (the key is never printed), and
// ONEDROID_CLAIMCHECK_EXPECT is SUPPORTED (an account with credits) or 402 (one without). It costs 1 credit.
func TestLiveTestsPass(t *testing.T) {
	file := os.Getenv("ONEDROID_CLAIMCHECK_LIVE")
	if file == "" {
		t.Skip("set ONEDROID_CLAIMCHECK_LIVE to run against the real claim witness")
	}
	key := readKey(t, file)
	url := os.Getenv("ONEDROID_CLAIMCHECK_URL")
	if url == "" {
		url = DefaultURL
	}
	c, err := New(Options{URL: url, Key: key, Home: t.TempDir(), Cmd: "test", Version: "live-test"})
	if err != nil {
		t.Fatal(err)
	}
	log := `{"Action":"run","Package":"example.com/r","Test":"TestReverse"}
{"Action":"output","Package":"example.com/r","Test":"TestReverse","Output":"--- PASS: TestReverse (0.00s)\n"}
{"Action":"pass","Package":"example.com/r","Test":"TestReverse","Elapsed":0}
{"Action":"output","Package":"example.com/r","Output":"ok  \texample.com/r\t0.003s\n"}
{"Action":"pass","Package":"example.com/r","Elapsed":0.003}
`
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	res, err := c.Check(ctx, Claim{Method: "tests.pass", MethodMajor: 1, Assertion: true, Label: "onedroid-indie live test",
		Evidence: []Evidence{{Slot: "log", Name: "go-test.json", MediaType: "application/x-ndjson", Bytes: []byte(log)}}})
	switch want := os.Getenv("ONEDROID_CLAIMCHECK_EXPECT"); want {
	case "402":
		var se *ServiceError
		if !errors.As(err, &se) || se.Status != 402 {
			t.Fatalf("want a 402 refusal, got %v (result %+v)", err, res)
		}
		t.Logf("refused as expected: %v", err)
	case Supported:
		if err != nil {
			t.Fatal(err)
		}
		if res.Outcome != Supported || res.RecordID == "" {
			t.Fatalf("got %+v", res)
		}
		t.Logf("record %s: %s (%s), %d credit(s); statement %q", res.RecordID, res.Outcome, res.Finding, res.Credits, res.Statement)
	default:
		t.Fatalf("set ONEDROID_CLAIMCHECK_EXPECT to SUPPORTED or 402 (got %q)", want)
	}
}

func readKey(t *testing.T, file string) string {
	t.Helper()
	f, err := os.Open(file)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		if v, ok := strings.CutPrefix(strings.TrimSpace(sc.Text()), "ONEDROID_WITNESS_KEY="); ok {
			return v
		}
	}
	t.Fatalf("no ONEDROID_WITNESS_KEY= line in %s", file)
	return ""
}
