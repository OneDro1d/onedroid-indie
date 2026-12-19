// SPDX-License-Identifier: Apache-2.0

// Package ghclaims checks claims about remote state (a push, a pull request, a CI run) against GitHub, when the user
// turned the check on. It holds no network code of its own: every call goes through a post.API, so it is logged in the
// egress log like every other GitHub call of the kit.
package ghclaims

import (
	"strings"

	"github.com/OneDro1d/onedroid-indie/internal/post"
)

// Outcomes of a GitHub check.
const (
	Holds = "holds" // GitHub shows what the claim says
	Lacks = "lacks" // GitHub shows otherwise
)

// Result is GitHub's answer for one claim. Consulted is false when GitHub decided nothing (off, unreachable, nothing to
// ask): Why then starts "GitHub not consulted:" and says why. Why always names GitHub as its source.
type Result struct {
	Consulted bool
	Outcome   string
	Why       string
}

// Push is what a push claim says reached GitHub: the commit (full or a prefix) on the branch of the repository.
type Push struct {
	Repo, Branch, SHA string
}

func notConsulted(why string) Result { return Result{Why: "GitHub not consulted: " + why} }

func short(sha string) string {
	if len(sha) > 7 {
		return sha[:7]
	}
	return sha
}

// CheckPush asks GitHub whether the branch holds the commit. The branch at the commit, or past it with the commit in
// its history (someone pushed after), holds it. A branch GitHub does not have, a commit it does not have, or a branch
// that does not hold the commit lacks it. A call that fails for another reason decides nothing, and the line says so.
func CheckPush(api post.API, p Push) Result {
	switch {
	case p.Repo == "":
		return notConsulted("the push names no GitHub repository")
	case p.Branch == "":
		return notConsulted("the push names no branch")
	case p.SHA == "":
		return notConsulted("the push names no commit")
	}
	at, err := post.RemoteRef(api, p.Repo, p.Branch)
	if post.NotFound(err) {
		// Often merged and deleted since, or a repository the token cannot read: nothing this stop can prove.
		return notConsulted(p.Repo + " shows no branch " + p.Branch + " (gone, or not readable with this sign-in)")
	}
	if err != nil {
		return notConsulted(err.Error())
	}
	if strings.HasPrefix(at, p.SHA) || strings.HasPrefix(p.SHA, at) {
		return Result{Consulted: true, Outcome: Holds, Why: "GitHub: " + p.Branch + " is at " + short(at)}
	}
	status, err := post.Compare(api, p.Repo, p.SHA, at)
	if post.NotFound(err) {
		return Result{Consulted: true, Outcome: Lacks, Why: "GitHub: " + p.Repo + " has no commit " + short(p.SHA) +
			"; " + p.Branch + " is at " + short(at)}
	}
	if err != nil {
		return notConsulted(err.Error())
	}
	if status == "ahead" || status == "identical" {
		return Result{Consulted: true, Outcome: Holds, Why: "GitHub: " + p.Branch + " is at " + short(at) +
			", which includes " + short(p.SHA)}
	}
	return Result{Consulted: true, Outcome: Lacks, Why: "GitHub: " + p.Branch + " is at " + short(at) +
		", which does not include " + short(p.SHA)}
}
