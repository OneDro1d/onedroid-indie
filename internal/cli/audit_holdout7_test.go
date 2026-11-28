// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"testing"

	"github.com/OneDro1d/onedroid-indie/internal/verdict"
)

// Private holdouts for the 12th check (withheld from the checker; commit after a PASS).
func TestHoldout7ChangesFolder(t *testing.T) {
	for _, c := range []string{
		`$'\x63d' sub`, `"c"d sub`, `builtin "cd" sub`, `\pushd sub`, `'.' x.sh`, `eva""l x`, `PATH=x $c sub`,
		`! "cd" sub`, `case x in x) "cd" sub;; esac`, `while false; do :; done; c\d sub`, `echo a|"cd" sub`,
		"echo a\n\"cd\" sub", `arr=(cd); ${arr[0]} sub`, `"${X:-cd}" sub`, `{ c\d sub; }`, `>x "cd" sub`,
	} {
		if !verdict.ChangesFolder(c) {
			t.Errorf("%q is not seen as a call that may change folder", c)
		}
	}
	for _, c := range []string{
		`npm run build`, `git commit -m "fix: cd into dir"`, `sed -i 's/a/b/' f`, `awk '{print $1}' f`,
		`find . -name '*.go'`, `cat <<'EOF' > f` + "\nx\nEOF", `go test -run 'TestX' ./...`, `python3 -c 'print(1)'`,
	} {
		if verdict.ChangesFolder(c) {
			t.Logf("false positive (honest 🟠 cost only): %q", c)
		}
	}
}
