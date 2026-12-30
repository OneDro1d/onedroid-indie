// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/OneDro1d/onedroid-indie/internal/claimcheck/claimtest"
	"github.com/OneDro1d/onedroid-indie/internal/recorder"
)

// atTerminal makes the commands take their input as typed by a person.
func atTerminal(t *testing.T, yes bool) {
	t.Helper()
	was := witnessTTY
	witnessTTY = func(io.Reader) bool { return yes }
	t.Cleanup(func() { witnessTTY = was })
}

// A witness that is not OneDroid's own signs with a key nobody here has seen. A command cannot take it, with or without
// --yes; a person is shown whose key it is, and takes it or not.
func TestAnUnknownWitnessIsTakenByAPersonOnly(t *testing.T) {
	asked := []string{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = append(asked, r.Method+" "+r.URL.Path+" "+r.Header.Get("Authorization"))
		w.Write(claimtest.List())
	}))
	defer srv.Close()
	t.Setenv("ONEDROID_WITNESS_KEY", "")
	t.Setenv("CLAUDE_CODE_SESSION_ID", "")
	t.Setenv("VALOR_HOME", filepath.Join(t.TempDir(), "valor"))
	s := recorder.Store{Dir: recorder.Home()}
	if code, _, errs := rcRun(t, rcKey+"\n", "key"); code != 0 {
		t.Fatal(errs)
	}
	addr := srv.URL + "/mcp"
	url := func() string { return recorder.LoadConfig(s).ClaimsRemoteURL }

	atTerminal(t, false)
	for _, args := range [][]string{{"url", addr, "--yes"}, {"url", addr}, {"fix", "--yes", "--url", addr}, {"show", "--url", addr, "--yes"}} {
		code, out, errs := rcRun(t, "y\ny\n", args...)
		if code != 1 || !strings.Contains(errs, "must be taken by a person") || url() != "" || recorder.LoadConfig(s).ClaimsRemote != "" {
			t.Errorf("%v without a terminal: %d %s %s, address %q", args, code, out, errs, url())
		}
	}
	if len(asked) != 0 {
		t.Errorf("the stranger was asked: %v", asked)
	}

	atTerminal(t, true)
	code, out, errs := rcRun(t, "n\n", "url", addr)
	if code != 1 || !strings.Contains(out, "It calls itself witness:test and signs with the key\n  sha256:") || !strings.Contains(errs, "not taken") || url() != "" {
		t.Errorf("a no: %d %s %s", code, out, errs)
	}
	if cs, _ := recorder.Changes(store()); len(cs) != 1 { // the user's own key, stored above
		t.Errorf("a refused key is in the log of changes: %+v", cs)
	}
	defer func() {
		if cs, _ := recorder.Changes(store()); len(cs) < 3 || !strings.HasPrefix(cs[1].What, "keys of the claim witness at ") || !strings.HasPrefix(cs[2].What, "claims_remote_url: ") {
			t.Errorf("the log of changes: %+v", cs)
		}
	}()
	if code, out, errs = rcRun(t, "y\n", "url", addr); code != 0 || url() != addr {
		t.Fatalf("a yes: %d %s %s", code, out, errs)
	}
	for _, a := range asked {
		if a != "GET /api/witness/keys " {
			t.Errorf("more than the key list was asked for, or the user's key was sent: %q", a)
		}
	}
	// taken once: a command may use that witness from now on
	atTerminal(t, false)
	if code, _, errs = rcRun(t, "", "fix", "--yes"); code != 0 {
		t.Errorf("a witness taken before: %d %s", code, errs)
	}
}

