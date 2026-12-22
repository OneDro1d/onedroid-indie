// SPDX-License-Identifier: Apache-2.0

package cli

// witnessturn.go — B12 at a turn end. A turn that made a release, a pull request, a deploy or a document (the PreToolUse
// notes, recorder.WitnessTurnNotes) has its claims checked by the claim witness when a key is stored and your consent is
// recorded, in mode show, fix or releases (releases checks only such turns and sends nothing back to the agent), and the
// turn end says what came of it, in one line, never in silence.

import (
	"fmt"
	"strings"

	"github.com/OneDro1d/onedroid-indie/internal/claimcheck"
	"github.com/OneDro1d/onedroid-indie/internal/recorder"
)

// remoteModeReleases checks only the turns that made a release, a pull request, a deploy or a document.
const remoteModeReleases = "releases"

const witnessNoClaims = "not witnessed: no claims"

// releasesConsentText is what you agree to with `onedroid claims remote releases`: the kinds, what is sent, what it costs.
func releasesConsentText(url string) string {
	return fmt.Sprintf(`When a turn ends that made a release (gh release create, a pushed tag, npm publish), a pull request (gh pr create
or merge), a deploy (kubectl apply, helm, docker push) or a document (a Markdown, reStructuredText, AsciiDoc or Word file,
or a page written through an MCP tool), Indie sends each claim of that turn's claims block, with the files and command
outputs it cites, to the OneDroid claim witness at %s.
No other turn is sent, and nothing is sent back to the agent.
A claim about a test run, with a test log the witness can read, is checked by the witness itself,
with no AI model: 1 credit.
Any other claim is sent with its evidence, through OpenRouter, to one or more AI models the witness has selected:
commercial, publicly available or open-weight models, run by their makers or by hosting providers.
It costs 1 credit plus the listed price of each model run. Each record is also sealed in a batch anchored on Base mainnet: at least 1 credit more.
The models in use and their prices are at https://evidence.onedroid.ai/api/witness/price.
The records are private and the witness keeps no copy of the evidence.
Turn it off at any time: onedroid claims remote off
`, url)
}

// consentFor is the consent text of a mode; in releases mode with some kinds chosen (B14 `--only`), it names only those.
func consentFor(mode, url string, kinds []string) string {
	switch {
	case mode == remoteModeReleases && len(kinds) > 0 && len(kinds) < len(onlyKindNames):
		return onlyConsentText(url, kinds)
	case mode == remoteModeReleases:
		return releasesConsentText(url)
	}
	return consentText(url)
}

// kindExamples say what each kind is, as the consent text names it.
var kindExamples = map[string]string{
	"release":      "a release (gh release create, a pushed tag, npm publish)",
	"pull request": "a pull request (gh pr create or merge)",
	"deploy":       "a deploy (kubectl apply, helm, docker push)",
	"document":     "a document (a Markdown, reStructuredText, AsciiDoc or Word file, or a page written through an MCP tool)",
}

// onlyConsentText is releasesConsentText for some of the kinds only.
func onlyConsentText(url string, kinds []string) string {
	var named []string
	for _, k := range kinds {
		named = append(named, kindExamples[k])
	}
	lead := named[0]
	if len(named) > 1 {
		lead = strings.Join(named[:len(named)-1], ", ") + " or " + named[len(named)-1]
	}
	full := releasesConsentText(url)
	rest := full[strings.Index(full, "Indie sends"):]
	return "When a turn ends that made " + lead + ",\n" + rest
}

// witnessKeyAndConsent says whether a turn that made one of the kinds may be sent: a key is stored, your consent is
// recorded, and the mode is show, fix or releases.
func witnessKeyAndConsent(s recorder.Store, c recorder.Config) (remoteSettings, bool) {
	switch c.ClaimsRemote {
	case remoteModeShow, remoteModeFix, remoteModeReleases:
	default:
		return remoteSettings{}, false
	}
	if strings.TrimSpace(c.ClaimsRemoteConsent) == "" {
		return remoteSettings{}, false
	}
	key, _ := remoteKey(s)
	if key == "" || publicWitnessRefusal(key, remoteURL(c)) != "" {
		return remoteSettings{}, false
	}
	return remoteSettings{mode: remoteMode(c), url: remoteURL(c), key: key, rounds: remoteRounds(c)}, true
}

// witnessActive says whether the witness checks this stop: as remoteActive says for show and fix, and for a turn with a
// note of a release, a pull request, a deploy or a document, whenever a key is stored and your consent is recorded. A turn
// that is checked only because it has a note is checked as in show (nothing is sent back).
func witnessActive(s recorder.Store, c recorder.Config, session string) (remoteSettings, bool) {
	if rs, ok := remoteActive(s, c); ok {
		return rs, true
	}
	if len(onlyNotes(c, recorder.WitnessTurnNotes(s, session, nil))) == 0 { // B14: only the kinds the setting checks
		return remoteSettings{}, false
	}
	rs, ok := witnessKeyAndConsent(s, c)
	if !ok {
		return remoteSettings{}, false
	}
	if rs.mode != remoteModeFix {
		rs.mode = remoteModeShow
	}
	return rs, true
}

// witnessedLine is `witnessed (<kind>: <prefix>): N supported, N not supported, N cannot witness; N credits` when the
// witness answered a row of the block (witnessTurnLines, remotesession.go, calls it only then). Credits are the sum
// reported for this turn's checks (a cached answer is 0).
func witnessedLine(kind, prefix string, a turnAudit) string {
	counts := map[string]int{}
	credits, answered := 0, 0
	why := ""
	for _, l := range a.Lines {
		r := l.Remote
		if l.Source != "block" || l.ID == "" || r == nil {
			continue
		}
		credits += r.Credits
		if r.answered() {
			counts[r.Outcome]++
			answered++
		} else if why == "" {
			why = r.Note
		}
	}
	if answered == 0 {
		return "not witnessed: " + witnessWhy(why)
	}
	cr := fmt.Sprintf("%d credits", credits)
	if credits == 1 {
		cr = "1 credit"
	}
	return fmt.Sprintf("witnessed (%s: %s): %d supported, %d not supported, %d cannot witness; %s", kind, prefix,
		counts[claimcheck.Supported], counts[claimcheck.NotSupported], counts[claimcheck.CannotWitness], cr)
}

// witnessWhy is the witness's error as the line says it: the row's note without its "not checked" or "not sent" lead.
func witnessWhy(note string) string {
	switch {
	case note == "":
		return "nothing was sent"
	case strings.HasPrefix(note, notCheckedPrefix+" in time"):
		return "out of time"
	case strings.HasPrefix(note, notCheckedPrefix+": "):
		return strings.TrimPrefix(note, notCheckedPrefix+": ")
	case strings.HasPrefix(note, notSentPrefix):
		return strings.TrimPrefix(note, notSentPrefix)
	}
	return note
}

// withWitnessLine puts the witness line under the audit's claims; with no claims in the audit it stands alone.
func withWitnessLine(msg, line string) string {
	switch {
	case line == "":
		return msg
	case msg == "":
		return "OneDroid Indie · " + line
	}
	return msg + "\n" + line
}

// witnessedTurnsText is which turns' claims leave the machine in a mode, as `onedroid egress` says it.
func witnessedTurnsText(mode string) string {
	if mode == remoteModeReleases {
		return "a turn that made a release, a pull request, a deploy or a document"
	}
	return "a turn that has a claims block"
}
