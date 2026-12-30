// SPDX-License-Identifier: Apache-2.0

package cli

// initsaid.go: what `init --claude` says without --details: what a person must know before the first session, in at most
// 120 words on a first run in a home that sends nothing. What went another way than usual (a skill left alone, a kept setting, a warning, an error) is always said.

import (
	"fmt"
	"io"
	"strings"

	"github.com/OneDro1d/onedroid-indie/internal/plane"
	"github.com/OneDro1d/onedroid-indie/internal/recorder"
)

// shortWhere says where the sessions go. A home that was connected to a plane, or whose claims go to the witness, sends
// some of it from the next session on, so it is not told that all stays here; nor is one whose connection cannot be read.
func shortWhere(s recorder.Store) string {
	_, connected, err := plane.Load(s.Dir)
	_, witness := witnessKeyAndConsent(s, recorder.LoadConfig(s))
	if connected || err != nil || witness {
		return fmt.Sprintf("Each new Claude Code session is recorded into %s, and sent where you set that up (onedroid connect, onedroid claims remote).", s.Dir)
	}
	return fmt.Sprintf("Each new Claude Code session is recorded, on this machine only (%s).", s.Dir)
}

// shortKept says how much of the text the record keeps, in the mode of this home. "At least", since the verdict on a turn
// and the agent's claims keep more of it.
func shortKept(mode string) string {
	switch mode {
	case recorder.ModeFull:
		return "Kept: the whole text of each prompt, command and reply, known secrets blanked (onedroid text)."
	case recorder.ModeHash:
		return "Kept: a fingerprint of each prompt, command and reply; the agent's claims and their checks still hold text (onedroid text)."
	}
	return "Kept: at least the first 200 characters of each prompt, command and reply, known secrets blanked."
}

// shortAsk is the claims ask in one line.
func shortAsk(s recorder.Store, on bool, stdout io.Writer) {
	if on {
		fmt.Fprintln(stdout, "Claims ask: on. After a change, the agent says what it did, and each point is checked. Turn off: onedroid claims ask off")
		return
	}
	fmt.Fprintln(stdout, "Claims ask: off. Turn it on: onedroid claims ask on (for one session: onedroid claims ask on --session)")
	askOffWitnessLine(s, "", stdout)
}

// shortInit prints what the install did. before: a hook of the kit was there already, so
// some may have been moved here from another program. said is what the claims setup said; backup is the copy of the settings file that
// this run made, or empty.
func shortInit(s recorder.Store, settings, bin, backup string, before bool, added []string, said string, stdout io.Writer) {
	const more = "More: onedroid init --claude --details"
	if len(added) == 0 {
		fmt.Fprintf(stdout, "Claude Code already records into %s (hooks in %s).\n%s%s\n", s.Dir, settings, said, more)
		return
	}
	if before {
		fmt.Fprintf(stdout, "Added or moved to this binary: %d recording hook(s) in %s: %s\n", len(added), settings, strings.Join(added, ", "))
	} else {
		fmt.Fprintf(stdout, "Recording is on: %d hooks added to %s.\n", len(added), settings)
	}
	fmt.Fprintf(stdout, "%s See it: onedroid ui\n", shortWhere(s))
	fmt.Fprintln(stdout, shortKept(recorder.LoadConfig(s).TextMode()))
	fmt.Fprintf(stdout, "At each session start in a git repository, its files are copied for onedroid restore: into .git, private ones into %s, ignored ones nowhere.\n", s.Dir)
	fmt.Fprint(stdout, said)
	if backup != "" {
		fmt.Fprintf(stdout, "Your settings file, secrets included, was copied for uninstall: %s\n", backup)
	}
	fmt.Fprintf(stdout, "Before deleting or moving %s, run onedroid uninstall --claude, or Claude Code refuses every prompt and tool call.\n", bin)
	fmt.Fprintln(stdout, more)
}
