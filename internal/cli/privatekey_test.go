// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/OneDro1d/onedroid-indie/internal/recorder"
)

// Other spellings of the public witness's address: the host decides, not the string.
var publicSpellings = []string{
	"https://evidence.onedroid.ai/mcp/",
	"https://EVIDENCE.OneDroid.AI/mcp",
	"https://evidence.onedroid.ai./mcp",
	"https://evidence.onedroid.ai../mcp",
	"https://evidence.onedroid.ai:443/mcp",
	"https://evidence.onedroid.ai/other",
}

// noNetwork makes any connection a test did not mean to open fail at once, on this machine: if a guard under test were
// missing, the public witness would otherwise be called for real.
func noNetwork(t *testing.T) {
	t.Helper()
	for _, k := range []string{"HTTPS_PROXY", "https_proxy", "HTTP_PROXY", "http_proxy"} {
		t.Setenv(k, "http://127.0.0.1:1")
	}
	t.Setenv("NO_PROXY", "")
	t.Setenv("no_proxy", "")
}

// show and fix refuse a private key on any spelling of the public witness's address, and change nothing.
func TestAPrivateKeyIsRefusedOnEverySpellingOfThePublicAddress(t *testing.T) {
	t.Setenv("ONEDROID_WITNESS_KEY", "")
	t.Setenv("VALOR_HOME", filepath.Join(t.TempDir(), "valor"))
	if code, _, errs := rcRun(t, pkKey+"\n", "key"); code != 0 {
		t.Fatalf("key: %d %s", code, errs)
	}
	for _, u := range publicSpellings {
		code, out, errs := rcRun(t, "", "show", "--url", u, "--yes")
		if code != 1 || !strings.Contains(errs, "never sent to evidence.onedroid.ai") || !strings.Contains(errs, "Nothing was changed. "+setInstanceURL) {
			t.Errorf("show --url %s with a private key: want exit 1 and the refusal, got %d %s %s", u, code, out, errs)
		}
		if _, st, _ := rcRun(t, "", "status"); !strings.Contains(st, "Claims remote check: off") || !strings.Contains(st, "address: https://evidence.onedroid.ai/mcp") {
			t.Errorf("a refused show --url %s changed the settings: %s", u, st)
		}
	}
	// an odk_ key is not concerned
	if code, _, errs := rcRun(t, rcKey+"\n", "key"); code != 0 {
		t.Fatalf("odk key: %d %s", code, errs)
	}
	if code, out, errs := rcRun(t, "", "show", "--url", publicSpellings[0], "--yes"); code != 0 {
		t.Errorf("show --url %s with an odk_ key: %d %s %s", publicSpellings[0], code, out, errs)
	}
}

// The turn-end check never runs with a private key on the public witness's address, whatever put it there: the
// environment's key changed after show --url, or the address in config.json changed by hand.
func TestTurnEndCheckStaysOffForAPrivateKeyOnThePublicAddress(t *testing.T) {
	t.Setenv("ONEDROID_WITNESS_KEY", "")
	t.Setenv("VALOR_HOME", filepath.Join(t.TempDir(), "valor"))
	if code, _, errs := rcRun(t, pkKey+"\n", "key"); code != 0 {
		t.Fatalf("key: %d %s", code, errs)
	}
	private := "https://witness.example.internal/mcp"
	knownWitness(t, private)
	if code, out, errs := rcRun(t, "", "show", "--url", private, "--yes"); code != 0 {
		t.Fatalf("show --url private: %d %s %s", code, out, errs)
	}
	s := recorder.Store{Dir: recorder.Home()}
	c := recorder.LoadConfig(s)
	if _, on := remoteActive(s, c); !on {
		t.Fatal("the check is not on for a private key at its own address")
	}
	for _, u := range append([]string{""}, publicSpellings...) {
		c.ClaimsRemoteURL = u
		if rs, on := remoteActive(s, c); on {
			t.Errorf("address %q with a private key: the check is on (would send to %s)", u, rs.url)
		}
	}
	// an odk_ key in the file, the private one in the environment: the environment's wins, so still off
	c.ClaimsRemoteURL = ""
	if code, _, errs := rcRun(t, rcKey+"\n", "key"); code != 0 {
		t.Fatalf("odk key: %d %s", code, errs)
	}
	if _, on := remoteActive(s, c); !on {
		t.Error("an odk_ key on the public address: the check is off")
	}
	t.Setenv("ONEDROID_WITNESS_KEY", pkKey)
	if _, on := remoteActive(s, c); on {
		t.Error("a private key from the environment on the public address: the check is on")
	}
}

// `onedroid audit witness` with a private key and the public witness's address exits 2 with the refusal and sends
// nothing.
func TestAuditWitnessSendsNoPrivateKeyToThePublicAddress(t *testing.T) {
	for _, u := range append([]string{""}, publicSpellings[0]) {
		t.Run(u, func(t *testing.T) {
			f := &awFake{}
			e := awStart(t, f, true, false)
			noNetwork(t)
			if code, _, errs := rcRun(t, pkKey+"\n", "key"); code != 0 {
				t.Fatalf("key: %d %s", code, errs)
			}
			cfg := recorder.LoadConfig(e.store)
			cfg.ClaimsRemoteURL = u
			if err := recorder.SaveConfig(e.store, cfg); err != nil {
				t.Fatal(err)
			}
			if code := e.witness(t); code != 2 {
				t.Fatalf("exit %d, want 2\n%s", code, e.stderr.String())
			}
			if !strings.Contains(e.stderr.String(), "never sent to evidence.onedroid.ai") || !strings.Contains(e.stderr.String(), "so nothing was sent. "+setInstanceURL) {
				t.Fatalf("stderr %q", e.stderr.String())
			}
			if len(f.tools()) != 0 || f.prices != 0 {
				t.Fatal("something was sent to the fake witness")
			}
		})
	}
}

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
		if code != 1 || !strings.Contains(errs, setInstanceURL) || !strings.Contains(errs, "evidence.onedroid.ai") {
			t.Errorf("%s with a private key and the public address: want exit 1 naming the command, got %d %s %s", mode, code, out, errs)
		}
		if strings.Contains(out+errs, pkKey) {
			t.Errorf("%s printed the key", mode)
		}
	}
	if _, out, _ := rcRun(t, "", "status"); !strings.Contains(out, "off") {
		t.Errorf("a refused show changed the mode: %s", out)
	}
	knownWitness(t, "https://witness.example.internal/mcp")
	if code, out, errs := rcRun(t, "", "show", "--url", "https://witness.example.internal/mcp", "--yes"); code != 0 {
		t.Fatalf("show --url with a private key: %d %s %s", code, out, errs)
	}
	// the environment's key, same rule
	rcRun(t, "", "off")
	rcRun(t, "", "key", "--remove")
	home2 := filepath.Join(t.TempDir(), "valor")
	t.Setenv("VALOR_HOME", home2)
	knownWitness(t, "https://witness.example.internal/mcp")
	t.Setenv("ONEDROID_WITNESS_KEY", pkKey)
	if code, _, errs := rcRun(t, "", "show", "--yes"); code != 1 || !strings.Contains(errs, setInstanceURL) {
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
