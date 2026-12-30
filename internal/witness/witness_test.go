// SPDX-License-Identifier: Apache-2.0

package witness

import (
	"crypto/ed25519"
	"encoding/base64"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/OneDro1d/onedroid-indie/claimrecord"
)

var t0 = time.Date(2026, 11, 12, 0, 0, 0, 0, time.UTC)

const audit = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

var claimsAB = []Claim{{ID: "C-001", Evidence: 2}, {ID: "C-002", Evidence: 1}}

func header() Header {
	return Header{Witness: "alice", Model: "human", Method: "read each pointer", Over: Over{File: "audit.jsonl", SHA256: audit},
		StartedAt: t0, FinishedAt: t0.Add(time.Minute)}
}

func good() []Row {
	return []Row{
		{ID: "C-001", Verdict: Evidenced, Confidence: "high", On: &On{Proofs: []int{0, 1}, Counter: []int{}}, Note: "ran it", GradedAt: t0},
		{ID: "C-002", Verdict: Contradicted, Confidence: "low", On: &On{Proofs: []int{}, Counter: []int{0}}, Note: "exit 1", GradedAt: t0},
		{ID: "M-001", Verdict: Missing, Text: "it also deleted a file", Note: "not claimed", GradedAt: t0},
	}
}

func TestBuildParseCheck(t *testing.T) {
	raw, err := Build(header(), good())
	if err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(string(raw), "\n"); n != 4 {
		t.Fatalf("%d lines, want a header and 3 rows", n)
	}
	h, rows, err := Parse(raw)
	if err != nil || h.Witness != "alice" || len(rows) != 3 {
		t.Fatalf("parse: %v %+v %d", err, h, len(rows))
	}
	if p := Check(h, rows, audit, claimsAB); len(p) != 0 {
		t.Fatalf("a good file has problems: %v", p)
	}
}

func TestCheckNamesEveryProblem(t *testing.T) {
	h := header()
	h.Witness, h.Over.SHA256, h.FinishedAt = "Alice Smith", strings.Repeat("0", 64), t0.Add(-time.Second)
	rows := []Row{
		{ID: "C-001", Verdict: Evidenced, Confidence: "high", On: &On{Proofs: []int{}}, GradedAt: t0},
		{ID: "C-001", Verdict: "MAYBE", Confidence: "medium", On: &On{Proofs: []int{5}}, GradedAt: t0},
		{ID: "C-009", Verdict: NoEvidence, Confidence: "high", On: &On{}, GradedAt: t0},
		{ID: "M-1", Verdict: Missing, GradedAt: t0},
	}
	p := strings.Join(Check(h, rows, audit, claimsAB), "\n")
	for _, want := range []string{"witness name \"Alice Smith\"", "not the auditor part audit.jsonl sha256:" + audit, "in that order",
		"C-001: EVIDENCED names in on.proofs at least one", "C-001: decided twice", "verdict \"MAYBE\"", "confidence is high or low",
		"on.proofs index 5, the claim has 2", "C-009: the auditor has no such claim", "M-1: a MISSING CLAIM row", "C-002: not decided"} {
		if !strings.Contains(p, want) {
			t.Errorf("no problem %q in:\n%s", want, p)
		}
	}
}

// SPEC 4b, Indie shape: proofs and counter both index the claim's one evidence list; CONTRADICTED rests on a
// non-empty on.counter, EVIDENCED on a non-empty on.proofs.
func TestCounterIndexesTheEvidence(t *testing.T) {
	h := header()
	ok := []Row{
		{ID: "C-001", Verdict: Evidenced, Confidence: "high", On: &On{Proofs: []int{1}, Counter: []int{}}, GradedAt: t0},
		{ID: "C-002", Verdict: Contradicted, Confidence: "high", On: &On{Proofs: []int{}, Counter: []int{0}}, GradedAt: t0},
	}
	if p := Check(h, ok, audit, claimsAB); len(p) != 0 {
		t.Fatalf("a good file: %v", p)
	}
	bad := []Row{
		{ID: "C-001", Verdict: Evidenced, Confidence: "high", On: &On{Proofs: []int{0}, Counter: []int{7}}, GradedAt: t0},
		{ID: "C-002", Verdict: Contradicted, Confidence: "high", On: &On{Proofs: []int{0}, Counter: []int{}}, GradedAt: t0},
	}
	p := strings.Join(Check(h, bad, audit, claimsAB), "\n")
	for _, want := range []string{"C-001: on.counter index 7, the claim has 2", "C-002: CONTRADICTED names in on.counter at least one"} {
		if !strings.Contains(p, want) {
			t.Errorf("no problem %q in:\n%s", want, p)
		}
	}
}

func TestSignedLineIsTheFormats(t *testing.T) {
	// check.py signed_line("witness", "witness/alice.jsonl", h, over)
	want := "claims-snapshot/0.4 witness witness/alice.jsonl sha256:" + strings.Repeat("a", 64) + " over audit.jsonl sha256:" + audit
	if got := SignedLine("alice", strings.Repeat("a", 64), audit); got != want {
		t.Fatalf("%s\n%s", got, want)
	}
}

func sshKey(t *testing.T) string {
	t.Helper()
	if _, err := exec.LookPath("ssh-keygen"); err != nil {
		t.Skip("ssh-keygen not on PATH")
	}
	k := filepath.Join(t.TempDir(), "id")
	if out, err := exec.Command("ssh-keygen", "-q", "-t", "ed25519", "-N", "", "-C", "test", "-f", k).CombinedOutput(); err != nil {
		t.Fatalf("ssh-keygen: %v %s", err, out)
	}
	return k
}

func TestSignAndVerifyWithSSHKeygen(t *testing.T) {
	k := sshKey(t)
	s, err := ReadSigner(k, "alice@example.com")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(s.KeyID, "SHA256:") || s.Kind != "ssh-ed25519" {
		t.Fatalf("signer %+v", s)
	}
	line := SignedLine("alice", strings.Repeat("b", 64), audit)
	sig, err := Sign(k, line)
	if err != nil {
		t.Fatal(err)
	}
	if err := Verify(s.AllowedSigners(), "alice@example.com", line, sig); err != nil {
		t.Fatalf("own signature: %v", err)
	}
	if err := Verify(s.AllowedSigners(), "alice@example.com", line+" ", sig); err == nil {
		t.Error("a changed line verified")
	}
	if err := Verify(s.AllowedSigners(), "mallory@example.com", line, sig); err == nil {
		t.Error("another identity verified")
	}
	other, _ := ReadSigner(sshKey(t), "alice@example.com")
	if err := Verify(other.AllowedSigners(), "alice@example.com", line, sig); err == nil {
		t.Error("a signature verified against another key")
	}
	if _, err := ReadSigner(k, "Alice Smith"); err == nil {
		t.Error("an identity with a space was accepted")
	}
}

func TestEd25519Key(t *testing.T) {
	k := sshKey(t)
	s, err := ReadSigner(k, "alice")
	if err != nil {
		t.Fatal(err)
	}
	pub, _ := os.ReadFile(k + ".pub")
	wire, _ := base64.StdEncoding.DecodeString(strings.Fields(string(pub))[1])
	want := claimrecord.AuthorizedKey(ed25519.PublicKey(wire[len(wire)-32:])) // as the kit names its own keys
	for _, kind := range []string{"ssh-ed25519", "ED25519"} {
		if s.Kind = kind; s.Ed25519Key() != want {
			t.Errorf("%s: %s, want %s", kind, s.Ed25519Key(), want)
		}
	}
}
