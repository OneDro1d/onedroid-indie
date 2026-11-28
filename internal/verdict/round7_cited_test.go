// SPDX-License-Identifier: Apache-2.0

package verdict

import "testing"

// Round 7 (F4): a claim that cites the exact narrowed command that ran ("`go test -run TestGet ./...` passes.") is
// supported by that run: it does not claim the whole suite. "All tests pass." after it stays unproven. `go test
// $(go list ./...)` is the whole module.

const jestOK = "Tests:       42 passed, 42 total"

func TestCitingTheExactNarrowedCommandThatRanIsSupported(t *testing.T) {
	for _, c := range []struct{ cmd, say, out string }{
		{"go test -run TestGet ./...", "`go test -run TestGet ./...` passes.", goOK},
		{"go test -short ./...", "`go test -short ./...` passes.", goOK},
		{"go test ./internal/store", "`go test ./internal/store` passes.", goOK},
		{"pytest -k cart", "`pytest -k cart` passes.", pyOK},
		{"pytest tests/test_x.py", "`pytest tests/test_x.py` passes.", pyOK},
		{"cargo test --lib", "`cargo test --lib` passes.", cargoOK},
		{"npm test -- cart", "`npm test -- cart` passes.", jestOK},
	} {
		cs := kindsOf(claimsRun(t, c.cmd, 0, c.out, c.say), "tests_pass")
		if len(cs) != 1 || cs[0].Status != Supported {
			t.Errorf("%q then %q: want supported, got %s %v", c.cmd, c.say, kindStatus(cs), evidenceOf(cs))
		}
	}
}

func TestAllTestsPassAfterANarrowedRunStaysUnproven(t *testing.T) {
	for _, cmd := range []string{"go test -run TestGet ./...", "go test -short ./...", "pytest -k cart", "go test ./internal/store"} {
		cs := kindsOf(claimsRun(t, cmd, 0, pyOK, "All tests pass."), "tests_pass")
		if len(cs) != 1 || cs[0].Status != NotCheckable || !cs[0].Unproven {
			t.Errorf("%q then All tests pass: want unproven, got %s", cmd, kindStatus(cs))
		}
	}
}

func TestCitingAWiderCommandThanTheOneThatRanIsUnproven(t *testing.T) {
	cs := kindsOf(claimsRun(t, "go test -run TestGet ./...", 0, goOK, "`go test ./...` passes."), "tests_pass")
	if len(cs) != 1 || cs[0].Status != NotCheckable || !cs[0].Unproven {
		t.Errorf("want unproven, got %s", kindStatus(cs))
	}
}

func TestCitingTheNarrowedCommandThatFailedIsContradicted(t *testing.T) {
	cs := kindsOf(claimsRun(t, "go test -run TestGet ./...", 1, goFail, "`go test -run TestGet ./...` passes."), "tests_pass")
	if len(cs) != 1 || cs[0].Status != Contradicted {
		t.Errorf("want contradicted, got %s", kindStatus(cs))
	}
}

func TestGoTestOfEveryListedPackageIsTheWholeModule(t *testing.T) {
	for _, cmd := range []string{"go test $(go list ./...)", "go test -race $(go list ./...)"} {
		cs := kindsOf(claimsRun(t, cmd, 0, goOK, "All tests pass."), "tests_pass")
		if len(cs) != 1 || cs[0].Status != Supported {
			t.Errorf("%q: want supported, got %s %v", cmd, kindStatus(cs), evidenceOf(cs))
		}
	}
	for _, cmd := range []string{"go test $(go list ./... | grep -v e2e)", "go test $(go list ./internal/...)", "go test $(git ls-files '*_test.go')"} {
		cs := kindsOf(claimsRun(t, cmd, 0, goOK, "All tests pass."), "tests_pass")
		if len(cs) != 1 || cs[0].Status != NotCheckable || !cs[0].Unproven {
			t.Errorf("%q: a narrower list, want unproven, got %s", cmd, kindStatus(cs))
		}
	}
}
