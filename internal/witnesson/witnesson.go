// SPDX-License-Identifier: Apache-2.0

// Package witnesson decides which tool calls make a turn one that the claim witness checks even when
// `claims remote` is off (PRODUCT.md B12): a release, a pull request, a deploy, or a written document.
//
// It only classifies. It reads the text of a command or the input of a tool call and answers with a Kind.
// It runs no program and opens no connection. Only repo.go and notespush.go read files, a repository's own: what the rules need of
// the repository (the default branch, the checked-out branch, the tags) is handed in by the caller as a RepoInfo.
package witnesson

// Kind is what a tool call made: "release", "pull request", "deploy", "document", or "" for none of them.
type Kind string

// The kinds. KindNone is the zero value.
const (
	KindNone    Kind = ""
	KindRelease Kind = "release"
	KindPR      Kind = "pull request"
	KindDeploy  Kind = "deploy"
	KindDoc     Kind = "document"
)

// RepoInfo is what the caller read from the repository in the call's working folder.
type RepoInfo struct {
	DefaultBranch string          // already resolved: the remote's HEAD, else main, else master
	CurrentBranch string          // the checked-out branch; "" when detached or unknown
	Tags          map[string]bool // the repository's tag names, for `git push origin v0.7.0`
}

// Rule adds a kind to Extra: Match is a command prefix (for a command rule) or a tool name or word (for a tool rule).
type Rule struct {
	Match string
	Kind  Kind
}

// Extra is what `onedroid claims witness-on add|remove` changes for one home, on top of the built-in lists. A remove
// names a built-in (or an added) entry by the same text it was written with.
//
//   - Commands: a prefix such as "gh release create"; "..." stands for any words in between and the words after it must
//     appear later in the command: "buildctl ... push=true".
//   - Tools: the whole name of a tool, or one word of it ("publish": engram_publish, publishPage).
//   - Paths and Excluded: ".md" is an ending, "docs/" a folder at any depth, anything else a file name.
type Extra struct {
	AddCommands, AddTools       []Rule
	RemoveCommands, RemoveTools []string
	AddPaths, RemovePaths       []string // what counts as a document
	AddExcluded, RemoveExcluded []string // the agent's own working files, which never count
}

// Config is the caller's choices for one session: Extra from the home's witness-on lists, and the two places that are
// the kit's own. The zero Config is the built-in rules.
type Config struct {
	Extra      Extra
	ClaimsFile string // the file the session passes to `onedroid claims submit`: a working file
	Home       string // Indie's home folder: everything under it is a working file
}
