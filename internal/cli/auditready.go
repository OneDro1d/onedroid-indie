// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"fmt"
	"io"
	"os/exec"

	"github.com/OneDro1d/onedroid-indie/internal/recorder"
)

// auditready.go — what an audit needs is looked for before Claude Code starts. The run's last two steps call `onedroid` by
// name and send the claims with the witness key: a run that lacks either did all of Claude's work, at its full cost, first.
//
// Not looked for: that Claude Code is signed in, that the key is valid, that its account has credits, and that the
// `onedroid` on the PATH is this version.

// witnessKeysPage is where a user makes a key of OneDroid's own witness.
const witnessKeysPage = "https://evidence.onedroid.ai/account/api-keys"

const auditKeyLaterHelp = "start without a claim witness key, to add it later: the run stops at the witness step, and onedroid audit witness RUN and onedroid audit report RUN finish it"

// auditReady is auditTools, then onedroid on the PATH, then the claim witness key, and gives claude's path. What is missing
// is one line and exit 2, before anything is asked, written or started. keyLater (--key-later) lets a missing key pass, not
// one the witness step would refuse.
func auditReady(s recorder.Store, keyLater bool, stderr io.Writer) (claude string, code int) {
	claude, code = auditTools(stderr)
	if code != 0 {
		return "", code
	}
	if _, err := exec.LookPath("onedroid"); err != nil {
		fmt.Fprintln(stderr, "onedroid audit: onedroid is needed and is not on PATH: the last two steps of a run call it by name, so nothing was started")
		return "", 2
	}
	key, _ := remoteKey(s)
	if key == "" {
		if keyLater {
			return claude, 0
		}
		fmt.Fprintf(stderr, "onedroid audit: no claim witness key, so nothing was started: the run needs it at its end, after all of Claude's work. Make one at %s and store it with onedroid claims remote key (or set %s). To start now and add it later: --key-later.\n", witnessKeysPage, keyEnv)
		return "", 2
	}
	if why := publicWitnessRefusal(key, remoteURL(recorder.LoadConfig(s))); why != "" {
		fmt.Fprintf(stderr, "onedroid audit: %s, so nothing was started. Set the instance's address: onedroid claims remote show --url https://...\n", why)
		return "", 2
	}
	return claude, 0
}
