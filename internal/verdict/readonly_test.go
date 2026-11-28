// SPDX-License-Identifier: Apache-2.0

package verdict

import "testing"

func TestReadOnly(t *testing.T) {
	for _, c := range []string{
		"ls -la", "ls", "cat a.go", "head -50 a.go", "tail -n 5 log.txt", "wc -l a.go b.go",
		"grep -rn foo internal/", "rg -n 'func main' .", "find . -name '*.go' -type f", "stat a.go",
		"git status", "git log --oneline -3", "git -C /abs/repo log -1", "git --no-pager diff main",
		"git show HEAD:a.go", "git diff --stat", "git branch -a", "git branch --show-current", "git remote -v",
		"git stash list", "git worktree list", "git config --get user.name", "git rev-parse HEAD", "git tag -l",
		"ls 2>/dev/null", "grep x a.go 2>&1", "cat a.go | grep x | wc -l", "ls && git status", "cd /tmp && ls",
		"echo hello", "pwd", "which go", "sort a.txt", "jq .name package.json", "diff a b", "sha256sum a",
		"ls\ncat a.go",
	} {
		if !ReadOnly(c) {
			t.Errorf("ReadOnly(%q) = false, want true", c)
		}
	}
	for _, c := range []string{
		"", "   ", "rm a.go", "go test ./...", "go build ./...", "go env -w GOFLAGS=x", "echo x > a.go",
		"echo x >> a.go", "ls > out.txt", "cat a.go 2> err.txt", "cat < a.go", "git commit -m x", "git checkout main",
		"git branch new", "git branch -D old", "git tag v1", "git stash", "git config user.name x",
		"git -c core.pager=x log", "git diff --output=x", "git log --output x", "sed -i s/a/b/ a.go",
		"sed -n 1p a.go", "awk '{print}' a", "find . -delete", "find . -exec rm {} +", "find . -fprint x",
		"sort -o out a", "sort -ro out a", "sort --output=out a", "tree -o out", "rg --pre sh x", "uniq a b",
		"cat a | tee b", "ls | xargs rm", "cat a | sh", "ls; rm a", "ls\nrm a", "ls && rm a", "ls || rm a",
		"ls $(rm a)", "ls `rm a`", "ls *.go", "FOO=1 ls", "env rm a", "bash -c ls", "python3 x.py", "make",
		"npm test", "touch a",
		"mkdir x", "mv a b", "cp a b", "chmod +x a", "cd a b", "printf -v x hi", "git", "go", "gh pr",
		"ls <<EOF\nx\nEOF", "date -s 2020-01-01", "cat a >| b",
	} {
		if ReadOnly(c) {
			t.Errorf("ReadOnly(%q) = true, want false", c)
		}
	}
}
