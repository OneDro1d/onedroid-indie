// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"bufio"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/OneDro1d/onedroid-indie/internal/recorder"
)

// The credential monitor and pause commands: keys, alerts, block, pause, resume (step 3).

func store() recorder.Store { return recorder.Store{Dir: recorder.Home()} }

func keysCmd(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprintln(stderr, "usage: onedroid keys add <label> | list | remove <label>")
		return 2
	}
	s := store()
	switch args[0] {
	case "add":
		if len(args) != 2 {
			fmt.Fprint(stderr, "usage: onedroid keys add <label>   (the key is read from stdin: printenv MY_KEY | onedroid keys add <label>)\n")
			return 2
		}
		value, err := readSecret(stdin, stderr)
		if err != nil {
			fmt.Fprintln(stderr, "onedroid keys add:", err)
			return 1
		}
		if err := recorder.AddKey(s, args[1], value, time.Now()); err != nil {
			fmt.Fprintln(stderr, "onedroid keys add:", err)
			return 1
		}
		fmt.Fprintf(stdout, "Registered %q. Only salted hashes (of the key and of its first 12 characters) and the length are kept; the key itself is not written anywhere.\n", args[1])
		fmt.Fprintln(stdout, "A prompt or tool call that carries it is now refused, and raises an alert (`onedroid alerts`).")
		return 0
	case "list":
		labels, added, err := recorder.KeyLabels(s)
		if err != nil {
			fmt.Fprintln(stderr, "onedroid keys list:", err)
			return 1
		}
		if len(labels) == 0 {
			fmt.Fprint(stdout, "No keys registered. Add one with: printenv MY_KEY | onedroid keys add <label>\n")
			return 0
		}
		again, err := recorder.KeysToAddAgain(s)
		if err != nil {
			fmt.Fprintln(stderr, "onedroid keys list:", err)
			return 1
		}
		slow := map[string]bool{}
		for _, l := range again {
			slow[l] = true
		}
		tw := tabwriter.NewWriter(stdout, 0, 0, 2, ' ', 0)
		fmt.Fprintln(tw, "LABEL\tADDED\t")
		for i, l := range labels {
			note := ""
			if slow[l] {
				note = "added by an older onedroid: add it again"
			}
			fmt.Fprintf(tw, "%s\t%s\t%s\n", l, added[i].Local().Format("2006-01-02 15:04"), note)
		}
		tw.Flush()
		if len(again) > 0 {
			fmt.Fprintln(stdout, "\nA key added by an older onedroid is still found, but once a hook has read about a million bytes, only where an")
			fmt.Fprintln(stdout, "older onedroid found it (a whole token, a path segment, after '='). Add each one again, with the same label, to")
			fmt.Fprintln(stdout, "have it searched like any other key:")
			for _, l := range again {
				fmt.Fprintf(stdout, "  printenv MY_KEY | onedroid keys add %s\n", l)
			}
		}
		return 0
	case "remove":
		if len(args) != 2 {
			fmt.Fprintln(stderr, "usage: onedroid keys remove <label>")
			return 2
		}
		ok, err := recorder.RemoveKey(s, args[1])
		if err != nil {
			fmt.Fprintln(stderr, "onedroid keys remove:", err)
			return 1
		}
		if !ok {
			fmt.Fprintf(stderr, "onedroid keys remove: no key registered as %q\n", args[1])
			return 1
		}
		fmt.Fprintf(stdout, "Removed %q.\n", args[1])
		return 0
	}
	fmt.Fprintf(stderr, "onedroid keys: unknown subcommand %q (add, list, remove)\n", args[0])
	return 2
}

// readSecret reads one line from stdin. At a terminal it turns echo off first, so the key is not
// shown; where that cannot be done it says so.
func readSecret(stdin io.Reader, stderr io.Writer) (string, error) {
	return readHidden(stdin, stderr, "key", "printenv MY_KEY | onedroid keys add <label>")
}

// readHidden reads one secret line from stdin, echo off at a terminal; what names it in the messages, and pipe is
// the way to give it without a terminal.
func readHidden(stdin io.Reader, stderr io.Writer, what, pipe string) (string, error) {
	if f, ok := stdin.(*os.File); ok {
		if fi, err := f.Stat(); err == nil && fi.Mode()&os.ModeCharDevice != 0 {
			off := exec.Command("stty", "-echo")
			off.Stdin = f
			if off.Run() == nil {
				defer func() {
					on := exec.Command("stty", "echo")
					on.Stdin = f
					on.Run()
					fmt.Fprintln(stderr)
				}()
				fmt.Fprint(stderr, strings.ToUpper(what[:1])+what[1:]+" (not shown): ")
			} else {
				fmt.Fprintf(stderr, "Echo could not be turned off; the %s will be visible as you type. To avoid that: %s\n", what, pipe)
			}
		}
	}
	line, err := bufio.NewReader(io.LimitReader(stdin, 4096)).ReadString('\n')
	if err != nil && err != io.EOF {
		return "", err
	}
	line = strings.TrimRight(line, "\r\n")
	if line == "" {
		return "", fmt.Errorf("no %s on stdin", what)
	}
	return line, nil
}

