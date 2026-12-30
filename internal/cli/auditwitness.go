// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/OneDro1d/onedroid-indie/claimrecord"
	"github.com/OneDro1d/onedroid-indie/internal/claimcheck"
	"github.com/OneDro1d/onedroid-indie/internal/recorder"
	"github.com/OneDro1d/onedroid-indie/internal/safefile"
)

// `onedroid audit witness RUN`: the claim witness's checks of a finished argus-claims run.
//
// It reads RUN/claims.jsonl, verdicts.jsonl, prove.jsonl, disprove.jsonl and RUN/corpus/ (the toolkit's `corpus export`),
// writes RUN/onedroid-claims.jsonl (the claims as Indie claim rows) and RUN/witness.jsonl (one line per call), and sends,
// in this order: match.text for each page, quote.in-source for each claim (one per fragment), judge.supports for each
// evidenced or contradicted claim that is for the judge (auditjudge.go). Every record is kept; a private one also gets a share link.

const (
	auditJudgeDefaultPrice  = 12 // the least credits a judge.supports costs (minimum 10 + run fee 2), assumed when the price list cannot be read
	auditObservationDefault = 5  // credits one page observation costs when the price list cannot be read
	auditWindowLines        = 20 // lines either side of a cited line sent as evidence when there is no observation
	auditMaxItems           = 5  // evidence items of one judge.supports
	auditMaxObject          = 4 << 20
	auditPriceBody          = 1 << 20
	quoteFragmentSep        = " [...] "
)

// auditCallTimeout bounds one claim's whole exchange with the witness (check, keep and share); a test shortens it.
var auditCallTimeout = 6 * time.Minute

var (
	// The graders write a range as #L<n>-L<m> (prompts/prove.md and disprove.md), and #L<n>-<m> is read too. The first
	// real run (29 Nov 2026) found that only the second form was read, so every range from a grader was refused.
	reAuditSrcRef  = regexp.MustCompile(`^sources/([^#\s]+)#L([0-9]+)(?:-L?([0-9]+))?$`)
	reAuditRepoRef = regexp.MustCompile(`^repo/([^#]+)#L([0-9]+)(?:-L?([0-9]+))?$`)
	reAuditURLRef  = regexp.MustCompile(`^(https://[^\s#]+)#[0-9]{3}$`)
	reAuditLocator = regexp.MustCompile(`^sources/([^\s]+)\s+(.*)$`)
	reAuditFirstLn = regexp.MustCompile(`L([0-9]+)`)
)

type auditClaim struct {
	ID      string `json:"id"`
	Claim   string `json:"claim"`
	Sources []struct {
		URL     string `json:"url"`
		Locator string `json:"locator"`
	} `json:"sources"`
	Parent string `json:"parent,omitempty"` // a fact a claim was split into (auditrevise.go, and the toolkit's split step): the claim's id
	// One fact per claim (the toolkit's split step): a claim that was split lists its facts here and is never graded or sent
	// to the witness; Split is the note of a claim that was not split ("not split: coverage up to").
	Children []string `json:"children,omitempty"`
	Split    string   `json:"split,omitempty"`
	// The lister's kind and checkability class. Class N (kind opinion, goal or forecast) is not a fact: it is never graded
	// or witnessed, and the report lists it apart. Kind not-for is the publisher's statement of who the product is not for.
	Kind         string `json:"kind,omitempty"`
	Checkability string `json:"checkability,omitempty"`
}

type auditRef struct {
	Ref   string `json:"ref"`
	Quote string `json:"quote"`
}

type auditPass struct {
	ID    string     `json:"id"`
	Refs  []auditRef `json:"refs"`
	Sides []auditRef `json:"sides"`
}

type auditIndexRow struct {
	File   string  `json:"file"`
	URL    *string `json:"url"`
	SHA256 string  `json:"sha256"`
}

// witnessLine is one line of RUN/witness.jsonl: one call, answered or not.
type witnessLine struct {
	ClaimID        string   `json:"claim_id,omitempty"`
	Page           string   `json:"page,omitempty"`
	File           string   `json:"file,omitempty"`
	Fragment       int      `json:"fragment,omitempty"`
	Method         string   `json:"method"`
	Assertion      bool     `json:"assertion"`
	Text           string   `json:"text,omitempty"`
	Outcome        string   `json:"outcome"`
	Finding        string   `json:"finding"`
	Statement      string   `json:"statement"`
	RecordID       string   `json:"record_id"`
	Link           string   `json:"link"`
	Public         bool     `json:"public"`
	Credits        int      `json:"credits"`
	KeepCredits    int      `json:"keep_credits,omitempty"`
	ShareCredits   int      `json:"share_credits,omitempty"`
	ObservationIDs []string `json:"observation_ids"`
	Note           string   `json:"note"`
	Evidence       string   `json:"evidence,omitempty"`   // judge.supports: the fingerprint of the evidence it was sent with (evidencePrint)
	Superseded     string   `json:"superseded,omitempty"` // an earlier answer, to another question than the line asks now (auditanswers.go)
	// Stands, on a judgement whose author added evidence that changes nothing the judge is sent: what became of each added
	// ref, "; " between them. The answer stands, and the report says why. "" otherwise.
	Stands string `json:"stands,omitempty"`
	// Attempt is which sending of this call made the answer: 0 the first, n the n-th re-send (--resend). It is part of the
	// idempotency key (claimcheck.Claim.Attempt), so a re-send is a new call and never a replay of the earlier answer.
	Attempt int `json:"attempt,omitempty"`
	// MethodVersion is the method version the witness answered with, read from the signed record; "" when it named none.
	MethodVersion string `json:"method_version,omitempty"`
	// Lost is what calls for this line cost whose answers did not count here (claimcheck.NotTakenError).
	Lost int `json:"lost_credits,omitempty"`
}

func (l witnessLine) key() string {
	return l.ClaimID + "|" + l.Page + "|" + l.Method + "|" + strconv.Itoa(l.Fragment)
}
func (l witnessLine) answered() bool { return l.Outcome != "" }
func (l witnessLine) spent() int     { return l.Credits + l.KeepCredits + l.ShareCredits + l.Lost }

// auditRunData is a run folder as the witness step reads it.
type auditRunData struct {
	dir, id     string
	settings    auditSettings
	claims      []auditClaim
	split       []auditClaim // the claims split into facts: never graded or judged, but their words are the page's (quote.in-source)
	verdicts    map[string]auditVerdictRow
	prove       map[string]auditPass
	added       map[string][]auditRef // the references a claim's author added (askback/revised.jsonl, "evidence"): first in prove
	unrevised   map[string][]auditRef // the claim's prove refs before they were added (what its judgement is compared with)
	disprove    map[string]auditPass
	index       map[string]auditIndexRow
	corpus      map[string][]byte
	listed      int      // claims the lister listed; claims holds the selected ones
	pageOrder   []string // the saved files the claims were found on, in claim order, then the saved web pages a sent judgement cites
	redact      func(string) string
	localText   map[string][2]string // each local file as saved and as corpus text, before redaction, and ASCII-lowered: read once by namedInLocalFile
	localUnread bool                 // a local file could not be read: every address counts as named in it
}

// readJSONL is the rows of a run's JSONL file, p being <runDir>/<name> or <runDir>/<folder>/<name>: opened by openRunFile
// from the folder that holds it, so neither that folder nor the file is ever read through a link (#47). No size cap: the
// scanner caps each line.
func readJSONL[T any](p string) ([]T, error) {
	dir := filepath.Dir(p)
	f, err := openRunFile(filepath.Dir(dir), filepath.Base(dir), filepath.Base(p), -1)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var out []T
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 16<<20)
	for n := 1; sc.Scan(); n++ {
		line := bytes.TrimSpace(sc.Bytes())
		if len(line) == 0 {
			continue
		}
		var v T
		if err := json.Unmarshal(line, &v); err != nil {
			return nil, fmt.Errorf("%s line %d: %v", filepath.Base(p), n, err)
		}
		out = append(out, v)
	}
	return out, sc.Err()
}

// loadAuditSettings reads RUN/../<id>.onedroid.json; a missing file is the private defaults.
func loadAuditSettings(runDir string) (auditSettings, error) {
	p := filepath.Join(filepath.Dir(runDir), filepath.Base(runDir)+".onedroid.json")
	b, err := os.ReadFile(p)
	if errors.Is(err, os.ErrNotExist) {
		return auditSettings{}.withDefaults(), nil
	}
	if err != nil {
		return auditSettings{}, err
	}
	var a auditSettings
	if err := json.Unmarshal(b, &a); err != nil {
		return auditSettings{}, fmt.Errorf("%s is not JSON: %v", filepath.Base(p), err)
	}
	return a.withDefaults(), nil
}

