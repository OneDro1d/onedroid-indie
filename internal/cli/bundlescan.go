// SPDX-License-Identifier: Apache-2.0

package cli

// B15: `onedroid claims bundle --scan <folder> --scan-rules <file|folder>` runs the user's own Semgrep with the user's
// own rules and adds scan.json to the bundle. scan.json is written here from a fixed list of fields: Semgrep's own JSON
// can hold the matched source text and absolute paths. Asked for and not possible: exit 1, nothing written.

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/OneDro1d/onedroid-indie/internal/extprog"
	"github.com/OneDro1d/onedroid-indie/internal/safefile"
)

const scanFile = "scan.json"

type bundleScan struct {
	folder, rules string // as given; real absolute paths after preflight
	asked         bool   // one of the two flags was given, even an empty one
	semgrep       string // its path on PATH
	version       string
	x             *bundleExtras
}

// scanReport is scan.json. Every list is there, also when it is empty.
type scanReport struct {
	Scanner    string        `json:"scanner"`
	Version    string        `json:"version"`
	RulesSHA   string        `json:"rules_sha256"`
	Findings   []scanFinding `json:"findings"`
	NotScanned []scanSkipped `json:"not_scanned"`
	InPart     []string      `json:"read_in_part"`
	Timeouts   []scanTimeout `json:"timeouts"`
	Other      []scanWarning `json:"other_warnings"`
}

type scanFinding struct {
	Rule     string `json:"rule"`
	Severity string `json:"severity"`
	Path     string `json:"path,omitempty"`
	Start    int    `json:"start_line"`
	End      int    `json:"end_line"`
}

type scanSkipped struct {
	Path   string `json:"path"`
	Reason string `json:"reason"`
}

type scanTimeout struct {
	Rule string `json:"rule"`
	Path string `json:"path"`
}

type scanWarning struct {
	Path string `json:"path,omitempty"`
}

// semgrepOutput is the part of Semgrep's JSON that is read. A pointer that stays nil is a part that is missing.
type semgrepOutput struct {
	Results *[]struct {
		Rule  string `json:"check_id"`
		Path  string `json:"path"`
		Start struct {
			Line int `json:"line"`
		} `json:"start"`
		End struct {
			Line int `json:"line"`
		} `json:"end"`
		Extra struct {
			Severity string `json:"severity"`
		} `json:"extra"`
	} `json:"results"`
	Errors *[]semgrepError `json:"errors"`
	Paths  struct {
		Scanned *[]string `json:"scanned"`
		Skipped *[]struct {
			Path   string `json:"path"`
			Reason string `json:"reason"`
		} `json:"skipped"`
	} `json:"paths"`
}

type semgrepError struct {
	Level string          `json:"level"`
	Type  json.RawMessage `json:"type"` // "Timeout", or ["PartialParsing", …]
	Path  string          `json:"path"`
	Rule  string          `json:"rule_id"`
}

func (e semgrepError) kind() string {
	var s string
	if json.Unmarshal(e.Type, &s) == nil {
		return s
	}
	var l []json.RawMessage
	if json.Unmarshal(e.Type, &l) == nil && len(l) > 0 && json.Unmarshal(l[0], &s) == nil {
		return s
	}
	return ""
}

// preflight checks the two flags, finds Semgrep and reads its version before anything is made.
func (c *bundleScan) preflight() error {
	if !c.asked {
		return nil
	}
	if c.rules == "" && c.folder != "" {
		return errors.New("scan: --scan needs --scan-rules")
	}
	if c.folder == "" && c.rules != "" {
		return errors.New("scan: --scan-rules needs --scan")
	}
	var fi fs.FileInfo
	if c.folder, fi = realPath(c.folder); fi == nil || !fi.IsDir() {
		return errors.New("scan: --scan must be a folder on this machine")
	}
	if c.rules, fi = realPath(c.rules); fi == nil || !(fi.IsDir() || fi.Mode().IsRegular()) {
		return errors.New("scan: --scan-rules must be a file or folder on this machine")
	}
	p, err := extprog.Find("semgrep")
	if err == nil {
		c.semgrep, err = filepath.Abs(p) // it is started in another folder
	}
	if err != nil {
		return errors.New("scan: semgrep not found on PATH")
	}
	out, err := c.start(extprog.SemgrepVersionArgs())
	if err != nil {
		return err
	}
	c.version = strings.TrimSpace(string(out))
	if !extprog.SemgrepReadable(c.version) {
		return errors.New("scan: semgrep's version could not be read")
	}
	if !extprog.AtLeast(c.version, extprog.MinSemgrep) {
		return fmt.Errorf("scan: semgrep %s is older than %s", c.version, extprog.MinSemgrep)
	}
	return nil
}

