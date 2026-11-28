// SPDX-License-Identifier: Apache-2.0

package claimrecord

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestVerifySSHOwnSignature(t *testing.T) {
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	msg := []byte(SignedLine("auditor", "audit.jsonl", strings.Repeat("a", 64), ""))
	sig := SignSSH(priv, Namespace, msg)
	if err := VerifySSH(AuthorizedKey(pub), Namespace, msg, sig); err != nil {
		t.Fatal(err)
	}
	other, _, _ := ed25519.GenerateKey(rand.Reader)
	cases := map[string]error{
		"another key":   VerifySSH(AuthorizedKey(other), Namespace, msg, sig),
		"another line":  VerifySSH(AuthorizedKey(pub), Namespace, append([]byte{}, append(msg, 'x')...), sig),
		"another space": VerifySSH(AuthorizedKey(pub), "git", msg, sig),
		"not armored":   VerifySSH(AuthorizedKey(pub), Namespace, msg, []byte("nope")),
		"rsa key":       VerifySSH("ssh-rsa AAAA", Namespace, msg, sig),
	}
	for name, err := range cases {
		if err == nil {
			t.Errorf("%s: verified", name)
		}
	}
	// one changed character near the end of the base64 body (inside the ed25519 signature bytes), armour intact
	bad := append([]byte{}, sig...)
	end := bytes.Index(bad, []byte("\n-----END"))
	k := end - 5
	if bad[k] == 'A' {
		bad[k] = 'B'
	} else {
		bad[k] = 'A'
	}
	if err := VerifySSH(AuthorizedKey(pub), Namespace, msg, bad); err == nil || !strings.Contains(err.Error(), "does not verify") {
		t.Errorf("a changed signature: %v", err)
	}
}

// The verifier accepts what ssh-keygen -Y sign writes, so a CI key held as an OpenSSH file verifies the same way.
func TestVerifySSHKeygenSignature(t *testing.T) {
	if _, err := exec.LookPath("ssh-keygen"); err != nil {
		t.Skip("ssh-keygen not on PATH")
	}
	d := t.TempDir()
	k := filepath.Join(d, "id")
	if out, err := exec.Command("ssh-keygen", "-q", "-t", "ed25519", "-N", "", "-C", "t", "-f", k).CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	msg := filepath.Join(d, "line")
	os.WriteFile(msg, []byte("claims-snapshot/0.4 auditor audit.jsonl sha256:"+strings.Repeat("b", 64)), 0o600)
	if out, err := exec.Command("ssh-keygen", "-Y", "sign", "-n", Namespace, "-f", k, msg).CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	sig, _ := os.ReadFile(msg + ".sig")
	pubLine, _ := os.ReadFile(k + ".pub")
	f := strings.Fields(string(pubLine))
	line, _ := os.ReadFile(msg)
	if err := VerifySSH(f[0]+" "+f[1], Namespace, line, sig); err != nil {
		t.Fatal(err)
	}
}
