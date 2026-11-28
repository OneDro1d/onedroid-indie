// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"time"

	"github.com/OneDro1d/onedroid-indie/internal/recorder"
)

// doctorCmd checks that the black box is recording, and says where it is not.
func doctorCmd(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("doctor", flag.ContinueOnError)
	fs.SetOutput(stderr)
	asJSON := fs.Bool("json", false, "print the report as JSON")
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
		fmt.Fprintln(stderr, "usage: onedroid doctor [session id, or the start of it] [--json]")
		return 2
	}
	only := ""
	if len(rest) == 1 {
		only = rest[0]
	}
	s := recorder.Store{Dir: recorder.Home()}
	recorder.FlagOpen(s, time.Now(), "")
	r := recorder.Doctor(s, recorder.ClaudeSettingsPath(), only, time.Now())
	code := 0
	if r.Problems() {
		code = 1
	}
	if *asJSON {
		b, _ := json.MarshalIndent(r, "", "  ")
		fmt.Fprintln(stdout, string(b))
		return code
	}
	fmt.Fprintf(stdout, "Settings  %s\nRecord    %s\nSessions  %d checked\n\n", r.Settings, s.Dir, r.Sessions)
	if len(r.Findings) == 0 {
		fmt.Fprintln(stdout, "OK: every hook is installed and runs, and each checked session's record matches Claude Code's transcript.")
		return 0
	}
	aboutSessions := false
	for _, f := range r.Findings {
		who := ""
		if f.Session != "" {
			who = "session " + f.Session + ": "
			aboutSessions = aboutSessions || f.Severity == "problem"
		}
		fmt.Fprintf(stdout, "%-8s  %s%s\n", f.Severity, who, f.Text)
	}
	if aboutSessions {
		fmt.Fprintln(stdout, "\nA gap found here is also written into that session's record, so `onedroid show` and `onedroid verdict` carry it.")
	}
	return code
}
