// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// I2: "not a fact" rows, the owner of a not-shown claim, "Who this is not for", "Limits", and the render gate, in the Go
// report (onedroid audit report). Fakes only: no network, no model.

const (
	i2Opinion = "We believe local-first is the future."
	i2Goal    = "Our goal is to be the default tool."
	i2NotFor  = "Not for teams over 50 people."
)

var i2Required = []string{"Pages", "Totals", "Claims", "Not a fact (opinion, goal, forecast)", "Who this is not for", "Limits"}

// i2Run is a copy of the fixture run with the expected witness.jsonl, ready for `audit report`.
func i2Run(t *testing.T) string {
	t.Helper()
	runs := t.TempDir()
	dir := filepath.Join(runs, "a-fixture")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	copyTree(t, filepath.Join(awFixture, "a-fixture"), dir)
	copyFile(t, filepath.Join(awFixture, "a-fixture.onedroid.json"), filepath.Join(runs, "a-fixture.onedroid.json"))
	copyFile(t, filepath.Join(awExpected, "witness.jsonl"), filepath.Join(dir, "witness.jsonl"))
	return dir
}

func i2Append(t *testing.T, path, line string) {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, append(b, []byte(line+"\n")...), 0o644); err != nil {
		t.Fatal(err)
	}
}

func i2Claim(id, text, kind, chk string) string {
	return `{"id":"` + id + `","claim":"` + text + `","sources":[{"url":"https://example.com/","locator":"sources/example.com-index.html L1"}],"kind":"` + kind + `","checkability":"` + chk + `","status":"new"}`
}

func i2Report(t *testing.T, dir string) (md, html string) {
	t.Helper()
	var out, errb strings.Builder
	if code := run([]string{"audit", "report", dir}, strings.NewReader(""), &out, &errb); code != 0 {
		t.Fatalf("report exit %d: %s", code, errb.String())
	}
	return readFile(t, filepath.Join(dir, "audit-report.md")), readFile(t, filepath.Join(dir, "audit-report.html"))
}

// mdSection is the lines of the "## heading" section, up to the next "## ".
func mdSection(md, heading string) string {
	var out []string
	on := false
	for _, l := range strings.Split(md, "\n") {
		if strings.HasPrefix(l, "## ") {
			on = l == "## "+heading
			continue
		}
		if on {
			out = append(out, l)
		}
	}
	return strings.Join(out, "\n")
}

// claimBlock is the "### id" block of a report, up to the next "### " or "## " heading.
func claimBlock(md, id string) string {
	_, rest, ok := strings.Cut(md, "### "+id+"\n")
	if !ok {
		return ""
	}
	for _, stop := range []string{"\n### ", "\n## "} {
		if i := strings.Index(rest, stop); i >= 0 {
			rest = rest[:i]
		}
	}
	return rest
}

// A2.1: the opinion is listed under "Not a fact" with its reason, is not a claim block, and never reaches the witness.
func TestI2NotAFactIsListedWithItsReasonAndNeverWitnessed(t *testing.T) {
	f := &awFake{}
	e := awStart(t, f, true, true)
	i2Append(t, filepath.Join(e.run, "claims-all.jsonl"), i2Claim("C-006", i2Opinion, "opinion", "N"))
	i2Append(t, filepath.Join(e.run, "claims-all.jsonl"), i2Claim("C-007", i2Goal, "goal", "N"))
	if code := e.witness(t); code != 0 {
		t.Fatalf("witness exit %d\n%s\n%s", code, e.stdout.String(), e.stderr.String())
	}
	for _, l := range readJSONLines(t, filepath.Join(e.run, "witness.jsonl")) {
		if l.ClaimID == "C-006" || l.ClaimID == "C-007" {
			t.Fatalf("a not-a-fact claim reached the witness: %+v", l)
		}
	}
	md, html := i2Report(t, e.run)
	sec := mdSection(md, "Not a fact (opinion, goal, forecast)")
	for _, want := range []string{"C-006", i2Opinion, "opinion", "C-007", i2Goal, "goal"} {
		if !strings.Contains(sec, want) {
			t.Errorf("the Not a fact section lacks %q:\n%s", want, sec)
		}
	}
	if strings.Contains(md, "### C-006") || strings.Contains(md, "### C-007") {
		t.Error("a not-a-fact claim has a claim block")
	}
	if !strings.Contains(html, "<h2>Not a fact (opinion, goal, forecast)</h2>") || !strings.Contains(html, i2Opinion) {
		t.Error("report.html does not list the opinion under its heading")
	}
}

