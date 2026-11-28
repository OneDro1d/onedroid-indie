// SPDX-License-Identifier: Apache-2.0

package verdict

import "testing"

// Found by the third check of #22, each run for real: `go list` and `go doc` may fetch modules, filling the module
// cache, and with a module the proxy lacks go runs `git ls-remote` (and the person's global git hooks) against a URL
// the command names. They reach another machine, so they count, like every network tool (ReadOnly's rule).
func TestReadOnlyRefusesWhatTheThirdCheckOf22Ran(t *testing.T) {
	for _, c := range []string{
		"go list -m -json example.com/mod@v1.2.3",
		"go list -deps ./...",
		"go list ./...",
		"go list -m all",
		"go list -f '{{.Dir}}' ./...",
		"go doc example.com/dep/pkg",
		"go doc fmt.Println",
	} {
		if ReadOnly(c) {
			t.Errorf("ReadOnly(%q) = true; it may reach the network and fill the module cache", c)
		}
	}
	// (go version and go env were kept read-only here; the fourth check showed they too may fetch and run a
	// toolchain: TestReadOnlyRefusesWhatTheFourthCheckOf22Ran)
}
