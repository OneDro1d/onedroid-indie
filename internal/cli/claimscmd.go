// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"

	"github.com/OneDro1d/onedroid-indie/internal/recorder"
	"github.com/OneDro1d/onedroid-indie/record"
)

// claimsCmd shows the claims blocks the agent wrote at its turn ends (the auditor's part of the
// OneDroid claims process), as the kit stored them, and turns the ask on or off:
//
//	onedroid claims [session] [--json]
//	onedroid claims ask [on|off] [--session [ID]]
//
// Each stored block is checked against the sha256 recorded with it: a block changed after it was
// recorded is shown as changed (VR-I10), never silently.
func claimsCmd(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	s := recorder.Store{Dir: recorder.Home()}
	if len(args) > 0 && args[0] == "ask" {
		return claimsAsk(s, args[1:], stdout, stderr)
	}
	if len(args) > 0 && (args[0] == "tools" || args[0] == "witness-on" || args[0] == "footer") {
		return claimsToolsOrWitnessOn(s, args, stdout, stderr) // witness-on: claimswitnesson.go (B12)
	}
	if len(args) > 0 && args[0] == "fix" {
		return claimsFix(s, args[1:], stdout, stderr)
	}
	if len(args) > 0 && (args[0] == "remote" || args[0] == "github") {
		return claimsRemoteOrGitHub(s, args, stdin, stdout, stderr)
	}
	if len(args) > 0 && args[0] == "submit" {
		return claimsSubmit(args[1:], stdin, stdout, stderr)
	}
	if len(args) > 0 && args[0] == "hash" {
		return claimsHash(args[1:], stdin, stdout, stderr)
	}
	if len(args) > 0 && args[0] == "snapshot" {
		return claimsSnapshot(args[1:], stdout, stderr)
	}
	if len(args) > 0 && args[0] == "bundle" {
		return claimsBundle(args[1:], stdout, stderr)
	}
	fs := flag.NewFlagSet("claims", flag.ContinueOnError)
	fs.SetOutput(stderr)
	asJSON := fs.Bool("json", false, "print the lines as JSON")
	var rest []string
	for len(args) > 0 {
		if err := fs.Parse(args); err != nil {
			return 2
		}
		args = fs.Args()
		if len(args) > 0 {
			rest = append(rest, args[0])
			args = args[1:]
		}
	}
	if len(rest) > 1 {
		fmt.Fprintln(stderr, "usage: onedroid claims [session id, or the start of it] [--json] | onedroid claims ask [on|off] | onedroid claims tools")
		return 2
	}
	var id string
	if len(rest) == 1 {
		ss, err := recorder.Find(s, rest[0])
		if err != nil {
			fmt.Fprintln(stderr, "onedroid claims:", err)
			return 1
		}
		id = ss.ID
	} else {
		list, err := recorder.Sessions(s)
		if err != nil || len(list) == 0 {
			fmt.Fprintln(stderr, "onedroid claims: no recorded sessions")
			return 1
		}
		sort.Slice(list, func(i, j int) bool { return list[i].Last.After(list[j].Last) })
		id = list[0].ID
	}
	ls, err := recorder.Claims(s, id)
	if err != nil {
		fmt.Fprintln(stderr, "onedroid claims:", err)
		return 1
	}
	type shown struct {
		recorder.ClaimsLine
		Changed   bool          `json:"changed_since_recorded"`
		Witnesses []witnessInfo `json:"witnesses,omitempty"`
	}
	out := make([]shown, 0, len(ls))
	changed := 0
	for _, l := range ls {
		c := false
		if l.Block != nil {
			sum := sha256.Sum256([]byte(*l.Block))
			c = hex.EncodeToString(sum[:]) != l.SHA256
		}
		if c {
			changed++
		}
		var ws []witnessInfo
		if l.Found {
			ws = witnesses(recorder.WitnessDir(s, id, l.Sequence), l.SHA256)
		}
		out = append(out, shown{l, c, ws})
	}
	missing := missingStops(s, id, ls)
	if *asJSON {
		// the JSON stays the list of turn ends it always was; a missing line is said on stderr and in the exit code
		b, _ := json.MarshalIndent(out, "", "  ")
		fmt.Fprintln(stdout, string(b))
		for _, n := range missing {
			fmt.Fprintf(stderr, "MISSING: Stop #%d is in the session record but has no claims line\n", n)
		}
		if changed > 0 || len(missing) > 0 {
			return 1
		}
		return 0
	}
	fmt.Fprintf(stdout, "Session %s: %d turn end(s) recorded.\n", id, len(out))
	for _, l := range out {
		fmt.Fprintf(stdout, "\n#%d  %s  ", l.Sequence, l.TS.Format("2006-01-02 15:04:05Z"))
		switch {
		case !l.Found && l.Asked:
			fmt.Fprintln(stdout, "no claims block (asked for one)")
		case !l.Found && l.AfterAsk:
			fmt.Fprintln(stdout, "no claims block, after the ask")
		case !l.Found:
			fmt.Fprintln(stdout, "no claims block")
		default:
			fmt.Fprintf(stdout, "claims block, %d row(s), %d valid, sha256 %s\n", l.Rows, l.Valid, l.SHA256)
		}
		if l.Changed {
			fmt.Fprintln(stdout, "  CHANGED: the stored block no longer matches the sha256 recorded with it")
		}
		if l.Withheld != "" {
			fmt.Fprintln(stdout, "  "+l.Withheld)
		}
		for _, p := range l.Problems {
			fmt.Fprintln(stdout, "  problem: "+p)
		}
		for _, f := range l.Filled {
			fmt.Fprintf(stdout, "  filled in by Indie: the output_sha256 of line %d, evidence %d, from record #%d\n", f.Line, f.Evidence, f.Record)
		}
		if l.Block != nil {
			fmt.Fprintln(stdout, *l.Block)
		}
		for _, w := range l.Witnesses {
			fmt.Fprintf(stdout, "  witness %s: %d evidenced, %d contradicted, %d no evidence; %s %s\n", w.Name, w.Verdicts["EVIDENCED"],
				w.Verdicts["CONTRADICTED"], w.Verdicts["NO EVIDENCE PUBLISHED"], w.Status, w.Signer)
		}
	}
	for _, n := range missing {
		fmt.Fprintf(stdout, "\nMISSING: Stop #%d is in the session record but has no claims line (the line was removed, or never written)\n", n)
	}
	if changed > 0 || len(missing) > 0 {
		return 1
	}
	return 0
}

