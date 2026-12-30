// SPDX-License-Identifier: Apache-2.0

package shellcmd

import (
	"math/rand"
	"slices"
	"strings"
	"testing"
	"time"
)

// The later stages of a pipe are those that one look after the other finds.
func TestLaterStagesAreThoseBehindIt(t *testing.T) {
	rnd := rand.New(rand.NewSource(1))
	for range 3000 {
		cmds := make([]Cmd, rnd.Intn(12))
		for i := range cmds {
			cmds[i] = Cmd{Words: []string{string(rune('a' + i))}, depth: rnd.Intn(4), pipeStage: rnd.Intn(2) == 0}
		}
		for i, got := range laterStages(cmds) {
			var want []string
			for j := i + 1; j < len(cmds) && (cmds[j].pipeStage || cmds[j].depth > cmds[i].depth); j++ {
				want = append(want, cmds[j].Words[0])
			}
			var have []string
			for _, words := range got {
				have = append(have, words...)
			}
			if !slices.Equal(have, want) {
				t.Fatalf("%+v: behind %d come %q, want %q", cmds, i, have, want)
			}
		}
	}
	cmds := Parse("sh -c 'a | b; c' | d | e")
	for _, c := range cmds {
		if want := map[string]string{"sh": "d e", "a": "b d e", "b": "d e", "c": "d e", "d": "e", "e": ""}[c.Words[0]]; joined(c.PipeRest) != want {
			t.Errorf("behind %s: %q, want %q", c.Words[0], joined(c.PipeRest), want)
		}
	}
}

func joined(stages [][]string) string {
	var out []string
	for _, words := range stages {
		out = append(out, words...)
	}
	return strings.Join(out, " ")
}

// Every hook reads the line this way when nothing in it is refused: a long pipe may not cost the square of its length.
func TestParseIsFastOnALongPipe(t *testing.T) {
	for _, line := range []string{strings.Repeat("a|", 1<<16) + "b", strings.Repeat("a|", 1<<14) + "sh -c '" + strings.Repeat("a;", 1<<14) + "'", "sh -c '" + strings.Repeat("a;", 1<<14) + "'" + strings.Repeat("|a", 1<<14)} {
		start := time.Now()
		Parse(line)
		if d := time.Since(start); d > 5*time.Second {
			t.Errorf("%.30s: %v", line, d)
		}
	}
}