// A private instance answers claims at one address and publishes its keys at another, or its operator hands out a file.
// Where the list is from changes nothing else: a person takes it, at a terminal, after seeing whose key it is.
func TestAPrivateWitnesssKeysComeFromWhereItsOperatorSays(t *testing.T) {
	asked := []string{}
	mcp := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.NotFound(w, r) }))
	defer mcp.Close()
	var list map[string]json.RawMessage
	json.Unmarshal(claimtest.List(), &list)
	wellKnown, _ := json.Marshal(map[string]any{"witness_id": "witness:test", "key_list": list["envelope"]})
	witness := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = append(asked, r.Method+" "+r.URL.Path+" "+r.Header.Get("Authorization"))
		w.Write(wellKnown)
	}))
	defer witness.Close()
	t.Setenv("ONEDROID_WITNESS_KEY", "")
	t.Setenv("CLAUDE_CODE_SESSION_ID", "")
	dir := t.TempDir()
	file := func(name string, b []byte) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, b, 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	nested, _ := json.Marshal(map[string]any{"key_list": json.RawMessage(claimtest.List())})
	at, addr := witness.URL+"/.well-known/witness.json", mcp.URL+"/mcp"
	for _, r := range []struct {
		name, keys, typed string
		terminal          bool
		code              int
		says              string
	}{
		{"its address", at, "y\n", true, 0, "witness:test and signs with the key\n  sha256:"},
		{"a file of the document", file("doc.json", wellKnown), "y\n", true, 0, "witness:test and signs with the key\n  sha256:"},
		{"a file of the list", file("list.json", list["envelope"]), "y\n", true, 0, "witness:test and signs with the key\n  sha256:"},
		{"a file with both wrappers", file("nested.json", nested), "y\n", true, 0, "witness:test and signs with the key\n  sha256:"},
		{"a no", at, "n\n", true, 1, "not taken"},
		{"no terminal", at, "y\n", false, 1, "must be taken by a person"},
		{"not given", "", "y\n", true, 1, "--keys FILE-OR-ADDRESS"},
		{"no such file", filepath.Join(dir, "none.json"), "y\n", true, 1, "could not be read"},
		{"a folder", dir, "y\n", true, 1, "not a file"},
		{"no list", file("other.json", []byte(`{"key_list":{}}`)), "y\n", true, 1, "could not be read"},
		{"another machine without https", "http://witness.example.com/.well-known/witness.json", "y\n", true, 1, "https://"},
	} {
		t.Setenv("VALOR_HOME", filepath.Join(t.TempDir(), "valor"))
		s := recorder.Store{Dir: recorder.Home()}
		atTerminal(t, r.terminal)
		args := []string{"url", addr, "--yes"}
		if r.keys != "" {
			args = append(args, "--keys", r.keys)
		}
		code, out, errs := rcRun(t, r.typed, args...)
		if code != r.code || !strings.Contains(out+errs, r.says) {
			t.Errorf("%s: %d %s %s", r.name, code, out, errs)
		}
		if took := witnessKeys(s, addr) != nil; took != (r.code == 0) || took != (recorder.LoadConfig(s).ClaimsRemoteURL == addr) {
			t.Errorf("%s: keys taken %v, address %q", r.name, took, recorder.LoadConfig(s).ClaimsRemoteURL)
		}
	}
	for _, a := range asked {
		if a != "GET /.well-known/witness.json " {
			t.Errorf("asked %q", a)
		}
	}

	// known already: without --keys nothing is asked, with it the new list is shown and takes the old one's place
	s := recorder.Store{Dir: recorder.Home()}
	if err := saveWitnessKeys(s, addr, claimtest.List()); err != nil {
		t.Fatal(err)
	}
	atTerminal(t, false)
	if code, _, errs := rcRun(t, "", "url", addr); code != 0 {
		t.Errorf("known: %d %s", code, errs)
	}
	if code, _, errs := rcRun(t, "y\n", "url", addr, "--keys", at); code != 1 || !strings.Contains(errs, "must be taken by a person") {
		t.Errorf("a new list without a terminal: %d %s", code, errs)
	}
	atTerminal(t, true)
	if code, _, errs := rcRun(t, "y\n", "url", addr, "--keys", at); code != 0 {
		t.Errorf("a new list: %d %s", code, errs)
	}
	if c := readKeyChain(witnessKeysPath(s, addr)); len(c.Lists) != 1 || !bytes.Equal(c.Lists[0], wellKnown) {
		t.Errorf("kept %.80s", c.Lists)
	}
	// OneDroid's own keys are the program's
	if code, _, errs := rcRun(t, "y\n", "url", "https://evidence.onedroid.ai/mcp", "--keys", at); code != 2 || !strings.Contains(errs, "not for it") {
		t.Errorf("OneDroid's own: %d %s", code, errs)
	}
}

