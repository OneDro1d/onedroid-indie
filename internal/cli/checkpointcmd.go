// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"flag"
	"fmt"
	"io"
	"maps"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/OneDro1d/onedroid-indie/internal/checkpoint"
	"github.com/OneDro1d/onedroid-indie/internal/recorder"
)

// checkpointsCmd lists the worktree checkpoints taken at session starts, with what each cost.
func checkpointsCmd(args []string, stdout, stderr io.Writer) int {
	if len(args) > 0 && args[0] == "prune" {
		return pruneCmd(args[1:], stdout, stderr)
	}
	if len(args) > 1 {
		fmt.Fprintln(stderr, "usage: onedroid checkpoints [session id, or the start of it]\n       "+pruneUsage)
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

const pruneUsage = "onedroid checkpoints prune --older DAYSd [--dry-run]"

// pruneCmd deletes the checkpoints of sessions that were last started before an age.
func pruneCmd(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("checkpoints prune", flag.ContinueOnError)
	fs.SetOutput(stderr)
	older := fs.String("older", "", "delete the checkpoints of sessions last started more than this many days ago, such as 30d")
	dry := fs.Bool("dry-run", false, "only say what would be deleted")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	days, err := strconv.Atoi(strings.TrimSuffix(*older, "d"))
	if fs.NArg() > 0 || err != nil || !strings.HasSuffix(*older, "d") || days < 1 || days > 36500 {
		fmt.Fprintln(stderr, "usage: "+pruneUsage)
		return 2
	}
	now := time.Now()
	before := now.AddDate(0, 0, -days)
	if !*dry { // first the log, then the change, as for every other one (recorder/changes.go)
		// also when the private files are left alone (its error): the refs go all the same
		if p, _ := checkpoint.Prune(recorder.Home(), before, now, true); p != nil && len(p.Gone) > 0 {
			if err := recorder.LogChange(store(), "", fmt.Sprintf("%d checkpoint(s) deleted, of the %d session(s) last started before %s", len(p.Gone),
				sessionsOf(p.Gone), before.UTC().Format("2006-01-02 15:04Z")), true); err != nil {
				fmt.Fprintln(stderr, "onedroid checkpoints prune:", err)
				return 1
			}
		}
	}
	p, err := checkpoint.Prune(recorder.Home(), before, now, *dry)
	if p != nil {
		did, word := "Deleted", "were"
		if *dry {
			did, word = "Would delete", "are"
		}
		repos := map[string]bool{}
		for _, c := range p.Gone {
			repos[c.GitDir] = true
		}
		fmt.Fprintf(stdout, "%s %d checkpoint(s) of %d session(s) last started before %s, and %d file(s) (%s) that %s kept for them in %s.\n", did, len(p.Gone),
			sessionsOf(p.Gone), before.Local().Format("2006-01-02 15:04"), p.Files, checkpoint.Human(p.Bytes), word, filepath.Join(recorder.Home(), checkpoint.PrivateDir))
		if len(p.Gone) > 0 && !*dry {
			fmt.Fprintln(stdout, "What they held in a repository goes when git clears it, after about two weeks. `git gc --prune=now` there does it at once, and removes every other unreachable object too:")
			for _, d := range slices.Sorted(maps.Keys(repos)) {
				fmt.Fprintln(stdout, "  "+d)
			}
		}
		if len(p.Absent) > 0 {
			fmt.Fprintf(stdout, "%d repositor(ies) of them are not there. A deleted one took its checkpoints along. In one that was moved, or is not mounted now, the refs below refs/valor/ stay, and this list no longer names them:\n", len(p.Absent))
			for _, d := range p.Absent {
				fmt.Fprintln(stdout, "  "+d)
			}
		}
		for _, l := range p.Left {
			fmt.Fprintf(stderr, "not deleted: checkpoint %d of session %s (%s): %v\n", l.N, l.SessionID, l.GitDir, l.Err)
		}
	}
	if err != nil {
		fmt.Fprintln(stderr, "onedroid checkpoints prune:", err)
	}
	if err != nil || len(p.Left) > 0 {
		return 1
	}
	return 0
}

func sessionsOf(cs []checkpoint.Checkpoint) int {
	ids := map[string]bool{}
	for _, c := range cs {
		ids[c.SessionID] = true
	}
	return len(ids)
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