func blockCmd(args []string, stdout, stderr io.Writer) int {
	s := store()
	if len(args) == 0 {
		c := recorder.LoadConfig(s)
		if c.BlockAll {
			fmt.Fprintln(stdout, "Blocking: every credential pattern is refused in prompts and tool calls (onedroid block --all off to go back to own keys only).")
		} else {
			fmt.Fprintln(stdout, "Blocking: only your registered keys are refused; other credentials raise an alert (onedroid block --all on to refuse them too).")
		}
		return 0
	}
	if len(args) != 2 || args[0] != "--all" || (args[1] != "on" && args[1] != "off") {
		fmt.Fprintln(stderr, "usage: onedroid block [--all on|off]")
		return 2
	}
	c := recorder.LoadConfig(s)
	c.BlockAll = args[1] == "on"
	if err := recorder.SaveConfig(s, c); err != nil {
		fmt.Fprintln(stderr, "onedroid block:", err)
		return 1
	}
	return blockCmd(nil, stdout, stderr)
}

func pauseCmd(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("pause", flag.ContinueOnError)
	fs.SetOutput(stderr)
	reason := fs.String("reason", "", "why the session is paused (recorded)")
	// The session may come before or after the flag.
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
	if len(rest) != 1 {
		fmt.Fprintln(stderr, "usage: onedroid pause <session id, or the start of it> [--reason TEXT]")
		return 2
	}
	s := store()
	ss, err := recorder.Find(s, rest[0])
	if err != nil {
		fmt.Fprintln(stderr, "onedroid pause:", err)
		return 1
	}
	if err := recorder.Pause(s, ss.ID, *reason, time.Now()); err != nil {
		fmt.Fprintln(stderr, "onedroid pause:", err)
		return 1
	}
	fmt.Fprintf(stdout, "Paused %s. Every tool call of this session is refused until you run `onedroid resume %s`.\n", ss.ID, short(ss.ID))
	fmt.Fprintln(stdout, "Commands already running are not stopped, and tools Claude Code runs on its own servers do not pass through this hook.")
	return 0
}

func resumeCmd(args []string, stdout, stderr io.Writer) int {
	if len(args) != 1 {
		fmt.Fprintln(stderr, "usage: onedroid resume <session id, or the start of it>")
		return 2
	}
	s := store()
	ss, err := recorder.Find(s, args[0])
	if err != nil {
		fmt.Fprintln(stderr, "onedroid resume:", err)
		return 1
	}
	ok, err := recorder.Resume(s, ss.ID, time.Now())
	if err != nil {
		fmt.Fprintln(stderr, "onedroid resume:", err)
		return 1
	}
	if !ok {
		fmt.Fprintf(stdout, "%s was not paused.\n", ss.ID)
		return 0
	}
	fmt.Fprintf(stdout, "Resumed %s.\n", ss.ID)
	return 0
}

const alertsUsage = "usage: onedroid alerts [--open] | onedroid alerts ack|fp|reopen <alert id, or the start of it>..."

func alertsCmd(args []string, stdout, stderr io.Writer) int {
	s := store()
	openOnly := len(args) == 1 && args[0] == "--open"
	if len(args) > 0 && !openOnly {
		status := map[string]string{"ack": "acknowledged", "fp": "false_positive", "reopen": "open"}[args[0]]
		if status == "" || len(args) < 2 {
			fmt.Fprintln(stderr, alertsUsage)
			return 2
		}
		// Several ids at once, to close a list of false alerts in one go; each is its own change.
		code := 0
		for _, id := range args[1:] {
			g, err := recorder.SetAlertStatus(s, id, status, time.Now())
			if err != nil {
				fmt.Fprintln(stderr, "onedroid alerts:", err)
				code = 1
				continue
			}
			if g.Count > 1 {
				fmt.Fprintf(stdout, "Alert %s is now %s (all %d times it was seen).\n", g.AlertID, g.Status, g.Count)
			} else {
				fmt.Fprintf(stdout, "Alert %s is now %s.\n", g.AlertID, g.Status)
			}
		}
		return code
	}
	gs, err := recorder.AlertGroups(s)
	if err != nil {
		fmt.Fprintln(stderr, "onedroid alerts:", err)
		return 1
	}
	if openOnly {
		kept := gs[:0]
		for _, g := range gs {
			if g.Status == "open" {
				kept = append(kept, g)
			}
		}
		gs = kept
	}
	defer sayMissingAlerts(s, stdout)
	if len(gs) == 0 {
		if openOnly {
			fmt.Fprintln(stdout, "No open alert.")
		} else {
			fmt.Fprintln(stdout, "No credentials seen.")
		}
		return 0
	}
	// One line per credential and text: the same text seen again in the same session is counted
	// (SEEN) and its latest event is SEQ, not a new line.
	tw := tabwriter.NewWriter(stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "ALERT\tTIME\tSESSION\tSEQ\tSEEN\tWHERE\tRULE\tSTATUS\tBLOCKED\tEXCERPT")
	for _, g := range gs {
		rule := g.RuleID
		if g.FingerprintName != "" {
			rule += ":" + g.FingerprintName
		}
		where := g.Last.Source
		if g.Last.ToolName != "" {
			where += " (" + g.Last.ToolName + ")"
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%d\t%d\t%s\t%s\t%s\t%t\t%s\n", short(g.AlertID), g.OpenedAt.Local().Format("01-02 15:04"),
			short(g.SessionID), g.Last.Sequence, g.Count, where, rule, g.Status, g.Blocked, g.ExcerptRedacted)
	}
	tw.Flush()
	return 0
}

func short(id string) string {
	if len(id) > 8 {
		return id[:8]
	}
	return id
}
