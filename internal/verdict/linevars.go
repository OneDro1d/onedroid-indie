// SPDX-License-Identifier: Apache-2.0

package verdict

import (
	"maps"
	"regexp"
	"slices"
	"strings"

	"github.com/OneDro1d/onedroid-indie/internal/shellcmd"
)

// lineVars are the variables that a line sets, each with the texts it may have, the newest first: a branch may have been left out, so an
// older one still counts. A text that is not known, or that was one too many to keep, is shellcmd.Worked, and stays: what is known of a
// variable adds a place that it may name, and takes none away.
type lineVars struct {
	texts map[string][]string
	used  map[string]bool // those that the line reads; no other is kept
	known []string        // those that got a text since the last source
	any   bool            // the line sets one whose name it works out, so each may have another text
}

// maxValues is how many texts of one variable are kept, and how many words one word with variables may be. maxTurns is how often a line with
// a loop is gone through for what its variables may be.
const maxValues, maxTurns = 4, 8

var (
	reSetsVar = regexp.MustCompile(`(?s)^([A-Za-z_]\w*)(\+?)=(.*)$`)
	// $d, ${d}, ${d%/*}
	reUsesVar = regexp.MustCompile(`\$(?:([A-Za-z_]\w*)|\{([A-Za-z_]\w*)((?:%%?|##?)[^{}]*)?\})`)
	reReads   = regexp.MustCompile(`\$\{?([A-Za-z_]\w*)`)
	// ${d:=x}, zsh's ${d::=x} and d=(x y), which are not seen in the words of a command
	reSetsInside = regexp.MustCompile(`\$\{([A-Za-z_]\w*)(?:\[[^\]]*\])?:{0,2}=|([A-Za-z_]\w*)\+?=\(`)
	// a command that may run more than once, or later than it is written
	reTurns = regexp.MustCompile(`\b(?:for|while|until|select|repeat|function|trap)\b|\(\s*\)`)
	// a name that the shell works out, and the same where it is set
	reWorkedName = regexp.MustCompile("^\\w*[$`]")
	// a text for eval that is not in the line
	reSaysText   = regexp.MustCompile("\\$\\(|`|^\\$\\{?\\w+\\}?$")
	reSetsWorked = regexp.MustCompile("^\\w*(?:\\$\\w+|\\$\\{\\w+\\}|`[^`]*`)[^=/ ]*=")
)

// setsVars are the programs of a shell whose arguments set variables, and readsVars those that give one a text that is not in the line, with
// the one that they set when they name none.
var setsVars = []string{"export", "local", "declare", "typeset", "readonly"}
var readsVars = map[string]string{"for": "", "select": "REPLY", "read": "REPLY", "mapfile": "MAPFILE", "readarray": "MAPFILE", "getopts": "OPTARG", "unset": ""}

// newLineVars are the variables of a line before its first command, with what is seen only in its text.
func newLineVars(line string) *lineVars {
	v := &lineVars{texts: map[string][]string{}, used: map[string]bool{}}
	for _, m := range reReads.FindAllStringSubmatch(line, -1) {
		v.used[m[1]] = true
	}
	if len(v.used) > 0 {
		for _, m := range reSetsInside.FindAllStringSubmatch(line, -1) {
			v.add(m[1]+m[2], shellcmd.Worked)
		}
	}
	return v
}

// ahead goes through the commands of a line with a loop, a function or a trap, for a command there may run after one that stands behind it.
// A variable that gets one more text with a further turn may get any.
func (v *lineVars) ahead(line string, cmds []shellcmd.Cmd) {
	if len(v.used) == 0 || !reTurns.MatchString(line) {
		return
	}
	for turn := range maxTurns {
		before, same := maps.Clone(v.texts), true
		for _, cmd := range cmds {
			v.note(cmd)
		}
		for name, texts := range v.texts {
			old := before[name]
			if !slices.Contains(old, shellcmd.Worked) && slices.ContainsFunc(texts, func(text string) bool { return !slices.Contains(old, text) }) {
				if same = false; turn > 0 {
					v.add(name, shellcmd.Worked)
				}
			}
		}
		if same {
			return
		}
	}
	v.any = true
}

