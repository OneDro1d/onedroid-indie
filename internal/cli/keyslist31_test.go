// SPDX-License-Identifier: Apache-2.0

package cli

// #31's check, F1: a key registered before the prefix tag is checked by the old, slow search; `onedroid keys list`
// says to add it again, naming the label and never a value. The key is made up.

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestKeysListSaysToAddAnOldKeyAgain(t *testing.T) {
	home := filepath.Join(t.TempDir(), "valor")
	t.Setenv("VALOR_HOME", home)
	old := "Zq7Lm2Xv9RtK" + "4wPn6HdSq8Lz"
	salt := []byte("0123456789abcdef0123456789abcdef")
	m := hmac.New(sha256.New, salt)
	m.Write([]byte(old))
	legacy := fmt.Sprintf(`{"salt":%q,"keys":[{"label":"old-token","mac":%q,"len":%d,"added_at":"2026-11-01T10:00:00Z"}]}`,
		hex.EncodeToString(salt), hex.EncodeToString(m.Sum(nil)), len(old))
	if err := os.MkdirAll(home, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, "keys.json"), []byte(legacy), 0o600); err != nil {
		t.Fatal(err)
	}
	if code := run([]string{"keys", "add", "new-token"}, strings.NewReader("Xk9mZ2vQw7Lp"+"3Rt8Yb5N\n"), discard{}, discard{}); code != 0 {
		t.Fatalf("keys add: %d", code)
	}
	var out, errs strings.Builder
	if code := run([]string{"keys", "list"}, strings.NewReader(""), &out, &errs); code != 0 {
		t.Fatalf("keys list: %d %s", code, errs.String())
	}
	lines := strings.Split(out.String(), "\n")
	var oldLine, newLine string
	for _, l := range lines {
		switch {
		case strings.HasPrefix(l, "old-token"):
			oldLine = l
		case strings.HasPrefix(l, "new-token"):
			newLine = l
		}
	}
	if !strings.Contains(oldLine, "add it again") {
		t.Errorf("keys list does not say to add old-token again:\n%s", out.String())
	}
	if strings.Contains(newLine, "add it again") {
		t.Errorf("keys list says to add a key added now again:\n%s", out.String())
	}
	if !strings.Contains(out.String(), "onedroid keys add old-token") {
		t.Errorf("keys list does not give the command:\n%s", out.String())
	}
	if strings.Contains(out.String(), old[:8]) || strings.Contains(out.String(), old[len(old)-8:]) {
		t.Errorf("keys list prints a part of a key")
	}
}

// #31's round-2 check, F1 and F2: a key stored with a tag of another size (the 32-bit tag 407df56 wrote, or the 64-hex
// one f00ab78 wrote) is not checked through it; `onedroid keys list` says to add it again.
func TestKeysListSaysToAddAKeyWithAnOldTagAgain(t *testing.T) {
	for _, bytes := range []int{4, 32} {
		home := filepath.Join(t.TempDir(), "valor")
		t.Setenv("VALOR_HOME", home)
		old := "Zq7Lm2Xv9RtK" + "4wPn6HdSq8Lz"
		salt := []byte("0123456789abcdef0123456789abcdef")
		m := hmac.New(sha256.New, salt)
		m.Write([]byte(old))
		p := hmac.New(sha256.New, salt)
		p.Write([]byte("own-key-prefix\x00" + old[:12]))
		legacy := fmt.Sprintf(`{"salt":%q,"keys":[{"label":"old-token","mac":%q,"prefix":%q,"len":%d,"added_at":"2026-11-01T10:00:00Z"}]}`,
			hex.EncodeToString(salt), hex.EncodeToString(m.Sum(nil)), hex.EncodeToString(p.Sum(nil)[:bytes]), len(old))
		if err := os.MkdirAll(home, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(home, "keys.json"), []byte(legacy), 0o600); err != nil {
			t.Fatal(err)
		}
		var out, errs strings.Builder
		if code := run([]string{"keys", "list"}, strings.NewReader(""), &out, &errs); code != 0 {
			t.Fatalf("keys list: %d %s", code, errs.String())
		}
		if !strings.Contains(out.String(), "onedroid keys add old-token") {
			t.Errorf("a %d-byte tag: keys list does not say to add old-token again:\n%s", bytes, out.String())
		}
		if strings.Contains(out.String(), old[:8]) || strings.Contains(out.String(), old[len(old)-8:]) {
			t.Errorf("keys list prints a part of a key")
		}
	}
}
