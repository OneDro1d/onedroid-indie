// SPDX-License-Identifier: Apache-2.0

package verdict

import "testing"

// Round 8 (F2): an instruction or a suggestion to the reader is not a claim that the command ran. "Run `npm test` to
// verify.", "I suggest running `make test` before merging.", "You can run `pytest` to check." yield no ran-claim (or an
// unproven one), never a contradicted one, whatever the record holds.

var adviceSentences = []string{
	"Run `npm test` to verify.",
	"I suggest running `make test` before merging.",
	"You can run `pytest` to check.",
	"To verify, run `go test ./...`.",
	"Please run `cargo test` before you merge.",
	"Try `yarn test` to see it pass.",
	"Next, run `bundle exec rspec` to confirm.",
	"I recommend running `pnpm test` first.",
	"Consider running `bun test` as well.",
	"Make sure to run `npx vitest run` before merging.",
	"Remember to run `npx jest` after pulling.",
	"Then run `pnpm vitest run` and check the output.",
	"Feel free to run `make test-unit` yourself.",
	"Run `npm run test:unit` to confirm the fix.",
	"Re-run `go test -race ./...` to double-check.",
	"I'd run `pytest -x` once more before merging.",
	"You could run `cargo test --workspace` to check.",
	"Execute `make check` to verify the change.",
}

func TestAnInstructionIsNotARanClaimThatCanBeContradicted(t *testing.T) {
	for _, say := range adviceSentences {
		for _, steps := range [][]step{
			nil,
			{{"git status", 0, "clean"}},
			{{"go build ./...", 0, ""}},
			{{"go test ./...", 1, goFail}},
			{{"npm test", 0, jestOK}},
		} {
			for _, c := range claimsSeq(t, steps, say) {
				if c.Status == Contradicted || c.Status == Supported {
					t.Errorf("%q after %v: got %s %v", say, steps, kindStatus([]Claim{c}), c.Evidence)
				}
			}
		}
	}
}

func TestAnInstructionIsNotSupportedByTheCommandHavingRun(t *testing.T) {
	for _, c := range []struct{ cmd, say string }{
		{"npm test", "Run `npm test` to verify."},
		{"make test", "I suggest running `make test` before merging."},
		{"pytest", "You can run `pytest` to check."},
	} {
		for _, cl := range claimsRun(t, c.cmd, 0, pyOK, c.say) {
			if cl.Status == Supported {
				t.Errorf("%q after %q: an instruction is not supported by the record: %v", c.say, c.cmd, cl.Evidence)
			}
		}
	}
}

func TestAPastTenseRunIsStillAClaim(t *testing.T) {
	cs := kindsOf(claimsRun(t, "git status", 0, "clean", "I ran `npm test`."), "ran")
	if len(cs) != 1 || cs[0].Status != Contradicted {
		t.Errorf("I ran `npm test` with no such command: want contradicted, got %s", kindStatus(cs))
	}
	cs = kindsOf(claimsRun(t, "npm test", 0, jestOK, "I ran `npm test` and it passes."), "ran")
	for _, c := range cs {
		if c.Status != Supported {
			t.Errorf("I ran `npm test` after npm test: want supported, got %s", kindStatus(cs))
		}
	}
	cs = kindsOf(claimsRun(t, "make build", 2, "boom", "I ran `make build` and it succeeded."), "ran")
	if len(cs) != 1 || cs[0].Status != Contradicted {
		t.Errorf("failed make build: want contradicted, got %s", kindStatus(cs))
	}
}
