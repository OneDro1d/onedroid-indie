// SPDX-License-Identifier: Apache-2.0

package claimrecord

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func rowsOf(t *testing.T, verdicts ...string) []row {
	t.Helper()
	var out []row
	for i, v := range verdicts {
		conf := "high"
		if strings.HasSuffix(v, "/low") {
			v, conf = strings.TrimSuffix(v, "/low"), "low"
		}
		b, _ := json.Marshal(map[string]any{"id": i, "kind": "process", "verdict": v, "confidence": conf})
		var r row
		json.Unmarshal(b, &r)
		out = append(out, r)
	}
	return out
}

func rep(v string, n int) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = v
	}
	return out
}

// evidence-score/1 as check.py computes it: half to even, the two caps.
func TestScoreIsEvidenceScore1(t *testing.T) {
	cases := []struct {
		verdicts []string
		cov, con int
		band     string
	}{
		{append(rep("EVIDENCED", 1), rep("NO EVIDENCE PUBLISHED", 7)...), 12, 0, "E"}, // 12.5 -> 12
		{append(rep("EVIDENCED", 5), rep("NO EVIDENCE PUBLISHED", 3)...), 62, 0, "C"}, // 62.5 -> 62
		{append(rep("EVIDENCED", 3), rep("NO EVIDENCE PUBLISHED", 5)...), 38, 0, "D"}, // 37.5 -> 38
		{append(rep("EVIDENCED", 19), "CONTRADICTED"), 95, 5, "C"},                    // a high contradiction caps at C
		{append(rep("EVIDENCED", 19), "CONTRADICTED/low"), 95, 5, "A"},                // a low one does not
		{append(rep("EVIDENCED", 18), rep("CONTRADICTED/low", 2)...), 90, 10, "D"},    // above 5% caps at D
	}
	for _, c := range cases {
		s := score(rowsOf(t, c.verdicts...))
		if *s.CoveragePct != c.cov || *s.ContradictionPct != c.con || *s.Band != c.band {
			t.Errorf("%v: got %d/%d %s, want %d/%d %s", c.verdicts[len(c.verdicts)-1], *s.CoveragePct, *s.ContradictionPct, *s.Band, c.cov, c.con, c.band)
		}
	}
	// promises and withdrawn claims are out of every denominator
	rs := rowsOf(t, "EVIDENCED", "WITHDRAWN")
	b, _ := json.Marshal("promise")
	p := rowsOf(t, "NO EVIDENCE PUBLISHED")[0]
	p["kind"] = b
	s := score(append(rs, p))
	if s.Checkable != 1 || *s.CoveragePct != 100 || s.Withdrawn != 1 {
		t.Errorf("denominators: %+v", s)
	}
}

func TestSafePath(t *testing.T) {
	for p, want := range map[string]bool{"a.go": true, "internal/x.go": true, "../x": false, "/etc/passwd": false, "a/../../x": false,
		"./a": false, "": false, "a\\b": false, "..": false} {
		if SafePath(p) != want {
			t.Errorf("SafePath(%q) = %v", p, !want)
		}
	}
}

// The auditor's signature is a real SSH signature: ssh-keygen verifies it over the format's line and refuses another.
func TestSignSSHVerifiesWithSSHKeygen(t *testing.T) {
	if _, err := exec.LookPath("ssh-keygen"); err != nil {
		t.Skip("ssh-keygen not on PATH")
	}
	_, priv, _ := ed25519.GenerateKey(rand.Reader)
	dir := t.TempDir()
	line := "claims-snapshot/0.4 auditor audit.jsonl sha256:" + strings.Repeat("ab", 32)
	os.WriteFile(filepath.Join(dir, "sig"), SignSSH(priv, Namespace, []byte(line)), 0o600)
	os.WriteFile(filepath.Join(dir, "allowed"), []byte(AllowedSignersLine("dev@example.com", priv.Public().(ed25519.PublicKey))), 0o600)
	verify := func(msg string) error {
		c := exec.Command("ssh-keygen", "-Y", "verify", "-f", filepath.Join(dir, "allowed"), "-I", "dev@example.com", "-n", Namespace, "-s", filepath.Join(dir, "sig"))
		c.Stdin = strings.NewReader(msg)
		return c.Run()
	}
	if err := verify(line); err != nil {
		t.Fatalf("does not verify: %v", err)
	}
	if verify(line+"x") == nil {
		t.Fatal("verifies over another line")
	}
}

// VR-I11: a witness file signed with the auditor's key is refused, whatever name it is listed under.
func TestBuildRefusesAWitnessSignedByTheAuditorsKey(t *testing.T) {
	_, priv, _ := ed25519.GenerateKey(rand.Reader)
	block := []byte(`{"id":"C-001","text":"x holds y","kind":"process","evidence":[{"file":"x","line":1}]}`)
	bsha := hexSHA(block)
	w := []byte(`{"witness":"eve","model":"human","method":"m","over":{"file":"audit.jsonl","sha256":"` + bsha + `"},"started_at":"2026-11-12T00:00:00Z","finished_at":"2026-11-12T00:00:01Z"}` + "\n" +
		`{"id":"C-001","verdict":"EVIDENCED","confidence":"high","on":{"proofs":[0],"counter":[]},"note":"n","graded_at":"2026-11-12T00:00:01Z"}` + "\n")
	wsha := hexSHA(w)
	line := SignedLine("witness", "witness/eve.jsonl", wsha, bsha)
	sig, _ := json.Marshal(map[string]any{"role": "witness", "file": "witness/eve.jsonl", "sha256": wsha, "line": line,
		"signer": map[string]any{"name": "eve@example.com"}, "signature": "witness/eve.jsonl.sig"})
	in := Input{SessionID: "s", Sequence: 2, TurnEnd: time.Now(), Block: block, BlockSHA: bsha, Now: time.Now(),
		Witnesses:      []WitnessPart{{Name: "eve", Raw: w, Sig: SignSSH(priv, Namespace, []byte(line))}},
		Signatures:     []json.RawMessage{sig},
		AllowedSigners: AllowedSignersLine("eve@example.com", priv.Public().(ed25519.PublicKey)),
		Auditor:        Auditor{Identity: "dev@example.com", Key: priv}}
	if _, err := Build(in); err == nil || !strings.Contains(err.Error(), "VR-I11") {
		t.Fatalf("want a VR-I11 refusal, got %v", err)
	}
	// a trailing comment on the allowed_signers line does not hide the key
	commented := in
	commented.AllowedSigners = strings.TrimSuffix(in.AllowedSigners, "\n") + " a-trailing-comment\n"
	if _, err := Build(commented); err == nil || !strings.Contains(err.Error(), "VR-I11") {
		t.Fatalf("trailing comment: want a VR-I11 refusal, got %v", err)
	}
	// with another key it builds, and the merge carries the witness's decision
	_, other, _ := ed25519.GenerateKey(rand.Reader)
	in.Auditor.Key = other
	res, err := Build(in)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(res.Files["claims.jsonl"]), `"verdict": "EVIDENCED"`) || !strings.Contains(string(res.Files["claims.jsonl"]), `"witness": "eve"`) {
		t.Fatalf("claims.jsonl:\n%s", res.Files["claims.jsonl"])
	}
	if string(res.Files["audit.jsonl"]) != string(block) {
		t.Fatal("audit.jsonl is not the block")
	}
}