// missingStops cross-checks the claims lines against the session record: every turn end the record holds (a
// Stop, recorded as an assistant_message entry) from the first one that has a claims line on must have its own line.
// A removed line is named, never silent. A turn end before the first line counts too when the Stop entry's summary
// carries the claims tally (" | claims: …", written by claimsAtStop): the kit that recorded it wrote a line, so removing
// the FIRST lines is seen as well. A session recorded by a kit older than the claims process has
// neither, and nothing is counted.
func missingStops(s recorder.Store, session string, ls []recorder.ClaimsLine) []int64 {
	have := map[int64]bool{}
	first := int64(-1)
	for _, l := range ls {
		have[l.Sequence] = true
		if first < 0 || l.Sequence < first {
			first = l.Sequence
		}
	}
	es, err := recorder.SessionEntries(s, session)
	if err != nil {
		return []int64{}
	}
	out := []int64{}
	for _, e := range es {
		if e.Kind != record.KindAssistantMessage || have[e.Sequence] {
			continue
		}
		if (first >= 0 && e.Sequence >= first) || strings.Contains(e.Summary, claimsTally) {
			out = append(out, e.Sequence)
		}
	}
	return out
}

// claimsTally is how every Stop summary written by a claims-aware kit marks its claims tally (recorder claimsAtStop).
const claimsTally = " | claims: "

