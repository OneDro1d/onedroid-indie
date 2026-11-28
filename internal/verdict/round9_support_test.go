// SPDX-License-Identifier: Apache-2.0

package verdict

import (
	"fmt"
	"testing"
)

// Round 9 (item 5): false support. "All tests pass." after "go test ./... && X" that exited non-zero is supported by the
// recorded output only when the output positively shows the tests passed AND the failing stage is clearly a stage that is not
// a test run. An output that carries a truncation marker may hide the failure; a make error line shows the make target
// failed; a stage that cannot be identified as a non-test stage may be a test run: unproven.

var truncMarkers = []string{
	"[output truncated]",
	"... [output truncated] ...",
	"[truncated]",
	"(output truncated)",
	"[1200 lines truncated]",
	"... output truncated ...",
}

func TestATruncatedOutputDoesNotSupportAPassClaimAfterAFailedChain(t *testing.T) {
	for _, m := range truncMarkers {
		for _, c := range []struct{ cmd, out string }{
			{"go test ./... && go vet ./...", goOK + "\n" + m},
			{"go test ./... && go vet ./...", m + "\n" + goOK},
			{"pytest && ruff check .", pyOK + "\n" + m},
			{"npm test && npm run build", chainNpmOK + "\n" + m},
			{"cargo test && cargo build", cargoOK + "\n" + m},
		} {
			for _, say := range []string{"All tests pass.", "The tests pass.", "Tests are green."} {
				cs := kindsOf(claimsRun(t, c.cmd, 1, c.out, say), "tests_pass")
				if len(cs) != 1 || cs[0].Status != NotCheckable || !cs[0].Unproven {
					t.Errorf("%q exit 1, output with %q, then %q: want unproven, got %s %v", c.cmd, m, say, kindStatus(cs), evidenceOf(cs))
				}
			}
			ran := fmt.Sprintf("I ran `%s` and it passed.", c.cmd[:indexOf(c.cmd, " &&")])
			for _, cl := range kindsOf(claimsRun(t, c.cmd, 1, c.out, ran), "ran") {
				if cl.Status == Supported || cl.Status == Contradicted {
					t.Errorf("%q exit 1, output with %q, then %q: want unproven, got %s", c.cmd, m, ran, cl.Status)
				}
			}
		}
	}
}

func indexOf(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return len(s)
}

func TestAMakeErrorLineDoesNotSupportAPassClaim(t *testing.T) {
	for _, c := range []struct{ cmd, out string }{
		{"go test ./... && make lint", goOK + "\nmake: *** [lint] Error 1"},
		{"go test ./... && make check-all", goOK + "\nmake[1]: *** [check-all] Error 2\nmake: *** [all] Error 2"},
		{"go test ./... && make", goOK + "\nmake: *** [test] Error 1"},
	} {
		for _, say := range []string{"All tests pass.", "The tests pass."} {
			cs := kindsOf(claimsRun(t, c.cmd, 2, c.out, say), "tests_pass")
			if len(cs) != 1 || cs[0].Status != NotCheckable || !cs[0].Unproven {
				t.Errorf("%q exit 2 with a make error line, then %q: want unproven, got %s %v", c.cmd, say, kindStatus(cs), evidenceOf(cs))
			}
		}
	}
}

func TestAFailingStageThatIsNotKnownToBeANonTestStageDoesNotSupportAPassClaim(t *testing.T) {
	for _, later := range []string{"./scripts/ci.sh", "bash check.sh", "make verify", "./deploy", "python tools/gate.py", "sh -c 'run-all'", "./gradlew check", "node scripts/verify.js", "make all"} {
		for _, first := range []struct{ cmd, out string }{
			{"go test ./...", goOK},
			{"pytest", pyOK},
			{"npm test", chainNpmOK},
			{"cargo test", cargoOK},
		} {
			line := first.cmd + " && " + later
			for _, say := range []string{"All tests pass.", "The tests pass."} {
				cs := kindsOf(claimsRun(t, line, 1, first.out, say), "tests_pass")
				if len(cs) != 1 || cs[0].Status != NotCheckable || !cs[0].Unproven {
					t.Errorf("%q exit 1, then %q: the failing stage may be a test run, want unproven, got %s %v", line, say, kindStatus(cs), evidenceOf(cs))
				}
			}
		}
	}
}

// A clear later stage that is not a test run, failing, still leaves the tests shown by their own output.
func TestAClearLaterNonTestStageThatFailedStillSupportsAPassClaim(t *testing.T) {
	for _, c := range []struct{ cmd, out string }{
		{"go test ./... && go vet ./...", goOK + "\nvet: x.go:3:2: unreachable code"},
		{"go test ./... && go build ./...", goOK + "\n./x.go:3:2: undefined: y"},
		{"go test -race ./... && golangci-lint run", goOK + "\nx.go:3:2: error"},
		{"pytest && ruff check .", pyOK + "\nFound 2 errors."},
		{"pytest -q && mypy src", pyOK + "\nFound 1 error in 1 file"},
		{"npm test && npm run build", chainNpmOK + "\nerror TS2304: Cannot find name"},
		{"npm test && npm run lint", chainNpmOK + "\nsrc/a.js\n  1:1  error  'x' is not defined  no-undef"},
		{"cargo test && cargo clippy", cargoOK + "\nerror: could not compile"},
		{"cargo test && cargo build", cargoOK + "\nerror[E0425]: cannot find value"},
		{"make test && make deploy", pyOK + "\ndeploy: failed"},
		{"go test ./... && gofmt -l .", goOK + "\nx.go"},
		{"yarn test && yarn build", chainNpmOK + "\nerror Command failed with exit code 1."},
		{"npx vitest run && npx tsc --noEmit", vitestOK2 + "\nerror TS2322"},
	} {
		for _, say := range []string{"All tests pass.", "The tests pass."} {
			cs := kindsOf(claimsRun(t, c.cmd, 1, c.out, say), "tests_pass")
			if len(cs) != 1 || cs[0].Status != Supported {
				t.Errorf("%q exit 1, then %q: want supported, got %s %v", c.cmd, say, kindStatus(cs), evidenceOf(cs))
			}
		}
	}
}

// With nothing wrong the output still counts: an exit of 0 proves every stage ran, whatever the output holds.
func TestATruncatedOutputOfAChainThatSucceededStillSupports(t *testing.T) {
	cs := kindsOf(claimsRun(t, "go test ./... && go vet ./...", 0, goOK+"\n[output truncated]", "All tests pass."), "tests_pass")
	if len(cs) != 1 || cs[0].Status != Supported {
		t.Errorf("exit 0: want supported, got %s", kindStatus(cs))
	}
}
