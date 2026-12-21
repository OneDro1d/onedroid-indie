// SPDX-License-Identifier: Apache-2.0

package witnesson

import (
	"strings"

	"github.com/OneDro1d/onedroid-indie/internal/shellcmd"
)

// This file only READS the text of a command. It names network tools and git's remote subcommands, because those are
// the commands it recognises; it never runs one (internal/egress/source_test.go lists it as read-only).

// cmdRule is a command prefix: the program and the words that follow it, then words that must appear later.
type cmdRule struct {
	key  string // as written: "gh release create", "buildctl ... push=true"
	kind Kind
	head []string
	tail []string
}

func parseRule(key string, kind Kind) cmdRule {
	r := cmdRule{key: key, kind: kind}
	words := strings.Fields(key)
	for i, w := range words {
		if w == "..." {
			r.head, r.tail = words[:i], words[i+1:]
			return r
		}
	}
	r.head = words
	return r
}

// gitPush is the rule that needs the repository: a push is a release by where it goes.
const gitPush = "git push"

var builtinRules = []cmdRule{
	parseRule("gh release create", KindRelease),
	parseRule(gitPush, KindRelease),
	parseRule("npm publish", KindRelease),
	parseRule("goreleaser release", KindRelease),
	parseRule("gh pr create", KindPR),
	parseRule("gh pr merge", KindPR),
	parseRule("kubectl apply", KindDeploy),
	parseRule("kubectl create", KindDeploy),
	parseRule("kubectl set image", KindDeploy),
	parseRule("kubectl rollout restart", KindDeploy),
	parseRule("helm install", KindDeploy),
	parseRule("helm upgrade", KindDeploy),
	parseRule("docker push", KindDeploy),
	parseRule("buildctl ... push=true", KindDeploy),
	parseRule("doctl apps create-deployment", KindDeploy),
	parseRule("az ... deploy", KindDeploy),
	parseRule("az deployment ... create", KindDeploy), // ARM/Bicep template deploys: group, sub, mg, tenant
	parseRule("az webapp up", KindDeploy),
}

// BashKind says what a Bash command made, and the prefix of it that says so (for the turn-end line). Every simple
// command of the line is read after its wrappers (sudo, env, timeout, nice, bash -c ...) are taken off, and the
// first one that counts decides: a && b, a; b and a | b count when any part does. A command that is a script, comes
// from a shell variable or is a redirect is not recognised.
func (c Config) BashKind(command string, repo RepoInfo) (Kind, string) {
	if strings.TrimSpace(command) == "" {
		return KindNone, ""
	}
	rules := c.commandRules()
	for _, cmd := range shellcmd.Parse(command) {
		if k, p := matchCommand(cmd.Words, rules, repo); k != KindNone {
			return k, p
		}
	}
	return KindNone, ""
}

// commandRules is the built-in list without what was removed, then what was added.
func (c Config) commandRules() []cmdRule {
	var out []cmdRule
	for _, r := range builtinRules {
		if !contains(c.Extra.RemoveCommands, r.key) {
			out = append(out, r)
		}
	}
	for _, r := range c.Extra.AddCommands {
		if r.Kind != KindNone && strings.TrimSpace(r.Match) != "" && !contains(c.Extra.RemoveCommands, r.Match) {
			out = append(out, parseRule(r.Match, r.Kind))
		}
	}
	return out
}

func matchCommand(words []string, rules []cmdRule, repo RepoInfo) (Kind, string) {
	for _, r := range rules {
		end, ok := matchRule(words, r)
		if !ok || isDryRun(r.key, words) {
			continue
		}
		if r.key == gitPush {
			if pushed, args := pushDestination(words[end:], repo); pushed {
				return r.kind, "git push" + joinArgs(args)
			}
			continue
		}
		if len(r.tail) > 0 {
			return r.kind, r.key
		}
		return r.kind, strings.Join(r.head, " ") + joinArgs(firstArg(words[end:]))
	}
	return KindNone, ""
}

// isDryRun: the command asks, in so many words, not to publish: `npm publish --dry-run` (or -n), `goreleaser release
// --snapshot`, `--skip=publish` (a list may hold it), `--skip publish`, `--skip-publish`. It makes nothing, as `git push
// --dry-run` does not. Only the rules named here read it; `az deployment … create --what-if` (-w) and `az webapp up
// --dryrun` are previews too.
func isDryRun(key string, words []string) bool {
	for i, w := range words {
		switch key {
		case "npm publish":
			// Not -n: that is npm's --no-yes. A bare --dry-run takes a following "false" as its value, as npm does.
			if w == "--dry-run=true" || (w == "--dry-run" && (i+1 >= len(words) || words[i+1] != "false")) {
				return true
			}
		case "goreleaser release":
			if w == "--snapshot" || w == "--skip-publish" {
				return true
			}
			list, isSkip := strings.CutPrefix(w, "--skip=")
			if w == "--skip" && i+1 < len(words) {
				list, isSkip = words[i+1], true
			}
			if isSkip && contains(strings.Split(list, ","), "publish") {
				return true
			}
		case "kubectl apply", "kubectl create", "kubectl set image", "kubectl rollout restart", "helm install", "helm upgrade", "gh pr create":
			if goFlagDryRun(w) { // a Go flag: --dry-run alone or =client|server|true; =none or =false is a real run
				return true
			}
		case "az deployment ... create":
			if w == "--what-if" || w == "-w" { // a preview; -c/--confirm-with-what-if deploys after the prompt
				return true
			}
		case "az webapp up":
			if w == "--dryrun" {
				return true
			}
		}
	}
	return false
}

