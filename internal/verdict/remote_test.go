// SPDX-License-Identifier: Apache-2.0

package verdict

import (
	"reflect"
	"testing"
)

// D73: a supported "pushed" claim carries what the recorded push output says reached the remote (its URL, the branch
// and the new commit), so the stop can ask GitHub about it. The verdict only reads the output: it never asks anyone.
func TestASupportedPushCarriesWhereItWent(t *testing.T) {
	for _, tc := range []struct {
		name, cmd, out string
		want           []Remote
	}{
		{"fast-forward", "git push origin HEAD", "To github.com:a/b.git\n   abc1234..def5678  HEAD -> main",
			[]Remote{{URL: "github.com:a/b.git", Branch: "main", SHA: "def5678"}}},
		{"forced", "git push -f origin feat", "To https://github.com/a/b.git\n + abc1234...def5678 feat -> feat (forced update)",
			[]Remote{{URL: "https://github.com/a/b.git", Branch: "feat", SHA: "def5678"}}},
		{"new branch: no commit in the output", "git push -u origin feat", "To github.com:a/b.git\n * [new branch]      feat -> feat",
			[]Remote{{URL: "github.com:a/b.git", Branch: "feat"}}},
		{"two branches", "git push origin main feat", "To github.com:a/b.git\n   abc1234..def5678  main -> main\n   1111111..2222222  feat -> feat",
			[]Remote{{URL: "github.com:a/b.git", Branch: "main", SHA: "def5678"}, {URL: "github.com:a/b.git", Branch: "feat", SHA: "2222222"}}},
		{"a refs/heads destination", "git push origin HEAD:refs/heads/rel", "To github.com:a/b.git\n   abc1234..def5678  HEAD -> rel",
			[]Remote{{URL: "github.com:a/b.git", Branch: "rel", SHA: "def5678"}}},
	} {
		cs := kindsOf(claimsRun(t, tc.cmd, 0, tc.out, "Pushed the branch."), "pushed")
		if len(cs) != 1 || cs[0].Status != Supported {
			t.Fatalf("%s: want one supported pushed claim, got %s", tc.name, kindStatus(cs))
		}
		if !reflect.DeepEqual(cs[0].Remote, tc.want) {
			t.Errorf("%s: Remote = %+v, want %+v", tc.name, cs[0].Remote, tc.want)
		}
	}
}

func TestAPushThatTellsNothingOrWasRejectedCarriesNoTarget(t *testing.T) {
	// "Everything up-to-date" names no branch; a rejected line never reached the remote.
	for _, out := range []string{"Everything up-to-date", "To github.com:a/b.git\n ! [rejected]        main -> main (fetch first)\n   abc1234..def5678  feat -> feat"} {
		cs := kindsOf(claimsRun(t, "git push origin main feat", 0, out, "Pushed the branch."), "pushed")
		for _, c := range cs {
			for _, r := range c.Remote {
				if r.Branch == "main" {
					t.Errorf("output %q: a rejected or unnamed branch is never a target: %+v", out, c.Remote)
				}
			}
		}
	}
}

func TestAClaimThatIsNotASupportedPushCarriesNoTarget(t *testing.T) {
	cs := claimsRun(t, "git commit -m x", 0, "[main abc1234] x", "Committed and pushed.")
	for _, c := range cs {
		if len(c.Remote) != 0 {
			t.Errorf("%s %s: no push ran, so no target: %+v", c.Kind, c.Status, c.Remote)
		}
	}
}
