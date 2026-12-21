// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"fmt"
	"io"
	"regexp"
	"strings"

	"github.com/OneDro1d/onedroid-indie/internal/recorder"
	"github.com/OneDro1d/onedroid-indie/internal/witnesson"
)

const witnessOnUsage = "usage: onedroid claims witness-on [add|remove release|pr|deploy|document [--command|--tool|--path] <command prefix|tool name|word|path>] [add|remove exclude <path>] [reset]"

var reWitnessWord = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

// witnessKindArg maps what a person types to a kind. "pr" is the kind "pull request".
var witnessKindArg = map[string]witnesson.Kind{"release": witnesson.KindRelease, "pr": witnesson.KindPR,
	"deploy": witnesson.KindDeploy, "document": witnesson.KindDoc}

// claimsWitnessOn shows or changes which turns the claim witness checks even when `claims remote` is off (PRODUCT.md B12,
// internal/witnesson):
//
//	onedroid claims witness-on                               the kinds, their commands and tools, the exclusions
//	onedroid claims witness-on add release make publish      a command prefix that makes a release (or pr, deploy)
//	onedroid claims witness-on add release publish_page      a tool name, or one word of one
//	onedroid claims witness-on add document .txt             an ending or a folder (reports/) that is a document
//	onedroid claims witness-on add exclude scratch/          a working file that is never a document
//	onedroid claims witness-on remove <the same forms>       a built-in or an added entry
//	onedroid claims witness-on reset                         every change dropped
//
// claimsToolsOrWitnessOn is the one dispatch line claimscmd.go keeps for both subcommands, so no line there moves and
// no PRODUCT.md cite of it goes stale. args[0] is "tools" or "witness-on".
func claimsToolsOrWitnessOn(s recorder.Store, args []string, stdout, stderr io.Writer) int {
	if args[0] != "tools" {
		return claimsWitnessOnOrFooter(s, args, stdout, stderr) // witness-on, footer (witnessfooter.go)
	}
	return claimsTools(s, args[1:], stdout, stderr)
}

func claimsWitnessOn(s recorder.Store, args []string, stdout, stderr io.Writer) int {
	fail := func(msg string) int {
		fmt.Fprintln(stderr, "onedroid claims witness-on: "+msg)
		return 2
	}
	switch {
	case len(args) == 0:
	case len(args) == 1 && args[0] == "reset":
		if err := recorder.SaveWitnessOn(s, witnesson.Extra{}); err != nil {
			fmt.Fprintln(stderr, "onedroid claims witness-on:", err)
			return 1
		}
	case args[0] == "add" || args[0] == "remove":
		e := recorder.LoadWitnessOn(s)
		if msg := changeWitnessOn(&e, args[0] == "add", args[1:]); msg != "" {
			return fail(msg)
		}
		if err := recorder.SaveWitnessOn(s, e); err != nil {
			fmt.Fprintln(stderr, "onedroid claims witness-on:", err)
			return 1
		}
	default:
		return fail(witnessOnUsage)
	}
	printWitnessOn(stdout, recorder.LoadWitnessOn(s))
	return 0
}

