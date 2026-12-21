// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"strings"
	"testing"

	"github.com/OneDro1d/onedroid-indie/internal/recorder"
)

// B12: in mode releases, `onedroid egress` names only the turns whose claims leave the machine (a release, a pull
// request, a deploy or a document), not every turn with a claims block. In show and fix the sentence is as before.
func TestEgressNamesTheReleasesModeTurns(t *testing.T) {
	for _, c := range []struct{ mode, want, not string }{
		{remoteModeReleases, "at the end of a turn that made a release, a pull request, a deploy or a document", "at the end of a turn that has a claims block"},
		{remoteModeShow, "at the end of a turn that has a claims block", "made a release"},
	} {
		home := t.TempDir()
		t.Setenv("VALOR_HOME", home)
		cfg := recorder.LoadConfig(recorder.Store{Dir: home})
		cfg.ClaimsRemote, cfg.ClaimsRemoteConsent = c.mode, "2026-12-21T00:00:00Z"
		if err := recorder.SaveConfig(recorder.Store{Dir: home}, cfg); err != nil {
			t.Fatal(err)
		}
		code, out, _ := call("egress")
		if code != 0 || !strings.Contains(out, c.want) || strings.Contains(out, c.not) {
			t.Fatalf("mode %s: %d\n%s", c.mode, code, out)
		}
	}
}
