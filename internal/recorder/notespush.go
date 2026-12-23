// SPDX-License-Identifier: Apache-2.0

package recorder

import (
	"encoding/json"
	"errors"

	"github.com/OneDro1d/onedroid-indie/internal/witnesson"
)

// afterCall is what a call that ran changes in what was kept before it.
func afterCall(s Store, h payload) {
	keepClaimsWrite(s, h)
	dropNotesPush(s, h)
}

// dropNotesPush runs in the PostToolUse hook: a push that was noted as a release (witnessnote.go) is no release when it only
// carried the agent's own working files. Only now is it known what was pushed: git printed it. Any failure keeps the note.
func dropNotesPush(s Store, h payload) {
	defer func() {
		if r := recover(); r != nil {
			s.logError("witness-on push of session "+h.SessionID, errors.New("recovered from a panic"))
		}
	}()
	if h.ToolName != "Bash" {
		return
	}
	cmd, ok := BashCommand(h.ToolInput)
	if !ok {
		return
	}
	var out struct{ Stdout, Stderr string }
	if json.Unmarshal(h.ToolResponse, &out) != nil {
		return
	}
	cfg := WitnessConfig(s, cmd, h.Cwd)
	dirs := witnesson.CommandDirs(cmd, h.Cwd)
	if len(dirs) > maxCmdDirs {
		return
	}
	for _, d := range dirs { // the folder that made it a release, as witnessKind finds it
		if k, _ := cfg.BashKind(cmd, witnesson.ReadRepo(d)); k != witnesson.KindNone {
			if k == witnesson.KindRelease && cfg.OnlyWorkingFilesPushed(cmd, out.Stdout+"\n"+out.Stderr, d) {
				dropWitnessNote(s, h.SessionID, h.ToolUseID)
			}
			return
		}
	}
}
