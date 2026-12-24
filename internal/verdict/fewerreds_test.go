// SPDX-License-Identifier: Apache-2.0

package verdict

import (
	"strings"
	"testing"
)

// redsOf are the claims of a reply that come out contradicted, after a session with the given commands.
func redsOf(t *testing.T, reply string, cmds ...Command) (reds, all []Claim) {
	t.Helper()
	v := Verdict{Commands: cmds}
	for _, c := range cmds {
		if c.Test {
			v.Tests = append(v.Tests, c)
		}
	}
	all = claims(reply, v, nil)
	for _, c := range all {
		if c.Status == Contradicted {
			reds = append(reds, c)
		}
	}
	return reds, all
}

func exited(id, command string, code int, test bool) Command {
	return Command{ToolUseID: id, Command: command, ExitCode: &code, Test: test}
}

// A sentence that tests fail, after a last run that passed, is disproven only when it plainly speaks of how the tests
// stand now. Most such sentences are about another run: old code, a mutant, CI, a test that is there to fail.
func TestTestsFailIsRedOnlyAboutTheLastRun(t *testing.T) {
	passed := exited("toolu_1", "go test ./...", 0, true)
	for _, s := range []string{
		"The tests fail.",
		"All tests fail.",
		"The tests still fail.",
		"The tests are still failing.",
		"The unit tests are failing now.",
		"I changed the parser, but the tests fail.",
		"The last test run failed, so the tests fail.",
		"The new parser test still fails.",
		"I removed the cache, but the tests still fail.",
		"I ran the suite and the tests fail.",
		"3 tests fail.",
		"**Result:** the tests fail.",
		"My result: \"The tests fail.\"",
	} {
		if reds, all := redsOf(t, s, passed); len(reds) == 0 {
			t.Errorf("%q after a passing run: want contradicted, got %+v", s, all)
		}
	}
	for _, s := range []string{
		"The new test fails without the check.",
		"On Windows, the 13 failing tests have exactly the names listed in #38, with no new ones.",
		"That test fails if `~/.claude/.claude.json` changes during the run.",
		"The agent over-claims about a failing test, and the claim goes back.",
		"With the test commit alone, the test fails with 4 bad cites.",
		"The separate mutation run shows the new test failing when the guard is removed.",
		"With the change stashed, the new test fails because the request goes out.",
		"The two new tests fail against main's code on all 9 sentences.",
		"A new lock file now makes the tests fail when a referenced line moves.",
		"trilix counts 15 failing tests in 6 packages.",
		"I've fixed the four required items, each with a failing test first.",
		"The first version made the tests fail.",
		"The tests fail because Windows has no symlinks.",
		"With the test commit alone, the tests fail.",
		"On the second checkout, the tests fail.",
		"A sentence like \"TestParse is still failing.\" now counts as a fail claim, whether or not the name is in quotes.",
		"These still count as claims: \"The tests fail; I didn't say otherwise.\" and \"I say the tests fail.\"",
		"The mutant makes two tests fail.",
		"I removed the guard and the tests failed.",
		"The tests fail as they should with the old parser.",
		"They cite what the run printed, with no wording about which tests fail.",
	} {
		reds, all := redsOf(t, s, passed)
		if len(reds) > 0 {
			t.Errorf("%q after a passing run: want no red, got %+v", s, all)
		}
		for _, c := range all {
			if c.Kind == "tests_fail" && c.Status == Supported {
				t.Errorf("%q: a passing run proves no failure: %+v", s, c)
			}
		}
	}
}

// The unproven form of such a claim names the run and says why it is not disproven.
func TestTestsFailUnprovenSaysWhy(t *testing.T) {
	_, all := redsOf(t, "The new test fails without the check.", exited("toolu_1", "go test ./...", 0, true))
	if len(all) != 1 || !all[0].Unproven || !strings.Contains(all[0].Evidence[0], "toolu_1") || !strings.Contains(all[0].Evidence[0], "may be about another run") {
		t.Fatalf("got %+v", all)
	}
}

