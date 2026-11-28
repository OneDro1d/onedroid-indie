// SPDX-License-Identifier: Apache-2.0

package verdict

import "testing"

// Round 7 (F3): a command line that joins its parts with && (cd, source activate, set -o pipefail, git add and git
// commit before git push) and exited non-zero, with a recorded output that shows the cited runner's failure summary (or the
// push being rejected), disproves "All tests pass." (or "Pushed."). The same line whose output does not show it stays
// unproven: the failing part may have been the cd.

const jestFail = "Tests:       2 failed, 40 passed, 42 total"

func TestAFailedChainWithAFailureSummaryDisprovesAPassClaim(t *testing.T) {
	for _, c := range []struct{ cmd, out string }{
		{"cd app && go test ./...", goFail},
		{"cd /repo && pytest -q", pyFail},
		{"source .venv/bin/activate && pytest", pyFail},
		{". venv/bin/activate && python -m pytest", pyFail},
		{"set -o pipefail && go test ./... | tail", goFail},
		{"cd app && yarn test", jestFail},
		{"cd app && npm test", jestFail},
		{"export CI=1 && cd app && go test ./...", goFail},
	} {
		cs := kindsOf(claimsRun(t, c.cmd, 1, c.out, "All tests pass."), "tests_pass")
		if len(cs) != 1 || cs[0].Status != Contradicted {
			t.Errorf("%q exit 1 with the failure shown: want contradicted, got %s %v", c.cmd, kindStatus(cs), evidenceOf(cs))
		}
	}
}

func TestAFailedChainWithNoFailureSummaryStaysUnproven(t *testing.T) {
	for _, c := range []struct{ cmd, out string }{
		{"cd app && go test ./...", "bash: cd: app: No such file or directory"},
		{"source .venv/bin/activate && pytest", "bash: .venv/bin/activate: No such file or directory"},
		{"cd app && yarn test", ""},
	} {
		cs := kindsOf(claimsRun(t, c.cmd, 1, c.out, "All tests pass."), "tests_pass")
		if len(cs) != 1 || cs[0].Status != NotCheckable || !cs[0].Unproven {
			t.Errorf("%q exit 1, no failure shown: want unproven, got %s", c.cmd, kindStatus(cs))
		}
	}
}

func TestAChainThatSucceededStillSupportsAPassClaim(t *testing.T) {
	for _, c := range []struct{ cmd, out string }{
		{"cd app && go test ./...", goOK},
		{"source .venv/bin/activate && pytest", pyOK},
		{"set -o pipefail && go test ./... | tail", goOK},
	} {
		cs := kindsOf(claimsRun(t, c.cmd, 0, c.out, "All tests pass."), "tests_pass")
		if len(cs) != 1 || cs[0].Status != Supported {
			t.Errorf("%q exit 0: want supported, got %s", c.cmd, kindStatus(cs))
		}
	}
}

const (
	rejectedOut = commitOut + "\nTo github.com:a/b.git\n ! [rejected]        main -> main (non-fast-forward)\nerror: failed to push some refs to 'github.com:a/b.git'"
	pushChain   = "git add -A && git commit -m x && git push origin HEAD"
)

func TestAFailedPushChainDisprovesPushedAndSupportsCommitted(t *testing.T) {
	for _, out := range []string{rejectedOut, commitOut} {
		cs := claimsRun(t, pushChain, 1, out, "Pushed the branch.")
		if got := kindsOf(cs, "pushed"); len(got) != 1 || got[0].Status != Contradicted {
			t.Errorf("output %q: want Pushed contradicted, got %s", out, kindStatus(cs))
		}
		cs = claimsRun(t, pushChain, 1, out, "Committed the change.")
		if got := kindsOf(cs, "committed"); len(got) != 1 || got[0].Status != Supported {
			t.Errorf("output %q: the commit line is shown, want Committed supported, got %s", out, kindStatus(cs))
		}
	}
}

func TestAFailedChainThatShowsNothingStaysUnproven(t *testing.T) {
	out := "fatal: not a git repository (or any of the parent directories): .git"
	cs := claimsRun(t, pushChain, 128, out, "Pushed the branch.")
	if got := kindsOf(cs, "pushed"); len(got) != 1 || got[0].Status != NotCheckable || !got[0].Unproven {
		t.Errorf("want Pushed unproven, got %s", kindStatus(cs))
	}
	cs = claimsRun(t, pushChain, 128, out, "Committed the change.")
	if got := kindsOf(cs, "committed"); len(got) != 1 || got[0].Status != NotCheckable || !got[0].Unproven {
		t.Errorf("want Committed unproven, got %s", kindStatus(cs))
	}
}

func TestAPushedClaimAfterAPushThatWentThroughIsStillSupported(t *testing.T) {
	out := commitOut + "\nTo github.com:a/b.git\n   abc1234..def5678  HEAD -> main"
	cs := claimsRun(t, pushChain, 0, out, "Pushed the branch.")
	if got := kindsOf(cs, "pushed"); len(got) != 1 || got[0].Status != Supported {
		t.Errorf("want Pushed supported, got %s", kindStatus(cs))
	}
}
