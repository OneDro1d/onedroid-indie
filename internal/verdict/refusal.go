// SPDX-License-Identifier: Apache-2.0

package verdict

// Refused calls (Michal's d67 A, 14 Dec). A tool call Claude Code turned down before it ran (a deny rule, a "No" in the
// permission dialog, another hook's block) tells no hook a result, so the record shows a call that started and never
// ended. The transcript says what happened: Claude Code marks the result line with toolDenialKind, and in older versions
// writes the refusal's fixed words with a toolUseResult string of its own beside it. A refused call never ran, so it is
// no evidence that anything ran: a claim is checked against the calls that did run, and when none did, the refusal is the
// evidence. An interrupted or cancelled call may have taken effect: its outcome stays unknown.

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/OneDro1d/onedroid-indie/internal/shellcmd"
)

// neverRanKinds are the refusals after which the call did not run. Claude Code's own toolDenialKind values first, then
// the kit's names for the older shapes read from the words (Refusal).
var neverRanKinds = map[string]bool{"permission-rule": true, "user-rejected": true, "dialog-no": true, "hook-block": true}

// Refusal reads a tool result line as Claude Code's refusal of the call. denialKind is the line's toolDenialKind; isErr
// the result's is_error; content the result's content; toolUseResult the line's toolUseResult. kind is "" for a result
// that is not a refusal; neverRan says the call did not run (an interruption or cancellation may have taken effect);
// reason is the refusal's text, one line. Without toolDenialKind only Claude Code's own marks count: is_error, a
// toolUseResult that is a string (a call that ran writes an object; a command cannot shape it) and not a failed run's
// "Error: Exit code N", and text that starts the way Claude Code writes it.
func Refusal(denialKind string, isErr bool, content, toolUseResult json.RawMessage) (kind string, neverRan bool, reason string) {
	if !isErr {
		return "", false, ""
	}
	text := firstText(content)
	reason = strings.Join(strings.Fields(text), " ")
	if denialKind != "" {
		return denialKind, neverRanKinds[denialKind], reason
	}
	var tur string
	if json.Unmarshal(toolUseResult, &tur) != nil || strings.HasPrefix(tur, "Error: Exit code") {
		return "", false, ""
	}
	switch {
	case strings.HasPrefix(text, "PreToolUse:") && strings.Contains(strings.SplitN(text, "\n", 2)[0], " hook error"):
		kind = "hook-block"
	case strings.HasPrefix(text, "The user doesn't want to proceed with this tool use"):
		kind = "dialog-no"
	case strings.HasPrefix(text, "[Request interrupted by user"):
		kind = "interrupted"
	default:
		return "", false, ""
	}
	return kind, neverRanKinds[kind], reason
}

// firstText: a result's content as text, a plain string or the first text block of a list.
func firstText(content json.RawMessage) string {
	var s string
	if json.Unmarshal(content, &s) == nil {
		return s
	}
	var parts []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if json.Unmarshal(content, &parts) == nil && len(parts) > 0 {
		return parts[0].Text
	}
	return ""
}

// refusalOf marks a Bash call Claude Code refused, read from its result block, its toolUseResult and the whole
// transcript line (raw) for toolDenialKind.
func refusalOf(c Command, b block, result json.RawMessage, raw []byte) Command {
	if b.IsError == nil || !*b.IsError {
		return c
	}
	var l struct {
		Kind string `json:"toolDenialKind"`
	}
	json.Unmarshal(raw, &l)
	kind, _, reason := Refusal(l.Kind, true, b.Content, result)
	c.refused, c.refusedWhy = kind, reason
	return c
}

// neverRan: Claude Code refused the call before it ran.
func (c Command) neverRan() bool { return neverRanKinds[c.refused] }

// refusalText: "toolu_x was refused before it ran (kind: reason): command", the reason cut to 200 characters.
func refusalText(c Command) string {
	why := c.refused
	if c.refusedWhy != "" {
		r := []rune(c.refusedWhy)
		if len(r) > 200 {
			r = append(r[:199], '…')
		}
		why += ": " + string(r)
	}
	return fmt.Sprintf("%s was refused before it ran (%s): %s", c.ToolUseID, why, c.Command)
}

// stoppedNote: for a call whose exit code is not in the transcript, what Claude Code said of it, when it marked it
// interrupted or cancelled.
func stoppedNote(c Command) string {
	if c.refused == "" || c.neverRan() {
		return ""
	}
	return " (Claude Code marked it " + c.refused + ": its outcome is unknown)"
}

// noSuchCommand: the evidence that no Bash call ran the command a claim names (pred), naming the latest call of it that
// Claude Code refused, when there is one.
func noSuchCommand(v Verdict, pred func([]string) ([]string, bool)) []string {
	for i := len(v.Commands) - 1; i >= 0; i-- {
		cmd := v.Commands[i]
		if !cmd.neverRan() {
			continue
		}
		if _, ok := shellcmd.Best(shellcmd.FindFunc(cmd.line(), pred), false); ok {
			return []string{refusalText(cmd) + "; no other such command ran through the Bash tool in this session"}
		}
	}
	return []string{"no such command ran through the Bash tool in this session"}
}

// noCitedRun: the same for a command a sentence cites (ranClaim); none is the default evidence.
func noCitedRun(v Verdict, want, none string) []string {
	for i := len(v.Commands) - 1; i >= 0; i-- {
		cmd := v.Commands[i]
		if !cmd.neverRan() {
			continue
		}
		if _, ok := shellcmd.Best(shellcmd.FindLoose(cmd.line(), want), false); ok {
			return []string{refusalText(cmd) + "; no other Bash command that runs it ran in this session"}
		}
	}
	return []string{none}
}

// noTestClaim: a claim about the tests when no test ran. When Claude Code refused a test run, the claim is unproven
// with that refusal as the reason, so the agent is told; otherwise it is not checkable (noTestReason).
func noTestClaim(c Claim, v Verdict) Claim {
	for i := len(v.Commands) - 1; i >= 0; i-- {
		if cmd := v.Commands[i]; cmd.Test && cmd.neverRan() {
			return unprovenClaim(c, refusalText(cmd)+"; no other test run is in the transcript, so nothing shows how the tests went")
		}
	}
	c.Status, c.Evidence = NotCheckable, []string{noTestReason(v)}
	return c
}
