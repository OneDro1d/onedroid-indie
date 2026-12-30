// SPDX-License-Identifier: Apache-2.0

package recorder

// notices.go: what a hook tells the person in the session, as Claude Code's systemMessage, which the agent does not get. An
// alert used to be a line in a file that nobody was told of.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// andNotice adds one more thing to say.
func andNotice(notice *string, more string) {
	if more != "" && *notice != "" {
		*notice += " "
	}
	*notice += more
}

var reToolName = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,80}$`)

// seenNotice says which credentials an event showed that no hook refused: each rule, or own key, once in a session, and none
// for a text that a person has marked as a false positive. A refusal says so itself. It is asked before as is written.
func seenNotice(s Store, session string, as []Alert) string {
	kind := func(a Alert) string { return a.RuleID + "\x00" + a.FingerprintName }
	said, judged := map[string]bool{}, map[string]bool{}
	open := slices.ContainsFunc(as, func(a Alert) bool { return !a.Blocked })
	if !open {
		return ""
	}
	before, _ := Alerts(s) // what cannot be read was not said
	for _, a := range before {
		if a.SessionID == session && !a.Blocked && a.Status != "false_positive" {
			said[kind(a)] = true
		}
		if a.Status == "false_positive" && a.ExcerptRedacted != "" {
			judged[kind(a)+"\x00"+a.ExcerptRedacted] = true
		}
	}
	var what []string
	for _, a := range as {
		if a.Blocked || said[kind(a)] || judged[kind(a)+"\x00"+a.ExcerptRedacted] {
			continue
		}
		said[kind(a)] = true
		name, tool := a.RuleID, "a tool"
		if a.FingerprintName != "" {
			name = "your key " + oneLine(a.FingerprintName)
		}
		if reToolName.MatchString(a.ToolName) {
			tool = a.ToolName
		}
		where := map[string]string{"prompt": "your prompt", "tool_input": "a call of " + tool, "tool_result": "the result of " + tool}[a.Source]
		what = append(what, name+" in "+where)
	}
	if len(what) == 0 {
		return ""
	}
	return "a credential was seen and not refused: " + strings.Join(what, ", ") + ". The agent has it now. `onedroid alerts` lists it. If it is real, replace it. " +
		"(Said once in a session for each kind.)"
}

// hooksNotice says which of the kit's hooks are gone from the settings file that `onedroid init --claude` put them in: ""
// when all are there, when the kit was not installed that way, or when the file cannot be read as Claude Code reads it.
func hooksNotice(s Store) string {
	var st installState
	b, err := os.ReadFile(statePath(s))
	if err != nil || json.Unmarshal(b, &st) != nil || !filepath.IsAbs(st.Settings) {
		return ""
	}
	raw, err := os.ReadFile(st.Settings)
	doc := map[string]any{}
	if err != nil || json.Unmarshal(raw, &doc) != nil {
		return ""
	}
	hooks, _ := doc["hooks"].(map[string]any)
	var gone []string
	refuse := false
	for _, ev := range ClaudeEvents {
		if groups, _ := hooks[ev].([]any); !hasOurs(groups) {
			gone = append(gone, ev)
			refuse = refuse || failClosed[ev]
		}
	}
	if len(gone) == 0 {
		return ""
	}
	which, effect := strings.Join(gone, ", "), "Those events are not recorded"
	if len(gone) == len(ClaudeEvents) {
		which = "every event"
	}
	if refuse {
		effect += ", and a pause or a registered key does not stop a call"
	}
	return "OneDroid's hooks for " + which + " are gone from " + st.Settings + ". " + effect + ". `onedroid init --claude` puts them back, and `onedroid uninstall --claude` ends this message."
}