// realPath is p as an absolute path with no link in it, and what is there; nil when there is nothing.
func realPath(p string) (string, fs.FileInfo) {
	if p == "" {
		return "", nil
	}
	abs, err := filepath.Abs(p)
	if err != nil {
		return "", nil
	}
	if abs, err = filepath.EvalSymlinks(abs); err != nil {
		return "", nil
	}
	fi, err := os.Stat(abs)
	if err != nil {
		return "", nil
	}
	return abs, fi
}

// start runs Semgrep in the scanned folder, with its settings, log and temporary files in a folder of Indie's home that is removed afterwards.
func (c *bundleScan) start(args []string) ([]byte, error) {
	home, err := filepath.Abs(c.x.home)
	if err != nil {
		return nil, err
	}
	if err := safefile.Home(home); err != nil {
		return nil, err
	}
	tmp, err := os.MkdirTemp(home, "scan-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tmp)
	out, code, err := extprog.RunIn(c.folder, c.semgrep, args, extprog.SemgrepEnv(os.Environ(), tmp))
	if err != nil {
		return nil, fmt.Errorf("scan: semgrep could not be run: %v", err)
	}
	if code != 0 {
		return nil, fmt.Errorf("scan: semgrep exited %d", code)
	}
	return out, nil
}

// run scans and returns scan.json and the bundle line.
func (c *bundleScan) run() ([]byte, string, error) {
	before, err := rulesSHA(c.rules)
	if err != nil {
		return nil, "", err
	}
	out, err := c.start(extprog.SemgrepArgs(c.rules, c.folder))
	c.x.record("ran semgrep (no network features)")
	if err != nil {
		return nil, "", err
	}
	if after, err := rulesSHA(c.rules); err != nil || after != before {
		return nil, "", errors.New("scan: the rules changed during the scan")
	}
	r, err := readScan(out, c.folder)
	if err != nil {
		return nil, "", err
	}
	r.Scanner, r.Version, r.RulesSHA = "semgrep", c.version, before
	b, err := json.MarshalIndent(r, "", " ")
	if err != nil {
		return nil, "", err
	}
	return append(b, '\n'), r.line(), nil
}

// rulesSHA is the sha256 of a rules file, or of a folder's list "<sha256>  <relative path>\n", in the byte order of the paths.
func rulesSHA(root string) (string, error) {
	fi, err := os.Lstat(root)
	if err != nil {
		return "", err
	}
	if !fi.IsDir() {
		b, err := os.ReadFile(root)
		if err == nil {
			err = refuseJoinRule(filepath.Base(root), b)
		}
		return sha256Hex(b), err
	}
	sums := map[string]string{}
	var names []string
	err = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		switch {
		case strings.ContainsAny(rel, "\n\r"):
			return errors.New("scan: --scan-rules holds a file name with a newline")
		case d.Type()&fs.ModeSymlink != 0:
			return fmt.Errorf("scan: --scan-rules holds a link: %s", rel)
		case !d.Type().IsRegular(): // a pipe would never end
			return fmt.Errorf("scan: --scan-rules holds something that is not a file or folder: %s", rel)
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		if semgrepReads(rel) {
			if err := refuseJoinRule(rel, b); err != nil {
				return err
			}
		}
		names, sums[rel] = append(names, rel), sha256Hex(b)
		return nil
	})
	if err != nil {
		return "", err
	}
	sort.Strings(names)
	var w strings.Builder
	for _, n := range names {
		fmt.Fprintf(&w, "%s  %s\n", sums[n], n)
	}
	return sha256Hex([]byte(w.String())), nil
}

var oneWord = regexp.MustCompile(`^[A-Za-z_]+$`)

// word is one of Semgrep's own words (a reason, a severity); a text that is not one word is not copied.
func word(s string) string {
	if oneWord.MatchString(s) {
		return s
	}
	return "other"
}

