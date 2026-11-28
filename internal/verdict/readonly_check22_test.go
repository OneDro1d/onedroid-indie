// SPDX-License-Identifier: Apache-2.0

package verdict

import "testing"

// Found by the independent check of #22: ReadOnly listed the options that WRITE, so an option nobody listed got
// through, and so did an abbreviation git, sort and Go accept for a listed one. Each command here was run for real
// by the checker and changed a file or ran another program (or, for date and hostname, changes the machine). They
// must count as work: only the options known to be safe are read-only now.
func TestReadOnlyRefusesWhatTheCheckOf22Ran(t *testing.T) {
	for _, c := range []string{
		"git grep --open=rm needle",
		"git grep --open-files-in=rm needle",
		"git blame --output=bl.txt a.txt",
		"git rev-list --output=r.txt HEAD",
		"git shortlog --output=s.txt HEAD",
		"git whatchanged --i-still-use-this --output=w.txt -1",
		"git log --out=x.txt",
		"git diff --outp=x.diff",
		"sort --out=o1.txt a.txt",
		"sort --outp=o2.txt a.txt",
		"sort --compress-program=./c.sh -S 1K big.txt",
		"file -C -m mymagic",
		"tree -R -L 1 -H . t",
		"rg --hostname-bin=./host.sh --hyperlink-format=default needle",
		"rg -z needle",
		"rg --pre=./x.sh needle",
		"go env --w GOFLAGS=-count=1",
		"go env --u GOFLAGS",
		"go env -w GOFLAGS=-count=1",
		"go list -mod=mod ./...",
		"go list --mod=mod ./...",
		"go list -export -toolexec=./x.sh ./...",
		"date --se=2020-01-01",
		"date 010100002020",
		"hostname newname",
		"git -c core.pager=./x.sh log",
		"find . -fprint out.txt",
		"find . -delete",
	} {
		if ReadOnly(c) {
			t.Errorf("ReadOnly(%q) = true; it can change a file, run a program or change the machine", c)
		}
	}
	// What a turn that only looks around runs still reads as read-only (else every such turn is asked).
	for _, c := range []string{
		"ls -la", "cat a.go", "head -n 20 a.go", "tail -5 a.go", "wc -l a.go", "grep -rn needle .",
		"rg -n needle", "rg -i --hidden -g '*.go' needle", "find . -name '*.go' -type f", "sort -n a.txt",
		"sort -k2,2 -t, a.csv", "tree -L 2", "file a.go", "date", "date -u +%Y-%m-%d", "hostname",
		"git status", "git status -sb", "git log --oneline -5", "git log -n 3 --stat", "git diff --stat",
		"git diff --cached", "git show HEAD --name-only", "git grep -n needle", "git blame a.go",
		"git rev-parse --show-toplevel", "git -C /w log --oneline", "git branch --show-current",
		"cat a.go | grep x | wc -l", "ls 2>/dev/null",
	} {
		if !ReadOnly(c) {
			t.Errorf("ReadOnly(%q) = false; it only reads", c)
		}
	}
}

// Found by the second check of #22, each run for real: a `--` that is the VALUE of a reading option (`-e --`,
// `-name --`, `-f --`) ended the check, and the program read every later word as an option; and a glued-value prefix
// let bundled flags through (`git grep -nO<cmd>`: -n takes no value there; `tree -Lo`: tree takes -L's value from
// the next word and reads the rest as flags).
func TestReadOnlyRefusesWhatTheSecondCheckOf22Ran(t *testing.T) {
	for _, c := range []string{
		"git grep -nOrm needle",
		"git grep -nO./x.sh needle",
		"git grep -e -- -Orm",
		"git grep -e -- -O./x.sh",
		"rg -e -- --pre=./x.sh needle .",
		"rg --regexp -- --pre=./x.sh .",
		"rg -r -- --hostname-bin=./x.sh --hyperlink-format=default needle .",
		"rg -e -- -z needle .",
		"find . -name -- -o -delete",
		"find . -path -- -o -delete",
		"find . -name -- -o -fprint out.txt",
		"tree -Lo 1 out.txt .",
		"tree -Io x out.txt .",
		"tree -Po x out.txt .",
		"tree -I -- -o out.txt .",
		"go list -f -- -export -toolexec=./x.sh ./...",
		"go list -f -- -mod=mod ./...",
		"git log -- --output=x.txt",
		"sort -- -o x.txt",
	} {
		if ReadOnly(c) {
			t.Errorf("ReadOnly(%q) = true; it can change a file or run a program", c)
		}
	}
	for _, c := range []string{
		"git log -n5", "git log -n 5", "git log -5", "git diff -U3", "git log -p -U10", "git grep -C2 needle",
		"git grep -e needle", "git grep -eneedle", "git log -- a.go", "git diff HEAD -- a.go b.go",
		"rg -e needle .", "rg -g'*.go' needle", "tree -L 2", "tree -I node_modules", "find . -name '*.go'",
		"sort -k2,2 a.txt",
	} {
		if !ReadOnly(c) {
			t.Errorf("ReadOnly(%q) = false; it only reads", c)
		}
	}
}
