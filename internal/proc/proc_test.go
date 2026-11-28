package proc

import (
	"testing"
)

func TestGitAmend(t *testing.T) {
	for _, c := range []struct {
		lines        []string
		amend, found bool
	}{
		{[]string{"sh .git/hooks/prepare-commit-msg .git/COMMIT_EDITMSG message", `"C:\Program Files\Git\mingw64\bin\git.exe" commit -q --amend -m "amended msg"`}, true, true},
		{[]string{"/usr/bin/git commit -m x"}, false, true},
		{[]string{"git -c a=b commit --amend --no-edit"}, true, true},
		{[]string{`bash -c "git commit --amend"`}, false, false}, // not a git process
		{[]string{"git rebase -i HEAD~2"}, false, false},
		{nil, false, false},
	} {
		a, f := GitAmend(c.lines)
		if a != c.amend || f != c.found {
			t.Errorf("%q: amend=%v found=%v", c.lines, a, f)
		}
	}
}

// The word --amend inside a message is not an amend (review 26 Oct, bug 4): Linux argv is
// NUL-separated and a message is one argument; the value of -m, -F, -c and -C is skipped,
// and nothing after -- is an option.
func TestGitAmendMessageMentionsAmend(t *testing.T) {
	for _, c := range []struct {
		line         string
		amend, found bool
	}{
		{"git\x00commit\x00-m\x00docs: mention --amend\x00", false, true},
		{"/usr/bin/git\x00commit\x00-q\x00-m\x00--amend", false, true},
		{"git\x00commit\x00-F\x00--amend", false, true},
		{"git\x00commit\x00--\x00--amend", false, true},
		{"git\x00-C\x00commit\x00commit\x00--amend\x00--no-edit", true, true},
		{"git\x00commit\x00--amend\x00-m\x00x", true, true},
		{`git commit -m "docs: mention --amend"`, false, true},
	} {
		a, f := GitAmend([]string{c.line})
		if a != c.amend || f != c.found {
			t.Errorf("%q: amend=%v found=%v, want %v %v", c.line, a, f, c.amend, c.found)
		}
	}
}

// macOS has no /proc: the command lines come from `ps -o args=`, which joins argv with spaces
// and drops the quotes, so `git commit -m "docs: mention --amend"` reads as separate words. The
// message git is committing tells where a -m value ends (found on the first macOS CI run).
func TestGitAmendMessageSpaceJoined(t *testing.T) {
	for _, c := range []struct {
		line, msg    string
		amend, found bool
	}{
		{"git commit -q -m docs: mention --amend in the guide", "docs: mention --amend in the guide\n", false, true},
		{"git commit --amend -m docs: mention --amend in the guide", "docs: mention --amend in the guide\n", true, true},
		{"git commit -m fix --amend", "fix\n", true, true},
		{"git commit -m amend the --amend note --amend", "amend the --amend note\n", true, true},
		{"git commit -m a  b -m --amend   c", "a b\n\n--amend c\n", false, true},
		{"git commit --message=see --amend", "see --amend\n", false, true},
		{"git commit -mquick --amend fix", "quick --amend fix\n", false, true},
		// a message that is not on the command line (from -F or an editor) changes nothing
		{"git commit -F msg.txt --amend", "words --amend\n", true, true},
		{"git commit -q -m x", "", false, true},
		// NUL-separated argv is read as before, whatever the message
		{"git\x00commit\x00-m\x00docs: mention --amend\x00", "docs: mention --amend\n", false, true},
		{`git commit -m "docs: mention --amend"`, "docs: mention --amend\n", false, true},
	} {
		a, f := GitAmendMessage([]string{c.line}, c.msg)
		if a != c.amend || f != c.found {
			t.Errorf("%q with message %q: amend=%v found=%v, want %v %v", c.line, c.msg, a, f, c.amend, c.found)
		}
	}
}

func TestAncestorsReadable(t *testing.T) {
	// The test binary's parent is go test (or a shell): something must be read.
	if a := Ancestors(3); len(a) == 0 || a[0] == "" {
		t.Errorf("Ancestors = %q", a)
	}
}