// readScan reads Semgrep's JSON and puts each path into one list.
func readScan(out []byte, root string) (scanReport, error) {
	r := scanReport{Findings: []scanFinding{}, NotScanned: []scanSkipped{}, InPart: []string{}, Timeouts: []scanTimeout{}, Other: []scanWarning{}}
	var o semgrepOutput
	if json.Unmarshal(out, &o) != nil || o.Results == nil || o.Errors == nil || o.Paths.Scanned == nil || o.Paths.Skipped == nil {
		return r, errors.New("scan: semgrep's output could not be read")
	}
	refused := 0
	for _, e := range *o.Errors {
		if e.Level != "warn" && e.Level != "info" { // "error", or a level a later Semgrep adds
			refused++
		}
	}
	if refused > 0 {
		return r, fmt.Errorf("scan: semgrep reported %d errors", refused)
	}
	scanned := map[string]bool{}
	for _, p := range *o.Paths.Scanned {
		if rel, ok := inside(root, p); ok {
			scanned[rel] = true
		}
	}
	if len(scanned) == 0 {
		return r, errors.New("scan: semgrep scanned 0 files")
	}
	for _, f := range *o.Results {
		rel, _ := inside(root, f.Path)
		r.Findings = append(r.Findings, scanFinding{Rule: f.Rule, Severity: word(f.Extra.Severity), Path: rel, Start: f.Start.Line, End: f.End.Line})
	}
	inPart, timedOut := map[string]bool{}, map[string]bool{}
	for _, e := range *o.Errors {
		rel, _ := inside(root, e.Path)
		switch kind := e.kind(); {
		case kind == "Timeout" && scanned[rel]:
			timedOut[rel] = true
			r.Timeouts = append(r.Timeouts, scanTimeout{Rule: e.Rule, Path: rel})
		case kind == "PartialParsing" && scanned[rel]:
			inPart[rel] = true
		default:
			r.Other = append(r.Other, scanWarning{Path: rel})
		}
	}
	seen := map[scanSkipped]bool{}
	for _, p := range *o.Paths.Skipped {
		rel, ok := inside(root, p.Path)
		s := scanSkipped{Path: rel, Reason: word(p.Reason)}
		switch {
		case !ok || seen[s]:
		case !scanned[rel]:
			seen[s] = true
			r.NotScanned = append(r.NotScanned, s)
		case !timedOut[rel]:
			inPart[rel] = true
		}
	}
	for p := range inPart {
		r.InPart = append(r.InPart, p)
	}
	sort.Strings(r.InPart)
	sort.SliceStable(r.Findings, func(i, j int) bool {
		a, b := r.Findings[i], r.Findings[j]
		if a.Path != b.Path {
			return a.Path < b.Path
		}
		if a.Start != b.Start {
			return a.Start < b.Start
		}
		return a.Rule < b.Rule
	})
	sort.Slice(r.NotScanned, func(i, j int) bool {
		a, b := r.NotScanned[i], r.NotScanned[j]
		return a.Path < b.Path || a.Path == b.Path && a.Reason < b.Reason
	})
	sort.Slice(r.Timeouts, func(i, j int) bool {
		a, b := r.Timeouts[i], r.Timeouts[j]
		return a.Path < b.Path || a.Path == b.Path && a.Rule < b.Rule
	})
	sort.Slice(r.Other, func(i, j int) bool { return r.Other[i].Path < r.Other[j].Path })
	return r, nil
}

// inside is p relative to the scanned folder, with /; false (and "") for a path outside it, or none.
func inside(root, p string) (string, bool) {
	if p == "" {
		return "", false
	}
	if !filepath.IsAbs(p) { // Semgrep runs in the folder
		p = filepath.Join(root, p)
	}
	rel, err := filepath.Rel(root, p)
	if err != nil || !filepath.IsLocal(rel) {
		return "", false
	}
	return filepath.ToSlash(rel), true
}

// line is the bundle line. A part whose count is 0 is left out, but never the findings.
func (r scanReport) line() string {
	files, skipped, reasons := map[string]bool{}, map[string]bool{}, map[string]int{}
	for _, f := range r.Findings {
		files[f.Path] = true
	}
	for _, s := range r.NotScanned {
		skipped[s.Path] = true
		reasons[s.Reason]++
	}
	var why []string
	for k, n := range reasons {
		why = append(why, fmt.Sprintf("%d %s", n, k))
	}
	sort.Slice(why, func(i, j int) bool { return why[i][strings.Index(why[i], " "):] < why[j][strings.Index(why[j], " "):] })
	l := fmt.Sprintf("scan: %s (Semgrep %s, rules sha256 %s, %d findings in %d files", scanFile, r.Version, r.RulesSHA, len(r.Findings), len(files))
	if len(skipped) > 0 {
		l += fmt.Sprintf("; %d paths not scanned: %s", len(skipped), strings.Join(why, ", "))
	}
	for _, p := range []struct {
		n    int
		text string
	}{{len(r.InPart), "files read only in part"}, {len(r.Timeouts), "times a rule ran out of time on a file"}, {len(r.Other), "other warnings"}} {
		if p.n > 0 {
			l += fmt.Sprintf("; %d %s", p.n, p.text)
		}
	}
	return l + ")"
}
