// SPDX-License-Identifier: Apache-2.0

package verdict

import (
	"regexp"
	"slices"
	"strings"

	"github.com/OneDro1d/onedroid-indie/internal/shellcmd"
)

// lineVars are the variables that a line sets, each with the texts it may have, the newest first: a branch may have been left out, so an
// older one still counts.
type lineVars map[string][]string

// maxValues is how many texts of one variable are kept, and how many words one word with variables may be.
const maxValues = 4

var (
	reSetsVar = regexp.MustCompile(`(?s)^([A-Za-z_]\w*)(\+?)=(.*)$`)
	// $d, ${d}, ${d%/*}
	reUsesVar = regexp.MustCompile(`\$(?:([A-Za-z_]\w*)|\{([A-Za-z_]\w*)((?:%%?|##?)[^{}]*)?\})`)
)

// setsVars are the programs of a shell whose arguments set variables, and readsVars those that give one a text that is not in the line.
var setsVars = []string{"export", "local", "declare", "typeset", "readonly"}
var readsVars = []string{"for", "select", "read", "mapfile", "readarray"}

// note takes in what one command of the line does to the variables.
func (v lineVars) note(cmd shellcmd.Cmd) {
	sets := cmd.Assign
	if len(cmd.Words) > 0 { // the text in front of a command is for that command alone
		sets = nil
		switch name := cmd.Words[0]; {
		case slices.Contains(setsVars, name):
			sets = cmd.Words[1:]
		case slices.Contains(readsVars, name):
			for _, w := range cmd.Words[1:min(len(cmd.Words), 8)] {
				if len(v[w]) > 0 {
					v.add(w, shellcmd.Worked)
				}
				if name == "for" || name == "select" {
					break
				}
			}
		}
	}
	for _, set := range sets {
		if m := reSetsVar.FindStringSubmatch(set); m != nil {
			texts := v.in(m[3], nil)
			if m[2] != "" {
				texts = []string{shellcmd.Worked}
			}
			for _, text := range slices.Backward(texts) {
				v.add(m[1], text)
			}
		}
	}
}

func (v lineVars) add(name, text string) {
	texts := append([]string{text}, slices.DeleteFunc(slices.Clone(v[name]), func(old string) bool { return old == text })...)
	v[name] = texts[:min(len(texts), maxValues)]
}

// in are the words that w may be with the texts of its variables. One that the line does not set stays. whole: a text that is a place for a
// whole name, of which a part can be taken off.
func (v lineVars) in(w string, whole func(string) bool) []string {
	if len(v) == 0 || !strings.Contains(w, "$") {
		return []string{w}
	}
	out := []string{""}
	from := 0
	for _, m := range reUsesVar.FindAllStringSubmatchIndex(w, 16) {
		name, cut := "", ""
		if m[2] >= 0 {
			name = w[m[2]:m[3]]
		} else {
			name = w[m[4]:m[5]]
		}
		if m[6] >= 0 {
			cut = w[m[6]:m[7]]
		}
		var texts []string
		for _, text := range v[name] {
			switch {
			case cut == "":
				texts = append(texts, text)
			case whole != nil && whole(text):
				texts = append(texts, "${1"+cut+"}")
			default:
				texts = append(texts, shellcmd.Worked)
			}
		}
		if texts == nil {
			texts = []string{w[m[0]:m[1]]}
		}
		var next []string
		for _, o := range out {
			for _, text := range texts {
				if len(next) < maxValues && len(o)+len(text) <= maxPath {
					next = append(next, o+w[from:m[0]]+text)
				}
			}
		}
		out, from = next, m[1]
	}
	for i := range out {
		out[i] += w[from:]
	}
	return out
}