// changeWitnessOn applies one add or remove to e. It returns a one-line reason when the arguments are refused; e is then
// not to be saved.
func changeWitnessOn(e *witnesson.Extra, add bool, args []string) string {
	if len(args) == 0 {
		return witnessOnUsage
	}
	if args[0] == "exclude" {
		if len(args) != 2 {
			return "exclude takes one path: " + witnessOnUsage
		}
		if msg := validWitnessEntry(args[1]); msg != "" {
			return msg
		}
		return changeList(&e.AddExcluded, &e.RemoveExcluded, add, args[1], witnesson.BuiltinExcluded(), "an exclusion")
	}
	kind, ok := witnessKindArg[args[0]]
	if !ok {
		return fmt.Sprintf("%q is not a kind: release, pr, deploy or document", args[0])
	}
	rest, form := args[1:], ""
	if len(rest) > 0 && (rest[0] == "--command" || rest[0] == "--tool" || rest[0] == "--path") {
		form, rest = strings.TrimPrefix(rest[0], "--"), rest[1:]
	}
	entry := strings.Join(rest, " ")
	if strings.TrimSpace(entry) == "" {
		return witnessOnUsage
	}
	if msg := validWitnessEntry(entry); msg != "" {
		return msg
	}
	if form == "" {
		form = witnessForm(kind, entry)
	}
	switch form {
	case "path":
		if kind != witnesson.KindDoc {
			return "only a document has paths"
		}
		if strings.ContainsAny(entry, " \t") {
			return "a path is one word: an ending (.txt), a folder (reports/) or a file name"
		}
		return changeList(&e.AddPaths, &e.RemovePaths, add, entry, witnesson.BuiltinPaths(), "a path")
	case "tool":
		if !reWitnessWord.MatchString(entry) {
			return fmt.Sprintf("%q is not a tool name or a word of one (letters, digits, _ and -)", entry)
		}
		return changeRules(&e.AddTools, &e.RemoveTools, add, kind, entry, witnesson.BuiltinTools(), "a tool")
	}
	if len(strings.Fields(entry)) > 12 {
		return "a command prefix of more than 12 words"
	}
	return changeRules(&e.AddCommands, &e.RemoveCommands, add, kind, strings.Join(strings.Fields(entry), " "), witnesson.BuiltinCommands(), "a command")
}

// witnessForm says what an entry is when no flag says: a document's ending or folder is a path; one word of letters,
// digits, _ and - is a tool name (or a word of one); anything else is a command prefix.
func witnessForm(kind witnesson.Kind, entry string) string {
	switch {
	case kind == witnesson.KindDoc && !strings.ContainsAny(entry, " \t") &&
		(strings.HasPrefix(entry, ".") || strings.HasSuffix(entry, "/") || strings.Contains(entry, "/")):
		return "path"
	case reWitnessWord.MatchString(entry):
		return "tool"
	}
	return "command"
}

func validWitnessEntry(e string) string {
	if len(e) > 200 {
		return "an entry of more than 200 characters"
	}
	for _, r := range e {
		if r < 0x20 || r == 0x7f {
			return "an entry with a control character"
		}
	}
	return ""
}

// changeList is add or remove on a list of plain entries (paths, exclusions): adding what was removed undoes the
// removal; removing what was added drops it; removing a built-in puts it on the removed list.
func changeList(added, removed *[]string, add bool, entry string, builtin []string, what string) string {
	switch {
	case add && contains(*removed, entry):
		*removed = without(*removed, entry)
	case add && !contains(*added, entry) && !contains(builtin, entry):
		*added = append(*added, entry)
	case add && !contains(*added, entry):
		// a built-in that was never removed: nothing to add
	case !add && contains(*added, entry):
		*added = without(*added, entry)
	case !add && contains(builtin, entry) && !contains(*removed, entry):
		*removed = append(*removed, entry)
	case !add && contains(*removed, entry):
	default:
		return fmt.Sprintf("%q is not %s on the list", entry, what)
	}
	return ""
}

// changeRules is the same for command and tool rules, which carry a kind. A removal names an entry of that kind.
func changeRules(added *[]witnesson.Rule, removed *[]string, add bool, kind witnesson.Kind, entry string, builtin []witnesson.Rule, what string) string {
	isBuiltin := false
	for _, r := range builtin {
		if r.Match == entry && r.Kind == kind {
			isBuiltin = true
		}
	}
	idx := -1
	for i, r := range *added {
		if r.Match == entry && r.Kind == kind {
			idx = i
		}
	}
	switch {
	case add && contains(*removed, entry) && isBuiltin:
		*removed = without(*removed, entry)
	case add && idx < 0 && !isBuiltin:
		// the same text with another kind is replaced
		var keep []witnesson.Rule
		for _, r := range *added {
			if r.Match != entry {
				keep = append(keep, r)
			}
		}
		*added = append(keep, witnesson.Rule{Match: entry, Kind: kind})
	case add:
		// already there
	case idx >= 0:
		*added = append((*added)[:idx:idx], (*added)[idx+1:]...)
	case isBuiltin && !contains(*removed, entry):
		*removed = append(*removed, entry)
	case isBuiltin:
	default:
		return fmt.Sprintf("%q is not %s of kind %s on the list", entry, what, kind)
	}
	return ""
}