// A hand-made folder with no selection holds every row in claims.jsonl: a not-a-fact row there is still not a claim block.
func TestI2NotAFactInClaimsJSONLWithoutASelectionIsStillNotAClaimBlock(t *testing.T) {
	dir := i2Run(t)
	for _, n := range []string{"selection.json", "ranking.json", "claims-all.jsonl"} {
		if err := os.Remove(filepath.Join(dir, n)); err != nil {
			t.Fatal(err)
		}
	}
	i2Append(t, filepath.Join(dir, "claims.jsonl"), i2Claim("C-006", i2Opinion, "opinion", "N"))
	md, _ := i2Report(t, dir)
	if strings.Contains(md, "### C-006") {
		t.Error("a not-a-fact claim has a claim block")
	}
	if !strings.Contains(mdSection(md, "Not a fact (opinion, goal, forecast)"), i2Opinion) {
		t.Error("the opinion is not listed")
	}
}

func TestI2NoNotAFactRowSaysNone(t *testing.T) {
	md, _ := i2Report(t, i2Run(t))
	if !strings.Contains(strings.ToLower(mdSection(md, "Not a fact (opinion, goal, forecast)")), "none") {
		t.Error("an empty Not a fact section does not say none")
	}
}

// A2.3: a not-shown claim shows its owner: the prover's, else the publisher.
func TestI2OwnerOfANotShownClaim(t *testing.T) {
	dir := i2Run(t)
	md, _ := i2Report(t, dir)
	block := claimBlock(md, "C-002")
	if !strings.Contains(block, "owner: the publisher") {
		t.Errorf("C-002 (no evidence published) has no default owner line:\n%s", block)
	}
	for _, id := range []string{"C-001", "C-003"} { // evidenced, contradicted
		if b := claimBlock(md, id); b == "" || strings.Contains(b, "owner:") {
			t.Errorf("%s: block %q must exist and have no owner line", id, b)
		}
	}

	dir = i2Run(t)
	p := filepath.Join(dir, "prove.jsonl")
	b := readFile(t, p)
	b = strings.Replace(b, `"note":"Only the page itself says so."`, `"note":"Only the page itself says so.","owner":"Acme Labs"`, 1)
	if err := os.WriteFile(p, []byte(b), 0o644); err != nil {
		t.Fatal(err)
	}
	md, _ = i2Report(t, dir)
	block = claimBlock(md, "C-002")
	if !strings.Contains(block, "owner: Acme Labs") || strings.Contains(block, "owner: the publisher") {
		t.Errorf("C-002 does not show its named owner:\n%s", block)
	}
}

// A2.4 and the section itself.
func TestI2WhoThisIsNotFor(t *testing.T) {
	md, html := i2Report(t, i2Run(t))
	if !strings.Contains(mdSection(md, "Who this is not for"), "not stated by the publisher") {
		t.Error("no not-for statement: the section must say not stated by the publisher")
	}
	if !strings.Contains(html, "<h2>Who this is not for</h2>") {
		t.Error("no heading in report.html")
	}
	dir := i2Run(t)
	i2Append(t, filepath.Join(dir, "claims-all.jsonl"), i2Claim("C-008", i2NotFor, "not-for", "A"))
	md, _ = i2Report(t, dir)
	sec := mdSection(md, "Who this is not for")
	if !strings.Contains(sec, i2NotFor) || strings.Contains(sec, "not stated by the publisher") {
		t.Errorf("a not-for statement is not listed alone:\n%s", sec)
	}
}

