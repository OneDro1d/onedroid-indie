// SPDX-License-Identifier: Apache-2.0

package agentkey

import (
	"bytes"
	"crypto/ed25519"
	"encoding/base64"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// The contract (SPEC M-20261128-SIGNER-KEYS A2, 28 Nov 2026): an unencrypted OpenSSH private key at
// ~/.config/onedroid/agent_ed25519, mode 0600, and agent_ed25519.pub with the public line; `ssh-keygen -y -f` must reproduce the .pub.

func TestDefaultPathIsInTheHomeConfigFolder(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	p, err := DefaultPath()
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(home, ".config", "onedroid", "agent_ed25519"); p != want {
		t.Errorf("path %s, want %s", p, want)
	}
}

func TestInitWritesAPrivateKeyThatSSHKeygenReads(t *testing.T) {
	p := filepath.Join(t.TempDir(), "cfg", "onedroid", "agent_ed25519")
	k, err := Init(p, false)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" {
		fi, err := os.Stat(p)
		if err != nil || fi.Mode().Perm() != 0o600 {
			t.Fatalf("private key mode: %v %v", fi.Mode().Perm(), err)
		}
	}
	priv, _ := os.ReadFile(p)
	if !bytes.HasPrefix(priv, []byte("-----BEGIN OPENSSH PRIVATE KEY-----\n")) ||
		!bytes.HasSuffix(priv, []byte("-----END OPENSSH PRIVATE KEY-----\n")) {
		t.Fatalf("not an OpenSSH private key file:\n%s", firstLine(priv))
	}
	pub, err := os.ReadFile(p + ".pub")
	if err != nil {
		t.Fatal(err)
	}
	line := strings.TrimSpace(string(pub))
	if line != k.PublicLine() || !strings.HasPrefix(line, "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAI") {
		t.Fatalf(".pub %q, key says %q", line, k.PublicLine())
	}
	raw, err := base64.StdEncoding.DecodeString(k.PublicB64())
	if err != nil || len(raw) != 32 || !bytes.Equal(raw, k.Public()) {
		t.Fatalf("PublicB64 is not std base64 of the raw 32 bytes: %q", k.PublicB64())
	}
	if _, err := exec.LookPath("ssh-keygen"); err != nil {
		t.Skip("ssh-keygen not installed: the OpenSSH round trip is not checked here")
	}
	out, err := exec.Command("ssh-keygen", "-y", "-f", p).CombinedOutput()
	if err != nil {
		t.Fatalf("ssh-keygen -y -f: %v\n%s", err, out)
	}
	if f := strings.Fields(string(out)); len(f) < 2 || strings.Join(f[:2], " ") != strings.Join(strings.Fields(line)[:2], " ") {
		t.Fatalf("ssh-keygen -y gives %q, the .pub says %q", strings.TrimSpace(string(out)), line)
	}
}

func TestInitNeverOverwritesWithoutForce(t *testing.T) {
	p := filepath.Join(t.TempDir(), "agent_ed25519")
	k1, err := Init(p, false)
	if err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(p)
	if _, err := Init(p, false); !errors.Is(err, ErrExists) {
		t.Fatalf("second init: want ErrExists, got %v", err)
	}
	if after, _ := os.ReadFile(p); !bytes.Equal(before, after) {
		t.Fatal("a refused init changed the key file")
	}
	k2, err := Init(p, true)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Equal(k1.Public(), k2.Public()) {
		t.Fatal("--force kept the old key")
	}
	if l, _ := Load(p); !bytes.Equal(l.Public(), k2.Public()) {
		t.Fatal("the file does not hold the new key")
	}
	if pub, _ := os.ReadFile(p + ".pub"); strings.TrimSpace(string(pub)) != k2.PublicLine() {
		t.Fatal("the .pub was not replaced with the new key's line")
	}
}

func TestLoadSignsWithTheSameKey(t *testing.T) {
	p := filepath.Join(t.TempDir(), "agent_ed25519")
	k, err := Init(p, false)
	if err != nil {
		t.Fatal(err)
	}
	l, err := Load(p)
	if err != nil {
		t.Fatal(err)
	}
	msg := []byte(`{"a":1}`)
	if !ed25519.Verify(ed25519.PublicKey(k.Public()), msg, l.Sign(msg)) {
		t.Fatal("a loaded key's signature does not verify with the made key")
	}
	if _, err := Load(filepath.Join(t.TempDir(), "none")); !errors.Is(err, ErrNoKey) {
		t.Fatalf("missing file: want ErrNoKey, got %v", err)
	}
}

func TestLoadReadsAKeyMadeBySSHKeygen(t *testing.T) {
	if _, err := exec.LookPath("ssh-keygen"); err != nil {
		t.Skip("ssh-keygen not installed")
	}
	p := filepath.Join(t.TempDir(), "id")
	if out, err := exec.Command("ssh-keygen", "-q", "-t", "ed25519", "-N", "", "-C", "made by ssh-keygen", "-f", p).CombinedOutput(); err != nil {
		t.Fatalf("ssh-keygen: %v %s", err, out)
	}
	k, err := Load(p)
	if err != nil {
		t.Fatal(err)
	}
	pub, _ := os.ReadFile(p + ".pub")
	if strings.Join(strings.Fields(string(pub))[:2], " ") != strings.Join(strings.Fields(k.PublicLine())[:2], " ") {
		t.Fatalf("public key differs: ssh-keygen %q, Load %q", strings.TrimSpace(string(pub)), k.PublicLine())
	}
}

func TestLoadRefusesAnEncryptedOrUnsafeKey(t *testing.T) {
	if _, err := exec.LookPath("ssh-keygen"); err != nil {
		t.Skip("ssh-keygen not installed")
	}
	p := filepath.Join(t.TempDir(), "enc")
	if out, err := exec.Command("ssh-keygen", "-q", "-t", "ed25519", "-N", "a passphrase", "-f", p).CombinedOutput(); err != nil {
		t.Fatalf("ssh-keygen: %v %s", err, out)
	}
	if _, err := Load(p); err == nil || !strings.Contains(err.Error(), "passphrase") {
		t.Fatalf("an encrypted key: want a passphrase error, got %v", err)
	}
	if runtime.GOOS == "windows" {
		return
	}
	q := filepath.Join(t.TempDir(), "agent_ed25519")
	if _, err := Init(q, false); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(q, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(q); err == nil || !strings.Contains(err.Error(), "chmod 600") {
		t.Fatalf("a key others can read: want a chmod 600 error, got %v", err)
	}
}

func TestTheKeyIsNeverInAnError(t *testing.T) {
	p := filepath.Join(t.TempDir(), "agent_ed25519")
	if _, err := Init(p, false); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(p)
	// break the key body: whatever Load says must not quote the file
	bad := bytes.Replace(b, []byte("\n"), []byte("\nAAAA"), 2)
	if err := os.WriteFile(p, bad, 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := Load(p)
	if err == nil {
		t.Fatal("a broken key loaded")
	}
	for _, l := range strings.Split(string(b), "\n")[1:3] {
		if len(l) > 8 && strings.Contains(err.Error(), l[:8]) {
			t.Fatalf("the error quotes the key file: %v", err)
		}
	}
}

func firstLine(b []byte) string {
	s, _, _ := strings.Cut(string(b), "\n")
	return s
}