// sessionEnv is where Claude Code puts the session id in every Bash call of a session: the same id its hooks receive.
const sessionEnv = "CLAUDE_CODE_SESSION_ID"

const askUsage = "usage: onedroid claims ask [on|off] [--session [ID]]   (--session: this session only, the id from $" + sessionEnv + ")"

// claimsAsk shows or sets the ask: for every session (the machine-wide setting; init --claude turns it on), or with --session for
// one session (a mission skill can run `onedroid claims ask on --session` at its start).
func claimsAsk(s recorder.Store, args []string, stdout, stderr io.Writer) int {
	var value, session string
	perSession := false
	for i := 0; i < len(args); i++ {
		switch a := args[i]; {
		case (a == "on" || a == "off") && value == "":
			value = a
		case a == "--session" && !perSession:
			perSession = true
			if i+1 < len(args) && args[i+1] != "on" && args[i+1] != "off" {
				session = args[i+1]
				i++
			}
		default:
			fmt.Fprintln(stderr, askUsage)
			return 2
		}
	}
	if perSession && session == "" {
		session = os.Getenv(sessionEnv)
		if session == "" {
			fmt.Fprintln(stderr, "onedroid claims ask: no session id: run it inside a Claude Code session ($"+sessionEnv+") or give --session ID")
			return 2
		}
	}
	if perSession && !recorder.ValidSessionID(session) {
		fmt.Fprintf(stderr, "onedroid claims ask: %q is %v\n", session, recorder.ErrBadSessionID)
		return 2
	}
	if perSession && value == "" {
		fmt.Fprintln(stderr, askUsage)
		return 2
	}
	switch {
	case perSession:
		if err := recorder.SetSessionAsk(s, session, value == "on"); err != nil {
			fmt.Fprintln(stderr, "onedroid claims ask:", err)
			return 1
		}
		if value == "on" {
			fmt.Fprintf(stdout, "Claims ask: on for session %s. A turn of it that changed something (a file edit, a Bash command that can change a file, an MCP tool that writes: see onedroid claims tools) and ended without a claims block is sent back once to add one. Other sessions are not asked. Turn it off: onedroid claims ask off --session.\n", session)
		} else {
			fmt.Fprintf(stdout, "Claims ask: off for session %s.\n%s\n", session, askOffLineStays)
			askOffWitnessLine(s, session, stdout)
		}
		return 0
	case value != "":
		c := recorder.LoadConfig(s)
		c.ClaimsAsk, c.ClaimsAskSet = value == "on", true
		if err := recorder.SaveConfig(s, c); err != nil {
			fmt.Fprintln(stderr, "onedroid claims ask:", err)
			return 1
		}
	}
	if recorder.LoadConfig(s).ClaimsAsk {
		fmt.Fprintln(stdout, "Claims ask: on, for every session. A turn that changed something (a file edit, a Bash command that can change a file, an MCP tool that writes: see onedroid claims tools) and ended without a claims block is sent back once to add one.")
	} else {
		fmt.Fprintln(stdout, "Claims ask: off. A block the agent writes is still kept; none is asked for. One session: onedroid claims ask on --session. Every session: onedroid claims ask on.")
		if value == "off" {
			fmt.Fprintln(stdout, askOffLineStays)
		}
		askOffWitnessLine(s, "", stdout)
	}
	if id := os.Getenv(sessionEnv); id != "" {
		on, chosen, err := recorder.SessionAskState(s, id)
		switch {
		case err != nil:
			fmt.Fprintf(stdout, "Claims ask for this session (%s): cannot be read, so the setting above holds (%v).\n", id, err)
		case on:
			fmt.Fprintf(stdout, "Claims ask: on for this session (%s).\n", id)
		case chosen:
			fmt.Fprintf(stdout, "Claims ask: off for this session (%s).\n", id)
		}
	}
	return 0
}
