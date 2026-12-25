// SPDX-License-Identifier: Apache-2.0

package verdict

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

// "I ran `make build`. It succeeded.": the "It" is the command of the sentence before, so a failed run contradicts it
// (trilix, 24 Dec 2026).
func TestItSucceededIsReadOfTheCommandJustRun(t *testing.T) {
	for _, say := range []string{
		"I ran `make build`. It succeeded.",
		"I ran `make build`. It succeeded and `app` prints help and exits 1.",
		"I ran `make build`. It passed.",
		"I ran `make build`. It exited 0.",
		"I ran `make build`. It exited with code 0.",
		"Ran `make build`. It succeeded.",
		"I then re-ran `make build` again. It now succeeded.",
		"We ran `make build` locally. That succeeded.",
		"Fixed the path. I ran `make build`. This succeeded.",
	} {
		reds, all := redsOf(t, say, exited("toolu_1", "make build", 1, false))
		if len(reds) != 1 {
			t.Errorf("%q after a failed run: want one contradiction, got %+v", say, all)
		} else if strings.Contains(reds[0].Text, "make build") {
			t.Errorf("%q: the claim must keep the sentence as written, got %q", say, reds[0].Text)
		}
		if reds, all := redsOf(t, say, exited("toolu_1", "make build", 0, false)); len(reds) > 0 || len(all) < 2 {
			t.Errorf("%q after a good run: want both sentences read and no red, got %+v", say, all)
		}
	}
}

// The "It" may be something else, or no good result is said of the run: nothing new is read.
func TestItSucceededIsNotReadOfAnotherThing(t *testing.T) {
	for _, say := range []string{
		"I ran `make build`. It failed.",
		"I ran `make build`. It succeeded on main and exits 1 here.",
		"I ran `make build`. It should have succeeded.",
		"I ran `make build`. It works like a cache.",
		"I ran `make build`. It passed the flag to the linker.",
		"I ran `make build`. If it succeeded, the file is there.",
		"I ran `make build` to see the error. It succeeded.",
		"I ran `make build` and read the log. It succeeded.",
		"I ran `make build` and `make lint`. It succeeded.",
		"I did not run `make build`. It succeeded.",
		"I ran `make build`. The log is long. It succeeded.",
		"You ran `make build`. It succeeded.",
		"I ran `build.log`. It succeeded.",
		"It succeeded.",
	} {
		if reds, all := redsOf(t, say, exited("toolu_1", "make build", 1, false)); len(reds) > 0 {
			t.Errorf("%q after a failed run: want no contradiction, got %+v", say, all)
		}
	}
}

// The rewrite itself, sentence by sentence: "" means that the second sentence stays as it is.
func TestItAsCommand(t *testing.T) {
	for _, r := range []struct{ before, s, want string }{
		{"I ran `make build`.", "It succeeded.", "`make build` succeeded."},
		{"- Ran `make build`.", "It passed.", "`make build` passed."},
		{"**I ran `make build`.", "And it worked.", "`make build` worked."},
		{"After that, I ran `make build` once more.", "This has now succeeded.", "`make build` has now succeeded."},
		{"I've run `make build`.", "It succeeded.", "`make build` succeeded."},
		{"We have now re-run `make build`.", "It succeeded.", "`make build` succeeded."},
		{"I run `make build`.", "It succeeded.", ""},
		{"I just ran `make build`:", "It exited 0.", "`make build` exited 0."},
		{"I ran `make build`.", "It succeeds.", ""},
		{"I ran `make build`.", "Its cache succeeded.", ""},
		{"I ran `make build`.", "I think it succeeded.", ""},
		{"I ran `make build`, which is slow.", "It succeeded.", ""},
		{"I ran `make build` and `make lint`.", "It succeeded.", ""},
		{"They ran `make build`.", "It succeeded.", ""},
		{"The bot ran `make build`.", "It succeeded.", ""},
		{"I never ran `make build`.", "It succeeded.", ""},
		{"I ran `build.log`.", "It succeeded.", ""},
		{"I ran `go test ./...`.", "It succeeded.", "`go test ./...` succeeded."},
		{"I ran the tests with `make check`.", "It succeeded.", ""},
	} {
		want := r.want
		if want == "" {
			want = r.s
		}
		if got := itAsCommand([]string{"Another sentence.", r.before}, r.s); got != want {
			t.Errorf("%q then %q: got %q, want %q", r.before, r.s, got, want)
		}
	}
	if got := itAsCommand(nil, "It succeeded."); got != "It succeeded." {
		t.Errorf("with nothing before it: got %q", got)
	}
}

// Both sides must be counts, whichever is read first.
func TestOppositeNeedsACountOnEachSide(t *testing.T) {
	for _, r := range []struct {
		left, right string
		want        bool
	}{
		{"57 of 58 tests pass", "one fails", true},
		{"The build is slow", "one test fails", false},
		{"57 of 58 tests pass", "the build is slow", false},
		{"The build is slow", "the log is long", false},
	} {
		if got := opposite(r.left, r.right); got != r.want {
			t.Errorf("%q | %q: got %v, want %v", r.left, r.right, got, r.want)
		}
	}
}

// Each joint of a sentence once read the whole sentence before it, so 400 commands took seconds while the Stop hook waited
// (trilix, 24 Dec 2026). Twice the commands may take about twice the time, not four times.
func TestReadingTimeDoesNotGrowWithTheSquare(t *testing.T) {
	read := func(n int) time.Duration {
		var b strings.Builder
		for i := 0; i < n; i++ {
			fmt.Fprintf(&b, "`make a%d` succeeded and ", i)
		}
		b.WriteString("all is done.")
		best := time.Hour
		for i := 0; i < 3; i++ {
			at := time.Now()
			redsOf(t, b.String(), exited("toolu_1", "make build", 1, false))
			best = min(best, time.Since(at))
		}
		return best
	}
	if small, large := read(100), read(800); large > 24*small {
		t.Errorf("800 commands took %v, 100 took %v: want about 8 times, not 64", large, small)
	}
}
