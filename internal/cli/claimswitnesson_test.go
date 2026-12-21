// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"strings"
	"testing"

	"github.com/OneDro1d/onedroid-indie/internal/recorder"
	"github.com/OneDro1d/onedroid-indie/internal/witnesson"
)

func TestClaimsWitnessOnListsTheBuiltIns(t *testing.T) {
	home, _ := gateEnv(t)
	s := recorder.Store{Dir: home}
	code, out, errs := initRun(t, "claims", "witness-on")
	if code != 0 {
		t.Fatalf("witness-on: %d %s", code, errs)
	}
	for _, want := range []string{"release", "pull request", "deploy", "document", "gh release create", "git push", "gh pr merge",
		"kubectl apply", "npm publish", "publish", "engram_write", ".md", "docs/", "NOTES.md", ".claude/", "handoffs/",
		"These are the built-in rules"} {
		if !strings.Contains(out, want) {
			t.Errorf("the list lacks %q:\n%s", want, out)
		}
	}
	if e := recorder.LoadWitnessOn(s); len(e.AddCommands)+len(e.RemoveCommands) != 0 {
		t.Fatalf("listing changed the list: %+v", e)
	}
}

func TestClaimsWitnessOnAddAndRemove(t *testing.T) {
	home, _ := gateEnv(t)
	s := recorder.Store{Dir: home}
	run := func(args ...string) (int, string, string) {
		return initRun(t, append([]string{"claims", "witness-on"}, args...)...)
	}
	load := func() witnesson.Extra { return recorder.LoadWitnessOn(s) }

	// a command prefix: several words, as separate arguments or as one
	if code, out, errs := run("add", "release", "make", "publish"); code != 0 || !strings.Contains(out, "Added for this home") || !strings.Contains(out, "make publish") {
		t.Fatalf("add command: %d %q %s", code, out, errs)
	}
	if code, _, errs := run("add", "deploy", "./deploy.sh staging"); code != 0 {
		t.Fatalf("add one-argument command: %d %s", code, errs)
	}
	e := load()
	if len(e.AddCommands) != 2 || e.AddCommands[0] != (witnesson.Rule{Match: "make publish", Kind: witnesson.KindRelease}) ||
		e.AddCommands[1] != (witnesson.Rule{Match: "./deploy.sh staging", Kind: witnesson.KindDeploy}) {
		t.Fatalf("commands: %+v", e.AddCommands)
	}
	// adding the same entry twice keeps one
	run("add", "release", "make", "publish")
	if len(load().AddCommands) != 2 {
		t.Fatalf("a duplicate was added: %+v", load().AddCommands)
	}
	// a tool name or a word; "pr" is the kind "pull request"
	if code, _, errs := run("add", "pr", "mcp__gitea__open_change"); code != 0 {
		t.Fatalf("add tool: %d %s", code, errs)
	}
	if code, _, errs := run("add", "release", "ship"); code != 0 {
		t.Fatalf("add word: %d %s", code, errs)
	}
	e = load()
	if len(e.AddTools) != 2 || e.AddTools[0] != (witnesson.Rule{Match: "mcp__gitea__open_change", Kind: witnesson.KindPR}) ||
		e.AddTools[1] != (witnesson.Rule{Match: "ship", Kind: witnesson.KindRelease}) {
		t.Fatalf("tools: %+v", e.AddTools)
	}
	// a document: an ending or a folder is a path, a plain word is a tool; --command forces a command prefix
	run("add", "document", ".txt")
	run("add", "document", "reports/")
	run("add", "document", "notion_create_page")
	run("add", "deploy", "--command", "terraform")
	run("add", "exclude", "scratch/")
	run("add", "exclude", "TODO.md")
	e = load()
	if strings.Join(e.AddPaths, ",") != ".txt,reports/" || len(e.AddTools) != 3 || e.AddTools[2].Kind != witnesson.KindDoc ||
		len(e.AddCommands) != 3 || e.AddCommands[2].Match != "terraform" || strings.Join(e.AddExcluded, ",") != "scratch/,TODO.md" {
		t.Fatalf("after the adds: %+v", e)
	}
	// it shows under what was changed
	_, out, _ := run()
	for _, want := range []string{"Changed for this home", "make publish", "mcp__gitea__open_change", ".txt", "scratch/", "terraform"} {
		if !strings.Contains(out, want) {
			t.Errorf("the list lacks %q:\n%s", want, out)
		}
	}
	// remove: an added entry leaves the added list; a built-in goes to the removed list
	if code, _, errs := run("remove", "release", "make", "publish"); code != 0 {
		t.Fatalf("remove added: %d %s", code, errs)
	}
	if code, out, errs := run("remove", "pr", "gh pr merge"); code != 0 || !strings.Contains(out, "Removed for this home") {
		t.Fatalf("remove built-in: %d %q %s", code, out, errs)
	}
	run("remove", "document", "publish_version")
	run("remove", "release", "publish")
	run("remove", "exclude", "NOTES.md")
	run("remove", "exclude", "TODO.md")
	run("remove", "document", ".md")
	e = load()
	if len(e.AddCommands) != 2 || strings.Join(e.RemoveCommands, ",") != "gh pr merge" ||
		strings.Join(e.RemoveTools, ",") != "publish_version,publish" ||
		strings.Join(e.RemoveExcluded, ",") != "NOTES.md" || strings.Join(e.AddExcluded, ",") != "scratch/" ||
		strings.Join(e.RemovePaths, ",") != ".md" {
		t.Fatalf("after the removes: %+v", e)
	}
	// the rules the command writes are the ones the hook reads
	cfg := recorder.WitnessConfig(s, "make deploy", "/w")
	if k, _ := cfg.BashKind("gh pr merge 3", witnesson.RepoInfo{}); k != witnesson.KindNone {
		t.Errorf("a removed built-in still counts: %q", k)
	}
	if k, _ := cfg.BashKind("./deploy.sh staging now", witnesson.RepoInfo{}); k != witnesson.KindDeploy {
		t.Errorf("an added command does not count: %q", k)
	}
	// reset drops every change
	if code, out, _ := run("reset"); code != 0 || !strings.Contains(out, "These are the built-in rules") {
		t.Fatalf("reset: %d %q", code, out)
	}
	if e := load(); len(e.AddCommands)+len(e.AddTools)+len(e.RemoveCommands)+len(e.AddExcluded)+len(e.RemoveExcluded)+len(e.AddPaths) != 0 {
		t.Fatalf("reset left %+v", e)
	}
}

