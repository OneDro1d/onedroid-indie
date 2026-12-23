// SPDX-License-Identifier: Apache-2.0

package cli

// `onedroid claims footer [--session ID] [--turn N]` (B12): the claims of a turn end with Indie's mark, the claim
// witness's answer and the record id of each, as Markdown, to put into a pull request, release notes or a document, with
// the command that verifies a record offline. It reads the turn ends the session's audit file kept (audits/<session>.jsonl:
// one line per turn end that had claims); --turn N is the Nth of them, the last by default. It adds no path of this
// machine and no key: the text goes into a public place. But a claim's text and its quote are printed as the agent wrote
// them, with keys and credentials taken out, and they can hold a path, a host name or an address.

import (
	"bufio"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"

	"github.com/OneDro1d/onedroid-indie/internal/recorder"
)

func claimsWitnessOnOrFooter(s recorder.Store, args []string, stdout, stderr io.Writer) int {
	if args[0] == "footer" {
		return claimsFooter(s, args[1:], stdout, stderr)
	}
	return claimsWitnessOn(s, args[1:], stdout, stderr)
}

func claimsFooter(s recorder.Store, args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("claims footer", flag.ContinueOnError)
	fs.SetOutput(stderr)
	session := fs.String("session", "", "the session (default: this one, else the latest)")
	turn := fs.Int("turn", 0, "the Nth turn end that had claims (default: the last)")
	if err := fs.Parse(args); err != nil || fs.NArg() != 0 || *turn < 0 {
		fmt.Fprintln(stderr, "usage: onedroid claims footer [--session ID] [--turn N]")
		return 2
	}
	id := *session
	if id == "" {
		id = os.Getenv(sessionEnv)
	}
	if id != "" {
		ss, err := recorder.Find(s, id)
		if err != nil {
			fmt.Fprintln(stderr, "onedroid claims footer:", err)
			return 1
		}
		id = ss.ID
	} else {
		list, err := recorder.Sessions(s)
		if err != nil || len(list) == 0 {
			fmt.Fprintln(stderr, "onedroid claims footer: no recorded sessions")
			return 1
		}
		sort.Slice(list, func(i, j int) bool { return list[i].Last.After(list[j].Last) })
		id = list[0].ID
	}
	audits := readAudits(s, id)
	if len(audits) == 0 {
		fmt.Fprintf(stderr, "onedroid claims footer: session %s has no turn end with claims checked yet\n", id)
		return 1
	}
	n := *turn
	if n == 0 {
		n = len(audits)
	}
	if n > len(audits) {
		fmt.Fprintf(stderr, "onedroid claims footer: session %s has %d turn end(s) with claims; there is no turn %d\n", id, len(audits), n)
		return 1
	}
	// with the keys registered now taken out (footerkeys.go)
	return printFooter(s, audits[n-1], stdout, stderr)
}

// readAudits are the turn ends audits/<session>.jsonl kept, oldest first.
func readAudits(s recorder.Store, session string) []turnAudit {
	f, err := os.Open(auditFile(s, session, ".jsonl"))
	if err != nil {
		return nil
	}
	defer f.Close()
	var out []turnAudit
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 64<<20)
	for sc.Scan() {
		var a turnAudit
		if json.Unmarshal(sc.Bytes(), &a) == nil && len(a.Lines) > 0 {
			out = append(out, a)
		}
	}
	return out
}

// codeSpan is a kept quote as Markdown code, so nothing in it is a link or a mention; "" for none.
func codeSpan(q string) string {
	if q == "" {
		return ""
	}
	fence, pad := "`", ""
	for strings.Contains(q, fence) { // a fence longer than any run of backticks in the quote
		fence, pad = fence+"`", " "
	}
	return fence + pad + q + pad + fence
}

// footerText is the Markdown for one turn end: each block row with its mark, the witness's answer and its record id.
func footerText(a turnAudit) string {
	var b strings.Builder
	b.WriteString("## Claims and witness record\n\n")
	b.WriteString("Each mark is [OneDroid Indie](https://onedroid.ai/checks)'s own check of the claim against the session record; the witness line is the OneDroid claim witness's answer. A line about a cited output or test log says what that holds, not that the claim is true.\n\n")
	for _, l := range a.Lines {
		if l.Source != "block" || l.ID == "" {
			continue
		}
		fmt.Fprintf(&b, "- %s **%s** %s\n", l.Mark, l.ID, strings.Join(strings.Fields(l.Text), " "))
		switch {
		case l.Remote == nil:
			b.WriteString("  - witness: not checked\n")
		default:
			fmt.Fprintf(&b, "  - %s\n", strings.Join(strings.Fields(l.Remote.textWith(codeSpan)), " "))
			if l.Remote.RecordID != "" {
				fmt.Fprintf(&b, "  - record: `%s`\n", l.Remote.RecordID)
			}
		}
	}
	b.WriteString("\nVerify a record offline: [`witness-verify`](https://onedroid.ai/evidence/verify) `--envelope <record id>.json --trust <key list>` (the witness's open verifier, run on the signed record file the person who ran the turn keeps; the key list is in the verifier's `trust/` folder).\n")
	return b.String()
}