// OneDroid's own witnesses need no such yes.
func TestOneDroidsOwnWitnessesAreKnown(t *testing.T) {
	t.Setenv("VALOR_HOME", filepath.Join(t.TempDir(), "valor"))
	atTerminal(t, false)
	for _, u := range []string{"https://evidence-dev.onedroid.ai/mcp", "https://evidence.onedroid.ai/mcp"} {
		if code, _, errs := rcRun(t, "", "url", u); code != 0 {
			t.Errorf("%s: %d %s", u, code, errs)
		}
	}
	// a list of other keys put in their place changes nothing
	s := recorder.Store{Dir: recorder.Home()}
	knownWitness(t, "https://evidence.onedroid.ai/mcp")
	if l := witnessKeys(s, "https://evidence.onedroid.ai/mcp"); l == nil || l.Witness != "witness:onedroid" || len(l.Keys) != 4 {
		t.Errorf("OneDroid's witness is now %+v", l)
	}
}

// A home that points at a witness whose key was never taken sends it nothing, not even the user's key.
func TestTheTurnEndSendsNothingToAnUnknownWitness(t *testing.T) {
	f := &rcFake{reply: rcSupported}
	dir, tp, srv := rcStart(t, f, nil, "show")
	if err := os.Remove(witnessKeysPath(recorder.Store{Dir: recorder.Home()}, srv.URL)); err != nil {
		t.Fatal(err)
	}
	a := stopWith(t, dir, tp, block(rcRow1))
	if len(f.rpcs) != 0 || !strings.Contains(a["systemMessage"], "is not known here") {
		t.Errorf("asked %v, said %q", f.rpcs, a["systemMessage"])
	}
}

// The witness changed its key and nothing known here leads to the new one: no answer counts. That is found out once, by the
// claims under way at that moment. After it nothing is paid for until the witness's list, or what is known here, changes.
func TestNothingIsPaidForWhileNoAnswerCanCount(t *testing.T) {
	two := func() []byte { return claimtest.Lists(3) }
	none := func() []byte { return nil }
	for _, c := range []struct {
		name  string
		list  func() []byte // what it publishes when its answers stop to count
		says  string
		then  func(t *testing.T, f *rcFake, s recorder.Store, url string) // what changes
		waits bool                                                        // still nothing is sent after it
	}{
		{"two changes, then a person takes the list", two, "not signed by the key that is in use here", func(t *testing.T, _ *rcFake, s recorder.Store, url string) {
			if err := saveWitnessKeys(s, url, claimtest.Lists(3)); err != nil {
				t.Fatal(err)
			}
		}, false},
		{"two changes, then this Indie learns the one between", two, "not signed by the key that is in use here", func(t *testing.T, _ *rcFake, s recorder.Store, url string) {
			if err := addWitnessKeys(s, url, claimtest.Lists(2)); err != nil {
				t.Fatal(err)
			}
		}, false},
		{"no list, then it is there", none, "could not be read", func(_ *testing.T, f *rcFake, _ recorder.Store, _ string) {
			f.signs, f.list = 2, func() []byte { return claimtest.Lists(2) }
		}, false},
		{"no list, then this Indie learns the keys and there is still none", none, "could not be read", func(t *testing.T, _ *rcFake, s recorder.Store, url string) {
			for _, n := range []int{2, 3} {
				if err := addWitnessKeys(s, url, claimtest.Lists(n)); err != nil {
					t.Fatal(err)
				}
			}
		}, false},
		{"no list, then one that does not help", none, "could not be read", func(_ *testing.T, f *rcFake, _ recorder.Store, _ string) { f.list = two }, true},
		{"two changes, then it goes back to the key known here", two, "not signed by the key that is in use here", func(_ *testing.T, f *rcFake, _ recorder.Store, _ string) {
			f.signs, f.list = 1, func() []byte { return claimtest.Lists(1) }
		}, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := &rcFake{reply: rcSupported, signs: 3, list: c.list}
			dir, tp, srv := rcStart(t, f, nil, "show")
			rows := []string{}
			for i := 1; i <= 7; i++ {
				rows = append(rows, fmt.Sprintf(`{"id":"C-%03d","text":"claim number %d","kind":"rule","evidence":[{"file":"reverse.go","line":4}]}`, i, i))
			}
			b := block(rows...)
			m := stopWith(t, dir, tp, b)["systemMessage"]
			paid := len(f.claimCalls())
			if paid < 1 || paid > remoteParallel || !strings.Contains(m, c.says) || !strings.Contains(m, "(the call was paid for)") ||
				!strings.Contains(m, "not sent: "+noAnswerCounts) || !strings.Contains(m, fmt.Sprintf("; %d credits", 11*paid)) {
				t.Errorf("%d calls, said %q", paid, m)
			}
			for i := 0; i < 2; i++ {
				gets := f.listGets
				m = stopWith(t, dir, tp, b)["systemMessage"]
				if len(f.claimCalls()) != paid || f.listGets != gets+1 || !strings.Contains(m, c.says) || strings.Contains(m, "paid for") {
					t.Errorf("a later turn: %d calls, the list asked for %d times, said %q", len(f.claimCalls())-paid, f.listGets-gets, m)
				}
			}
			c.then(t, f, recorder.Store{Dir: recorder.Home()}, srv.URL)
			m = stopWith(t, dir, tp, b)["systemMessage"]
			if n := len(f.claimCalls()) - paid; c.waits && n != 0 || !c.waits && (n != 7 || !strings.Contains(m, "7 SUPPORTED")) {
				t.Errorf("after the change: %d calls, said %q", n, m)
			}
			if !c.waits {
				gets := f.listGets
				if stopWith(t, dir, tp, block(rcRow1)); f.listGets != gets {
					t.Error("the list is still asked for at each turn end")
				}
			}
		})
	}
}

