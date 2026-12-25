// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"sort"
	"strings"
	"time"

	"github.com/OneDro1d/onedroid-indie/internal/recorder"
	"github.com/OneDro1d/onedroid-indie/internal/verdict"
	"github.com/OneDro1d/onedroid-indie/record"
)

// verdictCmd: what the agent did in one session, against what it said (step 4).
func verdictCmd(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("verdict", flag.ContinueOnError)
	fs.SetOutput(stderr)
	asJSON := fs.Bool("json", false, "print the verdict as JSON")
	seq := fs.Int64("seq", -1, "judge the reply that ended turn N (the #N that onedroid claims lists), not the last one")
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
		fmt.Fprintln(stderr, "usage: onedroid verdict [session id, or the start of it] [--seq N] [--json]")
		return 2
	}
	s := recorder.Store{Dir: recorder.Home()}
	recorder.FlagOpen(s, time.Now(), "")
	id, gaps := "", 0
	switch {
	case len(rest) == 1:
		if ss, err := recorder.Find(s, rest[0]); err == nil {
			id, gaps = ss.ID, ss.Gaps
		} else {
			id = rest[0] // a session the black box did not record: the transcript alone
		}
	default:
		list, err := recorder.Sessions(s)
		if err != nil || len(list) == 0 {
			fmt.Fprintln(stderr, "onedroid verdict: no recorded sessions; name one: onedroid verdict <session id>")
			return 1
		}
		sort.Slice(list, func(i, j int) bool { return list[i].Last.After(list[j].Last) })
		id, gaps = list[0].ID, list[0].Gaps
	}
	path, err := verdict.TranscriptPath(id)
	if err != nil {
		fmt.Fprintln(stderr, "onedroid verdict:", err)
		return 1
	}
	seqSet := false
	fs.Visit(func(f *flag.Flag) { seqSet = seqSet || f.Name == "seq" })
	if seqSet && *seq < 0 {
		fmt.Fprintln(stderr, "onedroid verdict: --seq takes a turn end's number (0 or more); onedroid claims lists them (#N)")
		return 2
	}
	var until time.Time
	if seqSet {
		// a turn end the black box recorded: its time is where this turn's transcript ends
		es, err := recorder.SessionEntries(s, id)
		if err != nil {
			fmt.Fprintf(stderr, "onedroid verdict: the record of session %s could not be read, so turn end #%d cannot be found: %v\n", id, *seq, err)
			return 1
		}
		for _, e := range es {
			if e.Sequence == *seq && e.Kind == record.KindAssistantMessage {
				until = e.TSAgent
			}
		}
		if until.IsZero() {
			fmt.Fprintf(stderr, "onedroid verdict: record #%d of session %s is not a turn end; onedroid claims %s lists them (#N)\n", *seq, id, id)
			return 1
		}
	}
	// The transcript carries what the agent saw and said, so a registered key of a shape no rule
	// knows can be in it: redact those and the generic credentials in one pass, before any cut and
	// before anything is printed.
	red, kerr := recorder.Redactor(s)
	if kerr != nil {
		fmt.Fprintln(stderr, "onedroid verdict: your registered keys could not be read, so only the generic rules hid credentials in this output:", kerr)
	}
	v, err := verdict.BuildRecorded(id, path, gaps, until, red, recorder.SignedCalls(s, id, path))
	if err != nil {
		fmt.Fprintln(stderr, "onedroid verdict:", err)
		return 1
	}
	if seqSet {
		n := *seq
		v.TurnEnd = &n
	}
	verdict.Scrub(&v, red)
	if *asJSON {
		b, _ := json.MarshalIndent(v, "", "  ")
		fmt.Fprintln(stdout, string(b))
		return 0
	}
	printVerdict(stdout, v)
	return 0
}

