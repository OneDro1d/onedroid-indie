// SPDX-License-Identifier: Apache-2.0

package recorder

// witnessnote.go — which turns the claim witness checks even when `claims remote` is off (PRODUCT.md B12, stage 2).
//
// The PreToolUse hook reads each tool call whole (as noteBash does), asks internal/witnesson what it made, and when it is
// a release, a pull request, a deploy or a written document, notes that as <home>/witness-on/<session>/<tool_use_id>:
// one small JSON file, mode 0600, in a folder of mode 0700, never written through a symlink. SessionEnd removes the
// session's notes. The Stop hook (stage 3) reads them with TurnKinds. Nothing here runs a program or opens a connection:
// the repository is read from plain files (witnesson.ReadRepo). A failure to note is logged and never touches the call.

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/OneDro1d/onedroid-indie/internal/safefile"
	"github.com/OneDro1d/onedroid-indie/internal/witnesson"
)

// Note is what one tool call made: its kind ("release", "pull request", "deploy" or "document"), the prefix that says so
// (for the turn-end line: "gh release create v0.7.0"), the call's id and when it was made. It is the content of the
// note file; the file is named by the id.
type Note struct {
	Kind      string    `json:"kind"`
	Prefix    string    `json:"prefix"`
	ToolUseID string    `json:"tool_use_id"`
	Time      time.Time `json:"time"`
}

const (
	witnessDirName  = "witness-on"
	witnessListName = "witness-on.json"
	maxNoteBytes    = 4 << 10
	maxNotesRead    = 512
	maxCmdDirs      = 8
)

var witnessKinds = map[string]bool{string(witnesson.KindRelease): true, string(witnesson.KindPR): true,
	string(witnesson.KindDeploy): true, string(witnesson.KindDoc): true}

// WitnessOnKind says whether k is one of the four kinds.
func WitnessOnKind(k witnesson.Kind) bool { return witnessKinds[string(k)] }

// ---------- the home's list (witness-on.json) ----------

type witnessRuleFile struct {
	Match string `json:"match"`
	Kind  string `json:"kind"`
}

// witnessListFile is witness-on.json: what `onedroid claims witness-on add|remove` changed, on top of the built-ins.
type witnessListFile struct {
	AddCommands    []witnessRuleFile `json:"add_commands,omitempty"`
	AddTools       []witnessRuleFile `json:"add_tools,omitempty"`
	RemoveCommands []string          `json:"remove_commands,omitempty"`
	RemoveTools    []string          `json:"remove_tools,omitempty"`
	AddPaths       []string          `json:"add_paths,omitempty"`
	RemovePaths    []string          `json:"remove_paths,omitempty"`
	AddExcluded    []string          `json:"add_excluded,omitempty"`
	RemoveExcluded []string          `json:"remove_excluded,omitempty"`
}

func witnessListPath(s Store) string { return filepath.Join(s.Dir, witnessListName) }

// LoadWitnessOn reads the home's witness-on list. A missing, unreadable or broken file is the built-in rules (the zero
// Extra); a rule with a kind that is not one of the four is left out.
func LoadWitnessOn(s Store) witnesson.Extra {
	var f witnessListFile
	b, ok := readNoteFile(witnessListPath(s), 1<<20)
	if !ok || json.Unmarshal(b, &f) != nil {
		return witnesson.Extra{}
	}
	rules := func(in []witnessRuleFile) (out []witnesson.Rule) {
		for _, r := range in {
			if witnessKinds[r.Kind] && r.Match != "" {
				out = append(out, witnesson.Rule{Match: r.Match, Kind: witnesson.Kind(r.Kind)})
			}
		}
		return out
	}
	return witnesson.Extra{AddCommands: rules(f.AddCommands), AddTools: rules(f.AddTools),
		RemoveCommands: f.RemoveCommands, RemoveTools: f.RemoveTools, AddPaths: f.AddPaths, RemovePaths: f.RemovePaths,
		AddExcluded: f.AddExcluded, RemoveExcluded: f.RemoveExcluded}
}

// SaveWitnessOn writes the home's list; an empty one removes the file.
func SaveWitnessOn(s Store, e witnesson.Extra) error {
	rules := func(in []witnesson.Rule) (out []witnessRuleFile) {
		for _, r := range in {
			out = append(out, witnessRuleFile{Match: r.Match, Kind: string(r.Kind)})
		}
		return out
	}
	f := witnessListFile{AddCommands: rules(e.AddCommands), AddTools: rules(e.AddTools),
		RemoveCommands: e.RemoveCommands, RemoveTools: e.RemoveTools, AddPaths: e.AddPaths, RemovePaths: e.RemovePaths,
		AddExcluded: e.AddExcluded, RemoveExcluded: e.RemoveExcluded}
	b, _ := json.MarshalIndent(f, "", "  ")
	if string(b) == "{}" {
		if err := os.Remove(witnessListPath(s)); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return nil
	}
	if err := safefile.Home(s.Dir); err != nil {
		return err
	}
	return writeAtomic(witnessListPath(s), append(b, '\n'))
}

// WitnessConfig is the witnesson Config for one call: the home's list, the home itself (everything under it is a working
// file), and the file a `onedroid claims submit <file>` command names, if the command is one.
func WitnessConfig(s Store, command, cwd string) witnesson.Config {
	c := witnesson.Config{Extra: LoadWitnessOn(s), Home: s.Dir}
	if f, ok := submittedFile(command, cwd); ok {
		c.ClaimsFile = f
	}
	return c
}

// ---------- the notes ----------

