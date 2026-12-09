// SPDX-License-Identifier: Apache-2.0

//go:build !windows

package cli

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// `onedroid audit <source> [<source> ...]`: one to ten sources, each a page at an https address or a local file, all in
// the run's sources file in the order given.

func writeMultiFile(t *testing.T, dir, name, text string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func multiSources(t *testing.T, runs, id string) []map[string]string {
	t.Helper()
	var sources []map[string]string
	if err := json.Unmarshal([]byte(readFile(t, filepath.Join(runs, id+".sources.json"))), &sources); err != nil {
		t.Fatal(err)
	}
	return sources
}

func multiSettings(t *testing.T, runs, id string) map[string]any {
	t.Helper()
	var set map[string]any
	if err := json.Unmarshal([]byte(readFile(t, filepath.Join(runs, id+".onedroid.json"))), &set); err != nil {
		t.Fatal(err)
	}
	return set
}

func TestAuditSeveralSourcesGoIntoTheSourcesFileInTheOrderGiven(t *testing.T) {
	e := acStart(t, "3 12", "claude", 0)
	e.consent(t)
	file := writeMultiFile(t, e.project, "notes.md", "We ship every Friday.\n")
	code, out, errs := audit(t, "", "https://Example.com/docs", "notes.md", "https://other.org/pricing", "--run", "m1")
	if code != 0 {
		t.Fatalf("exit %d\n%s\n%s", code, out, errs)
	}
	runs := filepath.Join(e.project, "argus-claims-runs")
	sources := multiSources(t, runs, "m1")
	real, _ := filepath.EvalSymlinks(file)
	if len(sources) != 3 || sources[0]["url"] != "https://Example.com/docs" || (sources[1]["file"] != file && sources[1]["file"] != real) ||
		sources[2]["url"] != "https://other.org/pricing" {
		t.Fatalf("sources %v", sources)
	}
	set := multiSettings(t, runs, "m1")
	kinds, _ := set["kinds"].([]any)
	if fmt.Sprint(kinds) != "[url file url]" {
		t.Fatalf("the settings keep one kind for each source, in order: %v", set)
	}
	// an older onedroid reads kind alone: with any file among the sources it must read "file", so it applies the file rule
	// (redacts, fetches nothing) to the whole run rather than to none of it
	if set["kind"] != "file" {
		t.Fatalf(`a run with a file among its sources has kind "file", even when the first source is a page: %v`, set)
	}
	a := e.claudeArgs(t)
	if want := "/argus-claims:run new m1 example.com example.com " + filepath.Join(runs, "m1.sources.json") + " none none none"; a[len(a)-1] != want {
		t.Fatalf("prompt %q, want %q", a[len(a)-1], want)
	}
}

func TestAuditSeveralSourcesTheDomainIsTheFirstUrlsHostAndThePublisherTheFirstSources(t *testing.T) {
	e := acStart(t, "3 12", "claude", 0)
	e.consent(t)
	writeMultiFile(t, e.project, "draft notes.md", "We ship every Friday.\n")
	// a file first: the domain is still the first URL's host, the default publisher is the first source's (the file's name)
	if code, _, errs := audit(t, "", "draft notes.md", "https://Example.com/docs", "https://other.org/", "--run", "m2"); code != 0 {
		t.Fatalf("exit %d %s", code, errs)
	}
	a := e.claudeArgs(t)
	if got := a[len(a)-1]; !strings.HasPrefix(got, `/argus-claims:run new m2 example.com "draft notes.md" `) {
		t.Fatalf("prompt %q", got)
	}
	// --publisher overrides
	if code, _, errs := audit(t, "", "draft notes.md", "https://Example.com/docs", "--publisher", "Acme", "--run", "m3"); code != 0 {
		t.Fatalf("exit %d %s", code, errs)
	}
	a = e.claudeArgs(t)
	if got := a[len(a)-1]; !strings.HasPrefix(got, `/argus-claims:run new m3 example.com Acme `) {
		t.Fatalf("prompt %q", got)
	}
}

func TestAuditSeveralFilesTheDomainIsLocalInvalid(t *testing.T) {
	e := acStart(t, "3 12", "claude", 0)
	e.consent(t)
	writeMultiFile(t, e.project, "a.md", "We ship every Friday.\n")
	writeMultiFile(t, e.project, "b.md", "We answer in a day.\n")
	if code, _, errs := audit(t, "", "a.md", "b.md", "--run", "m4"); code != 0 {
		t.Fatalf("exit %d %s", code, errs)
	}
	a := e.claudeArgs(t)
	if got := a[len(a)-1]; !strings.HasPrefix(got, "/argus-claims:run new m4 local.invalid a.md ") {
		t.Fatalf("prompt %q", got)
	}
	if set := multiSettings(t, filepath.Join(e.project, "argus-claims-runs"), "m4"); set["kind"] != "file" {
		t.Fatalf("settings %v", set)
	}
}

func TestAuditTenSourcesAreFineAndElevenAreAUsageError(t *testing.T) {
	e := acStart(t, "3 12", "claude", 0)
	e.consent(t)
	var urls []string
	for i := 1; i <= 11; i++ {
		urls = append(urls, fmt.Sprintf("https://example.com/p%d", i))
	}
	if code, _, errs := audit(t, "", append(append([]string{}, urls[:10]...), "--run", "m5")...); code != 0 {
		t.Fatalf("ten sources: exit %d %s", code, errs)
	}
	os.Remove(e.args)
	code, out, errs := audit(t, "", append(append([]string{}, urls...), "--run", "m6")...)
	if code != 2 || e.claudeRan() || out != "" {
		t.Fatalf("eleven sources: exit %d, claude ran %v, stdout %q", code, e.claudeRan(), out)
	}
	if strings.Count(strings.TrimSpace(errs), "\n") != 0 || !strings.Contains(errs, "at most 10 sources") {
		t.Fatalf("want one line naming the limit, got %q", errs)
	}
	if _, err := os.Stat(filepath.Join(e.project, "argus-claims-runs", "m6.sources.json")); err == nil {
		t.Fatal("a refused run wrote its sources")
	}
}

func TestAuditTheSameSourceTwiceIsAUsageError(t *testing.T) {
	e := acStart(t, "3 12", "claude", 0)
	e.consent(t)
	writeMultiFile(t, e.project, "a.md", "We ship every Friday.\n")
	for _, args := range [][]string{
		{"https://example.com/a", "https://example.com/b", "https://example.com/a"},
		{"a.md", "https://example.com/", "./a.md"},
		{"a.md", filepath.Join(e.project, "a.md")},
	} {
		os.Remove(e.args)
		code, out, errs := audit(t, "", args...)
		if code != 2 || e.claudeRan() || out != "" {
			t.Errorf("%v: exit %d, claude ran %v, stdout %q", args, code, e.claudeRan(), out)
		}
		if strings.Count(strings.TrimSpace(errs), "\n") != 0 || !strings.Contains(errs, "more than once") {
			t.Errorf("%v: want one line naming the rule, got %q", args, errs)
		}
	}
	// two different pages on one host are two sources
	if code, _, errs := audit(t, "", "https://example.com/a", "https://example.com/b", "--run", "m7"); code != 0 {
		t.Fatalf("two pages of one host: exit %d %s", code, errs)
	}
}

func TestAuditTheEstimateCountsAPageObservationForEachUrlSource(t *testing.T) {
	e := acStart(t, "3 12", "claude", 0)
	e.consent(t)
	writeMultiFile(t, e.project, "a.md", "We ship every Friday.\n")
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"https://example.com/a", "https://example.com/b", "a.md", "https://example.com/c"}, "plus 3 page observation x 5 credits"},
		{[]string{"a.md", "https://example.com/a"}, "plus 1 page observation x 5 credits"},
	} {
		code, out, errs := audit(t, "", append(tc.args, "--run", fmt.Sprintf("est%d", len(tc.args)))...)
		if code != 0 || !strings.Contains(out, tc.want) {
			t.Errorf("%v: exit %d %s\nwant %q in\n%s", tc.args, code, errs, tc.want, out)
		}
	}
	code, out, _ := audit(t, "", "a.md", "--run", "est1")
	if code != 0 || !strings.Contains(out, "no page observation") {
		t.Errorf("one file: %d %s", code, out)
	}
}