func loadAuditRun(runDir string, set auditSettings) (*auditRunData, error) {
	r := &auditRunData{dir: runDir, id: filepath.Base(runDir), settings: set,
		verdicts: map[string]auditVerdictRow{}, prove: map[string]auditPass{}, disprove: map[string]auditPass{},
		index: map[string]auditIndexRow{}, corpus: map[string][]byte{}, redact: func(s string) string { return s }}
	var err error
	if r.claims, err = readJSONL[auditClaim](filepath.Join(runDir, "claims.jsonl")); err != nil {
		return nil, err
	}
	// only the selected claims are audited: claims.jsonl holds exactly those (claims-all.jsonl has the whole list)
	sel, _, err := loadSelection(runDir)
	if err != nil {
		return nil, err
	}
	if !sel.sameClaims(r.claims) {
		return nil, errors.New("claims.jsonl is not the selection selection.json names; nothing is sent")
	}
	r.listed = len(withoutFacts(r.claims))
	if sel != nil {
		r.listed = sel.Listed
	}
	for _, c := range r.claims {
		if len(c.Children) > 0 {
			r.split = append(r.split, c)
		}
	}
	r.claims = withoutSplitParents(r.claims) // a split claim is never graded or judged: its facts are. Its words are looked for (pageClaims)
	vs, err := readJSONL[auditVerdictRow](filepath.Join(runDir, "verdicts.jsonl"))
	if err != nil {
		return nil, err
	}
	for _, v := range vs {
		r.verdicts[v.ID] = v
	}
	for name, dst := range map[string]map[string]auditPass{"prove.jsonl": r.prove, "disprove.jsonl": r.disprove} {
		rows, err := readJSONL[auditPass](filepath.Join(runDir, name))
		if err != nil {
			return nil, err
		}
		for _, p := range rows {
			dst[p.ID] = p
		}
	}
	b, err := readRunFile(runDir, "corpus", "index.json")
	if err != nil {
		return nil, fmt.Errorf("no corpus/index.json (the run's corpus export has not been made): %v", err)
	}
	var idx []auditIndexRow
	if err := json.Unmarshal(b, &idx); err != nil {
		return nil, fmt.Errorf("corpus/index.json: %v", err)
	}
	for _, row := range idx {
		r.index[row.File] = row
	}
	if err := r.applyRevisions(); err != nil {
		return nil, err
	}
	for _, c := range r.claims {
		if f := claimFile(c); f != "" && !containsStr(r.pageOrder, f) {
			r.pageOrder = append(r.pageOrder, f)
		}
	}
	// then each saved web page a judgement that is sent cites (sources/<file>#L..), though no claim was found on it: its lines
	// reach the judge only as the witness's observation of it (judgeClaim), so it is page-checked like the pages the claims
	// were found on. A run whose claims are all in one post or local file otherwise judged on none of its saved evidence
	// (claims-verification, 9 Dec 2026, run a-20261209T134612).
	for _, c := range r.claims {
		_, judge := claimQuestions(c, r.verdicts[c.ID])
		if judge.why != "" {
			continue
		}
		for _, ref := range r.judgeRefs(c.ID, judge.q.Assertion) {
			if m := reAuditSrcRef.FindStringSubmatch(ref.Ref); m != nil && r.pageURL(m[1]) != "" && !containsStr(r.pageOrder, m[1]) {
				r.pageOrder = append(r.pageOrder, m[1])
			}
		}
	}
	return r, nil
}

func containsStr(l []string, s string) bool {
	for _, x := range l {
		if x == s {
			return true
		}
	}
	return false
}

// claimFile is the saved file the claim's first source points to ("sources/<file> L3 ..."), "" when none does.
func claimFile(c auditClaim) string {
	for _, s := range c.Sources {
		if m := reAuditLocator.FindStringSubmatch(strings.TrimSpace(s.Locator)); m != nil {
			return m[1]
		}
	}
	return ""
}

// claimPlace is where a claim was found: a saved file and the first line of the locator.
type claimPlace struct {
	file string
	line int
}

// claimPlaces is every saved file the claim's sources point to, once each, in the sources' order, with the first line of each
// locator. claimFile and claimLine are the first of them.
func claimPlaces(c auditClaim) []claimPlace {
	var out []claimPlace
	for _, s := range c.Sources {
		m := reAuditLocator.FindStringSubmatch(strings.TrimSpace(s.Locator))
		if m == nil {
			continue
		}
		p := claimPlace{file: m[1], line: 1}
		if n := reAuditFirstLn.FindStringSubmatch(m[2]); n != nil {
			v, _ := strconv.Atoi(n[1])
			p.line = max(1, v)
		}
		if !slices.Contains(out, p) {
			out = append(out, p)
		}
	}
	return out
}

// isLocalFile says whether the saved file is the copy of a local file, so the file rule applies to it: its text is redacted
// before it is sent. In a run of files only, every saved file is one; in a run of pages only, none is; in a run of both, the
// files without an https address are.
func (r *auditRunData) isLocalFile(file string) bool {
	switch {
	case !r.settings.hasKind("file"):
		return false
	case !r.settings.hasKind("url"):
		return true
	}
	return r.pageURL(file) == ""
}

// mayFetch says whether the witness may fetch what the claim's judgement cites at an address: a file audit fetches nothing,
// the addresses in a person's private file are not sent to be fetched. A claim found in a local file (in any source it was
// found in) is under the file rule; in a run of pages only no claim is, in a run of files only every claim is.
func (r *auditRunData) mayFetch(c auditClaim) bool {
	if !r.settings.hasKind("url") {
		return false
	}
	if !r.settings.hasKind("file") {
		return true
	}
	for _, p := range claimPlaces(c) {
		if r.isLocalFile(p.file) {
			return false
		}
	}
	return true
}

// asciiLower lowers A-Z only, so every byte keeps its offset (strings.ToLower can change a text's length).
func asciiLower(s string) string {
	b := []byte(s)
	for i, c := range b {
		if 'A' <= c && c <= 'Z' {
			b[i] = c + 'a' - 'A'
		}
	}
	return string(b)
}

// namedInLocalFile says whether the address's host and path appear in any local file of the run, read before it is
// redacted, both as saved (sources/<file>: a link's href, which the prover sees in its check results) and as its corpus
// text: such an address is the person's own, whichever claim cites it, and is never sent to be fetched. The scheme,
// query and #fragment are not compared, nor a trailing "/" (a memo writes example.com/board/plan, the prover cites
// https://example.com/board/plan); the host is matched in any case. A file that cannot be read counts as naming it.
func (r *auditRunData) namedInLocalFile(u string) bool {
	if !r.settings.hasKind("file") {
		return false
	}
	rest := u
	if i := strings.Index(rest, "://"); i >= 0 {
		rest = rest[i+3:]
	}
	if i := strings.IndexAny(rest, "?#"); i >= 0 {
		rest = rest[:i]
	}
	host, p, _ := strings.Cut(rest, "/")
	p = strings.TrimRight("/"+p, "/") // "" for the site's root
	if host == "" {
		return true
	}
	if r.localText == nil {
		r.localText = map[string][2]string{}
		for file := range r.index {
			if !r.isLocalFile(file) {
				continue
			}
			for _, where := range [][2]string{{"sources", file}, {"corpus", file + ".txt"}} {
				b, err := readRunFile(r.dir, where[0], where[1])
				if err != nil {
					r.localUnread = true
					continue
				}
				r.localText[where[0]+"/"+where[1]] = [2]string{string(b), asciiLower(string(b))}
			}
		}
	}
	if r.localUnread {
		return true
	}
	lowHost := asciiLower(host)
	for _, t := range r.localText {
		text, low := t[0], t[1]
		for at := 0; ; at++ {
			i := strings.Index(low[at:], lowHost)
			if i < 0 {
				break
			}
			at += i
			if strings.HasPrefix(text[at+len(host):], p) {
				return true
			}
		}
	}
	return false
}

// claimLine is the first line of the claim's first locator, 1 when there is none.
func claimLine(c auditClaim) int {
	for _, s := range c.Sources {
		if m := reAuditLocator.FindStringSubmatch(strings.TrimSpace(s.Locator)); m != nil {
			if n := reAuditFirstLn.FindStringSubmatch(m[2]); n != nil {
				v, _ := strconv.Atoi(n[1])
				return max(1, v)
			}
		}
	}
	return 1
}

// corpusText is RUN/corpus/<file>.txt, redacted for a local file run; never read through a link (readRunFile).
func (r *auditRunData) corpusText(file string) ([]byte, error) {
	if b, ok := r.corpus[file]; ok {
		return b, nil
	}
	if file == "" || file != path.Base(file) {
		return nil, fmt.Errorf("no corpus text for %q", file)
	}
	b, err := readRunFile(r.dir, "corpus", file+".txt")
	if errors.Is(err, errRunFileTooBig) {
		return nil, fmt.Errorf("the corpus text of %s is over %d bytes", file, auditMaxObject)
	}
	if err != nil {
		return nil, fmt.Errorf("no corpus text for %s", file)
	}
	if r.isLocalFile(file) {
		b = []byte(r.redact(string(b)))
	}
	r.corpus[file] = b
	return b, nil
}

func (r *auditRunData) pageURL(file string) string {
	if u := r.index[file].URL; u != nil && strings.HasPrefix(*u, "https://") {
		return *u
	}
	return ""
}