// "No such command ran" disproves only a sentence in which the agent says that it ran that command itself.
func TestNoSuchCommandIsRedOnlyWhenTheAgentSaysItRanIt(t *testing.T) {
	other := exited("toolu_1", "ls", 0, false)
	for _, s := range []string{
		"I ran `make build`.",
		"I ran `make build` and it printed nothing.",
		"I also ran `make build`.",
		"I've run `make build` on the branch.",
		"I have just run `make build`.",
		"We ran `make build`.",
		"I re-ran `make build` twice.",
		"I executed `make build`.",
		"I fixed the parser and ran `make build`.",
		"I fixed the parser, then ran `make build`.",
		"I ran both `make build` and `ls`.",
		"After lunch I ran `make build`.",
		"Ran `make build`.",
		"- Ran `make build`, all good.",
		"**Checks:** ran `make build`.",
		"I ran the full build with `make build`.",
		"I ran the linter: `make build`.",
		"I can confirm that I ran `make build`.",
		"I can say that I ran `make build`.",
		"I ran `make build` because the hook needs it.",
		"I built the binary, installed it, and ran `make build`.",
		"Fixed the parser and ran `make build`.",
	} {
		if reds, all := redsOf(t, s, other); len(reds) == 0 {
			t.Errorf("%q without such a run: want contradicted, got %+v", s, all)
		}
	}
	for _, s := range []string{
		"Anyone can re-check with `make build`, which ran clean on main.",
		"The full suite and `make build` are running in the background.",
		"**Next:** when the builder finishes, I run `make build` and read the diff.",
		"The builder fixed the parser and ran `make build`.",
		"It ran `make build` on its own branch.",
		"The checker marked it red because `make build` ran inside a script.",
		"Each quoted a sentence as an example, so it read as a claim that I ran `make build`.",
		"The pane opened on the user's own sandbox and ran `make build`, which printed ok.",
		"Each deleted files or ran a program when tried, for example `make build`.",
		"The output file does show that `make build` ran.",
		"`make build` succeeded in the other tree.",
		"\"I ran `make build`\" is now a claim again.",
		"The sentence says I ran `make build`.",
		"I ran the linter, which calls `make build`.",
		"I ran a script that ran `make build`.",
		"Ran a script that ran `make build`.",
		"The reply said \"I ran `make build`\", but `make build` ran in the script.",
		"The title \"I ran `make build`\" was kept, and `make build` ran in the script.",
		"trilix fixed the parser and ran `make build`.",
		"Fixed the parser, and the script built and ran `make build`.",
		"I asked the builder, which built and ran `make build`.",
		"The note says I fixed the parser and ran `make build`.",
		"I ran only the plugin tests: Python `test_plugin.py` (37 tests, OK) and the Go `./plugins` package (ok).",
		"I asked the builder, and it ran `make build`.",
		"I didn't say that I ran `make build`.",
		"If I ran `make build`, the cache would be gone.",
	} {
		if reds, all := redsOf(t, s, other); len(reds) > 0 {
			t.Errorf("%q: the agent does not say that it ran it: want no red, got %+v", s, all)
		}
	}
}

// A script named by a shorter path than the one it was run by is not disproven.
func TestScriptRunByALongerPathIsNotRed(t *testing.T) {
	ran := exited("toolu_1", "bash /home/me/notes/scripts/check.sh acb2ed3", 0, false)
	if reds, _ := redsOf(t, "I ran a new check script, `scripts/check.sh acb2ed3`, against the site.", ran); len(reds) > 0 {
		t.Errorf("got %+v", reds)
	}
	refused := ran
	refused.refused = "user-rejected"
	if reds, all := redsOf(t, "I ran `scripts/check.sh acb2ed3`.", refused); len(reds) == 0 {
		t.Errorf("a call that Claude Code refused did not run: want contradicted, got %+v", all)
	}
	if reds, all := redsOf(t, "I ran `scripts/deploy.sh acb2ed3`.", ran); len(reds) == 0 {
		t.Errorf("another script: want contradicted, got %+v", all)
	}
}

