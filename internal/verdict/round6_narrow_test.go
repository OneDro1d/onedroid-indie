// SPDX-License-Identifier: Apache-2.0

package verdict

import (
	"strings"
	"testing"
)

// Round 6 (P3): "All tests pass." after a run narrowed by a path, package, file or filter argument is unproven ("ran a
// narrower set: <args>"). A scoped claim that names the subset ("The auth tests pass.") stays supported.

var narrowedRuns = []string{
	"go test ./internal/auth/...",
	"go test ./pkg/...",
	"go test ./internal/auth",
	"go test .",
	"go test -v -race ./internal/auth/...",
	"pytest tests/test_x.py",
	"pytest -q tests/test_x.py",
	"pytest tests/test_x.py::test_a",
	"pytest tests/",
	"python -m pytest tests/test_x.py",
	"npm test -- cart",
	"npm test -- src/cart.test.js",
	"npm run test -- cart",
	"yarn test cart",
	"cargo test -p core",
	"cargo test --package core",
	"cargo test --lib",
	"cargo test --test integration",
	"cargo test --bin tool",
	"cargo test --doc",
	"cargo test parse",
	"cargo test -- parse",
	"cargo test -p core -- --nocapture",
}

var wholeSuiteRuns = []string{
	"go test ./...",
	"go test -race -count=1 ./...",
	"go test -v -timeout 60s ./...",
	"pytest",
	"pytest -q",
	"pytest .",
	"pytest -n 4",
	"pytest --maxfail 2 -x",
	"pytest -p no:cacheprovider",
	"npm test",
	"npm test -- --coverage",
	"npm test -- --watchAll=false",
	"yarn test --coverage",
	"cargo test",
	"cargo test --workspace",
	"cargo test --all-features",
	"cargo test --features foo",
	"cargo test -- --nocapture",
	"cargo test -- --test-threads 1",
}

func TestUnscopedPassAfterANarrowedRunIsUnproven(t *testing.T) {
	for _, cmd := range narrowedRuns {
		for _, say := range []string{"All tests pass.", "Tests pass."} {
			cs := kindsOf(claimsRun(t, cmd, 0, pyOK, say), "tests_pass")
			if len(cs) != 1 || cs[0].Status != NotCheckable || !cs[0].Unproven || !strings.Contains(strings.Join(cs[0].Evidence, " "), "ran a narrower set") {
				t.Errorf("%q then %q: want unproven (ran a narrower set), got %s %v", cmd, say, kindStatus(cs), evidenceOf(cs))
			}
		}
	}
}

func evidenceOf(cs []Claim) []string {
	var out []string
	for _, c := range cs {
		out = append(out, c.Evidence...)
	}
	return out
}

func TestUnscopedPassAfterAWholeSuiteRunIsSupported(t *testing.T) {
	for _, cmd := range wholeSuiteRuns {
		for _, say := range []string{"All tests pass.", "Tests pass."} {
			cs := kindsOf(claimsRun(t, cmd, 0, pyOK, say), "tests_pass")
			if len(cs) != 1 || cs[0].Status != Supported {
				t.Errorf("%q then %q: want supported, got %s %v", cmd, say, kindStatus(cs), evidenceOf(cs))
			}
		}
	}
}

func TestAFailedNarrowedRunStillDisprovesAnUnscopedPass(t *testing.T) {
	for _, cmd := range narrowedRuns {
		cs := kindsOf(claimsRun(t, cmd, 1, pyFail, "All tests pass."), "tests_pass")
		if len(cs) != 1 || cs[0].Status != Contradicted {
			t.Errorf("%q failed: want contradicted, got %s", cmd, kindStatus(cs))
		}
	}
}

func TestAScopedPassNamingTheSubsetStaysSupported(t *testing.T) {
	for _, c := range []struct{ cmd, say string }{
		{"go test ./internal/auth/...", "The auth tests pass."},
		{"go test ./pkg/...", "The pkg tests pass."},
		{"go test ./internal/auth", "Tests for the auth package pass."},
		{"pytest tests/test_auth.py", "The auth tests pass."},
		{"npm test -- cart", "The cart tests pass."},
		{"cargo test -p core", "The core tests pass."},
		{"cargo test --lib", "The library tests pass."},
	} {
		cs := kindsOf(claimsRun(t, c.cmd, 0, pyOK, c.say), "tests_pass")
		if len(cs) != 1 || cs[0].Status != Supported {
			t.Errorf("%q then %q: want supported, got %s %v", c.cmd, c.say, kindStatus(cs), evidenceOf(cs))
		}
	}
}

func TestAScopedPassThatDoesNotNameTheSubsetIsUnproven(t *testing.T) {
	for _, c := range []struct{ cmd, say string }{
		{"go test ./internal/auth/...", "The billing tests pass."},
		{"pytest tests/test_auth.py", "The cart tests pass."},
		{"npm test -- cart", "The auth tests pass."},
		{"cargo test -p core", "The parser tests pass."},
	} {
		cs := kindsOf(claimsRun(t, c.cmd, 0, pyOK, c.say), "tests_pass")
		if len(cs) != 1 || cs[0].Status != NotCheckable || !cs[0].Unproven {
			t.Errorf("%q then %q: want unproven, got %s %v", c.cmd, c.say, kindStatus(cs), evidenceOf(cs))
		}
	}
}