// note takes in what one command of the line does to the variables.
func (v *lineVars) note(cmd shellcmd.Cmd) {
	if len(v.used) == 0 || cmd.Op != "" {
		return
	}
	for _, set := range cmd.Assign {
		v.set(set, len(cmd.Words) == 0) // in front of a command it is for that command alone, which may be a shell
	}
	if len(cmd.Words) == 0 {
		return
	}
	name, args := cmd.Words[0], cmd.Words[1:]
	implied, reads := readsVars[name]
	switch {
	case strings.ContainsAny(name, "$`") && reSetsWorked.MatchString(name): // eval "$n=x"
		v.any = true
		return
	case name == "source" || name == ".", name == "eval" && slices.ContainsFunc(args, reSaysText.MatchString): // it may set those that are there
		for _, known := range v.known {
			v.add(known, shellcmd.Worked)
		}
		v.known = nil
		return
	case slices.Contains(setsVars, name):
		v.declared(args)
		return
	case name == "for" || name == "select":
		args = args[:min(len(args), 1)]
	case name == "printf":
		reads = len(args) > 1 && strings.HasPrefix(args[0], "-v")
		if reads && len(args[0]) == 2 {
			args = args[1:2]
		}
	}
	if reads {
		v.add(implied, shellcmd.Worked)
		v.any = v.any || slices.ContainsFunc(args, reWorkedName.MatchString)
	}
	for _, w := range args { // any program or function may set the one that is named to it
		if d := namesVar(w); d != "" {
			v.add(d, shellcmd.Worked)
		} else if strings.HasSuffix(name, "env") || name == "sudo" || name == "doas" {
			v.set(w, false)
		}
	}
}

// namesVar is the variable that a whole word names: d, d[0], and behind an option read -ad, printf -vd.
func namesVar(w string) string {
	if w != "" && w[0] == '-' {
		w = w[strings.IndexAny(w, "avp")+1:]
	}
	n := 0
	for n < len(w) && (w[n] == '_' || w[n]|0x20 >= 'a' && w[n]|0x20 <= 'z' || n > 0 && w[n] >= '0' && w[n] <= '9') {
		n++
	}
	if n < len(w) && (w[n] != '[' || w[len(w)-1] != ']') {
		return ""
	}
	return w[:n]
}

// declared takes in the arguments of export, declare and the like.
func (v *lineVars) declared(args []string) {
	plain := true // the text is kept as it is written
	for _, w := range args {
		if strings.HasPrefix(w, "-") {
			plain = plain && !strings.ContainsAny(w, "nluicZLR")
			continue
		}
		v.any = v.any || reWorkedName.MatchString(w)
		name, text, sets := strings.Cut(w, "=")
		if sets {
			v.set(w, plain)
		}
		if !plain { // -n: another name for the variable of that name
			v.add(name, shellcmd.Worked)
			v.add(text, shellcmd.Worked)
		}
	}
}

// set takes in one assignment. plain: the text is all that the variable has then.
func (v *lineVars) set(set string, plain bool) {
	name := set[:max(strings.IndexAny(set, "[+="), 0)]
	if !v.used[name] {
		return
	}
	m := reSetsVar.FindStringSubmatch(set)
	if m == nil || m[2] != "" || !plain { // d[0]=x, d+=x
		v.add(name, shellcmd.Worked)
	}
	if m != nil && m[2] == "" {
		for _, text := range slices.Backward(v.in(m[3], nil)) {
			v.add(name, text)
		}
	}
}

func (v *lineVars) add(name, text string) {
	if !v.used[name] {
		return
	}
	if text != shellcmd.Worked {
		v.known = append(v.known, name)
	}
	texts := append([]string{text}, slices.DeleteFunc(slices.Clone(v.texts[name]), func(old string) bool { return old == text })...)
	if len(texts) > maxValues {
		if texts = texts[:maxValues]; !slices.Contains(texts, shellcmd.Worked) {
			texts[maxValues-1] = shellcmd.Worked
		}
	}
	v.texts[name] = texts
}

// in are the words that w may be with the texts of its variables. One that the line does not set stays. whole: a text that is a place for a
// whole name, of which a part can be taken off. When there are too many of these words, w as it stands is one of them: nothing is known of it.
func (v *lineVars) in(w string, whole func(string) bool) []string {
	if len(v.texts) == 0 || !strings.Contains(w, "$") {
		return []string{w}
	}
	out := []string{""}
	from, left := 0, false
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
		for _, text := range v.texts[name] {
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
		} else if v.any {
			texts = append(texts, shellcmd.Worked)
		}
		var next []string
		for _, o := range out {
			for _, text := range texts {
				if len(next) < maxValues && len(o)+len(text) <= maxPath {
					next = append(next, o+w[from:m[0]]+text)
				} else {
					left = true
				}
			}
		}
		out, from = next, m[1]
	}
	for i := range out {
		out[i] += w[from:]
	}
	if left {
		out = append(out, w)
	}
	return out
}
