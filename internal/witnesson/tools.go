// SPDX-License-Identifier: Apache-2.0

package witnesson

import (
	"encoding/json"
	"path"
	"strings"
	"unicode"
)

// The built-in lists. `witness-on add|remove` changes them through Extra.
var (
	docPaths      = []string{".md", ".mdx", ".rst", ".adoc", ".docx", "docs/"}
	workingFiles  = []string{"NOTES.md", "CLAUDE.md", "AGENTS.md", "MEMORY.md", ".claude/", "memory/", "handoffs/"}
	writeTools    = map[string]bool{"Write": true, "Edit": true, "MultiEdit": true}
	docTools      = []string{"engram_write", "engram_update", "confluence_create_page", "confluence_update_page", "publish_version"}
	releaseWords  = []string{"publish", "release"}
	prCreateWords = []string{"create", "merge"}
)

// BashKind is Config{}.BashKind: the built-in rules.
func BashKind(command string, repo RepoInfo) (Kind, string) { return Config{}.BashKind(command, repo) }

// ToolKind is Config{}.ToolKind: the built-in rules.
func ToolKind(toolName string, input json.RawMessage) Kind { return Config{}.ToolKind(toolName, input) }

// ToolKind says what a tool call other than Bash made: a document written by Write, Edit or MultiEdit, or what an
// MCP tool's name says it does. Bash is read by BashKind.
func (c Config) ToolKind(toolName string, input json.RawMessage) Kind {
	if writeTools[toolName] {
		if c.writesDocument(input) {
			return KindDoc
		}
		return KindNone
	}
	tool := toolPart(toolName)
	words := nameWords(tool)
	if k := c.extraToolKind(toolName, tool, words); k != KindNone {
		return k
	}
	// An explicit document tool wins over the release word: publish_version writes a page.
	for _, d := range docTools {
		if strings.EqualFold(tool, d) && !contains(c.Extra.RemoveTools, d) {
			return KindDoc
		}
	}
	if !strings.HasPrefix(toolName, "mcp__") {
		return KindNone
	}
	if c.hasWord(words, releaseWords) {
		return KindRelease
	}
	if !contains(c.Extra.RemoveTools, "pull_request") && strings.Contains("_"+strings.Join(words, "_")+"_", "_pull_request_") && c.hasWord(words, prCreateWords) {
		return KindPR
	}
	return KindNone
}

// hasWord: one of the words is in the name and has not been removed.
func (c Config) hasWord(name, words []string) bool {
	for _, w := range words {
		if contains(name, w) && !contains(c.Extra.RemoveTools, w) {
			return true
		}
	}
	return false
}

// extraToolKind: a tool rule added with witness-on, by the whole name or by one word of it.
func (c Config) extraToolKind(full, tool string, words []string) Kind {
	for _, r := range c.Extra.AddTools {
		m := strings.ToLower(r.Match)
		if r.Kind != KindNone && (m == strings.ToLower(full) || m == strings.ToLower(tool) || contains(words, m)) {
			return r.Kind
		}
	}
	return KindNone
}

// toolPart is the tool's own name: for mcp__server__tool, "tool". A server's name must not make a tool a release.
func toolPart(name string) string {
	if i := strings.LastIndex(name, "__"); i >= 0 {
		return name[i+2:]
	}
	return name
}

// nameWords splits a tool name into lower-case words at every character that is not a letter or digit and at every
// lower-to-upper case change: create_pull_request, createRelease.
func nameWords(s string) []string {
	var out []string
	var b strings.Builder
	prevLower := false
	flush := func() {
		if b.Len() > 0 {
			out = append(out, b.String())
			b.Reset()
		}
	}
	for _, r := range s {
		switch {
		case !unicode.IsLetter(r) && !unicode.IsDigit(r):
			flush()
			prevLower = false
			continue
		case unicode.IsUpper(r) && prevLower:
			flush()
		}
		b.WriteRune(unicode.ToLower(r))
		prevLower = unicode.IsLower(r) || unicode.IsDigit(r)
	}
	flush()
	return out
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// writesDocument reads the file path of a Write, Edit or MultiEdit input. A key spelled with other letter case
// ("File_Path") is read too, and any one of the paths that is a document counts: unreadable never means harmless.
func (c Config) writesDocument(input json.RawMessage) bool {
	var m map[string]json.RawMessage
	if json.Unmarshal(input, &m) != nil {
		return false
	}
	for k, raw := range m {
		var p string
		if strings.EqualFold(k, "file_path") && json.Unmarshal(raw, &p) == nil && p != "" && c.isDocument(p) {
			return true
		}
	}
	return false
}

func (c Config) isDocument(p string) bool {
	if c.WorkingFile(p) {
		return false
	}
	for _, pat := range withExtra(docPaths, c.Extra.AddPaths, c.Extra.RemovePaths) {
		if pathMatches(p, pat) {
			return true
		}
	}
	return false
}

// WorkingFile says whether p is one of the agent's own working files, which never count as a document.
func (c Config) WorkingFile(p string) bool {
	if c.ClaimsFile != "" && cleanPath(p) == cleanPath(c.ClaimsFile) {
		return true
	}
	if home := cleanPath(c.Home); c.Home != "" && strings.HasPrefix(cleanPath(p), strings.TrimSuffix(home, "/")+"/") {
		return true
	}
	for _, pat := range withExtra(workingFiles, c.Extra.AddExcluded, c.Extra.RemoveExcluded) {
		if pathMatches(p, pat) {
			return true
		}
	}
	return false
}

// withExtra is the built-in list with the added entries and without the removed ones.
func withExtra(base, add, remove []string) []string {
	var out []string
	for _, l := range [][]string{base, add} {
		for _, s := range l {
			if !contains(remove, s) {
				out = append(out, s)
			}
		}
	}
	return out
}

func cleanPath(p string) string { return path.Clean(strings.ReplaceAll(p, `\`, "/")) }

// pathMatches: a pattern ending in "/" is a folder at any depth above the file, one starting with "." is the ending of
// the file name, and any other is the file's name.
func pathMatches(p, pat string) bool {
	segs := strings.Split(cleanPath(p), "/")
	name := segs[len(segs)-1]
	switch {
	case strings.HasSuffix(pat, "/"):
		for _, s := range segs[:len(segs)-1] {
			if strings.EqualFold(s, strings.TrimSuffix(pat, "/")) {
				return true
			}
		}
		return false
	case strings.HasPrefix(pat, "."):
		return strings.HasSuffix(strings.ToLower(name), strings.ToLower(pat))
	}
	return name == pat
}