func TestClaimsWitnessOnRefusesWhatItDoesNotKnow(t *testing.T) {
	home, _ := gateEnv(t)
	s := recorder.Store{Dir: home}
	bad := [][]string{
		{"add"}, {"add", "release"}, {"add", "bogus", "x"}, {"add", "witness", "x"}, {"add", "pull request", "x"},
		{"remove", "release", "nothing", "like", "this"}, {"remove", "deploy", "kubectl apply --force"},
		{"remove", "pr", "gh release create"}, // a built-in of another kind
		{"add", "exclude"}, {"remove", "exclude"}, {"remove", "exclude", "NOPE.md"},
		{"add", "release", "a\nb"}, {"add", "release", strings.Repeat("x", 300)},
		{"frobnicate"}, {"reset", "now"},
		{"add", "document", "--path"}, {"add", "release", "--tool", "two words"},
	}
	for _, a := range bad {
		code, _, errs := initRun(t, append([]string{"claims", "witness-on"}, a...)...)
		if code != 2 {
			t.Errorf("claims witness-on %q: exit %d, want 2", a, code)
		}
		if strings.TrimSpace(errs) == "" || strings.Contains(strings.TrimSpace(errs), "\n") {
			t.Errorf("claims witness-on %q: want a one-line error, got %q", a, errs)
		}
	}
	e := recorder.LoadWitnessOn(s)
	if len(e.AddCommands)+len(e.AddTools)+len(e.RemoveCommands)+len(e.RemoveTools)+len(e.AddPaths)+len(e.AddExcluded)+len(e.RemoveExcluded) != 0 {
		t.Fatalf("a refused change was saved: %+v", e)
	}
}