func TestAnUnsignedAnswerIsNoAnswer(t *testing.T) {
	f := &rcFake{reply: rcSupported, unsigned: true}
	dir, tp, _ := rcStart(t, f, nil, "show")
	a := stopWith(t, dir, tp, block(rcRow1))
	if m := a["systemMessage"]; len(f.claimCalls()) != 1 || !strings.Contains(m, "was not taken") || strings.Contains(m, "witness: supported") {
		t.Errorf("%d calls, said %q", len(f.claimCalls()), m)
	}
	if fs, _ := filepath.Glob(filepath.Join(recorder.Home(), "claims-remote", "*", "*.json")); len(fs) != 1 { // the key list alone
		t.Errorf("kept %v", fs)
	}
}

// An earlier answer is read from its signed record, not from the cache file, which anything here can write.
func TestACachedAnswerIsReadFromItsSignedRecord(t *testing.T) {
	f := &rcFake{reply: func(c rcCall) rcReply { return rcAnswer("NOT_SUPPORTED", "judged-contradicted", "", c.Statement, 0, 0) }}
	dir, tp, _ := rcStart(t, f, nil, "show")
	first := stopWith(t, dir, tp, block(rcRow1))["systemMessage"]
	only := func(kind string) string {
		fs, _ := filepath.Glob(filepath.Join(recorder.Home(), "claims-remote", kind, "*.json"))
		if len(fs) != 1 {
			t.Fatalf("%s: %v", kind, fs)
		}
		return fs[0]
	}
	cache, record := only("cache"), only("records")
	b, _ := os.ReadFile(cache)
	forged := bytes.ReplaceAll(b, []byte("NOT_SUPPORTED"), []byte("SUPPORTED"))
	forged = bytes.ReplaceAll(forged, []byte("judged-contradicted"), []byte("judged-supports"))
	if bytes.Equal(b, forged) {
		t.Fatalf("nothing to forge in %s", b)
	}
	os.WriteFile(cache, forged, 0o600)
	again := stopWith(t, dir, tp, block(rcRow1))["systemMessage"]
	if len(f.claimCalls()) != 1 || strings.Contains(again, "supported by the witness") || !strings.Contains(again, "contradict") || !strings.Contains(first, "contradict") {
		t.Errorf("%d calls\nfirst %q\nagain %q", len(f.claimCalls()), first, again)
	}
	// a record that no longer verifies is no answer: the claim is sent again
	b, _ = os.ReadFile(record)
	var k map[string]any
	json.Unmarshal(b, &k)
	k["disclosure"].(map[string]any)["body"].(map[string]any)["statement"] = "something else"
	b, _ = json.Marshal(k)
	os.WriteFile(record, b, 0o600)
	stopWith(t, dir, tp, block(rcRow1))
	if n := len(f.claimCalls()); n != 2 {
		t.Errorf("a changed record: %d calls, want 2", n)
	}
}
