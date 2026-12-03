// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A private Evidence instance makes its API keys as 43 base64url characters, never odk_ (onedroid-witness
// tools/private_keys.py: secrets.token_urlsafe(32)). This one is a placeholder of that shape.
var pkKey = strings.Repeat("Ab3_-", 8) + "xyz"

// `onedroid claims remote key` stores a private instance's key as well as an odk_ one, and still refuses anything else.
func TestRemoteKeyTakesAPrivateInstanceKey(t *testing.T) {
	t.Setenv("ONEDROID_WITNESS_KEY", "")
	home := filepath.Join(t.TempDir(), "valor")
	t.Setenv("VALOR_HOME", home)
	keyPath := filepath.Join(home, "claims-remote", "key")
	if len(pkKey) != 43 {
		t.Fatalf("placeholder is %d characters", len(pkKey))
	}
	// not that shape: one short, one long, standard base64 (+ /), a space
	for _, bad := range []string{pkKey[:42], pkKey + "a", pkKey[:41] + "+/", pkKey[:21] + " " + pkKey[22:]} {
		code, out, errs := rcRun(t, bad+"\n", "key")
		if code != 1 {
			t.Errorf("key %q: want exit 1, got %d %s %s", bad, code, out, errs)
		}
		if _, err := os.Stat(keyPath); err == nil {
			t.Fatalf("key %q was stored", bad)
		}
		if !strings.Contains(errs, "private Evidence instance") {
			t.Errorf("the refusal does not say what a private instance's key looks like: %q", errs)
		}
	}
	code, out, errs := rcRun(t, pkKey+"\n", "key")
	if code != 0 || strings.Contains(out+errs, pkKey) {
		t.Fatalf("private instance key: %d %q %q (stored, never printed)", code, out, errs)
	}
	if b, _ := os.ReadFile(keyPath); strings.TrimSpace(string(b)) != pkKey {
		t.Errorf("key file: %q", b)
	}
}

// A private instance's key is never sent to the public witness: with no address of its own, show and fix refuse it and say
// how to give the address. With --url they take it, from the file or from ONEDROID_WITNESS_KEY.
func TestAPrivateKeyNeedsItsInstancesAddress(t *testing.T) {
	t.Setenv("ONEDROID_WITNESS_KEY", "")
	home := filepath.Join(t.TempDir(), "valor")
	t.Setenv("VALOR_HOME", home)
	if code, _, errs := rcRun(t, pkKey+"\n", "key"); code != 0 {
		t.Fatalf("key: %d %s", code, errs)
	}
	for _, mode := range []string{"show", "fix"} {
		code, out, errs := rcRun(t, "", mode, "--yes")
		if code != 1 || !strings.Contains(errs, "--url") || !strings.Contains(errs, "evidence.onedroid.ai") {
			t.Errorf("%s with a private key and the public address: want exit 1 naming --url, got %d %s %s", mode, code, out, errs)
		}
		if strings.Contains(out+errs, pkKey) {
			t.Errorf("%s printed the key", mode)
		}
	}
	if _, out, _ := rcRun(t, "", "status"); !strings.Contains(out, "off") {
		t.Errorf("a refused show changed the mode: %s", out)
	}
	if code, out, errs := rcRun(t, "", "show", "--url", "https://witness.example.internal/mcp", "--yes"); code != 0 {
		t.Fatalf("show --url with a private key: %d %s %s", code, out, errs)
	}
	// the environment's key, same rule
	rcRun(t, "", "off")
	rcRun(t, "", "key", "--remove")
	home2 := filepath.Join(t.TempDir(), "valor")
	t.Setenv("VALOR_HOME", home2)
	t.Setenv("ONEDROID_WITNESS_KEY", pkKey)
	if code, _, errs := rcRun(t, "", "show", "--yes"); code != 1 || !strings.Contains(errs, "--url") {
		t.Errorf("show with a private key from the environment and the public address: %d %s", code, errs)
	}
	if code, out, errs := rcRun(t, "", "show", "--url", "https://witness.example.internal/mcp", "--yes"); code != 0 {
		t.Errorf("show --url with a private key from the environment: %d %s %s", code, out, errs)
	}
}

// With no key at all, the message names the private instance's route too, not only odk_ keys from evidence.onedroid.ai.
func TestNoKeyMessageNamesThePrivateInstanceRoute(t *testing.T) {
	t.Setenv("ONEDROID_WITNESS_KEY", "")
	t.Setenv("VALOR_HOME", filepath.Join(t.TempDir(), "valor"))
	code, _, errs := rcRun(t, "", "show", "--yes")
	if code != 1 || !strings.Contains(errs, "private Evidence instance") || !strings.Contains(errs, "--url") {
		t.Errorf("no key: %d %q", code, errs)
	}
}