// printWitnessOn writes the rules in force: the built-ins without what was removed, then what was added.
func printWitnessOn(w io.Writer, e witnesson.Extra) {
	fmt.Fprintln(w, "A turn is checked by the claim witness, even when claims remote is off, if it made one of these calls (B12):")
	for _, k := range []witnesson.Kind{witnesson.KindRelease, witnesson.KindPR, witnesson.KindDeploy} {
		var cmds, tools []string
		for _, r := range witnesson.BuiltinCommands() {
			if r.Kind == k && !contains(e.RemoveCommands, r.Match) {
				cmds = append(cmds, r.Match)
			}
		}
		for _, r := range e.AddCommands {
			if r.Kind == k {
				cmds = append(cmds, r.Match)
			}
		}
		for _, r := range witnesson.BuiltinTools() {
			if r.Kind == k && !contains(e.RemoveTools, r.Match) {
				tools = append(tools, r.Match)
			}
		}
		for _, r := range e.AddTools {
			if r.Kind == k {
				tools = append(tools, r.Match)
			}
		}
		fmt.Fprintf(w, "  %s\n    Bash: %s\n    MCP tool names holding: %s\n", k, orNone(cmds), orNone(tools))
	}
	var docTools []string
	for _, r := range witnesson.BuiltinTools() {
		if r.Kind == witnesson.KindDoc && !contains(e.RemoveTools, r.Match) {
			docTools = append(docTools, r.Match)
		}
	}
	for _, r := range e.AddTools {
		if r.Kind == witnesson.KindDoc {
			docTools = append(docTools, r.Match)
		}
	}
	fmt.Fprintf(w, "  %s\n    Write, Edit, MultiEdit of: %s\n    Tools: %s\n", witnesson.KindDoc,
		orNone(withAdded(witnesson.BuiltinPaths(), e.AddPaths, e.RemovePaths)), orNone(docTools))
	fmt.Fprintln(w, "  Never a document (the agent's own working files, the session's claims files, and everything in Indie's home):")
	fmt.Fprintln(w, "    "+orNone(withAdded(witnesson.BuiltinExcluded(), e.AddExcluded, e.RemoveExcluded)))
	fmt.Fprintln(w, "  A git push counts when it pushes a tag or its destination is the repository's default branch; a dry run (git push --dry-run, npm publish --dry-run, goreleaser release --snapshot) never does.")
	changed := false
	line := func(label string, items []string) {
		if len(items) > 0 {
			if !changed {
				fmt.Fprintln(w, "Changed for this home. Undo one: onedroid claims witness-on remove <the same words>. Undo all: onedroid claims witness-on reset.")
				changed = true
			}
			fmt.Fprintf(w, "  %s: %s\n", label, strings.Join(items, "; "))
		}
	}
	rules := func(rs []witnesson.Rule) (out []string) {
		for _, r := range rs {
			out = append(out, string(r.Kind)+": "+r.Match)
		}
		return out
	}
	line("Added for this home (commands)", rules(e.AddCommands))
	line("Added for this home (tools)", rules(e.AddTools))
	line("Added for this home (document paths)", e.AddPaths)
	line("Added for this home (exclusions)", e.AddExcluded)
	line("Removed for this home (commands)", e.RemoveCommands)
	line("Removed for this home (tools)", e.RemoveTools)
	line("Removed for this home (document paths)", e.RemovePaths)
	line("Removed for this home (exclusions)", e.RemoveExcluded)
	if !changed {
		fmt.Fprintln(w, "These are the built-in rules. Change one: onedroid claims witness-on add|remove release|pr|deploy|document <command prefix|tool name|word|path>, or add|remove exclude <path>.")
	}
}

func orNone(l []string) string {
	if len(l) == 0 {
		return "(none)"
	}
	return strings.Join(l, ", ")
}

func withAdded(base, add, remove []string) []string {
	var out []string
	for _, b := range base {
		if !contains(remove, b) {
			out = append(out, b)
		}
	}
	return append(out, add...)
}