// ---------- the witness step decides for each source ----------

// A run of a page and a local file: the file's text is redacted and nothing it cites is fetched, the page is compared with its
// live copy and what it cites is fetched.
func TestAuditWitnessAMixedRunAppliesTheFileRuleToTheFileAndTheLivePageRuleToThePage(t *testing.T) {
	f := &awFake{}
	e := awStart(t, f, true, true)
	secret := "ghp_" + strings.Repeat("a1B2", 9)
	idx := filepath.Join(e.run, "corpus", "example.com-index.html.txt")
	if err := os.WriteFile(idx, []byte(readFile(t, idx)+"deploy token "+secret+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// the first source is a page (pricing), the second a local file (index): C-003 comes from the page, C-001 and C-002 from the file
	if err := os.WriteFile(filepath.Join(e.runs, "a-fixture.onedroid.json"), []byte(`{"kind":"url","kinds":["url","file"],"share_days":30,"max_credits":300,"max":25,"importance":"high"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	index := `[{"file":"example.com-index.html","url":"file:///work/draft.md","sha256":"00"},{"file":"example.com-pricing.html","url":"https://example.com/pricing","sha256":"00"}]`
	if err := os.WriteFile(filepath.Join(e.run, "corpus", "index.json"), []byte(index), 0o644); err != nil {
		t.Fatal(err)
	}
	if code := e.witness(t); code != 0 {
		t.Fatalf("exit %d\n%s\n%s", code, e.stdout.String(), e.stderr.String())
	}
	pages := f.checksOf("match.text")
	if len(pages) != 1 {
		t.Fatalf("the page is compared with its live copy, the file is not: %d match.text calls", len(pages))
	}
	if n := len(f.checksOf("page.live")); n != 0 {
		t.Fatalf("what a local file cites is never fetched: %d page.live calls", n)
	}
	for _, c := range f.checksOf("") {
		for _, ev := range c.Evidence {
			if strings.Contains(string(ev.Bytes), secret) {
				t.Fatalf("a credential in the file left the machine, in %s", c.Method)
			}
		}
	}
}

func TestAuditWitnessAMixedRunFetchesWhatAPageCitesButRedactsTheFile(t *testing.T) {
	f := &awFake{}
	e := awStart(t, f, true, true)
	secret := "ghp_" + strings.Repeat("a1B2", 9)
	pricing := filepath.Join(e.run, "corpus", "example.com-pricing.html.txt")
	if err := os.WriteFile(pricing, []byte(readFile(t, pricing)+"deploy token "+secret+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// the page is the index (it cites https://example.com/changelog), the file is the pricing text
	if err := os.WriteFile(filepath.Join(e.runs, "a-fixture.onedroid.json"), []byte(`{"kind":"url","kinds":["url","file"],"share_days":30,"max_credits":300,"max":25,"importance":"high"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	index := `[{"file":"example.com-index.html","url":"https://example.com/","sha256":"00"},{"file":"example.com-pricing.html","url":"file:///work/pricing.md","sha256":"00"}]`
	if err := os.WriteFile(filepath.Join(e.run, "corpus", "index.json"), []byte(index), 0o644); err != nil {
		t.Fatal(err)
	}
	if code := e.witness(t); code != 0 {
		t.Fatalf("exit %d\n%s\n%s", code, e.stdout.String(), e.stderr.String())
	}
	if n := len(f.checksOf("match.text")); n != 1 {
		t.Fatalf("one page is compared with its live copy: %d match.text calls", n)
	}
	if n := len(f.checksOf("page.live")); n != 1 {
		t.Fatalf("what the page cites is fetched: %d page.live calls", n)
	}
	for _, c := range f.checksOf("") {
		for _, ev := range c.Evidence {
			if strings.Contains(string(ev.Bytes), secret) {
				t.Fatalf("a credential in the file left the machine, in %s", c.Method)
			}
		}
	}
}

// An address whose host and path appear in a local file's text is never sent to be fetched, whichever claim cites it: the
// scheme, query, #fragment and a trailing "/" make no difference, and the host is matched in any case.
func TestAuditWitnessNeverFetchesAnAddressALocalFileNames(t *testing.T) {
	for _, tc := range []struct {
		mention string
		live    int
	}{
		{"", 1}, // the control: the file does not name it, so what the page cites is fetched
		{"see https://example.com/changelog for the plan\n", 0},
		{"see example.com/changelog for the plan\n", 0},
		{"see EXAMPLE.com/changelog/ for the plan\n", 0},
		{"see http://example.com/changelog?x=1#top for the plan\n", 0},
		{"see example.com/other for the plan\n", 1},
	} {
		t.Run(strings.TrimSpace(tc.mention), func(t *testing.T) {
			f := &awFake{}
			e := awStart(t, f, true, true)
			pricing := filepath.Join(e.run, "corpus", "example.com-pricing.html.txt")
			if err := os.WriteFile(pricing, []byte(readFile(t, pricing)+tc.mention), 0o644); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(e.runs, "a-fixture.onedroid.json"), []byte(`{"kind":"file","kinds":["url","file"],"share_days":30,"max_credits":300,"max":25,"importance":"high"}`), 0o644); err != nil {
				t.Fatal(err)
			}
			index := `[{"file":"example.com-index.html","url":"https://example.com/","sha256":"00"},{"file":"example.com-pricing.html","url":"file:///work/pricing.md","sha256":"00"}]`
			if err := os.WriteFile(filepath.Join(e.run, "corpus", "index.json"), []byte(index), 0o644); err != nil {
				t.Fatal(err)
			}
			if code := e.witness(t); code != 0 {
				t.Fatalf("exit %d\n%s\n%s", code, e.stdout.String(), e.stderr.String())
			}
			if n := len(f.checksOf("page.live")); n != tc.live {
				t.Fatalf("page.live calls: got %d, want %d", n, tc.live)
			}
		})
	}
}

// A local .html file can name an address only in a link: its corpus text has no tags, so the raw saved file is read too
// (the prover sees raw lines in its check results, prover.md). The judgement that cited it says why it was not observed.
func TestAuditWitnessNeverFetchesAnAddressOnlyInALocalFilesLink(t *testing.T) {
	f := &awFake{}
	e := awStart(t, f, true, true)
	raw := filepath.Join(e.run, "sources", "example.com-pricing.html")
	if err := os.WriteFile(raw, []byte(readFile(t, raw)+`<a href="https://example.com/changelog">Plan</a>`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(readFile(t, filepath.Join(e.run, "corpus", "example.com-pricing.html.txt")), "example.com/changelog") {
		t.Fatal("the corpus text already names it: the test would not test the raw file")
	}
	// C-001's judgement cites the address alone, so withholding it is what keeps the judgement from being sent
	prove := filepath.Join(e.run, "prove.jsonl")
	rows := strings.Replace(readFile(t, prove), `{"ref":"sources/example.com-index.html#L2","quote":"We ship every Friday."},{"ref":"repo/CHANGELOG.md#L2-3","quote":"Friday 2026-11-27: release 1.4."},`, "", 1)
	if strings.Contains(rows, "repo/CHANGELOG.md") {
		t.Fatal("the fixture's C-001 refs were not found to cut")
	}
	if err := os.WriteFile(prove, []byte(rows), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(e.runs, "a-fixture.onedroid.json"), []byte(`{"kind":"file","kinds":["url","file"],"share_days":30,"max_credits":300,"max":25,"importance":"high"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	index := `[{"file":"example.com-index.html","url":"https://example.com/","sha256":"00"},{"file":"example.com-pricing.html","url":"file:///work/pricing.html","sha256":"00"}]`
	if err := os.WriteFile(filepath.Join(e.run, "corpus", "index.json"), []byte(index), 0o644); err != nil {
		t.Fatal(err)
	}
	e.witness(t)
	if n := len(f.checksOf("page.live")); n != 0 {
		t.Fatalf("an address in a local file's link is never fetched: %d page.live calls", n)
	}
	if out := e.stdout.String() + e.stderr.String(); !strings.Contains(out, "withheld: a local file of this run names this address") ||
		strings.Contains(out, "its page check did not find it live") {
		t.Fatalf("the judgement says the address was withheld, not that it was not live:\n%s", out)
	}
}

// The same holds for a disprove side: C-003 (found on the page) is CONTRADICTED, and its side cites an address the file names.
func TestAuditWitnessNeverFetchesADisproveSideALocalFileNames(t *testing.T) {
	for _, tc := range []struct {
		mention   string
		termsLive bool
	}{
		{"", true},
		{"our terms draft: example.com/terms\n", false},
	} {
		t.Run(strings.TrimSpace(tc.mention), func(t *testing.T) {
			f := &awFake{}
			e := awStart(t, f, true, true)
			// the page is the pricing (C-003 is found there), the local file is the index text
			draft := filepath.Join(e.run, "corpus", "example.com-index.html.txt")
			if err := os.WriteFile(draft, []byte(readFile(t, draft)+tc.mention), 0o644); err != nil {
				t.Fatal(err)
			}
			dis := filepath.Join(e.run, "disprove.jsonl")
			rows := strings.Replace(readFile(t, dis), `"quote":"There is a free trial for 14 days."}]`,
				`"quote":"There is a free trial for 14 days."},{"ref":"https://example.com/terms#200","quote":"no free plan"}]`, 1)
			if !strings.Contains(rows, "example.com/terms") {
				t.Fatal("the fixture's C-003 side was not found to extend")
			}
			if err := os.WriteFile(dis, []byte(rows), 0o644); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(e.runs, "a-fixture.onedroid.json"), []byte(`{"kind":"file","kinds":["url","file"],"share_days":30,"max_credits":300,"max":25,"importance":"high"}`), 0o644); err != nil {
				t.Fatal(err)
			}
			index := `[{"file":"example.com-index.html","url":"file:///work/draft.md","sha256":"00"},{"file":"example.com-pricing.html","url":"https://example.com/pricing","sha256":"00"}]`
			if err := os.WriteFile(filepath.Join(e.run, "corpus", "index.json"), []byte(index), 0o644); err != nil {
				t.Fatal(err)
			}
			if code := e.witness(t); code != 0 {
				t.Fatalf("exit %d\n%s\n%s", code, e.stdout.String(), e.stderr.String())
			}
			terms := false
			for _, c := range f.checksOf("page.live") {
				terms = terms || strings.Contains(fmt.Sprint(c.Args), "example.com/terms")
			}
			if terms != tc.termsLive {
				t.Fatalf("example.com/terms fetched: %v, want %v (page.live calls %d)", terms, tc.termsLive, len(f.checksOf("page.live")))
			}
		})
	}
}

// claims-verification, 9 Dec 2026 (run a-20261209T134612): every claim was found in a local file (a post), and the judgements
// cite saved web pages no claim was found on. A saved web page's lines reach the judge only as the witness's observation of
// it, so such a page is page-checked too (one observation each), and the judge gets that observation. A page that only a
// judgement never sent cites is not checked: no observation is charged for nothing.
func TestAuditWitnessChecksASavedWebPageOnlyAJudgementCites(t *testing.T) {
	setup := func(t *testing.T, f *awFake) *awEnv {
		e := awStart(t, f, true, true)
		// every claim is found in the local file (the pricing file); the index is a saved web page no claim is found on
		claims := filepath.Join(e.run, "claims.jsonl")
		rows := strings.NewReplacer(`"locator":"sources/example.com-index.html L2"`, `"locator":"sources/example.com-pricing.html L1"`,
			`"locator":"sources/example.com-index.html L4-5"`, `"locator":"sources/example.com-pricing.html L2"`).Replace(readFile(t, claims))
		if strings.Contains(rows, "sources/example.com-index.html L") {
			t.Fatal("the fixture's claim locators were not found to move")
		}
		e.write(t, "claims.jsonl", rows)
		if err := os.WriteFile(filepath.Join(e.runs, "a-fixture.onedroid.json"), []byte(`{"kind":"file","kinds":["url","file"],"share_days":30,"max_credits":300,"max":25,"importance":"high"}`), 0o644); err != nil {
			t.Fatal(err)
		}
		e.write(t, "corpus/index.json", `[{"file":"example.com-index.html","url":"https://example.com/","sha256":"00"},{"file":"example.com-pricing.html","url":"file:///work/post.md","sha256":"00"}]`)
		return e
	}
	matchURLs := func(f *awFake) []string {
		var out []string
		for _, c := range f.checksOf("match.text") {
			for _, ev := range c.Evidence {
				if ev.Kind == "url" {
					out = append(out, ev.URL)
				}
			}
		}
		return out
	}
	const notConfirmed = "was not confirmed against the live page"

	t.Run("cited by a judgement", func(t *testing.T) {
		f := &awFake{}
		e := setup(t, f) // C-001's prove pass and C-003's disprove pass cite the index page
		if code := e.witness(t); code != 0 {
			t.Fatalf("exit %d\n%s\n%s", code, e.stdout.String(), e.stderr.String())
		}
		if got := matchURLs(f); len(got) != 1 || got[0] != "https://example.com/" {
			t.Fatalf("the cited saved web page is page-checked once: match.text pages %v", got)
		}
		if !strings.Contains(e.stdout.String(), "page observations (match.text, page.live): 1 page(s)") {
			t.Fatalf("the estimate charges the page check:\n%s", e.stdout.String())
		}
		if n := len(f.checksOf("page.live")); n != 0 {
			t.Fatalf("a claim found in a local file fetches no unsaved address: %d page.live calls", n)
		}
		indexObs := obsOf("https://example.com/")
		for _, statement := range []string{"We ship every Friday.", "There is no free trial."} {
			var j *awCall
			for _, c := range f.checksOf("judge.supports") {
				if c.Statement == statement {
					c := c
					j = &c
				}
			}
			if j == nil || !slices.ContainsFunc(j.Evidence, func(ev awEv) bool { return ev.Kind == "observation" && ev.ID == indexObs }) {
				t.Fatalf("%q is judged with the index page's observation %s: %+v", statement, indexObs, j)
			}
		}
		for _, l := range e.lines(t) {
			if strings.Contains(l.Note, notConfirmed) {
				t.Fatalf("a line still says the saved copy was not confirmed: %+v", l)
			}
		}
	})

	t.Run("cited only by a disprove pass", func(t *testing.T) {
		f := &awFake{}
		e := setup(t, f)
		prove := strings.Replace(readFile(t, filepath.Join(e.run, "prove.jsonl")), `{"ref":"sources/example.com-index.html#L2","quote":"We ship every Friday."},`, "", 1)
		if strings.Contains(prove, "sources/example.com-index.html") {
			t.Fatal("the fixture's C-001 ref was not found to cut")
		}
		e.write(t, "prove.jsonl", prove)
		if code := e.witness(t); code != 0 {
			t.Fatalf("exit %d\n%s\n%s", code, e.stdout.String(), e.stderr.String())
		}
		if got := matchURLs(f); len(got) != 1 || got[0] != "https://example.com/" {
			t.Fatalf("C-003's disprove pass cites the saved web page: match.text pages %v", got)
		}
		if l := lineFor(e.lines(t), "C-003", "judge.supports", 0); l == nil || !slices.Contains(l.ObservationIDs, obsOf("https://example.com/")) {
			t.Fatalf("C-003's judge line names the page's observation: %+v", l)
		}
	})

	// trilix, 9 Dec 2026 (#139): a local file that names a saved source page's address does not withhold that page's
	// check. The person gave the page as a source, so it is compared with its live copy as every page source is.
	t.Run("a local file names the saved source page", func(t *testing.T) {
		f := &awFake{}
		e := setup(t, f)
		post := filepath.Join(e.run, "corpus", "example.com-pricing.html.txt")
		e.write(t, "corpus/example.com-pricing.html.txt", readFile(t, post)+"More at https://example.com/ today.\n")
		set, err := loadAuditSettings(e.run)
		if err != nil {
			t.Fatal(err)
		}
		run, err := loadAuditRun(e.run, set)
		if err != nil {
			t.Fatal(err)
		}
		if !run.namedInLocalFile("https://example.com/") {
			t.Fatal("the local file must name the page's address, or this test tests nothing")
		}
		if code := e.witness(t); code != 0 {
			t.Fatalf("exit %d\n%s\n%s", code, e.stdout.String(), e.stderr.String())
		}
		if got := matchURLs(f); len(got) != 1 || got[0] != "https://example.com/" {
			t.Fatalf("the saved source page is still page-checked: match.text pages %v", got)
		}
		if l := lineFor(e.lines(t), "C-003", "judge.supports", 0); l == nil || !slices.Contains(l.ObservationIDs, obsOf("https://example.com/")) {
			t.Fatalf("C-003 is judged with the page's observation: %+v", l)
		}
	})

	// C-001 of that run: the judgement cited only an address the run never saved. A claim found in a local file fetches no
	// address, so the line says that, not that a page check did not find the page live (none was made).
	t.Run("an address a claim in a local file cites", func(t *testing.T) {
		f := &awFake{}
		e := setup(t, f)
		e.disproveC3(t, `{"ref":"https://example.com/changelog#200","quote":"x"}`)
		e.witness(t)
		l := lineFor(e.lines(t), "C-003", "judge.supports", 0)
		// trilix e13e99ed/4ba34df7: never "fetches no address", since a saved source page it cites is checked live
		if l == nil || l.Outcome != "" || !strings.Contains(l.Note, "the run saved no copy of it, and a claim found in a local file never fetches an unsaved address") ||
			strings.Contains(l.Note, "fetches no address") ||
			!strings.Contains(l.Note, "https://example.com/changelog") || strings.Contains(l.Note, "did not find it live") {
			t.Fatalf("C-003's line: %+v", l)
		}
	})

	t.Run("cited only by a judgement not sent", func(t *testing.T) {
		f := &awFake{}
		e := setup(t, f)
		// C-001 cites the index no more; C-003 cites its own file only; C-002 (NO EVIDENCE PUBLISHED, never judged) cites it
		prove := strings.Replace(readFile(t, filepath.Join(e.run, "prove.jsonl")), `{"ref":"sources/example.com-index.html#L2","quote":"We ship every Friday."},`, "", 1)
		prove = strings.Replace(prove, `"refs":[],"note":"Only the page itself says so."`, `"refs":[{"ref":"sources/example.com-index.html#L4","quote":"Support answers"}],"note":"x"`, 1)
		// and C-003 (CONTRADICTED: its disprove pass is what the judge is sent) has a prove pass that cites it
		prove = strings.Replace(prove, `"evidence":"none","refs":[]`, `"evidence":"none","refs":[{"ref":"sources/example.com-index.html#L5","quote":"free of charge"}]`, 1)
		if strings.Count(prove, "sources/example.com-index.html") != 2 {
			t.Fatal("the fixture's prove refs were not found to change")
		}
		e.write(t, "prove.jsonl", prove)
		e.disproveC3(t, refPricing)
		// C-002's disprove pass too: whichever pass a judgement would take, a judgement not sent charges no page
		dis := strings.Replace(readFile(t, filepath.Join(e.run, "disprove.jsonl")), `{"id":"C-002","contradiction":"no","confidence":"high","refs":[]`,
			`{"id":"C-002","contradiction":"no","confidence":"high","refs":[{"ref":"sources/example.com-index.html#L4","quote":"Support answers"}]`, 1)
		if !strings.Contains(dis, "example.com-index.html#L4") {
			t.Fatal("the fixture's C-002 disprove row was not found to change")
		}
		e.write(t, "disprove.jsonl", dis)
		e.witness(t)
		if got := matchURLs(f); len(got) != 0 {
			t.Fatalf("no judgement sent cites a saved web page, so none is checked: match.text pages %v", got)
		}
	})
}

// ---------- the reports show every source ----------

func TestAuditClaimWhereShowsEverySourceTheClaimWasFoundIn(t *testing.T) {
	var c auditClaim
	if err := json.Unmarshal([]byte(`{"id":"C-001","claim":"x","sources":[{"url":"https://example.com/","locator":"sources/example.com-index.html L2"},{"url":"https://example.com/pricing","locator":"sources/example.com-pricing.html L3-4"},{"url":"https://example.com/","locator":"sources/example.com-index.html L2"}]}`), &c); err != nil {
		t.Fatal(err)
	}
	want := "sources/example.com-index.html, line 2; sources/example.com-pricing.html, line 3"
	if got := claimWhere(c); got != want {
		t.Errorf("where %q, want %q", got, want)
	}
	if claimFile(c) != "example.com-index.html" {
		t.Errorf("the witness keeps reading the first source's file: %q", claimFile(c))
	}
	var one auditClaim
	json.Unmarshal([]byte(`{"id":"C-002","claim":"x","sources":[{"url":"https://example.com/","locator":"sources/example.com-index.html L4-5"}]}`), &one)
	if got := claimWhere(one); got != "sources/example.com-index.html, line 4" {
		t.Errorf("one source: %q", got)
	}
}

func TestAuditReportListsEverySource(t *testing.T) {
	f := &awFake{}
	e := awStart(t, f, true, true)
	if code := e.witness(t); code != 0 {
		t.Fatalf("witness exit %d\n%s", code, e.stderr.String())
	}
	if err := os.WriteFile(filepath.Join(e.runs, "a-fixture.onedroid.json"), []byte(`{"kind":"url","kinds":["url","file"],"share_days":30,"max_credits":300,"max":25,"importance":"high"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(e.runs, "a-fixture.sources.json"), []byte(`[{"url":"https://example.com/"},{"file":"/home/me/notes.md"}]`), 0o644); err != nil {
		t.Fatal(err)
	}
	claims := filepath.Join(e.run, "claims.jsonl")
	text := strings.Replace(readFile(t, claims), `"locator":"sources/example.com-index.html L2"}]`, `"locator":"sources/example.com-index.html L2"},{"url":"https://example.com/pricing","locator":"sources/example.com-pricing.html L3"}]`, 1)
	if err := os.WriteFile(claims, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	if code := run([]string{"audit", "report", e.run}, strings.NewReader(""), &e.stdout, &e.stderr); code != 0 {
		t.Fatalf("report exit %d\n%s", code, e.stderr.String())
	}
	md := readFile(t, filepath.Join(e.run, "audit-report.md"))
	for _, want := range []string{"Sources: https://example.com/ (a page), notes.md (a local file).", "where: sources/example.com-index.html, line 2; sources/example.com-pricing.html, line 3"} {
		if !strings.Contains(md, want) {
			t.Errorf("the report lacks %q", want)
		}
	}
	if strings.Contains(md, "/home/me") {
		t.Error("a local file's folder is in the report")
	}
}
