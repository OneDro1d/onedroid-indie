// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"bytes"
	"os"
	"strings"
	"testing"

	"github.com/OneDro1d/onedroid-indie/internal/recorder"
)

// D73 (trilix a): the GitHub check of push, PR and CI claims has its own consent, separate from the claim witness's: it
// goes to another place (GitHub, with the user's own sign-in, at every stop) and sends other data (owner/repo, branch,
// commit, PR number; never a claim's text). Off by default; on only with consent, recorded with its time; off stops it.

func ghHome(t *testing.T) recorder.Store {
	t.Helper()
	home := t.TempDir()
	t.Setenv("VALOR_HOME", home)
	return recorder.Store{Dir: home}
}

func runClaimsGitHub(t *testing.T, stdin *os.File, args ...string) (int, string, string) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	code := run(append([]string{"claims", "github"}, args...), stdin, &stdout, &stderr)
	return code, stdout.String(), stderr.String()
}

func TestClaimsGitHubIsOffByDefault(t *testing.T) {
	s := ghHome(t)
	code, out, errs := runClaimsGitHub(t, nil)
	if code != 0 || !strings.Contains(out, "Claims GitHub check: off") || !strings.Contains(out, "consent: never given") {
		t.Fatalf("status: code %d\n%s\n%s", code, out, errs)
	}
	if githubCheckOn(recorder.LoadConfig(s)) {
		t.Error("on with nothing set")
	}
}

func TestClaimsGitHubOnNeedsConsentAndNeverAsksANonTerminal(t *testing.T) {
	s := ghHome(t)
	f, err := os.Open(os.DevNull)
	if err != nil {
		t.Skipf("no null device: %v", err)
	}
	defer f.Close()
	code, out, errs := runClaimsGitHub(t, f, "on")
	if code == 0 || githubCheckOn(recorder.LoadConfig(s)) {
		t.Fatalf("turned on without consent: code %d\n%s\n%s", code, out, errs)
	}
	if strings.Contains(out, "[y/N]") || !strings.Contains(errs, "--yes") {
		t.Errorf("asked the null device, or the refusal does not name --yes:\n%s\n%s", out, errs)
	}
	// What the consent text must say: where it goes, with whose sign-in, what is sent, what is not, how to stop it.
	for _, want := range []string{"GitHub", "gh", "GH_TOKEN", "every turn end", "owner/repo", "branch", "commit", "no claim text", "onedroid claims github off"} {
		if !strings.Contains(out, want) {
			t.Errorf("the consent text does not say %q:\n%s", want, out)
		}
	}
}

func TestClaimsGitHubOnWithYesRecordsConsentAndOffClearsIt(t *testing.T) {
	s := ghHome(t)
	code, out, errs := runClaimsGitHub(t, nil, "on", "--yes")
	c := recorder.LoadConfig(s)
	if code != 0 || !githubCheckOn(c) || c.ClaimsGitHubConsent == "" {
		t.Fatalf("on --yes: code %d, config %+v\n%s\n%s", code, c, out, errs)
	}
	if _, out, _ := runClaimsGitHub(t, nil, "status"); !strings.Contains(out, "Claims GitHub check: on") || !strings.Contains(out, "consent: given "+c.ClaimsGitHubConsent) {
		t.Errorf("status after on:\n%s", out)
	}
	if code, out, errs := runClaimsGitHub(t, nil, "off"); code != 0 || !strings.Contains(out, "off") {
		t.Fatalf("off: code %d\n%s\n%s", code, out, errs)
	}
	c = recorder.LoadConfig(s)
	if githubCheckOn(c) || c.ClaimsGitHubConsent != "" {
		t.Errorf("off left it on: %+v", c)
	}
}

func TestClaimsGitHubOnWithoutConsentTimeIsOff(t *testing.T) {
	// A config edited by hand to "on" with no consent time asks nothing of GitHub.
	if githubCheckOn(recorder.Config{ClaimsGitHub: "on"}) {
		t.Error("on without a recorded consent")
	}
	if !githubCheckOn(recorder.Config{ClaimsGitHub: "on", ClaimsGitHubConsent: "2026-12-18T16:00:00Z"}) {
		t.Error("off with on and a consent time")
	}
}

// trilix (a): `onedroid egress` names GitHub at turn ends while the check is on, as it names the claim witness.
func TestEgressNamesTheGitHubCheckWhileOn(t *testing.T) {
	ghHome(t)
	var stdout, stderr bytes.Buffer
	if code := run([]string{"egress"}, nil, &stdout, &stderr); code != 0 || strings.Contains(stdout.String(), "onedroid claims github") {
		t.Fatalf("off: code %d, the GitHub check is named:\n%s\n%s", code, stdout.String(), stderr.String())
	}
	if code, out, errs := runClaimsGitHub(t, nil, "on", "--yes"); code != 0 {
		t.Fatalf("on --yes: %d\n%s\n%s", code, out, errs)
	}
	stdout.Reset()
	if code := run([]string{"egress"}, nil, &stdout, &stderr); code != 0 {
		t.Fatalf("egress: %d %s", code, stderr.String())
	}
	for _, want := range []string{"onedroid claims github on", "GitHub", "turn", "onedroid claims github off"} {
		if !strings.Contains(stdout.String(), want) {
			t.Errorf("on: egress does not say %q:\n%s", want, stdout.String())
		}
	}
	stdout.Reset()
	if code := run([]string{"egress", "--json"}, nil, &stdout, &stderr); code != 0 || !strings.Contains(stdout.String(), `"claims_github"`) {
		t.Errorf("on: egress --json does not name the GitHub check: code %d\n%s", code, stdout.String())
	}
}

func TestClaimsGitHubUsage(t *testing.T) {
	ghHome(t)
	if code, _, errs := runClaimsGitHub(t, nil, "sideways"); code != 2 || !strings.Contains(errs, "usage: onedroid claims github") {
		t.Errorf("an unknown word: code %d\n%s", code, errs)
	}
}
