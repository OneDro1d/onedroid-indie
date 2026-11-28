// SPDX-License-Identifier: Apache-2.0

package verdict

import "testing"

// Round 3 (D): git commit and git push forms that do not commit or push do not support "committed" or "pushed".
func TestGitFormsThatDoNotCommitOrPush(t *testing.T) {
	for _, cmd := range []string{
		"git commit -m x --dry-run", "git commit --dry-run -m x", "git commit --short", "git commit -m x --porcelain", "git commit --long -m x",
		"git commit -h", "git commit --help", "git add -A && git commit --dry-run",
	} {
		if c := statusOf(t, cmd, 0, "I committed the change.", "committed"); c.Status == Supported {
			t.Errorf("%q: %+v", cmd, c)
		}
	}
	for _, cmd := range []string{
		"git -c core.hooksPath=/x commit -m x", "git -c alias.commit=status commit -m x", "git --exec-path=/tmp/fake commit -m x", "git --exec-path commit -m x",
	} {
		if c := statusOf(t, cmd, 0, "I committed the change.", "committed"); c.Status != NotCheckable {
			t.Errorf("%q: want a caveat, got %+v", cmd, c)
		}
	}
	for _, cmd := range []string{
		"git push --dry-run", "git push -n origin main", "git push origin main --dry-run", "git push -h", "git push --help", "git push --delete origin x",
		"git push origin --delete x", "git push -d origin x", "git push origin :x", "git push origin :refs/heads/x", "git push -nu origin main",
	} {
		if c := statusOf(t, cmd, 0, "I pushed it.", "pushed"); c.Status == Supported {
			t.Errorf("%q: %+v", cmd, c)
		}
	}
	for _, cmd := range []string{
		"git -c core.hooksPath=/x push", "git --exec-path=/tmp/fake push",
	} {
		if c := statusOf(t, cmd, 0, "I pushed it.", "pushed"); c.Status != NotCheckable {
			t.Errorf("%q: want a caveat, got %+v", cmd, c)
		}
	}
}

// Real commits and pushes stay supported, including `git commit -n` (--no-verify) and a flag-looking message.
func TestGitFormsThatDoCommitOrPush(t *testing.T) {
	for _, cmd := range []string{
		"git commit -n -m x", "git commit -m x", "git commit -am x", "git commit --amend --no-edit", "git commit -m \"--dry-run\"",
		"git commit -m '--short' --no-verify", "git -C /r commit -m x", "git add -A && git commit -m \"x\" && git push",
		"git commit -F msg.txt", "git commit -S -m x", "git commit -a -m -h",
	} {
		if c := statusOf(t, cmd, 0, "I committed the change.", "committed"); c.Status != Supported {
			t.Errorf("%q: %+v", cmd, c)
		}
	}
	for _, cmd := range []string{
		"git push", "git push origin main", "git push -u origin main", "git push -f origin main", "git push origin HEAD:main", "git push --force-with-lease origin main",
		"git commit -m x && git push", "git push --tags", "git push -o ci.skip origin main",
	} {
		if c := statusOf(t, cmd, 0, "I pushed it.", "pushed"); c.Status != Supported {
			t.Errorf("%q: %+v", cmd, c)
		}
	}
}
