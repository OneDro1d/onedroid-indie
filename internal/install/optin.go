package install

import (
	"bufio"
	"os"
	"path/filepath"
	"strings"

	"github.com/OneDro1d/onedroid-indie/internal/gitx"
)

// OptInFile is the committed file by which a repository opts in to Valor's lines.
const OptInFile = ".github/valor.yml"

// AuthorWarning is said wherever a repository opts in: the
// numbers sit on authored commits, so anyone who can read the repository can rebuild spend
// per author from git log. "Admins only" is a view on the hosted page, not a secret.
const AuthorWarning = "On an opted-in repository, `git log` shows AI spend per author: every commit carries its author's token counts, readable by anyone who can read the repository. \"Admins only\" applies to the hosted page only."

// OptInTemplate is what `onedroid init --opt-in` writes.
const OptInTemplate = `# OneDroid Indie: this repository opts in to AI-cost lines on commits.
#
# WARNING: committing this file makes AI spend PER AUTHOR readable by anyone who
# can read this repository. Each later commit gets "Valor:" lines with token counts per
# model, the ticket key and an id, on the author's own commit, so ` + "`git log`" + `
# shows who spent what. "Admins only" on the hosted page is a view, not a secret.
# Prompts, code and logs are never written. Settings take effect once committed.
# Delete this file (or set enabled: false) and commit that to opt out.
# https://github.com/OneDro1d/onedroid-indie
enabled: true
ticket:
  # Extra key patterns, tried beside the default [A-Z][A-Z0-9]+-\d+ (which keeps
  # its deny list, so SHA-256 is not a ticket). Examples:
  # PROJ-B[0-9]+ for keys like PROJ-B28; [0-9]{7,} for bare numeric ids.
  patterns: []
  # A pattern of your own that REPLACES the default and its deny list.
  pattern: ""
  # Also take GitHub issue numbers (#123) as ticket keys (off: GitHub appends
  # "(#145)", the PR number, to squash commits).
  hash_numbers: false
`

// Config is the opt-in file as read.
type Config struct {
	Present        bool // the file is in the working tree
	Committed      bool // the file is in HEAD's tree (staged or untracked does not count)
	Enabled        bool // enabled is not false (as committed, once Committed)
	TicketPattern  string
	TicketPatterns []string
	HashNumbers    bool
	Unknown        []string // keys Valor does not know (said, not fatal)
}

// OptedIn: the repository decided, in the open, to carry Valor lines: the file is in the
// commit HEAD points at. A staged file is not a decision yet, so the opt-in commit itself
// carries no lines; the commits after it do. An unborn HEAD is not opted in.
func (c Config) OptedIn() bool { return c.Committed && c.Enabled }

// ReadOptIn reads .github/valor.yml as HEAD has it (git cat-file -e HEAD:.github/valor.yml
// decides the opt-in, and the settings come from that committed copy). When HEAD has no such
// file, the working tree's copy is read for display only: it does not opt in.
func ReadOptIn(top string) (Config, error) {
	_, statErr := os.Stat(filepath.Join(top, filepath.FromSlash(OptInFile)))
	present := statErr == nil
	if src, err := gitx.Run(top, "cat-file", "-p", "HEAD:"+OptInFile); err == nil {
		c := ParseOptIn(src)
		c.Present, c.Committed = present, true
		return c, nil
	}
	b, err := os.ReadFile(filepath.Join(top, filepath.FromSlash(OptInFile)))
	if os.IsNotExist(err) {
		return Config{}, nil
	}
	if err != nil {
		return Config{}, err
	}
	return ParseOptIn(string(b)), nil
}

