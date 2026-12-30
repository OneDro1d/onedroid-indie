// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/OneDro1d/onedroid-indie/internal/claimcheck"
	"github.com/OneDro1d/onedroid-indie/internal/recorder"
)

// meanwhile answers a question with yes, after another command ran while it was open.
type meanwhile struct {
	run  func()
	done bool
}

func (m *meanwhile) Read(p []byte) (int, error) {
	if !m.done {
		m.done = true
		m.run()
	}
	return copy(p, "y\n"), nil
}

// A yes holds for the address of the claim witness that the question named. When another command changes the address while
// the question is open, nothing is turned on.
func TestAYesHoldsForTheAddressAskedAbout(t *testing.T) {
	const dev, id = "https://evidence-dev.onedroid.ai/mcp", "11111111-2222-4333-8444-555555555555"
	atTerminal(t, true)
	was := auditTTY
	defer func() { auditTTY = was }()
	auditTTY = witnessTTY
	start := func(t *testing.T) recorder.Store {
		t.Setenv("ONEDROID_WITNESS_KEY", "")
		t.Setenv("CLAUDE_CODE_SESSION_ID", "")
		t.Setenv("VALOR_HOME", filepath.Join(t.TempDir(), "valor"))
		if code, _, errs := rcRun(t, rcKey+"\n", "key"); code != 0 {
			t.Fatal(errs)
		}
		return recorder.Store{Dir: recorder.Home()}
	}
	ask := func(t *testing.T, other []string, args ...string) (int, string) {
		t.Helper()
		var out, errb strings.Builder
		in := &meanwhile{run: func() {
			if other == nil {
				return
			}
			if code, _, errs := rcRun(t, "", other...); code != 0 {
				t.Fatalf("%v: %s", other, errs)
			}
		}}
		return run(append([]string{"claims", "remote"}, args...), in, &out, &errb), errb.String()
	}
	for _, args := range [][]string{{"show"}, {"fix"}, {"releases"}, {"show", "--session", id}} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			s := start(t)
			code, errs := ask(t, []string{"url", dev, "--yes"}, args...)
			own, _ := recorder.SessionRemoteState(s, id)
			if c := recorder.LoadConfig(s); code != 1 || !strings.Contains(errs, "was changed to "+dev+" after you were asked about "+claimcheck.DefaultURL) ||
				c.ClaimsRemote != "" || c.ClaimsRemoteConsent != "" || own != nil || c.ClaimsRemoteURL != dev {
				t.Errorf("%d %s: %+v, session %+v", code, errs, c, own)
			}
			// asked again, about the new address; a change of another session's setting meanwhile does not matter
			if code, errs := ask(t, []string{"off", "--session", "66666666-2222-4333-8444-555555555555"}, args...); code != 0 {
				t.Errorf("asked again: %d %s", code, errs)
			}
		})
	}
	t.Run("the address itself", func(t *testing.T) {
		s := start(t)
		if code, errs := ask(t, nil, "show"); code != 0 {
			t.Fatal(errs)
		}
		code, errs := ask(t, []string{"fix", "--yes"}, "url", dev)
		if c := recorder.LoadConfig(s); code != 1 || !strings.Contains(errs, "changed by another command meanwhile") || c.ClaimsRemoteURL != "" || c.ClaimsRemote != "fix" {
			t.Errorf("%d %s: %+v", code, errs, c)
		}
	})
	t.Run("the audit", func(t *testing.T) {
		s := start(t)
		var out, errb strings.Builder
		in := &meanwhile{run: func() { rcRun(t, "", "url", dev, "--yes") }}
		if _, code := auditConsent(s, recorder.LoadConfig(s), false, false, auditCost{}, in, &out, &errb); code != 1 || recorder.LoadConfig(s).AuditConsent != "" {
			t.Errorf("%d %s", code, errb.String())
		}
	})
}
