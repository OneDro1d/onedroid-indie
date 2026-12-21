// SPDX-License-Identifier: Apache-2.0

package witnesson

import "strings"

// goFlagDryRun reads one word as kubectl, helm and gh read --dry-run (Go flags): `--dry-run` alone (kubectl's and helm's
// default is client, gh's is true) or `--dry-run=client|server|true|...` asks not to change anything; `--dry-run=none` or
// `--dry-run=false` is a real run. A Go flag never takes the next word as its value, unlike npm's, so `--dry-run false`
// is a dry run here.
func goFlagDryRun(w string) bool {
	if w == "--dry-run" {
		return true
	}
	v, ok := strings.CutPrefix(w, "--dry-run=")
	if !ok {
		return false
	}
	v = strings.ToLower(v)
	return v != "none" && v != "false" && v != "0" && v != ""
}
