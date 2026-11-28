// SPDX-License-Identifier: Apache-2.0

package verdict

import "testing"

// Found by the fifth check of #22, each run for real: git reads one modifier between % and a field (`%+GS`, `%-G?`,
// `% GK`), and for-each-ref reads `%(*signature…)` for the object a tag points at. Each made git run gpg, which the
// plain "%G" / "%(signature" text test missed.
func TestReadOnlyRefusesWhatTheFifthCheckOf22Ran(t *testing.T) {
	for _, c := range []string{
		"git log --format=%+GS -3", "git log '--format=%-G?' -3", "git log '--format=% GK' -3",
		"git log --pretty=tformat:%+GS -3", "git show -s --format=%+GS HEAD", "git rev-list --format=%+GK -3 HEAD",
		"git shortlog --format=%+GS -3 HEAD", "git for-each-ref '--format=%(*signature:grade)' refs/tags",
		"git for-each-ref '--format=%( signature)'",
	} {
		if ReadOnly(c) {
			t.Errorf("ReadOnly(%q) = true; git runs gpg for that signature field", c)
		}
	}
	for _, c := range []string{
		"git log --format='%+s %-b' -3", "git log '--format=%h %gs' -3", "git for-each-ref '--format=%(*objectname)'",
		"git log --grep=signature -3",
	} {
		if !ReadOnly(c) {
			t.Errorf("ReadOnly(%q) = false; it only reads", c)
		}
	}
}
