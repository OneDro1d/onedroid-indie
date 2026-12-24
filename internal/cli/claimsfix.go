// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"fmt"
	"io"

	"github.com/OneDro1d/onedroid-indie/internal/recorder"
)

// claimsFix: `onedroid claims fix [on|off]`, whether the turn audit sends a turn with a red or orange claim back to the
// agent to fix it (on, the default), or only reports it at the end of the turn (off).
func claimsFix(s recorder.Store, args []string, stdout, stderr io.Writer) int {
	if len(args) > 1 || (len(args) == 1 && args[0] != "on" && args[0] != "off") {
		fmt.Fprintln(stderr, "usage: onedroid claims fix [on|off]")
		return 2
	}
	if len(args) == 1 {
		c := recorder.LoadConfig(s)
		c.ClaimsFixOff = args[0] == "off"
		if err := recorder.SaveConfig(s, c); err != nil {
			fmt.Fprintln(stderr, "onedroid claims fix:", err)
			return 1
		}
	}
	if recorder.LoadConfig(s).ClaimsFixOff {
		fmt.Fprintln(stdout, "Claims fix: off. Each turn's claims are still checked and shown at its end (🟢 proven, 🔴 disproven, 🟠 unproven, ⚪ not checkable); none is sent back. Turn it on: onedroid claims fix on")
		return 0
	}
	fmt.Fprintf(stdout, "Claims fix: on. A turn that ends with a disproven (🔴) or unproven (🟠) claim is sent back to the agent to fix it, at most %d times per prompt; a 🟠 sentence of the reply beside clean submitted claims, one of them proven, is only shown, unless it says that tests pass after a failed run or that a command went well which never ran. Turn it off: onedroid claims fix off\n", maxFixRounds)
	return 0
}
