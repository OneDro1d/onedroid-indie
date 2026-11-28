// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"strings"
	"testing"
)

// The help names every claims command a user or an agent is told to run elsewhere: README tells users to run
// `onedroid claims remote agent-key init`, and the onedroid-claims skill and every send-back tell the agent to cite
// `onedroid claims hash '<command>'` (docs audit, 28 Nov 2026: neither was in the help).
func TestHelpNamesAgentKeyAndClaimsHash(t *testing.T) {
	_, _, errs := call()
	for _, want := range []string{
		"onedroid claims remote agent-key [init [--force]]",
		"onedroid claims hash '<command>'",
	} {
		if !strings.Contains(errs, want) {
			t.Errorf("onedroid help lacks %q", want)
		}
	}
}