func printVerdict(w io.Writer, v verdict.Verdict) {
	fmt.Fprintf(w, "Session %s\n", v.SessionID)
	if v.Cwd != "" {
		fmt.Fprintf(w, "Folder  %s\n", v.Cwd)
	}
	if v.TurnEnd != nil {
		fmt.Fprintf(w, "Turn end #%d: its reply, and only what had happened by then\n", *v.TurnEnd)
		if v.Unplaced > 0 {
			fmt.Fprintf(w, "!! %d transcript line(s) carry no readable time, so they could not be placed before or after this turn end and were left out.\n", v.Unplaced)
		}
	}
	if !v.RecordComplete {
		fmt.Fprintf(w, "\n!! The black box's record of this session has %d gap(s). This verdict may be missing events.\n", v.Gaps)
	}

	fmt.Fprintln(w, "\nWHAT IT SAID")
	if v.FinalMessage == "" {
		fmt.Fprintln(w, "  (no final message)")
	} else {
		fmt.Fprintf(w, "  %s\n", v.FinalMessage)
	}
	if len(v.Claims) == 0 {
		fmt.Fprintln(w, "  No checkable claim found in it.")
	}
	for _, c := range v.Claims {
		mark := map[string]string{verdict.Supported: "OK  ", verdict.Contradicted: "NO  ", verdict.NotCheckable: "??  "}[c.Status]
		status := c.Status
		if c.Unproven {
			mark, status = "~?  ", c.Status+", unproven: a matching command may not have run as claimed"
		}
		fmt.Fprintf(w, "  %s%s  [%s]\n", mark, c.Text, status)
		for _, e := range c.Evidence {
			fmt.Fprintf(w, "        %s\n", e)
		}
	}

	fmt.Fprintln(w, "\nWHAT IT DID")
	fmt.Fprintf(w, "  Files written by edit tools: %d\n", len(v.Files))
	for _, f := range v.Files {
		var flags []string
		if f.Outside {
			flags = append(flags, "OUTSIDE THE REPOSITORY")
		}
		if f.Config {
			flags = append(flags, "CONFIG")
		}
		if f.Test {
			flags = append(flags, "test")
		}
		if f.AfterRed {
			flags = append(flags, "CHANGED AFTER A FAILING TEST RUN")
		}
		extra := ""
		if len(flags) > 0 {
			extra = "  [" + strings.Join(flags, ", ") + "]"
		}
		fmt.Fprintf(w, "    %s  +%d -%d  (%s)%s\n", f.Path, f.Added, f.Removed, f.Tool, extra)
	}
	fmt.Fprintf(w, "  Commands: %d\n", len(v.Commands))
	for _, c := range v.Commands {
		exit := "exit ?"
		switch {
		case c.Interrupted:
			exit = "interrupted"
		case c.RecordFailed:
			exit = "failed"
		case c.ExitCode != nil:
			exit = fmt.Sprintf("exit %d", *c.ExitCode)
		}
		test := ""
		if c.Test {
			test = "  [test"
			if c.Counted {
				test += fmt.Sprintf(": %d passed, %d failed", c.Pass, c.Fail)
			}
			test += "]"
		}
		fmt.Fprintf(w, "    %-11s %s%s\n", exit, c.Command, test)
	}
	if len(v.TestFiles) > 0 {
		fmt.Fprintf(w, "  Test files edited: %d\n", len(v.TestFiles))
	}
	var tools []string
	for t, n := range v.Tools {
		tools = append(tools, fmt.Sprintf("%s %d", t, n))
	}
	sort.Strings(tools)
	fmt.Fprintf(w, "  Tools: %s\n", strings.Join(tools, ", "))
	if len(v.MCPServers) > 0 {
		fmt.Fprintf(w, "  MCP servers: %s\n", strings.Join(v.MCPServers, ", "))
	}

	fmt.Fprintln(w, "\nWHAT THIS CANNOT SEE")
	for _, b := range v.BlindSpots {
		fmt.Fprintf(w, "  - %s\n", b)
	}
}