// ParseOptIn reads the small YAML subset the opt-in file uses: top-level `key: value`
// pairs, one nested section (ticket:) and one list (ticket.patterns, as `- item` lines or
// `[a, b]`). Comments and blank lines are skipped.
func ParseOptIn(src string) Config {
	c := Config{Present: true, Enabled: true}
	section, list := "", ""
	sc := bufio.NewScanner(strings.NewReader(src))
	for sc.Scan() {
		raw := strings.TrimRight(sc.Text(), " \t\r")
		line := stripComment(raw)
		if strings.TrimSpace(line) == "" {
			continue
		}
		indented := line[0] == ' ' || line[0] == '\t'
		t := strings.TrimSpace(line)
		if indented && strings.HasPrefix(t, "- ") && list != "" {
			if v := unquoteYAML(strings.TrimSpace(t[2:])); v != "" {
				c.TicketPatterns = append(c.TicketPatterns, v)
			}
			continue
		}
		list = ""
		k, v, ok := strings.Cut(t, ":")
		if !ok {
			c.Unknown = append(c.Unknown, t)
			continue
		}
		k, v = strings.TrimSpace(k), strings.TrimSpace(v)
		if !indented {
			section = ""
			switch k {
			case "enabled":
				c.Enabled = !isFalse(unquoteYAML(v))
			case "ticket":
				section = "ticket"
			default:
				c.Unknown = append(c.Unknown, k)
			}
			continue
		}
		switch section + "." + k {
		case "ticket.pattern":
			c.TicketPattern = unquoteYAML(v)
		case "ticket.patterns":
			if strings.HasPrefix(v, "[") && strings.HasSuffix(v, "]") {
				for _, it := range splitFlow(v[1 : len(v)-1]) {
					if it = unquoteYAML(strings.TrimSpace(it)); it != "" {
						c.TicketPatterns = append(c.TicketPatterns, it)
					}
				}
			} else if v == "" {
				list = "ticket.patterns"
			} else {
				c.TicketPatterns = append(c.TicketPatterns, unquoteYAML(v))
			}
		case "ticket.hash_numbers":
			c.HashNumbers = isTrue(unquoteYAML(v))
		default:
			c.Unknown = append(c.Unknown, section+"."+k)
		}
	}
	return c
}

// splitFlow splits a YAML flow list's inside on commas outside quotes.
func splitFlow(s string) []string {
	var out []string
	inS, inD, start := false, false, 0
	for i, r := range s {
		switch {
		case r == '\'' && !inD:
			inS = !inS
		case r == '"' && !inS:
			inD = !inD
		case r == ',' && !inS && !inD:
			out = append(out, s[start:i])
			start = i + 1
		}
	}
	return append(out, s[start:])
}

func stripComment(s string) string {
	inS, inD := false, false
	for i, r := range s {
		switch {
		case r == '\'' && !inD:
			inS = !inS
		case r == '"' && !inS:
			inD = !inD
		case r == '#' && !inS && !inD && (i == 0 || s[i-1] == ' ' || s[i-1] == '\t'):
			return s[:i]
		}
	}
	return s
}

func unquoteYAML(v string) string {
	if len(v) >= 2 && ((v[0] == '"' && v[len(v)-1] == '"') || (v[0] == '\'' && v[len(v)-1] == '\'')) {
		inner := v[1 : len(v)-1]
		if v[0] == '"' {
			inner = strings.ReplaceAll(inner, `\\`, `\`)
		} else {
			inner = strings.ReplaceAll(inner, "''", "'")
		}
		return inner
	}
	return v
}

func isTrue(v string) bool {
	switch strings.ToLower(v) {
	case "true", "yes", "on":
		return true
	}
	return false
}

func isFalse(v string) bool {
	switch strings.ToLower(v) {
	case "false", "no", "off":
		return true
	}
	return false
}

// WriteOptIn writes the template unless the file is there already. It never commits.
func WriteOptIn(top string) (string, bool, error) {
	p := filepath.Join(top, filepath.FromSlash(OptInFile))
	if _, err := os.Stat(p); err == nil {
		return p, false, nil
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return p, false, err
	}
	return p, true, os.WriteFile(p, []byte(OptInTemplate), 0o644)
}
