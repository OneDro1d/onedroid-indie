// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/OneDro1d/onedroid-indie/internal/recorder"
)

const (
	ruPrivate = "https://witness.example.internal/mcp"
	ruOther   = "https://other.example.internal/mcp"
)

// ruHome is a throwaway home with a private instance's key and the public witness's address.
func ruHome(t *testing.T) recorder.Store {
	t.Helper()
	t.Setenv("ONEDROID_WITNESS_KEY", "")
	t.Setenv("CLAUDE_CODE_SESSION_ID", "")
	t.Setenv("VALOR_HOME", filepath.Join(t.TempDir(), "valor"))
	noNetwork(t)
	if code, _, errs := rcRun(t, pkKey+"\n", "key"); code != 0 {
		t.Fatalf("key: %d %s", code, errs)
	}
	knownWitness(t, ruPrivate) // a person took both instances' keys before (witnesskeys_test.go)
	knownWitness(t, ruOther)
	return recorder.Store{Dir: recorder.Home()}
}

// ruStatus is the status without the address and without the time of the consent.
func ruStatus(t *testing.T) (rest, address string) {
	t.Helper()
	_, out, _ := rcRun(t, "")
	address = regexp.MustCompile(`(?m)^address: (.*)$`).FindStringSubmatch(out)[1]
	rest = regexp.MustCompile(`(?m)^address: .*$`).ReplaceAllString(out, "")
	return regexp.MustCompile(`given \S+`).ReplaceAllString(rest, "given"), address
}

// Each refusal ends with the command that saves the address. Following it changes the address and nothing else, and the
// user's own command then works as they wrote it.
func TestTheRefusalsCommandChangesOnlyTheAddress(t *testing.T) {
	const id = "aaaaaaaa-1111-2222-3333-444444444444"
	for _, c := range []struct {
		name  string
		setup func(c *recorder.Config)
		cmd   []string
		want  string // in the status, after the user's own command ran again
	}{
		{"one session", nil, []string{"show", "--session", id, "--yes"}, "Claims remote check: off"},
		{"some kinds", nil, []string{"releases", "--only", "deploy", "--yes"}, "only: deploy turns"},
		{"rounds", nil, []string{"fix", "--rounds", "5", "--yes"}, "rounds: 5 send-backs"},
		{"the home was on", func(c *recorder.Config) {
			c.ClaimsRemote, c.ClaimsRemoteOnly, c.ClaimsRemoteConsent = remoteModeReleases, []string{"deploy"}, "2026-12-01T00:00:00Z"
		}, []string{"show", "--session", id, "--yes"}, "only: deploy turns"},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := ruHome(t)
			if c.setup != nil {
				cfg := recorder.LoadConfig(s)
				c.setup(&cfg)
				if err := recorder.SaveConfig(s, cfg); err != nil {
					t.Fatal(err)
				}
			}
			before, _ := ruStatus(t)
			code, _, errs := rcRun(t, "", c.cmd...)
			if code != 1 || !strings.HasSuffix(errs, "Nothing was changed. "+setInstanceURL+"\n") {
				t.Fatalf("%v: %d %q", c.cmd, code, errs)
			}
			// the printed command, with the address filled in
			printed := strings.Fields(strings.TrimSpace(errs[strings.LastIndex(errs, "onedroid claims remote"):]))
			args := append(printed[3:len(printed)-1], ruPrivate, "--yes")
			if code, out, errs := rcRun(t, "", args...); code != 0 {
				t.Fatalf("%v: %d %s %s", args, code, out, errs)
			}
			after, addr := ruStatus(t)
			if after != before || addr != ruPrivate {
				t.Errorf("following the refusal changed more than the address (%s):\n%s\nbefore:\n%s", addr, after, before)
			}
			if code, out, errs := rcRun(t, "", c.cmd...); code != 0 {
				t.Fatalf("the user's command again: %d %s %s", code, out, errs)
			}
			if st, _ := ruStatus(t); !strings.Contains(st, c.want) {
				t.Errorf("no %q in:\n%s", c.want, st)
			}
			if r, err := recorder.SessionRemoteState(s, id); (err != nil || r == nil || r.Mode != "show") && c.cmd[1] == "--session" {
				t.Errorf("the session's setting: %+v %v", r, err)
			}
		})
	}
}