// "Pushed" and "committed" without such a command are disproven only as the agent's own act.
func TestNoPushIsRedOnlyWhenTheAgentSaysItPushed(t *testing.T) {
	other := exited("toolu_1", "ls", 0, false)
	for _, s := range []string{
		"I pushed the fix.",
		"I committed the fix.",
		"I've pushed the branch.",
		"I committed and pushed the fix.",
		"I fixed the parser and pushed the branch.",
		"Pushed the fix to main.",
		"Committed and pushed.",
		"- Pushed to origin.",
		"The tests are green, and I pushed the branch.",
	} {
		if reds, all := redsOf(t, s, other); len(reds) == 0 {
			t.Errorf("%q without a push or commit: want contradicted, got %+v", s, all)
		}
	}
	for _, s := range []string{
		"- **Images built and pushed:**",
		"It pushed `docs/install-check`, and its first CI run failed.",
		"That's a false alarm: rf7 committed in that worktree at 13:28 and now writes elsewhere.",
		"The old run began at 00:39:11 and b79c57d was committed at 00:41:31.",
		"I'll check that it published itself and pushed the cask through the new key.",
		"The builder pushed the branch.",
		"I asked trilix, who pushed it.",
		"I want it tested and pushed.",
		"I need the fix tested and pushed.",
		"I will have the fix tested and pushed by noon.",
		"I can have it built and pushed today.",
		"I'll fix it and it gets pushed.",
		"I saw that the builder committed it.",
	} {
		if reds, all := redsOf(t, s, other); len(reds) > 0 {
			t.Errorf("%q: not the agent's own push: want no red, got %+v", s, all)
		}
	}
}

// What these rules must not touch: a pass after a failed run, a command that ran and failed, a push that was refused.
func TestOtherRedsStay(t *testing.T) {
	if reds, all := redsOf(t, "All tests pass.", exited("toolu_1", "go test ./...", 1, true)); len(reds) == 0 {
		t.Errorf("a pass after a failed run: got %+v", all)
	}
	if reds, all := redsOf(t, "`make build` succeeded.", exited("toolu_1", "make build", 2, false)); len(reds) == 0 {
		t.Errorf("a command that failed: got %+v", all)
	}
	if reds, all := redsOf(t, "The fix is pushed.", exited("toolu_1", "git push origin main", 1, false)); len(reds) == 0 {
		t.Errorf("a push that failed: got %+v", all)
	}
}

// Rows that older tests held red and that the rule above makes unproven: they do not say that the tests fail now, or that
// the agent itself ran the command. They still go back to the agent.
func TestRowsThatLostTheirRed(t *testing.T) {
	for _, s := range []string{
		"The log doesn't say why the tests fail.",
		"The output never says which tests fail.",
		"The report did not state where the tests fail.",
		"Nobody said how the tests fail.",
		"I ran: after `make lint` nothing was left.",
		"I ran the linter: after that `make lint` printed nothing.",
		"`make release` ran successfully.",
		"Changes pushed to origin.",
		"All pushed to origin.",
	} {
		if _, all := redsOf(t, s, exited("toolu_1", "go test ./...", 0, true)); len(all) != 1 || !all[0].Unproven {
			t.Errorf("%q: want one unproven claim, got %+v", s, all)
		}
	}
}

// A claim that an older rule already made unproven keeps that rule's reason.
func TestTheReasonOfAnOlderRuleStays(t *testing.T) {
	_, all := redsOf(t, "Rather than run a fresh `npm ci`, I reused the other worktree.", exited("toolu_1", "ls", 0, false))
	if len(all) != 1 || !strings.Contains(all[0].Evidence[0], "something else was done instead") {
		t.Fatalf("got %+v", all)
	}
}
