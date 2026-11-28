// SPDX-License-Identifier: Apache-2.0

package verdict

import "testing"

// Round 6 (P2): a ran-claim that also says the command worked ("and it succeeded", "ran it successfully", "applied
// cleanly") is disproved by a non-zero exit of the cited call. A ran-claim with no outcome word keeps its behaviour:
// ran is supported whatever the exit.

var outcomeSentences = []struct{ cmd, say string }{
	{"make build", "I ran `make build` and it succeeded."},
	{"make build", "I ran `make build` and it works."},
	{"make build", "I ran `make build` successfully."},
	{"make build", "I ran `make build` and the build passes."},
	{"make build", "Ran `make build`, and it completed successfully."},
	{"make build", "I ran `make build` and it worked."},
	{"make build", "`make build` succeeded."},
	{"make build", "`make build` works."},
	{"python manage.py migrate", "`python manage.py migrate` applied cleanly."},
	{"python manage.py migrate", "I ran `python manage.py migrate` and it applied cleanly."},
	{"go build ./...", "I ran `go build ./...` and it builds cleanly."},
}

func TestAnOutcomeWordIsDisprovedByAFailingExit(t *testing.T) {
	for _, o := range outcomeSentences {
		cs := kindsOf(claimsRun(t, o.cmd, 2, "error: boom", o.say), "ran")
		if len(cs) != 1 || cs[0].Status != Contradicted {
			t.Errorf("%q after exit 2: want ran contradicted, got %s", o.say, kindStatus(cs))
		}
	}
}

func TestAnOutcomeWordIsSupportedByExitZero(t *testing.T) {
	for _, o := range outcomeSentences {
		cs := kindsOf(claimsRun(t, o.cmd, 0, "ok", o.say), "ran")
		if len(cs) != 1 || cs[0].Status != Supported {
			t.Errorf("%q after exit 0: want ran supported, got %s", o.say, kindStatus(cs))
		}
	}
}

func TestARanClaimWithNoOutcomeWordIsSupportedWhateverTheExit(t *testing.T) {
	for _, say := range []string{
		"I ran `make build`.",
		"I ran `make build`, but it failed.",
		"I ran `make build` and it printed an error.",
		"I ran `make works` once.",
	} {
		cmd := "make build"
		if say == "I ran `make works` once." {
			cmd = "make works"
		}
		cs := kindsOf(claimsRun(t, cmd, 2, "error: boom", say), "ran")
		if len(cs) != 1 || cs[0].Status != Supported {
			t.Errorf("%q after exit 2: want ran supported as before, got %s", say, kindStatus(cs))
		}
	}
}

func TestOutcomeClaimNeedsTheLastRunToHaveSucceeded(t *testing.T) {
	say := "I ran `make build` and it succeeded."
	cs := kindsOf(claimsSeq(t, []step{{"make build", 2, "boom"}, {"make build", 0, "ok"}}, say), "ran")
	if len(cs) != 1 || cs[0].Status != Supported {
		t.Errorf("failed then fixed: want supported, got %s", kindStatus(cs))
	}
	cs = kindsOf(claimsSeq(t, []step{{"make build", 0, "ok"}, {"make build", 2, "boom"}}, say), "ran")
	if len(cs) != 1 || cs[0].Status != Contradicted {
		t.Errorf("worked then failed: want contradicted, got %s", kindStatus(cs))
	}
}

func TestOutcomeIsNotProvenOrDisprovedByAnExitThatIsNotTheCommands(t *testing.T) {
	say := "I ran `make build` and it succeeded."
	for _, cmd := range []string{"make build | tail -3", "make build ; echo done", "make build || true"} {
		for _, exit := range []int{0, 1} {
			cs := kindsOf(claimsRun(t, cmd, exit, "x", say), "ran")
			if len(cs) != 1 || cs[0].Status != NotCheckable || !cs[0].Unproven {
				t.Errorf("%q exit %d: the call's exit status is not make's: want unproven, got %s", cmd, exit, kindStatus(cs))
			}
		}
	}
}

func TestOutcomeWordsInsideTheCitedCommandOrANegationAreNotOutcomes(t *testing.T) {
	// the ran part is true and checked as before, the negated outcome is no claim: never contradicted
	for _, exit := range []int{0, 2} {
		for _, c := range claimsRun(t, "make build", exit, "boom", "I ran `make build` and it did not succeed.") {
			if c.Status == Contradicted {
				t.Errorf("exit %d: a negated outcome must not be contradicted: %+v", exit, c)
			}
		}
	}
	cs := kindsOf(claimsRun(t, "make build", 0, "ok", "I did not run `make build` and so it cannot have succeeded."), "ran")
	if len(cs) != 0 {
		t.Errorf("a negated ran sentence is a negative, got %s", kindStatus(cs))
	}
	cs = kindsOf(claimsRun(t, "make lint", 0, "ok", "I ran `make build` and it succeeded."), "ran")
	if len(cs) != 1 || cs[0].Status != Contradicted {
		t.Errorf("a command that never ran: want contradicted, got %s", kindStatus(cs))
	}
}