// While the check is off nothing is sent, so nothing is asked. While it is on, the new address is another party: the
// consent text names it, and without a yes nothing changes.
func TestTheAddressNeedsConsentOnlyWhileACheckIsOn(t *testing.T) {
	s := ruHome(t)
	code, out, errs := rcRun(t, "", "url", ruPrivate)
	if code != 0 || strings.Contains(out, "credit") || !strings.Contains(out, "stays: off") {
		t.Fatalf("off: %d %s %s", code, out, errs)
	}
	if _, st, _ := rcRun(t, ""); !strings.Contains(st, "consent: never given") {
		t.Errorf("an address is taken for consent:\n%s", st)
	}
	if code, _, errs := rcRun(t, "", "releases", "--only", "deploy", "--yes"); code != 0 {
		t.Fatal(errs)
	}
	const other = ruOther
	cfg := recorder.LoadConfig(s)
	cfg.ClaimsRemoteConsent = "2026-12-01T00:00:00Z"
	if err := recorder.SaveConfig(s, cfg); err != nil {
		t.Fatal(err)
	}
	// the same address asks nothing, and keeps the consent
	if code, out, _ := rcRun(t, "", "url", ruPrivate); code != 0 || strings.Contains(out, "credit") || recorder.LoadConfig(s).ClaimsRemoteConsent != "2026-12-01T00:00:00Z" {
		t.Errorf("the same address: %d %s", code, out)
	}
	code, out, errs = rcRun(t, "y\n", "url", other)
	if code != 1 || !strings.Contains(out, other) || !strings.Contains(out, "deploy") || !strings.HasSuffix(errs, "onedroid claims remote url "+other+" --yes\n") {
		t.Errorf("on, no --yes: %d\n%s\n%s", code, out, errs)
	}
	if _, addr := ruStatus(t); addr != ruPrivate {
		t.Errorf("the address changed without consent: %s", addr)
	}
	code, out, _ = rcRun(t, "", "url", "--yes", other)
	if c := recorder.LoadConfig(s); code != 0 || !strings.Contains(out, "stays: releases") || c.ClaimsRemoteURL != other || c.ClaimsRemoteConsent == "2026-12-01T00:00:00Z" {
		t.Errorf("on, --yes: %d %s %+v", code, out, c)
	}
	// the home is off, one session is on
	if code, _, errs := rcRun(t, "", "show", "--session", "aaaaaaaa-1111-2222-3333-444444444444", "--yes"); code != 0 {
		t.Fatal(errs)
	}
	rcRun(t, "", "off")
	code, out, _ = rcRun(t, "", "url", ruPrivate)
	if code != 1 || !strings.Contains(out, "1 session(s) with their own setting send to this address too.") {
		t.Errorf("a session is on: %d %s", code, out)
	}
	if code, _, _ = rcRun(t, "", "url", ruPrivate, "--yes"); code != 0 || recorder.LoadConfig(s).ClaimsRemoteConsent != "" {
		t.Errorf("a session's consent was written as the home's: %d", code)
	}
}

func TestTheAddressCommandRefuses(t *testing.T) {
	s := ruHome(t)
	for _, c := range []struct {
		args []string
		code int
		want string
	}{
		{[]string{"url"}, 2, "usage: onedroid claims remote url"},
		{[]string{"url", ruPrivate, "more"}, 2, "usage: onedroid claims remote url"},
		{[]string{"url", "--yes"}, 2, "usage: onedroid claims remote url"},
		{[]string{"url", "http://witness.example.internal/mcp"}, 2, "Nothing was changed."},
		{[]string{"url", publicSpellings[0]}, 1, "never sent to evidence.onedroid.ai. Nothing was changed. " + setInstanceURL},
		{[]string{"address", ruPrivate}, 2, remoteUsage},
	} {
		if code, out, errs := rcRun(t, "", c.args...); code != c.code || !strings.Contains(errs, c.want) {
			t.Errorf("%v: %d %s %s", c.args, code, out, errs)
		}
		if u := recorder.LoadConfig(s).ClaimsRemoteURL; u != "" {
			t.Fatalf("%v saved %q", c.args, u)
		}
	}
	// back to the public witness, with its own kind of key: kept as the default
	rcRun(t, "", "url", ruPrivate)
	if code, _, errs := rcRun(t, rcKey+"\n", "key"); code != 0 {
		t.Fatal(errs)
	}
	if code, out, errs := rcRun(t, "", "url", "https://evidence.onedroid.ai/mcp"); code != 0 || recorder.LoadConfig(s).ClaimsRemoteURL != "" {
		t.Errorf("the default: %d %s %s %q", code, out, errs, recorder.LoadConfig(s).ClaimsRemoteURL)
	}
	// no key yet: the address can come first
	rcRun(t, "", "key", "--remove")
	if code, _, errs := rcRun(t, "", "url", ruPrivate); code != 0 {
		t.Errorf("no key: %d %s", code, errs)
	}
}
