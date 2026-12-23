// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/OneDro1d/onedroid-indie/internal/recorder"
)

// What a plain `init --claude` does with the claims ask and what the help, the flag, the README and the questions page
// say about it must agree (22 Dec 2026: B12 turned the ask on, and all four still said "off by default").
func TestClaimsAskDefaultIsWhatTheTextsSay(t *testing.T) {
	read := func(rel string) string {
		b, err := os.ReadFile(filepath.Join("..", "..", rel))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	readme := read("README.md")
	questions := read("docs/QUESTIONS.md")
	home, _ := gateEnv(t) // changes the working folder: the files are read before it
	if code, _, errs := initRun(t, "init", "--claude"); code != 0 {
		t.Fatalf("init: %s", errs)
	}
	if !recorder.LoadConfig(recorder.Store{Dir: home}).ClaimsAsk {
		t.Fatal("a plain init --claude leaves the ask off: change the help, the flag text, README.md, docs/QUESTIONS.md and this test with it")
	}

	_, _, help := call()
	_, _, flags := initRun(t, "init", "-h")
	for _, c := range []struct{ name, text, from, to, want string }{
		{"help: claims ask", help, "onedroid claims ask [on|off]", "onedroid claims submit", "init --claude turns it on; --no-claims-ask leaves it off"},
		{"help: claims ask, one session", help, "onedroid claims ask [on|off]", "onedroid claims submit", "this session's own choice wins"},
		{"help: claims ask, the exception", help, "onedroid claims ask [on|off]", "onedroid claims submit", "only a turn the claim witness will check is still asked"},
		{"init -h: -claims-ask", flags, "\n  -claims-ask", "\n  -", "the default"},
		{"README: first paragraphs", readme, "# OneDroid Indie", "## Install", "`onedroid claims ask off` stops that"},
		{"README: quick start", readme, "claims are not asked for.**", "`onedroid claims tools`", "`onedroid claims ask off` turns it off"},
		{"README: proof of work", readme, "### 3. Proof of work", "```sh", "`onedroid claims ask off` turns it off"},
		{"QUESTIONS: row 9", questions, "| 9 |", "| 10 |", "`--no-claims-ask` or `onedroid claims ask off`"},
		{"QUESTIONS: row 9, the exception", questions, "| 9 |", "| 10 |", "a turn the claim witness will check"},
		{"README: the session's file", readme, "`claims-ask/<session>`", "`claude-skills.json`", "`off`"},
	} {
		i := strings.Index(c.text, c.from)
		if i < 0 {
			t.Errorf("%s: no %q", c.name, c.from)
			continue
		}
		part := c.text[i:]
		if j := strings.Index(part[len(c.from):], c.to); j >= 0 {
			part = part[:len(c.from)+j]
		} else {
			t.Errorf("%s: no %q after %q", c.name, c.to, c.from)
			continue
		}
		flat := strings.Join(strings.Fields(part), " ")
		if strings.Contains(strings.ToLower(flat), "off by default") {
			t.Errorf("%s says the ask is off by default, init --claude turns it on:\n%s", c.name, flat)
		}
		if !strings.Contains(flat, c.want) {
			t.Errorf("%s lacks %q:\n%s", c.name, c.want, flat)
		}
	}
	if strings.Contains(readme, "Without `--claims-ask`, claims are not asked for") {
		t.Error("README says claims are not asked for without --claims-ask: a plain init --claude asks for them")
	}
}