// pageClaims are the claims whose words are the page's: the graded claims and the claims split into facts (a fact's words
// are not the page's; the caller skips them by Parent).
func (r *auditRunData) pageClaims() []auditClaim {
	return slices.Concat(r.claims, r.split)
}

// auditClaimRows writes onedroid-claims.jsonl: one Indie claim row per claim, the page's words as its text, kind quote,
// pointing at the saved page and line. It carries no `quote` field: in an Indie row that field is the exact text a
// command printed and needs a command or test pointer (internal/claims), so a page sentence there would make every row
// invalid. The page's words are checked word for word by the witness's quote.in-source instead.
func (r *auditRunData) writeClaimRows() error {
	var buf bytes.Buffer
	for _, c := range r.pageClaims() {
		file := claimFile(c)
		if file == "" || c.Parent != "" { // a fact is not the page's words
			continue
		}
		row := struct {
			ID       string           `json:"id"`
			Text     string           `json:"text"`
			Kind     string           `json:"kind"`
			Evidence []map[string]any `json:"evidence"`
		}{c.ID, c.Claim, "quote", []map[string]any{{"file": "sources/" + file, "line": claimLine(c)}}}
		b, err := json.Marshal(row)
		if err != nil {
			return err
		}
		buf.Write(b)
		buf.WriteByte('\n')
	}
	return safefile.WriteAtomic(filepath.Join(r.dir, "onedroid-claims.jsonl"), buf.Bytes(), 0o644)
}

// witnessSession carries one invocation: the client, the lines so far and what was spent.
type witnessSession struct {
	r       *auditRunData
	client  *claimcheck.Client
	public  bool
	days    int
	key     string
	stdout  io.Writer
	lines   []*witnessLine
	byKey   map[string]*witnessLine
	prev    map[string]witnessLine   // answered lines planned again only to fetch the run's missing copy of their record
	earlier map[string][]witnessLine // the answered lines of an earlier run of this step, by key, until a line takes them
	order   []string                 // the keys of earlier, in the file's order

	known   []*claimcheck.KeyList // whose signatures count on a kept answer (signedLine)
	lost    map[string]int        // by key: Lost of the unanswered lines of an earlier run of this step
	refused func(why string)      // keeps that no answer of this witness can count (noteRefusedKeys)

	evidence evidenceNow // what each judgement would be sent with, by the observations the file held when the step began
	stopped  string
	failed   int
	sent     int

	// --resend page-not-loaded: a judgement whose answer is CANNOT_WITNESS page-not-loaded is sent again, as a new attempt;
	// --resend unreachable: a page check (match.text, page.live) whose answer is CANNOT_WITNESS unreachable is sent again
	resend       witnessResend
	judgeVersion string            // the judge.supports version the witness serves now, from its method list
	versionKnown bool              // ... and whether the list could be read
	resent       map[string]string // the keys of the lines sent again this step, with the finding that sent them; their earlier answer waits in prev
}

// resendable: o, the answer a line has, is one --resend sends again. A page check answered unreachable is sent again with
// --resend unreachable whatever the witness serves: the page, or the witness's fetcher, may have changed since, and no
// method version tells which. A judgement answered page-not-loaded is sent again with --resend page-not-loaded, but not
// when the witness still serves the judge.supports version that gave it: the same version over the same evidence gives
// the same answer (an answer with no version recorded, or a version the method list does not tell, is sent again).
func (a *witnessSession) resendable(o witnessLine) (bool, string) {
	if o.Outcome == claimcheck.CannotWitness && o.Finding == findingUnreachable && (o.Method == "match.text" || o.Method == "page.live") {
		return a.resend.unreachable, ""
	}
	if !a.resend.notLoaded || o.Method != "judge.supports" || o.Outcome != claimcheck.CannotWitness || o.Finding != pageNotLoaded {
		return false, ""
	}
	v := o.MethodVersion
	if v == "" { // a line written before the version was recorded: its kept record copy names it
		v = a.keptVersion(o.RecordID)
	}
	if a.versionKnown && v != "" && v == a.judgeVersion {
		return false, fmt.Sprintf("not sent again: the witness still serves judge.supports %s, the version that answered %s", v, pageNotLoaded)
	}
	return true, ""
}

// maxRecordCopy bounds how much of a kept record copy is read.
const maxRecordCopy = 4 << 20

// keptVersion is the method version the kept copy of record id (RUN/records/<id>.json) names; "" when there is no copy,
// it is not a regular file (a link is never followed), or it names none.
func (a *witnessSession) keptVersion(id string) string {
	p := a.recordPath(id)
	if p == "" {
		return ""
	}
	if fi, err := os.Lstat(p); err != nil || !fi.Mode().IsRegular() {
		return ""
	}
	f, err := os.Open(p)
	if err != nil {
		return ""
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, maxRecordCopy))
	if err != nil {
		return ""
	}
	return claimcheck.RecordMethodVersion(b)
}

// pageNotLoaded is the witness's finding when a page a judgement cites was not loaded (or not filled in) when observed.
const pageNotLoaded = "page-not-loaded"

// findingUnreachable is the witness's finding when it could not fetch a page a page check names (a refused address, a
// download its fetcher would not read, an error): no observation was made, so nothing that cites the page can be judged.
const findingUnreachable = "unreachable"

func (a *witnessSession) clean(s string) string { return strings.ReplaceAll(s, a.key, "[key]") }

func (a *witnessSession) save() error {
	var buf bytes.Buffer
	for _, l := range a.lines {
		if p, ok := a.prev[l.key()]; ok && !l.answered() && l.Superseded == "" {
			l = &p // sent again, not answered yet: a step that is stopped here leaves the answer in the file
		}
		b, err := json.Marshal(l)
		if err != nil {
			return err
		}
		buf.Write(b)
		buf.WriteByte('\n')
	}
	// the share links hold tokens: the file is the person's alone
	return safefile.WriteAtomic(filepath.Join(a.r.dir, "witness.jsonl"), buf.Bytes(), 0o600)
}

// recordPath is RUN/records/<record id>.json, "" for an id that is not 64 hex characters.
func (a *witnessSession) recordPath(id string) string {
	if !reRecordID.MatchString(id) {
		return ""
	}
	return filepath.Join(a.r.dir, "records", id+".json")
}

// saveRecord writes the signed envelope and, for a private record, its disclosure exactly as the witness answered them:
// the person's own copy, so the records can be verified (witness-verify, or anyone the person hands the folder to) with
// no share link. The disclosure is the private body: the file is 0600 in a 0700 folder.
func (a *witnessSession) saveRecord(res claimcheck.Result) error {
	p := a.recordPath(res.RecordID)
	if p == "" || len(res.Envelope) == 0 {
		return fmt.Errorf("the answer has no record id or envelope to keep a copy of")
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return err
	}
	rec := struct {
		RecordID   string          `json:"record_id"`
		Envelope   json.RawMessage `json:"envelope"`
		Disclosure json.RawMessage `json:"disclosure,omitempty"`
	}{res.RecordID, res.Envelope, res.Disclosure}
	b, err := json.MarshalIndent(rec, "", " ")
	if err != nil {
		return err
	}
	return safefile.WriteAtomic(p, append(b, '\n'), 0o600)
}

func (a *witnessSession) pageObservation(file string) string {
	l := a.byKey[witnessLine{Page: a.r.pageURL(file), Method: "match.text"}.key()]
	if l != nil && l.Outcome == claimcheck.Supported && len(l.ObservationIDs) > 0 {
		return l.ObservationIDs[0]
	}
	return ""
}

// pageFileOf is the saved page whose address is u, "" when no saved page has it.
func (r *auditRunData) pageFileOf(u string) string {
	for _, file := range r.pageOrder {
		if r.pageURL(file) == u {
			return file
		}
	}
	return ""
}

// urlObservation is the witness's own observation of the page at u: the saved page's match.text observation when the run
// saved that page, else the observation of the page.live check made for it. "" when there is none (judge.supports takes no
// url item: README_CLAIM.md "Evidence", 422 wrong-evidence-slots).
func (a *witnessSession) urlObservation(u string) string {
	if file := a.r.pageFileOf(u); file != "" {
		return a.pageObservation(file)
	}
	l := a.byKey[witnessLine{Page: u, Method: "page.live"}.key()]
	if l != nil && l.Outcome == claimcheck.Supported && len(l.ObservationIDs) > 0 {
		return l.ObservationIDs[0]
	}
	return ""
}

// unreachableHint names the first page of cites whose page check the witness answered unreachable, and how to observe it
// again; "" when none was.
func (a *witnessSession) unreachableHint(cites []string) string {
	for _, u := range cites {
		for _, m := range []string{"match.text", "page.live"} {
			l := a.byKey[witnessLine{Page: u, Method: m}.key()]
			if l != nil && l.Outcome == claimcheck.CannotWitness && l.Finding == findingUnreachable {
				return fmt.Sprintf("; the witness could not fetch %s (%s %s); --resend unreachable observes it again", cutRunes(u, 80), m, findingUnreachable)
			}
		}
	}
	return ""
}

