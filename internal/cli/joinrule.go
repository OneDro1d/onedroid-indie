// SPDX-License-Identifier: Apache-2.0

package cli

// B15: a Semgrep join rule (`mode: join`) names other rules under `join: refs: - rule:`, and Semgrep resolves each name the
// way it resolves --config: a registry id or a URL is fetched, and a file outside --scan-rules is read without being in
// the rules' sha256. So a rules file that holds one is refused. This is a search in the text, not a YAML parser: it sees
// the forms people write, and a rule text that quotes `mode: join` is refused too. A spelling it does not see still cannot
// fetch: Semgrep's proxies lead nowhere (extprog.SemgrepEnv).

import (
	"fmt"
	"path/filepath"
	"regexp"
	"strings"
)

var (
	// mode, colon, join: plain or quoted, in YAML or JSON, on the next line, after a comment, a tag or an anchor, as a block
	// text; or a quoted value with an escape in it, which no other mode needs
	reJoinMode = regexp.MustCompile(`(?:^|[^\w$.-])mode["']?\s*:(?:\s|#[^\n]*\n)*(?:[&!]\S*\s+)*(?:["']?join(?:["'\s,}\]]|$)|[|>][-+\d]*\s+join(?:\s|$)|"[^"\n]*\\)`)
	// x: &m join, and then mode: *m
	reJoinAnchor = regexp.MustCompile(`&[\w-]+\s+["']?join(?:["'\s,}\]]|$)`)
)

func holdsJoinRule(b []byte) bool { return reJoinMode.Match(b) || reJoinAnchor.Match(b) }

// refuseJoinRule is the refusal of a rules file with a join rule; name is the one to print.
func refuseJoinRule(name string, b []byte) error {
	if holdsJoinRule(b) {
		return fmt.Errorf("scan: --scan-rules holds a join rule (mode: join), which can use rules from elsewhere: %s", name)
	}
	return nil
}

// semgrepReads: of a folder Semgrep reads only these files as rules.
func semgrepReads(name string) bool {
	ext := strings.ToLower(filepath.Ext(name))
	return ext == ".yaml" || ext == ".yml"
}
