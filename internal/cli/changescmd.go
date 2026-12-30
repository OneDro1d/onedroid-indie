// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"text/tabwriter"

	"github.com/OneDro1d/onedroid-indie/internal/recorder"
)

// changesShown is how many changes `onedroid changes` lists without --all.
const changesShown = 50

// changesCmd: onedroid changes [--all] [--json]. It lists the home's log of changes (recorder/changes.go) and checks its
// signatures. Exit 0 when every line is signed in one chain, 1 when not, 2 on usage.
func changesCmd(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("changes", flag.ContinueOnError)
	fs.SetOutput(stderr)
	all := fs.Bool("all", false, "every line, the credentials seen too (the default: the last 50 changes)")
	asJSON := fs.Bool("json", false, "print every line and the check as JSON")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() != 0 {
		fmt.Fprintln(stderr, "usage: onedroid changes [--all] [--json]")
		return 2
	}
	s := store()
	cs, err := recorder.Changes(s)
	if err != nil {
		fmt.Fprintln(stderr, "onedroid changes:", err)
		return 1
	}
	purges, bad, perr := recorder.Purges(s)
	if !*asJSON {
		sayPurges(s, stdout)
	}
	lost := recorder.LostChanges(s)
	if len(cs) == 0 && lost == "" && !*asJSON && (bad > 0 || perr != nil) {
		return 1
	}
	if len(cs) == 0 && lost == "" && !*asJSON {
		fmt.Fprintln(stdout, "No change is logged in this home yet. Changes made with an onedroid older than this log are not in it.")
		return 0
	}
	ok, problems := true, []string{}
	if len(cs) > 0 {
		v, err := recorder.VerifyChanges(s)
		if err != nil {
			problems = append(problems, err.Error())
		}
		problems = append(problems, v.Problems...)
		ok = err == nil && v.OK()
	}
	if bad > 0 || perr != nil {
		ok, problems = false, append(problems, recorder.PurgesName+" is not as onedroid wrote it")
	}
	if lost != "" {
		ok, problems = false, append(problems, lost)
	}
	code := map[bool]int{true: 0, false: 1}[ok]
	if *asJSON {
		if cs == nil {
			cs = []recorder.Change{}
		}
		if purges == nil {
			purges = []recorder.Purge{}
		}
		b, _ := json.MarshalIndent(map[string]any{"ok": ok, "problems": problems, "purges": purges, "changes": cs}, "", "  ")
		fmt.Fprintln(stdout, string(b))
		return code
	}
	seen, listed := 0, []recorder.Change{}
	for _, c := range cs {
		if c.Kind == recorder.ChangeAlert {
			seen++
			if !*all {
				continue
			}
		}
		listed = append(listed, c)
	}
	if earlier := len(listed) - changesShown; earlier > 0 && !*all {
		listed = listed[earlier:]
		fmt.Fprintf(stdout, "The last %d changes; %d earlier (onedroid changes --all).\n", changesShown, earlier)
	}
	tw := tabwriter.NewWriter(stdout, 0, 0, 2, ' ', 0)
	if len(listed) > 0 {
		fmt.Fprintln(tw, "SEQ\tTIME\tFROM\tCHANGE")
	}
	for _, c := range listed {
		from := c.From
		switch {
		case c.From != "command":
		case c.ClaudeCode:
			from += " in Claude Code"
		case !c.Terminal:
			from += ", no terminal"
		}
		fmt.Fprintf(tw, "%d\t%s\t%s\t%s\n", c.Sequence, c.At.Local().Format("2006-01-02 15:04:05"), from, c.What)
	}
	tw.Flush()
	if seen > 0 && !*all {
		fmt.Fprintf(stdout, "Credentials seen: %d (onedroid alerts, or onedroid changes --all).\n", seen)
	}
	for _, p := range problems {
		fmt.Fprintln(stdout, "PROBLEM: "+p)
	}
	if ok {
		fmt.Fprintln(stdout, "Signed: every line, in one chain, by this home's key. The key is a file in this home, so this does not show who made a change; an end that was cut off with its signatures and its counter is not seen.")
	}
	return code
}

// sayMissingAlerts names the credentials that the log of changes holds and alerts.jsonl does not.
func sayMissingAlerts(s recorder.Store, stdout io.Writer) {
	gone, err := recorder.MissingAlerts(s)
	if err != nil || len(gone) == 0 {
		return
	}
	fmt.Fprintf(stdout, "Gone from alerts.jsonl, and still in the signed log of changes: %d.\n", len(gone))
	for i, c := range gone {
		if i == 20 {
			fmt.Fprintf(stdout, "  and %d more: onedroid changes --all\n", len(gone)-i)
			break
		}
		fmt.Fprintf(stdout, "  %s  %s  session %s  %s\n", short(c.AlertID), c.At.Local().Format("01-02 15:04"), short(c.SessionID), c.What)
	}
}
