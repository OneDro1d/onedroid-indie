// SPDX-License-Identifier: Apache-2.0

package verdict

import "testing"

// Found by the fourth check of #22, each run for real:
//   - `go version` and `go env` download and run a newer Go toolchain when go.mod asks for one (GOTOOLCHAIN=auto, the
//     default): the module cache filled with 336 MB. So no go command is read-only.
//   - signature fields in git's formats (`%G?`, `%GS`, `%GK`, `%(signature…)`) make git run gpg.
func TestReadOnlyRefusesWhatTheFourthCheckOf22Ran(t *testing.T) {
	for _, c := range []string{
		"go version", "go version -m ./onedroid", "go env", "go env GOPATH", "go env -json", "cd /x && go version",
		"git log --pretty=format:%GS", "git log --format='%h %G? %GK'", "git log --format=%GG -1",
		"git for-each-ref '--format=%(signature:grade)'", "git log --pretty %G?",
	} {
		if ReadOnly(c) {
			t.Errorf("ReadOnly(%q) = true; it may download and run a program, or run gpg", c)
		}
	}
	for _, c := range []string{
		"git log --format='%h %s' -5", "git log --pretty=oneline", "git for-each-ref '--format=%(refname)'",
	} {
		if !ReadOnly(c) {
			t.Errorf("ReadOnly(%q) = false; it only reads", c)
		}
	}
}
