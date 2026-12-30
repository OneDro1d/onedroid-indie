// SPDX-License-Identifier: Apache-2.0

package runset

import (
	"bytes"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/OneDro1d/onedroid-indie/internal/passlist"
)

var t0 = time.Date(2026, 11, 11, 23, 0, 0, 0, time.UTC)

func key(t *testing.T, b byte) Signer {
	t.Helper()
	k, err := ParseSeed(bytes.Repeat([]byte{b}, 32))
	if err != nil {
		t.Fatal(err)
	}
	return k
}

func files() []File {
	return []File{{Name: "B2.md", Body: []byte("# two\n")}, {Name: "B1.md", Body: []byte("# one\n")}}
}

func signedSet(t *testing.T, k Signer) ([]byte, Set) {
	t.Helper()
	s, err := NewSet("org_a", "basic", "1", files(), Envelope{WallSeconds: 600}, SUT{}, "u1", t0)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := SignSet(s, k)
	if err != nil {
		t.Fatal(err)
	}
	got, err := VerifySet(raw, k.Public())
	if err != nil {
		t.Fatal(err)
	}
	return raw, got
}

func signedRequest(t *testing.T, k Signer, setRaw []byte, mod func(*Request)) []byte {
	t.Helper()
	d, err := Digest(SetFormat, setRaw)
	if err != nil {
		t.Fatal(err)
	}
	r := Request{RequestID: "req_1", OrgID: "org_a", SetID: "basic", SetVersion: "1", SetDigest: d,
		SUT: SUT{Repository: "github.com/example/service", Commit: "c5a8f9f"}, Kind: KindBaseline, Runs: 1,
		RequestedBy: "u1", RunnerID: "m-runner1", RequestedAt: t0, ExpiresAt: t0.Add(time.Hour)}
	if mod != nil {
		mod(&r)
	}
	raw, err := SignRequest(r, k)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func TestParseSeed(t *testing.T) {
	raw := key(t, 7)
	hexed, err := ParseSeed([]byte(strings.Repeat("07", 32) + "\n"))
	if err != nil || hexed.Public() != raw.Public() {
		t.Fatalf("hex seed: %v %s != %s", err, hexed.Public(), raw.Public())
	}
	for _, b := range [][]byte{nil, []byte("short"), []byte(strings.Repeat("zz", 32))} {
		if _, err := ParseSeed(b); err == nil {
			t.Errorf("ParseSeed(%q) accepted", b)
		}
	}
}

func TestSetSignVerify(t *testing.T) {
	k := key(t, 1)
	raw, s := signedSet(t, k)
	if s.Items[0].Name != "B1.md" || s.Items[1].ScenarioID != "B2" || s.Items[0].SHA256 != SHA256([]byte("# one\n")) {
		t.Fatalf("items not sorted and hashed: %+v", s.Items)
	}
	if s.Items[0].Envelope.Hosts == nil {
		t.Fatal("an envelope's hosts are [] when none, never null")
	}
	// another key
	if _, err := VerifySet(raw, key(t, 2).Public()); err == nil {
		t.Error("a set checked against another key verified")
	}
	// one byte changed after signing
	bad := bytes.Replace(raw, []byte(`"version":"1"`), []byte(`"version":"2"`), 1)
	if _, err := VerifySet(bad, k.Public()); !errors.Is(err, errBadSig) {
		t.Errorf("a changed set: %v, want the signature mismatch", err)
	}
	// re-signed by an attacker key that claims to be the centre
	var forged Set
	json.Unmarshal(raw, &forged)
	fraw, _ := SignSet(forged, key(t, 3))
	if _, err := VerifySet(fraw, k.Public()); err == nil || !strings.Contains(err.Error(), "not the centre key") {
		t.Errorf("a set signed by another key: %v", err)
	}
	// unknown field
	extra := bytes.Replace(raw, []byte(`{"format"`), []byte(`{"x":1,"format"`), 1)
	if _, err := VerifySet(extra, k.Public()); err == nil {
		t.Error("a set with an unknown field verified")
	}
}

func TestSetRules(t *testing.T) {
	k := key(t, 1)
	for name, f := range map[string]func() ([]File, string, Envelope){
		"no files":   func() ([]File, string, Envelope) { return nil, "1", Envelope{} },
		"bad name":   func() ([]File, string, Envelope) { return []File{{"B1.txt", []byte("x")}}, "1", Envelope{} },
		"empty file": func() ([]File, string, Envelope) { return []File{{"B1.md", nil}}, "1", Envelope{} },
		"version 0":  func() ([]File, string, Envelope) { return files(), "0", Envelope{} },
		"negative":   func() ([]File, string, Envelope) { return files(), "1", Envelope{Tokens: -1} },
		"bad host":   func() ([]File, string, Envelope) { return files(), "1", Envelope{Hosts: []string{"a b"}} },
		"twice":      func() ([]File, string, Envelope) { return append(files(), files()[0]), "1", Envelope{} },
		"too big file": func() ([]File, string, Envelope) {
			return []File{{"B1.md", make([]byte, MaxItemBytes+1)}}, "1", Envelope{}
		},
	} {
		fs, v, env := f()
		s, err := NewSet("org_a", "basic", v, fs, env, SUT{}, "u1", t0)
		if err == nil {
			if _, err = SignSet(s, k); err == nil {
				t.Errorf("%s: accepted", name)
			}
		}
	}
}

func TestCheckFiles(t *testing.T) {
	_, s := signedSet(t, key(t, 1))
	ok := map[string][]byte{"B1.md": []byte("# one\n"), "B2.md": []byte("# two\n")}
	got, err := s.CheckFiles(ok)
	if err != nil || len(got) != 2 || got[0].Name != "B1.md" {
		t.Fatalf("CheckFiles: %v %v", got, err)
	}
	changed := map[string][]byte{"B1.md": []byte("# onf\n"), "B2.md": []byte("# two\n")}
	if _, err := s.CheckFiles(changed); err == nil {
		t.Error("a changed byte passed")
	}
	if _, err := s.CheckFiles(map[string][]byte{"B1.md": []byte("# one\n")}); err == nil {
		t.Error("a missing file passed")
	}
	extra := map[string][]byte{"B1.md": []byte("# one\n"), "B3.md": []byte("# two\n")}
	if _, err := s.CheckFiles(extra); err == nil {
		t.Error("a file the set does not name passed")
	}
}

func TestDigestIgnoresWhitespaceAndSignature(t *testing.T) {
	raw, _ := signedSet(t, key(t, 1))
	var v map[string]any
	json.Unmarshal(raw, &v)
	pretty, _ := json.MarshalIndent(v, "", "    ")
	d1, _ := Digest(SetFormat, raw)
	d2, _ := Digest(SetFormat, pretty)
	if d1 != d2 || len(d1) != 64 {
		t.Fatalf("digest %s != %s", d1, d2)
	}
	if d3, _ := Digest(RequestFormat, raw); d3 == d1 {
		t.Fatal("the format line is not part of the digest")
	}
}

func TestAdmit(t *testing.T) {
	k := key(t, 1)
	setRaw, s := signedSet(t, k)
	good := signedRequest(t, k, setRaw, nil)
	r, err := Admit(good, k.Public(), "m-runner1", t0.Add(time.Minute))
	if err != nil {
		t.Fatalf("a good request: %v", err)
	}
	if err := r.MatchesSet(setRaw, s); err != nil {
		t.Fatalf("MatchesSet: %v", err)
	}
	refused := func(name string, raw []byte, runner string, now time.Time, want string) {
		t.Helper()
		_, err := Admit(raw, k.Public(), runner, now)
		var ref *Refusal
		if !errors.As(err, &ref) || !strings.Contains(ref.Reason, want) {
			t.Errorf("%s: %v, want a refusal containing %q", name, err, want)
		}
	}
	refused("another key (VR-F21)", signedRequest(t, key(t, 9), setRaw, nil), "m-runner1", t0, "not signed by this runner's centre")
	refused("another runner", good, "m-other", t0, "addressed to runner m-runner1")
	refused("expired", good, "m-runner1", t0.Add(time.Hour), "expired")
	refused("from the future", good, "m-runner1", t0.Add(-MaxAhead-time.Second), "ahead of this machine's clock")
	if _, err := Admit(good, k.Public(), "m-runner1", t0.Add(-MaxAhead)); err != nil {
		t.Errorf("a clock that is %s late: %v", MaxAhead, err)
	}
	refused("not JSON", []byte("nope"), "m-runner1", t0, "not a run request")
	changed := bytes.Replace(good, []byte(`"runs":1`), []byte(`"runs":2`), 1)
	refused("changed after signing", changed, "m-runner1", t0, "not signed by this runner's centre")
	// a request pinning another set version
	other := signedRequest(t, k, setRaw, func(r *Request) { r.SetDigest = strings.Repeat("0", 64) })
	r2, err := Admit(other, k.Public(), "m-runner1", t0)
	if err != nil {
		t.Fatal(err)
	}
	if err := r2.MatchesSet(setRaw, s); err == nil {
		t.Error("a request pinning other set bytes matched")
	}
}

func TestRequestRules(t *testing.T) {
	k := key(t, 1)
	setRaw, _ := signedSet(t, k)
	d, _ := Digest(SetFormat, setRaw)
	base := Request{RequestID: "req_1", OrgID: "org_a", SetID: "basic", SetVersion: "1", SetDigest: d,
		SUT: SUT{ImageDigest: "sha256:" + strings.Repeat("a", 64)}, Kind: KindCanary, Runs: 3, RequestedBy: "schedule:sch_1",
		RunnerID: "m-1", RequestedAt: t0, ExpiresAt: t0.Add(time.Minute)}
	if _, err := SignRequest(base, k); err != nil {
		t.Fatalf("a good request: %v", err)
	}
	for name, mod := range map[string]func(*Request){
		"no sut":       func(r *Request) { r.SUT = SUT{} },
		"repo, no sha": func(r *Request) { r.SUT = SUT{Repository: "x"} },
		"bad digest":   func(r *Request) { r.SUT = SUT{ImageDigest: "latest"} },
		"bad kind":     func(r *Request) { r.Kind = "nightly" },
		"runs 0":       func(r *Request) { r.Runs = 0 },
		"runs 21":      func(r *Request) { r.Runs = 21 },
		"no runner":    func(r *Request) { r.RunnerID = "" },
		"expiry first": func(r *Request) { r.ExpiresAt = r.RequestedAt },
		"bad version":  func(r *Request) { r.SetVersion = "v1" },
		"over 7 days":  func(r *Request) { r.ExpiresAt = r.RequestedAt.Add(7*24*time.Hour + time.Second) },
	} {
		r := base
		mod(&r)
		if _, err := SignRequest(r, k); err == nil {
			t.Errorf("%s: signed", name)
		}
	}
	week := base
	week.ExpiresAt = week.RequestedAt.Add(7 * 24 * time.Hour)
	raw, err := SignRequest(week, k)
	if err != nil {
		t.Fatalf("7 days: %v", err)
	}
	if _, err := Admit(raw, k.Public(), "m-1", t0.Add(6*24*time.Hour)); err != nil {
		t.Errorf("7 days, on the sixth: %v", err)
	}
}

func TestCheckPassList(t *testing.T) {
	pk, _, err := passlist.LoadOrCreateKey(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	l := passlist.List{Pack: passlist.Pack{ID: "basic", Version: "1", SHA256: strings.Repeat("b", 64)}, KitVersion: "t",
		Driver: "claude -p", AgentVersion: "t", RequestID: "run_abc", CreatedAt: t0, Results: []passlist.Result{
			{Scenario: "B1", Version: "1", Verdict: passlist.Pass, Runs: 1, Passed: 1, KOfN: "1 of 1", Tokens: 100, CostUSD: "0.0125", Label: passlist.Label},
			{Scenario: "B2", Version: "1", Verdict: passlist.Fail, Runs: 1, Passed: 0, KOfN: "0 of 1", Tokens: 50, CostUSD: "0.005", Label: passlist.Label},
		}}
	raw, err := passlist.Sign(l, pk)
	if err != nil {
		t.Fatal(err)
	}
	got := CheckPassList(raw, pk.Public())
	if !got.OK || got.PackID != "basic" || got.PackVersion != "1" || got.Results != 2 || got.Passed != 1 ||
		got.Tokens != 150 || got.CostUSD != "0.0175" || got.MachineID != pk.MachineID {
		t.Fatalf("CheckPassList: %+v", got)
	}
	if got.RequestID != "run_abc" || !got.CreatedAt.Equal(t0) || len(got.Lines) != 2 || got.Lines[1] != (Line{Scenario: "B2", Version: "1"}) {
		t.Fatalf("request id, created_at, lines: %+v", got)
	}
	// the request id is under the signature
	if CheckPassList(bytes.Replace(raw, []byte(`"run_abc"`), []byte(`"run_xyz"`), 1), pk.Public()).OK {
		t.Error("a pass list with its request id changed passed")
	}
	if other, _, _ := passlist.LoadOrCreateKey(t.TempDir()); CheckPassList(raw, other.Public()).OK {
		t.Error("a pass list checked against another runner's key passed")
	}
	if CheckPassList(bytes.Replace(raw, []byte(`"passed": 0`), []byte(`"passed": 1`), 1), pk.Public()).OK {
		t.Error("a changed pass list passed")
	}
}