// liveClaim is page.live over u: the witness fetches the page itself, and its record names the observation a judge can cite.
func (r *auditRunData) liveClaim(u string) *claimcheck.Claim {
	return &claimcheck.Claim{Method: "page.live", MethodMajor: 1, Params: map[string]any{"url": u}, Assertion: true,
		Evidence: []claimcheck.Evidence{{Slot: "page", Kind: claimcheck.KindURL, URL: u, Capture: "page"}},
		Label:    fmt.Sprintf("audit %s page.live", r.id)}
}

// ownWords: the quote is the claim's own sentence (or a piece of it), so on the claim's own page it is not evidence.
func ownWords(claim, quote string) bool {
	q := strings.Join(strings.Fields(quote), " ")
	if q == "" {
		return false
	}
	for _, f := range append(splitFragments(claim), claim) {
		f = strings.Join(strings.Fields(f), " ")
		if f != "" && (strings.Contains(f, q) || strings.Contains(q, f)) {
			return true
		}
	}
	return false
}

// shareMissing: an answered private record was kept but its share link was refused (a rate limit, say). A rerun makes it.
func (a *witnessSession) shareMissing(l *witnessLine) bool {
	return l.answered() && !a.public && !l.Public && l.RecordID != "" && strings.HasPrefix(l.Note, "kept, no share link")
}

// share makes the missing share link of an answered, kept record.
func (a *witnessSession) share(l *witnessLine) {
	if a.stopped != "" {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), auditCallTimeout)
	defer cancel()
	sh, err := a.client.Share(ctx, l.RecordID, a.days)
	if err != nil {
		l.Note = "kept, no share link: " + a.clean(shortenMiddle(err.Error(), 300))
		a.failed++
		return
	}
	l.ShareCredits, l.Link, l.Note = sh.Credits, sh.Link, ""
}

// unsent: the call was not made or not answered. A line that is sent again (its record was not kept, or the run has no copy
// of it) keeps the answer it had, so a refusal never takes an answer out of the file.
func (a *witnessSession) unsent(l *witnessLine, note string) {
	a.failed++
	if p, ok := a.prev[l.key()]; ok {
		*l = p
		if a.resent[l.key()] != "" {
			// the earlier answer stands; it says the re-send did not get through (a later --resend tries again)
			if l.Note == "" {
				l.Note = "kept; the re-send was " + note
			}
			return
		}
		if l.kept() && !strings.HasPrefix(l.Note, "kept, no share link") {
			l.Note = "answered, no copy of the record kept here: " + note
		}
		return
	}
	l.Note = note
}

// send makes one claim_check, keeps the record and, when it is private, shares it; the line gets the answer or the reason.
func (a *witnessSession) send(l *witnessLine, cl claimcheck.Claim) {
	if l.answered() {
		return
	}
	if a.stopped != "" {
		a.unsent(l, "not sent: "+a.stopped)
		return
	}
	cl.Public = a.public
	cl.Attempt = l.Attempt // 0 for a first send: its idempotency key is the one it always was
	ctx, cancel := context.WithTimeout(context.Background(), auditCallTimeout)
	defer cancel()
	res, err := a.client.Check(ctx, cl)
	if err != nil {
		var se *claimcheck.ServiceError
		if errors.As(err, &se) && (se.Status == 401 || se.Status == 402 || se.Status == 403) {
			a.stopped = fmt.Sprintf("the witness refused an earlier call (HTTP %d%s)", se.Status, codeSuffix(se.Code))
		}
		var no *claimcheck.NotTakenError
		if !errors.As(err, &no) {
			a.unsent(l, "not answered: "+a.clean(shortenMiddle(err.Error(), 300)))
			return
		}
		if no.Behind {
			a.stopped = noAnswerCounts
		}
		if no.Refused {
			a.refused(no.Err.Error())
		}
		lost := l.Lost + no.Credits
		a.unsent(l, "not answered: "+a.clean(shortenMiddle(err.Error(), 500)))
		l.Lost = lost
		return
	}
	a.sent++
	l.Outcome, l.Finding, l.Statement, l.RecordID, l.Credits = res.Outcome, firstNonEmpty(res.Finding, res.Reason), res.Statement, res.RecordID, res.Credits
	l.ObservationIDs, l.Public, l.Link, l.Note = res.Observations, a.public, "", ""
	l.MethodVersion = res.MethodVersion
	if l.ObservationIDs == nil {
		l.ObservationIDs = []string{}
	}
	if err := a.saveRecord(res); err != nil {
		l.Note = "answered, no copy of the record kept here: " + a.clean(shortenMiddle(err.Error(), 300))
		a.failed++
	}
	p, again := a.prev[l.key()]
	if again && p.RecordID != res.RecordID {
		why := newRecordMade
		switch a.resent[l.key()] {
		case pageNotLoaded:
			why = resentPageNotLoaded
		case findingUnreachable:
			why = resentUnreachable
		}
		a.keepEarlier(l, p, why)
		p, again = witnessLine{}, false
	}
	delete(a.prev, l.key())
	if again {
		l.Credits = p.Credits // what it cost is what the first answer said; the replay is free
	}
	if again && p.Link != "" && p.kept() && !strings.HasPrefix(p.Note, "kept, no share link") {
		// the same record as before, already kept and shared: only the run's copy of it was missing
		l.KeepCredits, l.ShareCredits, l.Link = p.KeepCredits, p.ShareCredits, p.Link
		return
	}
	ks, err := a.client.Keep(ctx, res, a.public)
	if err != nil {
		l.Note = "answered, not kept: " + a.clean(shortenMiddle(err.Error(), 300))
		l.KeepCredits = p.KeepCredits // what an earlier keep of this record cost
		a.failed++
		return
	}
	l.KeepCredits, l.Link = max(ks.Credits, p.KeepCredits), ks.Link
	if a.public {
		return
	}
	sh, err := a.client.Share(ctx, res.RecordID, a.days)
	if err != nil {
		l.Note = "kept, no share link: " + a.clean(shortenMiddle(err.Error(), 300))
		a.failed++
		return
	}
	l.ShareCredits, l.Link = sh.Credits, sh.Link
}

// lineWho names a line's subject on screen: its claim, else its saved page's file, else its address.
func lineWho(l *witnessLine) string {
	who := l.ClaimID
	if who == "" {
		who = l.File
	}
	if who == "" {
		who = l.Page
	}
	return who
}

func (a *witnessSession) progress(l *witnessLine) {
	who := lineWho(l)
	switch {
	case l.answered():
		fmt.Fprintf(a.stdout, "%s %s: %s %s (%d credits)\n", who, l.Method, outcomeName(l.Outcome), l.Finding, l.spent())
	default:
		fmt.Fprintf(a.stdout, "%s %s: %s\n", who, l.Method, l.Note)
	}
}

// linkedRunFolder is why a run folder that is itself a link is refused, "" when it is not one. A link is never followed
// into a run (openRunFile): the session that writes the run could point it at another run. The settings file stays beside
// the path given, so following the link would also read the wrong settings. Known limit: the real path must be given.
func linkedRunFolder(runDir string) string {
	fi, err := os.Lstat(runDir)
	if err != nil || fi.Mode()&os.ModeSymlink == 0 {
		return ""
	}
	target, err := filepath.EvalSymlinks(runDir)
	if err != nil { // a dangling link: name what it points at as written
		target, _ = os.Readlink(runDir)
	}
	return fmt.Sprintf("the run folder %s is a link (to %s); a run is never read through a link, since the session that writes it could point it at another run: give the real folder, with its <id>.onedroid.json beside it", runDir, target)
}

const witnessUsage = "usage: onedroid audit witness RUN [--resend page-not-loaded] [--resend unreachable] [--dry-run]"

// witnessResend is what --resend asks to send again: notLoaded the judgements answered page-not-loaded, unreachable the
// page checks (match.text, page.live) answered unreachable.
type witnessResend struct{ notLoaded, unreachable bool }

func (w witnessResend) any() bool { return w.notLoaded || w.unreachable }

// witnessArgs reads `audit witness`'s arguments: one run folder, and the flags in any order. bad is why they are refused
// (witnessUsage alone when there is nothing more to say). --resend takes one value, page-not-loaded or unreachable, and may
// be given once for each; the ceiling is not a flag here: max_credits in RUN.onedroid.json is its one record.
func witnessArgs(args []string) (runArg string, resend witnessResend, dryRun bool, bad string) {
	var runs []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--dry-run":
			dryRun = true
		case a == "--resend" || strings.HasPrefix(a, "--resend="):
			v, ok := strings.CutPrefix(a, "--resend=")
			if !ok {
				if i+1 >= len(args) {
					return "", witnessResend{}, false, "--resend needs a value: page-not-loaded or unreachable"
				}
				i++
				v = args[i]
			}
			switch v {
			case pageNotLoaded:
				resend.notLoaded = true
			case findingUnreachable:
				resend.unreachable = true
			default:
				return "", witnessResend{}, false, fmt.Sprintf("--resend %q: only page-not-loaded and unreachable are sent again", shorten(v, 40))
			}
		case strings.HasPrefix(a, "-"):
			return "", witnessResend{}, false, fmt.Sprintf("unknown flag %s (the ceiling is max_credits in RUN.onedroid.json)", shorten(a, 40))
		default:
			runs = append(runs, a)
		}
	}
	if len(runs) != 1 {
		return "", witnessResend{}, false, witnessUsage
	}
	return runs[0], resend, dryRun, ""
}