// witnessKind says what a tool call made, and the prefix that says so.
func witnessKind(s Store, h payload) (witnesson.Kind, string) {
	if h.ToolName == "Bash" {
		cmd, ok := BashCommand(h.ToolInput)
		if !ok {
			return witnesson.KindNone, ""
		}
		cfg := WitnessConfig(s, cmd, h.Cwd)
		dirs := witnesson.CommandDirs(cmd, h.Cwd)
		if len(dirs) == 0 {
			dirs = []string{h.Cwd}
		}
		if len(dirs) > maxCmdDirs {
			dirs = dirs[:maxCmdDirs]
		}
		for _, d := range dirs {
			if k, p := cfg.BashKind(cmd, witnesson.ReadRepo(d)); k != witnesson.KindNone {
				return k, p
			}
		}
		return witnesson.KindNone, ""
	}
	cfg := WitnessConfig(s, "", h.Cwd)
	k := cfg.ToolKind(h.ToolName, h.ToolInput)
	prefix := h.ToolName
	if k == witnesson.KindDoc {
		if p := inputFilePath(h.ToolInput); p != "" {
			prefix += " " + filepath.Base(p)
		}
	}
	return k, prefix
}

// inputFilePath is the file_path of a Write, Edit or MultiEdit input (a key of any letter case, as witnesson reads it).
func inputFilePath(input json.RawMessage) string {
	var m map[string]json.RawMessage
	if json.Unmarshal(input, &m) != nil {
		return ""
	}
	var keys []string
	for k := range m {
		if strings.EqualFold(k, "file_path") {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	for _, k := range keys {
		var p string
		if json.Unmarshal(m[k], &p) == nil && p != "" {
			return p
		}
	}
	return ""
}

// noteWitnessOn runs in the PreToolUse hook for every tool call that is not refused: when the call made a release, a pull
// request, a deploy or a document, it is noted. Any failure is logged; the call goes on.
func noteWitnessOn(s Store, h payload, now time.Time) {
	defer func() {
		if r := recover(); r != nil {
			s.logError("witness-on note for session "+h.SessionID, errors.New("recovered from a panic"))
		}
	}()
	if !reToolUse.MatchString(h.ToolUseID) || !ValidSessionID(h.SessionID) {
		return
	}
	kind, prefix := witnessKind(s, h)
	if !WitnessOnKind(kind) {
		return
	}
	d, err := noteDir(s, witnessDirName, h.SessionID, true)
	if err != nil {
		s.logError("witness-on note for session "+h.SessionID, err)
		return
	}
	n := Note{Kind: string(kind), Prefix: oneLineMax(prefix, 200), ToolUseID: h.ToolUseID, Time: now.UTC()}
	b, _ := json.Marshal(n)
	if err := writeAtomic(filepath.Join(d, h.ToolUseID), append(b, '\n')); err != nil {
		s.logError("witness-on note for session "+h.SessionID, err)
	}
}

// dropWitnessNote removes one call's note (a call that was denied did not happen).
func dropWitnessNote(s Store, session, toolUseID string) {
	if !reToolUse.MatchString(toolUseID) {
		return
	}
	d, err := noteDir(s, witnessDirName, session, false)
	if err != nil {
		return
	}
	if err := os.Remove(filepath.Join(d, toolUseID)); err != nil && !errors.Is(err, os.ErrNotExist) {
		s.logError("witness-on note for session "+session, err)
	}
}

// dropWitnessNotes runs at SessionEnd: the session's notes are no longer needed.
func dropWitnessNotes(s Store, session string) {
	d, err := noteDir(s, witnessDirName, session, false)
	if err != nil {
		return
	}
	if err := os.RemoveAll(d); err != nil {
		s.logError("witness-on notes for session "+session, err)
	}
}

// readNoteFile reads a regular file, never a link, of at most max bytes.
func readNoteFile(path string, max int64) ([]byte, bool) {
	fi, err := os.Lstat(path)
	if err != nil || !fi.Mode().IsRegular() || fi.Size() > max {
		return nil, false
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, false
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, max+1))
	if err != nil || int64(len(b)) > max {
		return nil, false
	}
	return b, true
}

// TurnKinds are the notes the session wrote since the turn started (at or after since; the zero time is all of them),
// oldest first. The Stop hook uses it to know whether the turn made a release, a pull request, a deploy or a document.
// A missing or unreadable folder, a folder that is a symlink, and any file that is not a plain note are an empty answer or
// are skipped: never an error, and never more than maxNotesRead files read.
func TurnKinds(s Store, session string, since time.Time) []Note {
	d, err := noteDir(s, witnessDirName, session, false)
	if err != nil {
		return nil
	}
	f, err := os.Open(d)
	if err != nil {
		return nil
	}
	defer f.Close()
	var out []Note
	read := 0
	for read < maxNotesRead {
		ents, err := f.ReadDir(64)
		for _, e := range ents {
			if read >= maxNotesRead {
				break
			}
			read++
			if !e.Type().IsRegular() || !reToolUse.MatchString(e.Name()) {
				continue
			}
			b, ok := readNoteFile(filepath.Join(d, e.Name()), maxNoteBytes)
			if !ok {
				continue
			}
			var n Note
			if json.Unmarshal(b, &n) != nil || !witnessKinds[n.Kind] || n.Time.Before(since) {
				continue
			}
			n.ToolUseID = e.Name()
			out = append(out, n)
		}
		if err != nil {
			break
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if !out[i].Time.Equal(out[j].Time) {
			return out[i].Time.Before(out[j].Time)
		}
		return out[i].ToolUseID < out[j].ToolUseID
	})
	return out
}
