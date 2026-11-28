// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"fmt"
	"io"
	"strings"

	"github.com/OneDro1d/onedroid-indie/internal/recorder"
)

const toolsUsage = "usage: onedroid claims tools [count|skip|default <word or mcp__server__tool>] [reset]"

// claimsTools shows or changes which tool calls make a turn one that is asked for claims (recorder/worktools.go):
//
//	onedroid claims tools                 the rule and both word lists
//	onedroid claims tools count send      a tool name word (or a whole mcp__server__tool) that counts as work
//	onedroid claims tools skip delete     one that does not
//	onedroid claims tools default send    back to the default for that word or tool
//	onedroid claims tools reset           every change dropped
func claimsTools(s recorder.Store, args []string, stdout, stderr io.Writer) int {
	switch {
	case len(args) == 0:
	case len(args) == 1 && args[0] == "reset":
		c := recorder.LoadConfig(s)
		c.WorkTools = nil
		if err := recorder.SaveConfig(s, c); err != nil {
			fmt.Fprintln(stderr, "onedroid claims tools:", err)
			return 1
		}
	case len(args) == 2 && (args[0] == "count" || args[0] == "skip" || args[0] == "default"):
		e := args[1]
		if err := recorder.ValidWorkToolEntry(e); err != nil {
			fmt.Fprintln(stderr, "onedroid claims tools:", err)
			return 2
		}
		c := recorder.LoadConfig(s)
		w := recorder.WorkTools{}
		if c.WorkTools != nil {
			w = *c.WorkTools
		}
		w.Count, w.Skip = without(w.Count, e), without(w.Skip, e)
		switch args[0] {
		case "count":
			w.Count = append(w.Count, e)
		case "skip":
			w.Skip = append(w.Skip, e)
		}
		c.WorkTools = &w
		if len(w.Count) == 0 && len(w.Skip) == 0 {
			c.WorkTools = nil
		}
		if err := recorder.SaveConfig(s, c); err != nil {
			fmt.Fprintln(stderr, "onedroid claims tools:", err)
			return 1
		}
	default:
		fmt.Fprintln(stderr, toolsUsage)
		return 2
	}
	c := recorder.LoadConfig(s)
	var count, skip []string
	if c.WorkTools != nil {
		count, skip = c.WorkTools.Count, c.WorkTools.Skip
	}
	fmt.Fprintln(stdout, "A turn is asked for claims (when the ask is on) if it made one of these calls since its prompt:")
	fmt.Fprintln(stdout, "  Edit, Write, MultiEdit, NotebookEdit: always.")
	fmt.Fprintln(stdout, "  Bash: unless the whole command plainly cannot change a file (ls, cat, grep, git log, git status, ...).")
	fmt.Fprintln(stdout, "  An MCP tool: by the first of these words in its tool name. A name with none of them does not count.")
	fmt.Fprintln(stdout, "    counts:   "+strings.Join(toolWords(recorder.CountWords, count, skip), " "))
	fmt.Fprintln(stdout, "    does not: "+strings.Join(toolWords(recorder.SkipWords, skip, count), " "))
	for _, e := range count {
		if strings.HasPrefix(e, "mcp__") {
			fmt.Fprintln(stdout, "  Counts, whatever its words: "+e)
		}
	}
	for _, e := range skip {
		if strings.HasPrefix(e, "mcp__") {
			fmt.Fprintln(stdout, "  Does not count, whatever its words: "+e)
		}
	}
	if c.WorkTools == nil {
		fmt.Fprintln(stdout, "These are the defaults. Change one: onedroid claims tools count|skip <word or mcp__server__tool>.")
	} else {
		fmt.Fprintln(stdout, "Changed from the defaults. Undo one: onedroid claims tools default <word>. Undo all: onedroid claims tools reset.")
	}
	return 0
}

// toolWords is the default list with the developer's added words (plain words only) and without the moved ones.
func toolWords(def, add, drop []string) []string {
	var out []string
	for _, w := range def {
		if !contains(drop, w) {
			out = append(out, w)
		}
	}
	for _, w := range add {
		if !strings.HasPrefix(w, "mcp__") && !contains(out, w) {
			out = append(out, w)
		}
	}
	return out
}

func without(l []string, e string) []string {
	var out []string
	for _, x := range l {
		if x != e {
			out = append(out, x)
		}
	}
	return out
}

func contains(l []string, e string) bool {
	for _, x := range l {
		if x == e {
			return true
		}
	}
	return false
}
