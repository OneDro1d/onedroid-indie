// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"flag"
	"fmt"
	"io"
	"path/filepath"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/OneDro1d/onedroid-indie/internal/checkpoint"
	"github.com/OneDro1d/onedroid-indie/internal/recorder"
)

// checkpointsCmd lists the worktree checkpoints taken at session starts, with what each cost.
func checkpointsCmd(args []string, stdout, stderr io.Writer) int {
	if len(args) > 1 {
		fmt.Fprintln(stderr, "usage: onedroid checkpoints [session id, or the start of it]")
		return 2
	}
	list, err := checkpoint.List(recorder.Home())
	if err != nil {
		fmt.Fprintln(stderr, "onedroid checkpoints:", err)
		return 1
	}
	var shown []checkpoint.Checkpoint
	for _, c := range list {
		if len(args) == 0 || strings.HasPrefix(c.SessionID, args[0]) {
			shown = append(shown, c)
		}
	}
	if len(shown) == 0 {
		fmt.Fprintln(stdout, "No checkpoints. One is taken each time a recorded Claude Code session starts in a git worktree.")
		return 0
	}
	tw := tabwriter.NewWriter(stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "SESSION\tN\tTAKEN\tWORKTREE\tCOMMIT\tFILES\tCHANGED\tNEW\tSKIPPED\tTOOK")
	var total int64
	for _, c := range shown {
		total += c.NewBytes
		fmt.Fprintf(tw, "%s\t%d\t%s\t%s\t%s\t%d\t%d\t%s\t%d\t%dms\n", c.SessionID, c.N, c.At.Local().Format("2006-01-02 15:04"),
			c.Worktree, c.ShortCommit(), c.Files, c.Changed, checkpoint.Human(c.NewBytes), len(c.Skipped), c.TookMS)
	}
	tw.Flush()
	fmt.Fprintf(stdout, "\nNew content kept by these checkpoints: %s (before git's compression; unchanged files cost nothing).\n", checkpoint.Human(total))
	for _, c := range shown {
		for _, s := range c.Skipped {
			fmt.Fprintf(stdout, "Not captured in %s/%d: %s (%s)\n", c.SessionID[:min(8, len(c.SessionID))], c.N, s.Path, s.Reason)
		}
	}
	return 0
}

// restoreCmd brings a file or folder back to how it was when the session started.
func restoreCmd(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("restore", flag.ContinueOnError)
	fs.SetOutput(stderr)
	at := fs.Int("at", -1, "the checkpoint number (0 = the session's start, 1 = its first resume, …)")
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
	if len(rest) != 2 {
		fmt.Fprintln(stderr, "usage: onedroid restore <session id, or the start of it> <file or folder> [--at N]")
		return 2
	}
	cp, err := checkpoint.Find(recorder.Home(), rest[0], *at)
	if err != nil {
		fmt.Fprintln(stderr, "onedroid restore:", err)
		return 1
	}
	res, err := checkpoint.Restore(recorder.Home(), cp, rest[1], time.Now())
	for _, r := range res {
		p := filepath.Join(cp.Worktree, filepath.FromSlash(r.Path))
		switch {
		case r.Skipped != "":
			fmt.Fprintf(stdout, "skipped   %s: %s\n", p, r.Skipped)
		case r.Unchanged:
			fmt.Fprintf(stdout, "unchanged %s\n", p)
		case r.Backup != "":
			fmt.Fprintf(stdout, "restored  %s (the file that was there is now %s)\n", p, r.Backup)
		default:
			fmt.Fprintf(stdout, "restored  %s\n", p)
		}
	}
	if err != nil {
		fmt.Fprintln(stderr, "onedroid restore:", err)
		return 1
	}
	fmt.Fprintf(stdout, "From checkpoint %d of session %s, taken %s (%s).\n", cp.N, cp.SessionID, cp.At.Local().Format("2006-01-02 15:04"), cp.ShortCommit())
	return 0
}