// auditWitness is `onedroid audit witness RUN [--resend page-not-loaded] [--dry-run]`. Exit 0: every call that should be
// sent got an answer (a dry run: the plan was printed). 1: some were not sent or failed (each line says why). 2 or 3:
// refused before anything was sent.
func auditWitness(s recorder.Store, args []string, stdout, stderr io.Writer) int {
	runArg, resend, dryRun, bad := witnessArgs(args)
	if bad != "" {
		if bad != witnessUsage {
			fmt.Fprintln(stderr, "onedroid audit witness:", bad)
		}
		fmt.Fprintln(stderr, witnessUsage)
		return 2
	}
	runDir, err := filepath.Abs(runArg)
	if err != nil {
		fmt.Fprintln(stderr, "onedroid audit witness:", err)
		return 3
	}
	if why := linkedRunFolder(runDir); why != "" {
		fmt.Fprintln(stderr, "onedroid audit witness:", why)
		return 3
	}
	if fi, err := os.Stat(runDir); err != nil || !fi.IsDir() {
		fmt.Fprintf(stderr, "onedroid audit witness: %s is not a run folder\n", runArg)
		return 3
	}
	cfg := recorder.LoadConfig(s)
	if strings.TrimSpace(cfg.AuditConsent) == "" {
		fmt.Fprintln(stderr, "onedroid audit witness: no consent is on record, so nothing was sent. Give it with onedroid audit <url|file> in a terminal.")
		return 2
	}
	key, _ := remoteKey(s)
	if key == "" {
		fmt.Fprintf(stderr, "onedroid audit witness: no claim witness key, so nothing was sent. Store yours: onedroid claims remote key (or set %s).\n", keyEnv)
		return 2
	}
	set, err := loadAuditSettings(runDir)
	if err != nil {
		fmt.Fprintln(stderr, "onedroid audit witness:", err)
		return 3
	}
	run, err := loadAuditRun(runDir, set)
	if err != nil {
		fmt.Fprintln(stderr, "onedroid audit witness:", err)
		return 3
	}
	if set.hasKind("file") {
		if red, err := recorder.Redactor(s); err == nil {
			run.redact = red
		} else {
			fmt.Fprintln(stderr, "onedroid audit witness: the kit could not read its list of your keys, so a local file is not sent")
			return 3
		}
	}
	witnessURL := remoteURL(cfg)
	if why := publicWitnessRefusal(key, witnessURL); why != "" {
		fmt.Fprintf(stderr, "onedroid audit witness: %s, so nothing was sent. %s\n", why, setInstanceURL)
		return 2
	}
	keys := witnessKeys(s, witnessURL)
	if keys == nil && !dryRun {
		fmt.Fprintf(stderr, "onedroid audit witness: %s\n", noWitnessKeys(witnessURL))
		return 2
	}
	stopped := ""
	if !dryRun {
		var why string
		if keys, why = usableKeys(s, witnessURL, keys, claimcheck.Options{Home: s.Dir, Cmd: "audit witness", Version: kitVersion()}); why != "" {
			stopped = noAnswerCounts + ": " + why
		}
	}
	var agent *claimcheck.Agent
	if !dryRun && stopped == "" { // a dry run signs nothing, so it does not look the agent key up at the witness
		agent, _ = remoteAgent(s, witnessURL, key, false, "audit witness")
	}
	client, err := claimcheck.New(claimcheck.Options{URL: witnessURL, Key: key, Home: s.Dir, Cmd: "audit witness", Version: kitVersion(), Agent: agent,
		Keys: keys, NewKeys: func(raw []byte) { addWitnessKeys(s, witnessURL, raw) }})
	if err != nil {
		fmt.Fprintln(stderr, "onedroid audit witness:", err)
		return 2
	}
	if !dryRun { // a dry run writes nothing in the run folder
		if err := run.writeClaimRows(); err != nil {
			fmt.Fprintln(stderr, "onedroid audit witness:", err)
			return 3
		}
	}

	a := &witnessSession{r: run, client: client, public: set.isPublic(), days: set.ShareDays, key: key, stdout: stdout, byKey: map[string]*witnessLine{},
		prev: map[string]witnessLine{}, resend: resend, resent: map[string]string{}, known: knownWitnesses(s),
		stopped: stopped, refused: func(why string) { noteRefusedKeys(s, witnessURL, keys, why) }}
	if resend.notLoaded || dryRun {
		// the judge.supports version the witness serves now: a re-send is worth its credits only when it is not the
		// version that answered page-not-loaded (the method list is public: no key is sent)
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		a.judgeVersion, a.versionKnown = client.MethodVersion(ctx, "judge.supports")
		cancel()
		if a.versionKnown {
			fmt.Fprintf(stdout, "the witness serves judge.supports %s now (its method list)\n", a.judgeVersion)
		} else {
			fmt.Fprintln(stdout, "the witness's judge.supports version is not known: its method list could not be read, so every page-not-loaded judgement is sent again")
		}
	}
	a.loadEarlier(runDir)
	if set.Public && !a.public {
		fmt.Fprintln(stderr, "onedroid audit witness: the run says public but the confirmation was not given, so the records are private")
	}

	// the plan: pages, then each claim's quote checks, then each claim's judgement
	type job struct {
		l     *witnessLine
		claim func() (*claimcheck.Claim, string) // nil claim: the string says why not
		// a judgement's: run once the pages are observed, it decides whether the line is answered. True: it changed the line
		settle func() bool
		cites  []string // a judgement's: the addresses of the pages whose observation it would be sent with
	}
	var pageJobs, liveJobs, quoteJobs, judgeJobs []job
	var liveURLs []string // the cited web pages the run did not save: each gets a page.live, whose observation a judge cites
	seenLive := map[string]bool{}
	if set.hasKind("url") {
		for _, file := range run.pageOrder {
			u := run.pageURL(file)
			if u == "" {
				continue
			}
			file := file
			l := a.line(witnessLine{Page: u, File: file, Method: "match.text", Assertion: true})
			pageJobs = append(pageJobs, job{l: l, claim: func() (*claimcheck.Claim, string) { return run.pageClaim(file, u) }})
		}
	}
	for _, c := range run.claims {
		c := c
		v := run.verdicts[c.ID]
		quotes, judge := claimQuestions(c, v)
		judge = judge.withEvidence(c, a.evidence)
		for _, q := range quotes {
			q := q
			if q.why != "" {
				continue
			}
			l := a.line(q.q)
			quoteJobs = append(quoteJobs, job{l: l, claim: func() (*claimcheck.Claim, string) { return run.quoteClaim(c, q.q.Text) }})
		}
		if judge.why != "" {
			a.notJudged(judge)
			continue
		}
		assertion := judge.q.Assertion
		for _, ref := range run.judgeRefs(c.ID, assertion) {
			// a file audit fetches nothing: the addresses in a person's private file are not sent to be fetched, neither for a
			// claim found there nor for any other claim that cites one (prove refs and disprove sides alike)
			if m := reAuditURLRef.FindStringSubmatch(ref.Ref); run.mayFetch(c) && m != nil && !seenLive[m[1]] && run.pageFileOf(m[1]) == "" &&
				!run.namedInLocalFile(m[1]) {
				seenLive[m[1]] = true
				liveURLs = append(liveURLs, m[1])
			}
		}
		l := a.line(judge.q)
		refs := run.judgeRefs(c.ID, assertion)
		judgeJobs = append(judgeJobs, job{l: l, cites: run.observedPages(c, refs),
			claim: func() (*claimcheck.Claim, string) {
				cl, _, why := run.judgeClaim(a, c, assertion, refs)
				return cl, why
			},
			settle: func() bool {
				added := run.added[c.ID]
				var noted map[string]string
				if assertion && len(added) > 0 {
					noted = map[string]string{}
				}
				_, asked, _ := run.judgeClaimNoting(a, c, assertion, refs, noted)
				now := evidencePrint(asked)
				changed := a.settleJudge(l, judge.q, now)
				l.Stands = "" // set again below while it holds; a revision taken back, or evidence that changed, clears it
				if noted != nil && !changed && l.answered() && now != "" && l.Evidence == now && now == run.unrevisedPrint(a, c, assertion) {
					// what its author added changes nothing the judge would be sent: the earlier answer stands, and says why,
					// here and in witness.jsonl, which the report reads (a publisher reads the report, not this output). It is
					// compared with what the claim would be sent WITHOUT the added refs, never with the last run: after a
					// revision that changed the evidence and was judged, a rerun sends the same again, and that answer was
					// judged on what the author added (trilix, 10 Dec 2026)
					var each []string
					for _, ref := range added {
						each = append(each, cutRunes(ref.Ref, 80)+": "+cmp.Or(noted[ref.Ref], "not sent"))
					}
					l.Stands = strings.Join(each, "; ")
					fmt.Fprintf(stdout, "%s judge.supports: the earlier answer stands: the evidence its author added changes nothing the judge is sent (%s)\n",
						c.ID, l.Stands)
				}
				return changed
			}})
	}
	// a split claim's words are the page's: they are looked for, as any claim's are; the claim is not judged (its facts are)
	for _, c := range run.split {
		c := c
		quotes, judge := claimQuestions(c, run.verdicts[c.ID])
		for _, q := range quotes {
			q := q
			if q.why != "" {
				continue
			}
			l := a.line(q.q)
			quoteJobs = append(quoteJobs, job{l: l, claim: func() (*claimcheck.Claim, string) { return run.quoteClaim(c, q.q.Text) }})
		}
		a.notJudged(judge)
	}
	for _, u := range liveURLs {
		u := u
		l := a.line(witnessLine{Page: u, Method: "page.live", Assertion: true})
		liveJobs = append(liveJobs, job{l: l, claim: func() (*claimcheck.Claim, string) { return run.liveClaim(u), "" }})
	}
	a.carryRest()

	// the estimate, before anything is sent
	pendingQuote, pendingJudge, pendingPages, pendingObservations := 0, 0, 0, 0
	// the pages sent now: observed for the first time, or sent again (no copy of the record, not kept). One sent again is usually
	// replayed with the same observation, but the witness remembers a call for a day only, and then observes the page again.
	// No observation is free (onedroid-witness #60): a match.text page is at most one fresh observation, a page.live at
	// most two, as a page that is gone is observed again to confirm it.
	observedNow := map[string]bool{}
	for _, jobs := range []struct {
		jobs []job
		most int
	}{{pageJobs, 1}, {liveJobs, 2}} {
		for _, j := range jobs.jobs {
			if !j.l.answered() {
				pendingPages++
				pendingObservations += jobs.most
				observedNow[j.l.Page] = true
			}
		}
	}
	for _, j := range quoteJobs {
		if !j.l.answered() {
			pendingQuote++
		}
	}
	mayChange := 0 // answered judgements that are asked again if a page observed now changes what they are sent with
	// held: an unanswered judgement that has nothing to be sent with now, and cites no page observed in this step, can only
	// end "not sent". It is never listed as would send nor counted in the estimate, and the real step sends it as nothing:
	// the dry run and the step agree (talos, 11 Dec 2026: a run whose CSV pages came back unreachable listed 7 judgements
	// at 84 credits that could not go)
	held := map[*witnessLine]string{}
	for _, j := range judgeJobs {
		if j.l.answered() || slices.ContainsFunc(j.cites, func(u string) bool { return observedNow[u] }) {
			continue
		}
		if cl, why := j.claim(); cl == nil {
			held[j.l] = why + a.unreachableHint(j.cites)
		}
	}
	for _, j := range judgeJobs {
		if !j.l.answered() {
			if _, h := held[j.l]; !h {
				pendingJudge++
			}
		} else if j.l.Evidence != "" && slices.ContainsFunc(j.cites, func(u string) bool { return observedNow[u] }) {
			pendingJudge++
			mayChange++
		}
	}
	prices := auditPriceInfoOf(client, pendingJudge > 0, pendingPages > 0)
	price, priceNote := prices.judge, prices.judgeNote
	estimate := pendingQuote + pendingJudge*price
	atMost := ""
	if mayChange > 0 {
		atMost = "at most "
	}
	fmt.Fprintf(stdout, "estimate: %s%d quote check(s) x 1 + %d judged claim(s) x %d%s = %d credits at the least (%d of the %d listed claims were selected; ceiling %d)\n",
		atMost, pendingQuote, pendingJudge, price, priceNote, estimate, len(run.claims), run.listed, set.MaxCredits)
	if mayChange > 0 {
		fmt.Fprintf(stdout, "%d of these judged claim(s) have an answer: they are asked again only if a page observed now changes what they are sent with\n", mayChange)
	}
	observations := pendingObservations * prices.observation
	fmt.Fprintf(stdout, "page observations (match.text, page.live): %d page(s) x %d credits%s; each fresh observation is charged and a reused one costs 0, so they add 0 to %d credits (a page.live counts twice: a page that is gone is observed again to confirm it)\n",
		pendingPages, prices.observation, prices.observationNote, observations)
	ceilingHeld := estimate + observations
	fmt.Fprintf(stdout, "held against the ceiling: %d + at most %d for page observations = %d credits (ceiling %d)\n", estimate, observations, ceilingHeld, set.MaxCredits)
	fmt.Fprintln(stdout, "evidence bytes kept: 0, no evidence bytes kept, so the price list's kept-evidence charge does not apply; a keep or share may cost more, and the report adds up what the answers say")
	if len(held) > 0 {
		fmt.Fprintf(stdout, "%d judged claim(s) held, not counted: nothing they cite can be sent now, and no page they cite is observed in this step\n", len(held))
	}
	if ceilingHeld > set.MaxCredits {
		fmt.Fprintf(stderr, "onedroid audit witness: the estimate, %d credits (%d for the claims + at most %d for page observations), is over the ceiling, %d. Nothing was sent. Raise it with --max-credits when you start the check, or edit max_credits in %s.onedroid.json\n",
			ceilingHeld, estimate, observations, set.MaxCredits, run.id)
		return 2
	}
	if dryRun {
		// the plan, one line per call that would be sent, and nothing else: no call, no keep, no share, no file written
		for _, jobs := range [][]job{pageJobs, liveJobs, quoteJobs, judgeJobs} {
			for _, j := range jobs {
				if j.l.answered() {
					continue
				}
				if why, h := held[j.l]; h {
					fmt.Fprintf(stdout, "held: %s %s: %s\n", lineWho(j.l), j.l.Method, why)
					continue
				}
				again := ""
				if r := a.resent[j.l.key()]; r != "" {
					again = fmt.Sprintf(" (re-send: %s, attempt %d)", r, j.l.Attempt)
				}
				fmt.Fprintf(stdout, "would send: %s %s%s\n", lineWho(j.l), j.l.Method, again)
			}
		}
		fmt.Fprintln(stdout, "dry run: Nothing was sent, and nothing in the run folder was written.")
		return 0
	}

	for _, jobs := range [][]job{pageJobs, liveJobs, quoteJobs, judgeJobs} {
		for _, j := range jobs {
			for i := 0; i < 2; i++ { // the line as planned, and the line it became when the pages it cites were observed
				if a.shareMissing(j.l) {
					a.share(j.l)
					if err := a.save(); err != nil {
						fmt.Fprintln(stderr, "onedroid audit witness:", err)
						return 1
					}
				}
				if i == 1 || j.settle == nil || !j.settle() {
					break
				}
			}
			if !j.l.answered() {
				cl, why := j.claim()
				if cl == nil {
					a.unsent(j.l, "not sent: "+why+a.unreachableHint(j.cites))
				} else {
					a.send(j.l, *cl)
				}
				if err := a.save(); err != nil {
					fmt.Fprintln(stderr, "onedroid audit witness:", err)
					return 1
				}
			}
			a.progress(j.l)
		}
	}
	if err := a.save(); err != nil {
		fmt.Fprintln(stderr, "onedroid audit witness:", err)
		return 1
	}
	spent, lost := 0, 0
	for _, l := range a.lines {
		spent += l.spent()
		lost += l.Lost
	}
	what := "checks, keeps and shares"
	if lost > 0 {
		what += fmt.Sprintf("; %d of them for answers that do not count here", lost)
	}
	fmt.Fprintf(stdout, "witness: %d call(s) sent now, %d not sent or failed, %d credits in all so far (%s). witness.jsonl is in the run folder.\n", a.sent, a.failed, spent, what)
	if a.failed > 0 {
		return 1
	}
	return 0
}

