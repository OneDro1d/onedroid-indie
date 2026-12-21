// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"text/tabwriter"

	"github.com/OneDro1d/onedroid-indie/internal/recorder"
	"github.com/OneDro1d/onedroid-indie/internal/scope"
)

const scopeUsage = "usage: onedroid scope check --scope <file> --session <id> [--json]"

// scopeCmd compares one recorded session with an approved scope: every host its tool calls named and every MCP tool
// it called must be in the scope, inside its validity window. Exit 0: nothing outside; 1: something outside, each
// listed with its entry's sequence number; 2: the scope or the session could not be read (a scope whose digest does
// not match its content is refused).
func scopeCmd(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 || args[0] != "check" {
		fmt.Fprintln(stderr, scopeUsage)
		return 2
	}
	fs := flag.NewFlagSet("scope check", flag.ContinueOnError)
	fs.SetOutput(stderr)
	file := fs.String("scope", "", "the scope file (JSON, RFC 8785 with its digest)")
	session := fs.String("session", "", "the session id, or the start of it")
	asJSON := fs.Bool("json", false, "machine-readable")
	if err := fs.Parse(args[1:]); err != nil {
		return 2
	}
	if *file == "" || *session == "" || fs.NArg() > 0 {
		fmt.Fprintln(stderr, scopeUsage)
		return 2
	}
	raw, err := os.ReadFile(*file)
	if err != nil {
		fmt.Fprintln(stderr, "onedroid scope check:", err)
		return 2
	}
	sc, err := scope.Load(raw)
	if err != nil {
		fmt.Fprintln(stderr, "onedroid scope check:", err)
		return 2
	}
	ss, err := recorder.Find(recorder.Store{Dir: recorder.Home()}, *session)
	if err != nil {
		fmt.Fprintln(stderr, "onedroid scope check:", err)
		return 2
	}
	es, err := recorder.Entries(ss)
	if err != nil {
		fmt.Fprintln(stderr, "onedroid scope check:", err)
		return 2
	}
	res := scope.Check(sc, ss.ID, es)
	code := 0
	if len(res.Violations) > 0 {
		code = 1
	}
	if *asJSON {
		out := map[string]any{"scope_id": sc.ID, "version": sc.Version, "digest": sc.Digest,
			"digest_verified": sc.DigestVerified, "session_id": ss.ID, "calls": res.Calls,
			"violations": res.Violations, "not_checked": res.NotChecked}
		b, _ := json.MarshalIndent(out, "", "  ")
		fmt.Fprintf(stdout, "%s\n", b)
		return code
	}
	digest := "digest not verified (the scope carries none)"
	if sc.DigestVerified {
		digest = "digest verified, " + sc.Digest
	}
	fmt.Fprintf(stdout, "Scope %s, version %s: %s\n", sc.ID, sc.Version, digest)
	fmt.Fprintf(stdout, "Session %s: %d tool calls, %d outside the scope\n", ss.ID, res.Calls, len(res.Violations))
	if len(res.Violations) > 0 {
		tw := tabwriter.NewWriter(stdout, 0, 0, 2, ' ', 0)
		for _, v := range res.Violations {
			seq := fmt.Sprintf("seq %d", v.Sequence)
			if v.Sequence < 0 {
				seq = "session"
			}
			reason := v.Reason
			if v.Refused {
				reason += " (the call was refused before it ran)"
			}
			fmt.Fprintf(tw, "  %s\t%s\t%s %s\t%s\n", seq, v.Tool, v.Kind, v.Target, reason)
		}
		tw.Flush()
	}
	fmt.Fprintln(stdout, "Not checked:")
	for _, n := range res.NotChecked {
		fmt.Fprintln(stdout, "  "+n)
	}
	return code
}
