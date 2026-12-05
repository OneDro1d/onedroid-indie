// SPDX-License-Identifier: Apache-2.0

package verdict

import "testing"

// #94: a sentence that cites a command it places outside this session (in CI, a workflow, a job or leg of one, a run id,
// a link, another machine) is not a claim that the command ran here. With no such run in the record it is unproven,
// never contradicted: the record of this session holds nothing about runs elsewhere.

var ranElsewhereSays = []string{
	"The release's install check passed its `go install` builds on Linux, macOS and Windows WSL.",
	"The WSL `go install` leg printed `onedroid 0.6.3`, with the commit shown as unknown.",
	"CI ran `go install ./cmd/onedroid` on three systems.",
	"Run 47112812618 ran `go install ./cmd/onedroid` and it succeeded.",
	"The release workflow ran `make release` successfully.",
	"I ran `make build` on the laptop and it worked.",
	"`make build` passed in GitHub Actions: https://github.com/OneDro1d/onedroid-indie/actions/runs/47112812618",
}

func TestACommandRunPlacedElsewhereIsNeverContradicted(t *testing.T) {
	for _, say := range ranElsewhereSays {
		cs := claimsSeq(t, nil, say)
		for _, c := range cs {
			if c.Status == Contradicted {
				t.Errorf("%q: a run outside this session must not be contradicted by its record, got %s", say, kindStatus(cs))
			}
		}
	}
}

func TestACommandRunPlacedElsewhereIsStillAClaimLeftUnproven(t *testing.T) {
	for _, say := range ranElsewhereSays[2:6] {
		cs := kindsOf(claimsSeq(t, nil, say), "ran")
		if len(cs) != 1 || !cs[0].Unproven {
			t.Errorf("%q: want one ran claim, unproven, got %s", say, kindStatus(cs))
		}
	}
}

func TestACommandRunHereThatDidNotHappenIsStillContradicted(t *testing.T) {
	for _, say := range []string{
		"I ran `go install ./cmd/onedroid`.",
		"`make release` ran successfully.",
		"I ran `make build` and it worked.",
		"I ran `make build` on the `ci` branch.",
		"I ran `make build` on the `job-runner` service.",
	} {
		cs := kindsOf(claimsSeq(t, nil, say), "ran")
		if len(cs) != 1 || cs[0].Status != Contradicted {
			t.Errorf("%q with no such run in the record: want ran contradicted, got %s", say, kindStatus(cs))
		}
	}
}

func TestACommandRunPlacedElsewhereThatAlsoRanHereIsJudgedOnTheLocalRun(t *testing.T) {
	cs := kindsOf(claimsRun(t, "make build", 2, "make: *** [build] Error 2", "CI ran `make build` and it worked."), "ran")
	if len(cs) != 1 || cs[0].Status != Contradicted {
		t.Errorf("a local run of the same command that failed still decides: want ran contradicted, got %s", kindStatus(cs))
	}
}