// judgeRefs are the places a claim's judgement cites: the prove pass's for a claim said to be supported, the disprove pass's
// for one said to be contradicted.
func (r *auditRunData) judgeRefs(id string, assertion bool) []auditRef {
	if assertion {
		return r.prove[id].Refs
	}
	return passRefs(r.disprove[id])
}

// observedPages are the addresses of the pages whose observation a judgement citing refs would be sent with.
func (r *auditRunData) observedPages(c auditClaim, refs []auditRef) []string {
	var out []string
	for _, ref := range refs {
		if m := reAuditSrcRef.FindStringSubmatch(ref.Ref); m != nil && m[1] != claimFile(c) {
			out = append(out, r.pageURL(m[1]))
		}
		if m := reAuditURLRef.FindStringSubmatch(ref.Ref); m != nil {
			out = append(out, m[1])
		}
	}
	return out
}

func passRefs(p auditPass) []auditRef {
	out := append([]auditRef(nil), p.Sides...)
	for _, r := range p.Refs {
		dup := false
		for _, s := range out {
			if s.Ref == r.Ref {
				dup = true
			}
		}
		if !dup {
			out = append(out, r)
		}
	}
	return out
}

func splitFragments(text string) []string {
	var out []string
	for _, f := range strings.Split(text, quoteFragmentSep) {
		if f = strings.TrimSpace(f); f != "" {
			out = append(out, f)
		}
	}
	return out
}

