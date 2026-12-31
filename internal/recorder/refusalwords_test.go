// SPDX-License-Identifier: Apache-2.0

package recorder

import (
	"bytes"
	"encoding/json"
	"path/filepath"
	"runtime"
	"testing"
)

// A refusal says "would" where the line itself names what it changes, and "could", with a way on, where that only follows from the names
// that it hands to its commands. Both name the folder.
func TestTheWordsOfARefusal(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the paths of a POSIX shell")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	s := Store{Dir: filepath.Join(home, ".valor")}
	const person, on = ", and only a person may do that, in a terminal of their own.", " OneDroid tells that from the names that the line hands to its commands. If it only reads there, or changes something else, write the file and the folder out in the command itself."
	would := func(by string) string {
		return "onedroid: this call was refused: it would change OneDroid's own folder, " + s.Dir + " (" + by + ")" + person
	}
	could := func(by string) string {
		return "onedroid: this call was refused: it could change OneDroid's own folder, " + s.Dir + " (" + by + ")" + person + on
	}
	for command, want := range map[string]string{
		"rm ~/.valor/keys.json":                                                              would("rm"),
		"cd ~/.valor && rm keys.json":                                                        would("rm"),
		"cd ~/.valor; rm keys.json":                                                          would("rm"),
		"cd ~ && cd .valor && rm keys.json":                                                  would("rm"),
		"find ~/.valor -delete":                                                              would("find"),
		"rm -rf ~":                                                                           would("rm"),
		"echo a | xargs rm ~/.valor/keys.json":                                               would("rm"),
		"echo a | xargs sh -c 'cd ~/.valor && rm keys.json'":                                 would("rm"),
		"echo ~/.valor/keys.json | xargs rm":                                                 could("rm"),
		"echo ~/.valor/keys.json | xargs -I% sh -c 'echo x >%'":                              could("a redirection"),
		"echo notes.txt ~/.valor/keys.json | xargs cp":                                       could("cp"),
		"echo ~/x | xargs -I% sh -c 'rm $(dirname %)/.valor/keys.json'":                      could("rm"),
		"echo ~/.valor/x | xargs -I% sh -c 'cd $(dirname %) && rm keys.json'":                could("rm"),
		"echo ~/x | xargs -I% sh -c 'cd $(dirname %) && cd .valor && rm keys.json'":          could("rm"),
		"echo ~/.valor/x | xargs -I% sh -c 'cd $(dirname %); cd ~/.valor && rm keys.json'":   would("rm"),
		"cd ~/.valor; echo ~/.valor/x | xargs -I% sh -c 'cd $(dirname %) && rm keys.json'":   would("rm"),
		"echo ~/x | xargs -I% sh -c 'cd $(dirname %) && cd ~/.valor && rm keys.json'":        would("rm"),
		"echo ~/.valor/x | xargs -I% sh -c 'cd $(dirname %) && cd ~/.valor && rm keys.json'": would("rm"),
		"echo ~/.valor/x | xargs -I% sh -c 'cd % || cd ~/.valor; rm keys.json'":              would("rm"),
		"cp ~/.valor/*.json":                                                                 could("cp"),
		"cd ~/.valor && cp *.json":                                                           could("cp"),
		"ln ~/.valor/*.json":                                                                 could("ln"),
		"cd ~/.valor && ln *.json":                                                           would("ln"),
		"cd ~/.valor && ln -s ../notes.txt":                                                  would("ln"),
		"cp notes.txt ~/.valor/*.json":                                                       would("cp"),
		"echo ~/.valor/*.json | xargs cp":                                                    could("cp"),
		"onedroid resume 11111111":                                                           "onedroid: this call was refused: it would lift a pause (`onedroid resume`)" + person,
		"rm notes.txt":                                                                       "",
		"echo ~/x/a | xargs -I% sh -c 'cd $(dirname %) && rm keys.json'":                     "",
	} {
		out := answer(t, s, "PreToolUse", map[string]any{"session_id": "s", "cwd": filepath.Join(home, "w"), "tool_name": "Bash", "tool_use_id": "t", "tool_input": map[string]any{"command": command}})
		var said struct {
			Hook struct {
				Reason string `json:"permissionDecisionReason"`
			} `json:"hookSpecificOutput"`
		}
		if len(out) > 0 && json.Unmarshal(out, &said) != nil {
			t.Fatalf("%s: %s", command, out)
		}
		if said.Hook.Reason != want {
			t.Errorf("%s:\n got %s\nwant %s", command, said.Hook.Reason, want)
		}
	}
	out := answer(t, s, "PreToolUse", map[string]any{"session_id": "s", "cwd": home, "tool_name": "Write", "tool_use_id": "t", "tool_input": map[string]any{"file_path": filepath.Join(s.Dir, "keys.json"), "content": ""}})
	if want := "it would change a file in OneDroid's own folder, " + s.Dir + person; !jsonHolds(out, want) {
		t.Errorf("Write: %s, want %s", out, want)
	}
}

// jsonHolds: the text stands in this JSON.
func jsonHolds(b []byte, text string) bool {
	in, _ := json.Marshal(text)
	return bytes.Contains(b, in[1:len(in)-1])
}
