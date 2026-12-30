// SPDX-License-Identifier: Apache-2.0

package ui

import (
	"strings"
	"testing"

	"github.com/OneDro1d/onedroid-indie/internal/checkpoint"
)

// The session page shows a damaged checkpoint as `onedroid checkpoints` does, and offers no command that would be refused.
func TestThePageSaysThatACheckpointIsDamaged(t *testing.T) {
	good := strings.Repeat("0123456789abcdef", 3)[:40]
	same := func(s string) string { return s }
	for commit, want := range map[string][2]string{
		good:           {good[:12], "onedroid restore s <file or folder> --at 3"},
		"abc":          {"(damaged)", "not possible: damaged"},
		"--output=PWN": {"(damaged)", "not possible: damaged"},
	} {
		r := checkpointView(checkpoint.Checkpoint{SessionID: "s", N: 3, Commit: commit}, same)
		if r.Commit != want[0] || r.Restore != want[1] {
			t.Errorf("%q: commit %q, restore %q", commit, r.Commit, r.Restore)
		}
	}
}
