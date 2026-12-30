// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"fmt"
	"io"

	"github.com/OneDro1d/onedroid-indie/internal/recorder"
)

// keptOnMachine is what `init --claude` says the record holds.
const keptOnMachine = "Kept on this machine: event, time, tool, a hash and size of each prompt, tool input and result, and a one-line summary with secrets redacted. " +
	"How much of the text the summary keeps is your choice (`onedroid text`): short, the default, keeps the first 200 characters of prompts, tool inputs, messages, errors and denial reasons; " +
	"full keeps all of that text, so whole prompts, which can hold anything you typed, sit on disk in this home (secrets are still redacted); " +
	"hash keeps only a fingerprint (sha256) of it. " +
	"Credential alerts, claims and verdicts keep some text too; each session start snapshots the repository's working tree, untracked files included and ignored ones not, into its .git; changed or new files that hold a credential, or that not everybody can read, go into this home instead. Changed or new files over 5 MiB (100 MiB in all) and nested repositories are not copied. `onedroid restore` brings a file back. A plain `git push` leaves the snapshots here; `git push --mirror` sends them along."

// textModeText says what each mode keeps.
func textModeText(mode string) string {
	switch mode {
	case recorder.ModeFull:
		return "Text mode: full. From the next event, the record keeps the whole text of prompts, the agent's last messages, tool call inputs, errors and denial reasons, secrets redacted, on one line each (white space folded; a text past " +
			"262144 characters is cut with \"…\", its size and sha256 stay in the record). Whole prompts, which can contain anything you typed, are now on disk in this home. Syncing to a connected plane still sends only the first 511 characters of each summary, but a claims folder made with --with-record holds the record as it is, so evidence push of it sends whole texts. " +
			"Events already recorded keep what they hold. Claude Code's own transcript, and the claims and verdict files in this home, hold text as before."
	case recorder.ModeHash:
		return "Text mode: hash. From the next event, the record keeps the sha256 of prompts, the agent's last messages, tool call inputs, errors and denial reasons, not their text, and credential alerts keep no excerpt. " +
			"Events already recorded keep what they hold. Claude Code's own transcript, and the claims and verdict files in this home, still hold the text; hosts and Claude Code's short labels (sub-agent type, start source, end reason) stay as they are."
	}
	return "Text mode: short (the default). Each event's summary keeps the first 200 characters of its text, redacted, then \"…\"."
}

// textCmd: onedroid text [short|full|hash]
func textCmd(args []string, stdout, stderr io.Writer) int {
	s := recorder.Store{Dir: recorder.Home()}
	if len(args) > 1 || (len(args) == 1 && args[0] != recorder.ModeShort && args[0] != recorder.ModeFull && args[0] != recorder.ModeHash) {
		fmt.Fprintln(stderr, "usage: onedroid text [short|full|hash]")
		return 2
	}
	if len(args) == 1 {
		if code := setTextMode(s, args[0], "onedroid text", stderr); code != 0 {
			return code
		}
	}
	fmt.Fprintln(stdout, textModeText(recorder.LoadConfig(s).TextMode()))
	if len(args) == 0 {
		fmt.Fprintln(stdout, "Change it with: onedroid text short | full | hash")
	}
	return 0
}

// hashTextCmd: onedroid hash-text [on|off], the first form of the setting: an alias for `text hash` and `text short`.
func hashTextCmd(args []string, stdout, stderr io.Writer) int {
	s := recorder.Store{Dir: recorder.Home()}
	if len(args) > 1 || (len(args) == 1 && args[0] != "on" && args[0] != "off") {
		fmt.Fprintln(stderr, "usage: onedroid hash-text [on|off]   (an alias: on is `onedroid text hash`, off is `onedroid text short`)")
		return 2
	}
	if len(args) == 1 {
		mode := recorder.ModeShort
		if args[0] == "on" {
			mode = recorder.ModeHash
		}
		if code := setTextMode(s, mode, "onedroid hash-text", stderr); code != 0 {
			return code
		}
		fmt.Fprintf(stdout, "onedroid hash-text %s is now an alias for `onedroid text %s`.\n", args[0], mode)
	}
	fmt.Fprintln(stdout, textModeText(recorder.LoadConfig(s).TextMode()))
	return 0
}

func setTextMode(s recorder.Store, mode, who string, stderr io.Writer) int {
	c := recorder.LoadConfig(s)
	if err := c.SetTextMode(mode); err != nil {
		fmt.Fprintln(stderr, who+":", err)
		return 2
	}
	if err := recorder.SaveConfig(s, c); err != nil {
		fmt.Fprintln(stderr, who+":", err)
		return 1
	}
	return 0
}