func (r *auditRunData) objectEvidence(slot, name string, b []byte) claimcheck.Evidence {
	return claimcheck.Evidence{Slot: slot, Name: shorten(name, 200), MediaType: "text/plain", Bytes: b}
}

// errRunFileTooBig is openRunFile's and readRunFile's answer for a file over its cap.
var errRunFileTooBig = fmt.Errorf("over %d bytes", auditMaxObject)

// openRunFile opens <runDir>/<folder>/<file> when the folder is a real folder there and the file a regular file in it, no
// bigger than limit (any size when limit < 0). The run folder is the session's to write, so no link is ever followed, at
// the folder or at the file: a planted link would send any file on the machine to the witness (#42 for sources/, #43 for
// corpus/, #47 for the run's JSONL files). The folder and the file are each checked with Lstat and then again on what was
// opened (os.SameFile), so a link swapped in between the look and the open is refused too; the caller reads from that open
// file. A hard link, which Lstat cannot see, is refused by its link count on the opened file (unix). Known limits: on
// Windows the link count is not checked, so a hard link there is read; a file swapped for a FIFO in the gap makes the open
// wait (no leak, the run hangs), as os.Root has no portable non-blocking open.
func openRunFile(runDir, folder, file string, limit int64) (*os.File, error) {
	if file == "" || file != path.Base(file) || file == "." || file == ".." {
		return nil, fmt.Errorf("%q is not a file name", file)
	}
	root, err := os.OpenRoot(runDir + string(filepath.Separator) + ".")
	if err != nil {
		return nil, err
	}
	defer root.Close()
	pre, err := root.Lstat(folder)
	if err != nil {
		return nil, err
	}
	if !pre.IsDir() {
		return nil, fmt.Errorf("%s is not a folder of the run (a link is never followed)", folder)
	}
	// "<folder>/." opens it as a middle element, which os.Root opens O_DIRECTORY|O_NOFOLLOW where it can
	dir, err := root.OpenRoot(folder + string(filepath.Separator) + ".")
	if err != nil {
		return nil, err
	}
	defer dir.Close()
	if st, err := dir.Lstat("."); err != nil || !os.SameFile(pre, st) {
		return nil, fmt.Errorf("%s changed while it was opened", folder)
	}
	look, err := dir.Lstat(file)
	if err != nil {
		return nil, err
	}
	if !look.Mode().IsRegular() {
		return nil, fmt.Errorf("%s/%s is not a regular file (a link is never followed)", folder, file)
	}
	if limit >= 0 && look.Size() > limit {
		return nil, errRunFileTooBig
	}
	f, err := dir.Open(file)
	if err != nil {
		return nil, err
	}
	st, err := f.Stat()
	if err == nil && (!st.Mode().IsRegular() || !os.SameFile(look, st)) {
		err = fmt.Errorf("%s/%s changed while it was opened", folder, file)
	}
	if err == nil && hardLinked(st) {
		err = fmt.Errorf("%s/%s has more than one hard link (it may be a file from outside the run)", folder, file)
	}
	if err != nil {
		f.Close()
		return nil, err
	}
	return f, nil // a file opened from a Root stays open when the Root is closed
}

// readRunFile is openRunFile's file read whole, up to the object cap (errRunFileTooBig over it).
func readRunFile(runDir, folder, file string) ([]byte, error) {
	f, err := openRunFile(runDir, folder, file, auditMaxObject)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, auditMaxObject+1))
	if err != nil {
		return nil, err
	}
	if len(b) > auditMaxObject {
		return nil, errRunFileTooBig
	}
	return b, nil
}

// savedHTML is RUN/sources/<file>, the page as saved, when it is an .html or .htm regular file within the object cap,
// never read through a link (readRunFile).
func (r *auditRunData) savedHTML(file string) ([]byte, bool) {
	ext := strings.ToLower(path.Ext(file))
	if ext != ".html" && ext != ".htm" {
		return nil, false
	}
	b, err := readRunFile(r.dir, "sources", file)
	return b, err == nil
}

// pageClaim is match.text: the saved page as submitted, and the live page the witness fetches itself. The saved HTML goes
// as text/html, which the witness reduces to its text the way it does the live page; the corpus text goes as text/plain
// only when there is no saved HTML to send.
func (r *auditRunData) pageClaim(file, u string) (*claimcheck.Claim, string) {
	b, err := r.corpusText(file)
	if err != nil {
		return nil, err.Error()
	}
	submitted := r.objectEvidence("submitted", file+".txt", b)
	if raw, ok := r.savedHTML(file); ok {
		submitted = claimcheck.Evidence{Slot: "submitted", Name: shorten(file, 200), MediaType: "text/html", Bytes: raw}
	}
	return &claimcheck.Claim{Method: "match.text", MethodMajor: 1, Params: map[string]any{}, Assertion: true,
		Evidence: []claimcheck.Evidence{submitted, {Slot: "page", Kind: claimcheck.KindURL, URL: u, Capture: "page"}},
		Label:    fmt.Sprintf("audit %s %s match.text", r.id, file)}, ""
}

// quoteClaim is quote.in-source for one fragment of a claim, in the corpus text of the claim's page.
func (r *auditRunData) quoteClaim(c auditClaim, frag string) (*claimcheck.Claim, string) {
	if n := len([]rune(frag)); n > 4000 {
		return nil, fmt.Sprintf("the quote is over 4000 characters (%d)", n)
	}
	file := claimFile(c)
	if file == "" {
		return nil, "the claim names no saved page"
	}
	b, err := r.corpusText(file)
	if err != nil {
		return nil, err.Error()
	}
	source := r.objectEvidence("source", file+".txt", b)
	// a web page's quote is looked for in the same saved HTML that match.text sends, as text/html: the witness reduces it
	// to the visible text, as it does the live page, so a quote found only inside <style> or <script> no longer counts. A
	// local file keeps its corpus text (redacted, and with no live page to compare it with).
	if strings.HasPrefix(r.pageURL(file), "http") {
		if raw, ok := r.savedHTML(file); ok {
			source = claimcheck.Evidence{Slot: "source", Name: shorten(file, 200), MediaType: "text/html", Bytes: raw}
		}
	}
	return &claimcheck.Claim{Method: "quote.in-source", MethodMajor: 1, Params: map[string]any{"quote": frag}, Assertion: true,
		Evidence: []claimcheck.Evidence{source},
		Label:    fmt.Sprintf("audit %s %s quote.in-source", r.id, c.ID)}, ""
}

// itemPrint is one evidence item in a fingerprint: what it is, and the sha256 of its bytes when it has any. The bytes are the
// run's own, before a file run's redaction, which the report cannot repeat.
func itemPrint(what, text string) string {
	sum := sha256.Sum256([]byte(text))
	return what + " sha256:" + hex.EncodeToString(sum[:])
}

// rawWindow is lines from to to of a saved page's corpus text as the run holds it, "" when it cannot be read; never read
// through a link (readRunFile).
func (r *auditRunData) rawWindow(file string, from, to int) string {
	b, err := readRunFile(r.dir, "corpus", file+".txt")
	if err != nil {
		return ""
	}
	return lineWindow(string(b), from, to)
}

// judgeClaim is judge.supports: the claim's words as the statement, at most five evidence items from the refs, and what each
// item is (evidencePrint).
func (r *auditRunData) judgeClaim(a *witnessSession, c auditClaim, assertion bool, refs []auditRef) (*claimcheck.Claim, []string, string) {
	return r.judgeClaimNoting(a, c, assertion, refs, nil)
}

// unrevisedPrint is the fingerprint of the evidence the claim's judgement would be sent with if its author had added
// nothing (its prove refs before applyRevisions).
func (r *auditRunData) unrevisedPrint(a *witnessSession, c auditClaim, assertion bool) string {
	_, asked, _ := r.judgeClaim(a, c, assertion, r.unrevised[c.ID])
	return evidencePrint(asked)
}