func TestI2LimitsIsLastAndStatesTheLimits(t *testing.T) {
	dir := i2Run(t)
	if err := os.MkdirAll(filepath.Join(dir, "askback"), 0o755); err != nil {
		t.Fatal(err)
	}
	i2Append(t, filepath.Join(dir, "askback", "breaker.jsonl"),
		`{"id":"C-001","question":"yes","record_id":"r1","facts":[],"not_shown":null,"note":"n","at":"2026-12-02T10:00:00Z","model":"acme/second-1"}`)
	md, html := i2Report(t, dir)
	var h2 []string
	for _, l := range strings.Split(md, "\n") {
		if strings.HasPrefix(l, "## ") {
			h2 = append(h2, l)
		}
	}
	if h2[len(h2)-1] != "## Limits" {
		t.Fatalf("the report does not end with Limits: %v", h2)
	}
	if !strings.HasSuffix(strings.TrimSpace(html), "</body>\n</html>") || strings.LastIndex(html, "<h2>") != strings.Index(html, "<h2>Limits</h2>") {
		t.Error("report.html does not end with Limits")
	}
	lim := strings.ToLower(mdSection(md, "Limits"))
	for _, want := range []string{"sign-in", "other languages", "outside the source list", "the evidence shows the claim, not that",
		"one round", "claude-opus-5-5", "acme/second-1", "not recorded"} {
		if !strings.Contains(lim, want) {
			t.Errorf("Limits lacks %q:\n%s", want, lim)
		}
	}
}

// The graders' model named in Limits is the plugin's.
func TestI2GradersModelIsThePluginsModel(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "..", "plugins", "argus-claims", "toolkit", "grade_request.py"))
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`MODEL, EFFORT, MAX_TOKENS, BATCH = "([^"]+)", "([^"]+)"`).FindStringSubmatch(string(b))
	if m == nil || m[1] != reportGradersModel || m[2] != reportGradersEffort {
		t.Fatalf("grade_request.py says %v, the report says %s at %s", m, reportGradersModel, reportGradersEffort)
	}
}

func TestI2RequiredHeadingsAreTheListed(t *testing.T) {
	if strings.Join(reportRequiredHeadings, "|") != strings.Join(i2Required, "|") {
		t.Fatalf("required headings: %v", reportRequiredHeadings)
	}
}

// The gate: take any one required section out and the render fails, names the heading and writes nothing.
func TestI2RemovingAnyRequiredSectionFailsTheRenderAndWritesNothing(t *testing.T) {
	defer func() { reportNodesHook = nil }()
	for _, h := range i2Required {
		reportNodesHook = func(ns []reportNode) []reportNode {
			var out []reportNode
			skip := false
			for _, n := range ns {
				if n.kind == "h2" {
					skip = n.text == h
				}
				if !skip {
					out = append(out, n)
				}
			}
			return out
		}
		dir := i2Run(t)
		var out, errb strings.Builder
		code := run([]string{"audit", "report", dir}, strings.NewReader(""), &out, &errb)
		if code == 0 {
			t.Errorf("%q: the render passed without it", h)
		}
		if !strings.Contains(errb.String(), h) {
			t.Errorf("%q: stderr does not name it: %s", h, errb.String())
		}
		for _, n := range []string{"audit-report.md", "audit-report.html"} {
			if _, err := os.Stat(filepath.Join(dir, n)); err == nil {
				t.Errorf("%q: %s was written", h, n)
			}
		}
	}
}

// The gate also checks the rendered text, not only the nodes: a heading missing from either rendering fails.
func TestI2GateReadsTheRenderedText(t *testing.T) {
	render := func(skipMD, skipHTML string) (string, string) {
		var md, html strings.Builder
		for _, h := range i2Required {
			if h != skipMD {
				md.WriteString("## " + h + "\n\n")
			}
			if h != skipHTML {
				html.WriteString("<h2>" + h + "</h2>\n")
			}
		}
		return md.String(), html.String()
	}
	if md, html := render("", ""); missingHeading(md, html) != "" {
		t.Fatalf("a complete report misses %q", missingHeading(md, html))
	}
	for _, h := range i2Required {
		if md, html := render(h, ""); missingHeading(md, html) != h {
			t.Errorf("md without %q: missing %q", h, missingHeading(md, html))
		}
		if md, html := render("", h); missingHeading(md, html) != h {
			t.Errorf("html without %q: missing %q", h, missingHeading(md, html))
		}
	}
}