// flagsWithArg are the options that sit between a program and its subcommand and take a value: git -C dir,
// kubectl -n ns, gh -R repo.
var flagsWithArg = map[string]bool{"-C": true, "-c": true, "-n": true, "-R": true, "--namespace": true, "--context": true,
	"--kubeconfig": true, "--repo": true, "--git-dir": true, "--work-tree": true}

// matchRule reads the program's name without its folder, skips options before the subcommand, then the rule's words,
// and last looks for the words after "..." anywhere later. end is where the rest of the arguments begin.
func matchRule(words []string, r cmdRule) (end int, ok bool) {
	if len(words) == 0 || len(r.head) == 0 || (words[0] != r.head[0] && baseName(words[0]) != r.head[0]) {
		return 0, false
	}
	i := 1
	if len(r.head) > 1 {
		i = skipOptions(words, i)
	}
	for _, h := range r.head[1:] {
		if i >= len(words) || words[i] != h {
			return 0, false
		}
		i++
	}
	for _, t := range r.tail {
		in := words[i:]
		if !strings.Contains(t, "=") {
			in = subcommandWords(in) // a plain word is a subcommand: `az webapp deploy`, never `--name deploy`
		}
		if !appears(in, t) {
			return 0, false
		}
	}
	return i, true
}

// subcommandWords are the rest of the command's subcommand path: after any options that lead (`terraform -chdir=x
// apply`), the words up to the next option.
func subcommandWords(words []string) []string {
	words = words[skipOptions(words, 0):]
	for i, w := range words {
		if strings.HasPrefix(w, "-") {
			return words[:i]
		}
	}
	return words
}

func baseName(w string) string { return w[strings.LastIndex(w, "/")+1:] }

func skipOptions(words []string, i int) int {
	for i < len(words) && strings.HasPrefix(words[i], "-") {
		if flagsWithArg[words[i]] {
			i++
		}
		i++
	}
	return i
}

// appears: a word equal to t, or, when t is key=value, a word that holds it (an option's value: type=image,push=true).
func appears(words []string, t string) bool {
	for _, w := range words {
		if w == t || (strings.Contains(t, "=") && strings.Contains(w, t)) {
			return true
		}
	}
	return false
}

// firstArg is the word right after the prefix when it is not an option, for the turn-end line: "gh release create
// v0.7.0". An option's value is never taken for it.
func firstArg(words []string) []string {
	if len(words) > 0 && !strings.HasPrefix(words[0], "-") {
		return words[:1]
	}
	return nil
}

// joinArgs puts the arguments after a prefix. A word that looks like an address with a login in it is not copied: the
// line is shown to people and kept in a record.
func joinArgs(args []string) string {
	var b strings.Builder
	for _, a := range args {
		if strings.Contains(a, "://") || strings.Contains(a, "@") {
			a = "<url>"
		}
		if len(a) > 80 {
			a = a[:80]
		}
		b.WriteString(" " + a)
	}
	return b.String()
}

// pushOpts are git push's options that take the next word as their value.
var pushOpts = map[string]bool{"-o": true, "--push-option": true, "--receive-pack": true, "--exec": true, "--repo": true}

// pushDestination reads what follows `git push` and says whether the push is a release: it pushes a tag, or its
// destination is the default branch. It also returns the arguments to show (remote and refspecs).
func pushDestination(args []string, repo RepoInfo) (bool, []string) {
	var tags, all, del, dry, repoGiven bool
	var pos []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--" || !strings.HasPrefix(a, "-"):
			pos = append(pos, a)
		case a == "--tags" || a == "--follow-tags":
			tags = true
		case a == "--all" || a == "--mirror":
			all = true
		case a == "--delete" || a == "-d":
			del = true
		case a == "--dry-run" || a == "-n":
			dry = true
		case strings.HasPrefix(a, "--repo="):
			repoGiven = true
		case pushOpts[a]:
			repoGiven = repoGiven || a == "--repo"
			i++
		}
	}
	if del || dry {
		return false, nil
	}
	remote := ""
	if !repoGiven && len(pos) > 0 {
		remote, pos = pos[0], pos[1:]
		if strings.Contains(remote, "$") {
			return false, nil // the remote is from a variable: the destination cannot be read
		}
	}
	shown := append([]string(nil), pos...)
	if remote != "" {
		shown = append([]string{remote}, shown...)
	}
	if tags || all {
		return true, shown
	}
	if len(pos) == 0 {
		return repo.DefaultBranch != "" && repo.CurrentBranch == repo.DefaultBranch, shown
	}
	for i := 0; i < len(pos); i++ {
		spec := pos[i]
		if spec == "tag" && i+1 < len(pos) {
			i++
			return true, shown
		}
		if refIsRelease(spec, repo) {
			return true, shown
		}
	}
	return false, nil
}

// refIsRelease reads one refspec: its destination is a tag or the default branch.
func refIsRelease(spec string, repo RepoInfo) bool {
	spec = strings.TrimPrefix(spec, "+")
	if strings.ContainsAny(spec, "$`(") {
		return false
	}
	dst := spec
	if i := strings.LastIndex(spec, ":"); i >= 0 {
		if i == 0 {
			return false // :main deletes
		}
		dst = spec[i+1:]
	}
	if dst == "HEAD" {
		dst = repo.CurrentBranch
	}
	switch {
	case strings.HasPrefix(dst, "refs/tags/"):
		return true
	case strings.HasPrefix(dst, "refs/heads/"):
		dst = strings.TrimPrefix(dst, "refs/heads/")
	case repo.Tags[dst]:
		return true
	}
	return dst != "" && dst == repo.DefaultBranch
}