// judgeClaimNoting is judgeClaim, and, when noted is not nil, what became of each ref (by its ref): the item it went as
// ("sent as ..."), or why it went as none.
func (r *auditRunData) judgeClaimNoting(a *witnessSession, c auditClaim, assertion bool, refs []auditRef, noted map[string]string) (*claimcheck.Claim, []string, string) {
	var asked []string
	if n := len([]rune(c.Claim)); n > 4000 {
		return nil, nil, fmt.Sprintf("the claim is over 4000 characters (%d); it is never cut", n)
	}
	if why := claimStandsAlone(c.Claim); why != "" {
		return nil, nil, notStandingAlone(why) // claimQuestions already keeps such a claim from being judged; this holds every other caller
	}
	var items []claimcheck.Evidence
	seenObs, seenRef := map[string]bool{}, map[string]bool{}
	var why []string
	own := claimFile(c)
	for _, ref := range refs {
		note := func(s string) {
			if _, done := noted[ref.Ref]; noted != nil && !done {
				noted[ref.Ref] = s
			}
		}
		sent := func() { note("sent as " + asked[len(asked)-1]) }
		whyNot := func(s string) {
			// one reason per cause: two refs to lines of one unconfirmed page give the same sentence, said once (each ref's
			// own note still says it)
			if !slices.Contains(why, s) {
				why = append(why, s)
			}
			note("not sent: " + s)
		}
		if len(items) == auditMaxItems {
			note(fmt.Sprintf("not sent: a judgement goes with at most %d evidence items, and the refs before it filled them", auditMaxItems))
			continue
		}
		m := reAuditSrcRef.FindStringSubmatch(ref.Ref)
		if m != nil && m[1] == own && ownWords(c.Claim, ref.Quote) {
			// the claim's own words on its own page are never its evidence (a disprove side often quotes the claim it sets
			// against another passage); skipped before the ref counts as seen, since another quote may cite the same lines
			note("not sent: the claim's own words on its own page are never its evidence")
			continue
		}
		if seenRef[ref.Ref] {
			continue
		}
		seenRef[ref.Ref] = true
		if m != nil {
			file := m[1]
			if file == own {
				// the page the claim is made on is never its own evidence: the whole page holds the claim's sentence, so a
				// judge shown it finds the claim "supported" by itself. Only the cited lines go, exactly.
				b, err := r.corpusText(file)
				if err != nil {
					whyNot(err.Error())
					continue
				}
				from, to := exactRange(m[2], m[3], len(strings.Split(strings.TrimSuffix(string(b), "\n"), "\n")))
				// the name ties the window to the whole saved copy: its sha256 is that of the saved corpus text, so a
				// reader takes those lines of that text and gets this item's sha256
				sum := sha256.Sum256(b)
				name := fmt.Sprintf("%s.txt#L%d-L%d sha256:%s", shorten(file, 80), from, to, hex.EncodeToString(sum[:]))
				items = append(items, r.objectEvidence("evidence", name, []byte(lineWindow(string(b), from, to))))
				asked = append(asked, itemPrint(fmt.Sprintf("%s#L%d-L%d", file, from, to), r.rawWindow(file, from, to)))
				sent()
				continue
			}
			if obs := a.pageObservation(file); obs != "" {
				if !seenObs[obs] {
					seenObs[obs] = true
					items = append(items, claimcheck.Evidence{Slot: "evidence", Kind: claimcheck.KindObservation, ObservationID: obs})
					asked = append(asked, "observation "+obs)
					sent()
				}
				note("sent as observation " + obs + " (its whole page, which another ref also cites)")
				continue
			}
			// a web page's saved copy goes only as the witness's own observation, which exists only when match.text found
			// the saved copy equal to the live page. Sending the saved lines instead would let an edited copy reach the
			// judge exactly when the page check found it differs (trilix, 2 Dec 2026). A local file has no live page: its
			// saved lines go, and the report's limits say nothing outside the session pins them.
			if u := r.pageURL(file); strings.HasPrefix(u, "http") {
				whyNot("the saved copy of " + cutRunes(u, 80) + " was not confirmed against the live page, so its lines are not sent")
				continue
			}
			b, err := r.corpusText(file)
			if err != nil {
				whyNot(err.Error())
				continue
			}
			from, to := windowOf(m[2], m[3], len(strings.Split(strings.TrimSuffix(string(b), "\n"), "\n")))
			items = append(items, r.objectEvidence("evidence", fmt.Sprintf("%s:%d-%d", file, from, to), []byte(lineWindow(string(b), from, to))))
			asked = append(asked, itemPrint(fmt.Sprintf("%s:%d-%d", file, from, to), r.rawWindow(file, from, to)))
			sent()
			continue
		}
		if m := reAuditRepoRef.FindStringSubmatch(ref.Ref); m != nil {
			text, err := r.repoText(m[1])
			if err != nil {
				whyNot(err.Error())
				continue
			}
			from, to := windowOf(m[2], m[3], len(strings.Split(strings.TrimSuffix(text, "\n"), "\n")))
			items = append(items, r.objectEvidence("evidence", fmt.Sprintf("repo/%s:%d-%d", m[1], from, to), []byte(r.redact(lineWindow(text, from, to)))))
			asked = append(asked, itemPrint(fmt.Sprintf("repo/%s:%d-%d", m[1], from, to), lineWindow(text, from, to)))
			sent()
			continue
		}
		if m := reAuditURLRef.FindStringSubmatch(ref.Ref); m != nil {
			// judge.supports takes no url item (422 wrong-evidence-slots): the page goes as the witness's own observation of it
			obs := a.urlObservation(m[1])
			if obs == "" {
				if r.namedInLocalFile(m[1]) {
					whyNot("withheld: a local file of this run names this address (" + cutRunes(m[1], 80) + "), so it is never sent to be fetched")
				} else if !r.mayFetch(c) {
					// no page.live was planned for it (the file rule), so no page check can have failed
					whyNot("the witness has no observation of " + cutRunes(m[1], 80) + ": the run saved no copy of it, and a claim found in a local file never fetches an unsaved address")
				} else {
					whyNot("the witness has no observation of " + cutRunes(m[1], 80) + " (its page check did not find it live)")
				}
				continue
			}
			if !seenObs[obs] {
				seenObs[obs] = true
				items = append(items, claimcheck.Evidence{Slot: "evidence", Kind: claimcheck.KindObservation, ObservationID: obs})
				asked = append(asked, "observation "+obs)
				sent()
			}
			note("sent as observation " + obs + " (its whole page, which another ref also cites)")
			continue
		}
		whyNot("a ref the kit cannot send: " + cutRunes(ref.Ref, 80))
	}
	if len(items) == 0 {
		reason := "no cited place could be sent as evidence"
		if len(why) > 0 {
			reason += " (" + strings.Join(why, "; ") + ")"
		}
		return nil, nil, reason
	}
	return &claimcheck.Claim{Method: "judge.supports", MethodMajor: 1, Params: map[string]any{}, Assertion: assertion, Statement: c.Claim,
		Evidence: items, Label: fmt.Sprintf("audit %s %s judge.supports", r.id, c.ID)}, asked, ""
}

// exactRange is the lines a cited range names, not widened, within 1..n.
func exactRange(first, last string, n int) (int, int) {
	a, _ := strconv.Atoi(first)
	b := a
	if last != "" {
		b, _ = strconv.Atoi(last)
	}
	if b < a {
		a, b = b, a
	}
	return max(1, min(a, n)), max(1, min(b, n))
}

// windowOf is the lines a cited range names, widened by auditWindowLines each way, within 1..n.
func windowOf(first, last string, n int) (int, int) {
	a, _ := strconv.Atoi(first)
	b := a
	if last != "" {
		b, _ = strconv.Atoi(last)
	}
	return max(1, a-auditWindowLines), min(max(n, 1), b+auditWindowLines)
}

func lineWindow(text string, from, to int) string {
	lines := strings.Split(strings.TrimSuffix(text, "\n"), "\n")
	from, to = max(1, from), min(len(lines), to)
	if from > to {
		return ""
	}
	return strings.Join(lines[from-1:to], "\n") + "\n"
}

// repoText is a file of the run's saved repository, read inside RUN/repo.
func (r *auditRunData) repoText(rel string) (string, error) {
	base := filepath.Join(r.dir, "repo")
	clean, ok := claimrecord.Resolve(base, rel)
	if !ok {
		return "", fmt.Errorf("repo/%s is not a file inside the saved repository", cutRunes(rel, 60))
	}
	b, err := claimrecord.ReadInside(base, clean)
	if err != nil || len(b) > auditMaxObject {
		return "", fmt.Errorf("repo/%s cannot be read", cutRunes(rel, 60))
	}
	return string(b), nil
}

// auditPrices is what the witness's price list says one audit costs: the least a judged claim costs (the per-claim
// minimum plus the run fee: more when the models' reported cost passes the minimum) and one page observation. A note says where each number came from.
type auditPrices struct {
	judge, observation         int
	judgeNote, observationNote string
}

// auditPriceInfoOf reads the witness's price list, or assumes the defaults when it cannot be read; the notes say which. It
// asks only when a judgement or an observation is to be sent.
func auditPriceInfoOf(client *claimcheck.Client, needJudge, needObs bool) auditPrices {
	p := auditPrices{judge: auditJudgeDefaultPrice, observation: auditObservationDefault}
	if !needJudge && !needObs {
		return p
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	return p.fromList(client.Prices(ctx))
}

func (p auditPrices) fromList(l claimcheck.Prices, ok bool) auditPrices {
	if !ok {
		p.judgeNote, p.observationNote = " at the least (price list unreadable, assumed)", " (price list unreadable, assumed)"
		return p
	}
	if l.JudgeKnown {
		p.judge, p.judgeNote = l.Judge, " at the least (price list)"
	} else {
		p.judgeNote = " at the least (the price list names no minimum, assumed)"
	}
	if l.ObservationKnown {
		p.observation, p.observationNote = l.Observation, " each (price list)"
	} else {
		p.observationNote = " each (the price list names none, assumed)"
	}
	return p
}
