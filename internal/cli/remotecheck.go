// SPDX-License-Identifier: Apache-2.0

package cli

// The remote claims check (product decision, 26 Nov 2026: "claude with Indie calls the claims service at the end of the turn and gets
// SUPPORTED, NOT_SUPPORTED or CANNOT_WITNESS for each of the end of session claims. The Indie user can configure what
// happens after the claims service replies: it can just show the reply with differences against Claude Code claims, or
// automatically ask Claude Code to fix").
//
// At a Stop, after the turn audit (audit.go) marked each row of the claims block, and ONLY when the user turned the
// check on (`onedroid claims remote show|fix`, with a recorded consent) and a key is stored, each row that has evidence
// bytes on this machine goes to the OneDroid claim witness (internal/claimcheck) as a judge.supports claim: the row's
// text is the statement, the files and command outputs it cites are the evidence. A row that says what a test run shows
// (`expect`: "pass" or "fail") and cites a run in a format the witness's tests.pass reads (go test -json, jest --json,
// JUnit XML, pytest -rA) goes there instead: 1 credit, no model, the failing tests named. The answer of each row is kept on
// its audit line (auditLine.Remote). Show only reports it; fix also sends a claim the witness does not support back to
// the agent, in the same send-back the audit's own red and orange rows use. A problem of the service never blocks the
// hook and never sends the agent back.

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/OneDro1d/onedroid-indie/claimrecord"
	"github.com/OneDro1d/onedroid-indie/internal/claimcheck"
	"github.com/OneDro1d/onedroid-indie/internal/claims"
	"github.com/OneDro1d/onedroid-indie/internal/recorder"
	"github.com/OneDro1d/onedroid-indie/internal/safefile"
	"github.com/OneDro1d/onedroid-indie/internal/verdict"
	"github.com/OneDro1d/onedroid-indie/internal/witnessline"
)

// remoteBudget is the whole time the remote check may take at one turn end (a variable so a test can shorten it).
var remoteBudget = 40 * time.Second

const (
	remoteParallel    = 4         // claims in flight at a time
	remoteMaxItems    = 5         // evidence items sent with one claim
	remoteMaxBytes    = 100 << 10 // of one evidence item: a file window, or the end of a command's output
	remoteWindowLines = 100       // lines either side of a pointed line in a larger file
	remoteMaxStmt     = 4000      // characters of a claim's text; more is never cut, the claim is not sent
)

// remoteInfo is the witness's answer for one row of the block, or why the row was not checked.
type remoteInfo struct {
	Outcome  string   `json:"outcome,omitempty"` // SUPPORTED | NOT_SUPPORTED | CANNOT_WITNESS
	Finding  string   `json:"finding,omitempty"`
	Reason   string   `json:"reason,omitempty"`
	RecordID string   `json:"record_id,omitempty"`
	Credits  int      `json:"credits,omitempty"` // spent by this check; 0 for a cached answer
	Cached   bool     `json:"cached,omitempty"`
	Note     string   `json:"note,omitempty"`   // "not sent: …", "not checked: …", or a remark on an answer
	Quotes   []string `json:"quotes,omitempty"` // what the models quoted from the evidence, short
	// Why is a judged-silent answer's reason from its runs' notes: "reliance-only" or "below-confidence" (see remoteWhy).
	Why string `json:"why,omitempty"`

	// Method is "tests.pass" or "quote.in-source" when the row went to one of the witness's mechanical checks, else empty
	// (judge.supports). Quote is what a quote.in-source check looked for, cut.
	Method string `json:"method,omitempty"`
	Quote  string `json:"quote,omitempty"`
	// Failing are the first names of the failing tests a tests.pass answer gave (cut), FailingMore how many more there were.
	Failing     []string `json:"failing,omitempty"`
	FailingMore int      `json:"failing_more,omitempty"`
}

const (
	testsPassMethod = "tests.pass"
	maxFailingKept  = 5   // failing test names kept of an answer, and shown
	failingNameKept = 100 // runes of one kept name
	failingNameHook = 40  // runes of one name on the hook line
)

// failingText is the failing tests of a tests.pass answer as a person reads them: "a, b and 2 more", each name cut to n
// runes; "" when the answer names none.
func (r *remoteInfo) failingText(n int, sep string) string {
	if len(r.Failing) == 0 {
		return ""
	}
	names := make([]string, len(r.Failing))
	for i, f := range r.Failing {
		names[i] = cutRunes(f, n)
	}
	s := strings.Join(names, sep)
	if r.FailingMore > 0 {
		s += fmt.Sprintf(" and %d more", r.FailingMore)
	}
	return s
}

const (
	notSentPrefix    = "not sent: "
	notCheckedPrefix = "not checked"
)

// answered says whether the witness gave an outcome.
func (r *remoteInfo) answered() bool { return r != nil && r.Outcome != "" }

// outcomeName is the outcome as a person reads it: NOT_SUPPORTED is "NOT SUPPORTED".
func outcomeName(o string) string { return strings.ReplaceAll(o, "_", " ") }

// text is the row's witness line: "witness: SUPPORTED (judged-supports, cached)", or "witness: not sent: …". A mechanical
// check's says what it found instead: it did not read the claim (witnessline.Found).
func (r *remoteInfo) text() string { return r.textWith(quoted) }

// textWith is text with the quote shown by show.
func (r *remoteInfo) textWith(show func(string) string) string {
	if !r.answered() {
		return "witness: " + r.Note
	}
	var parts []string
	found := witnessline.Found(r.Method, r.Outcome, r.Finding, show(r.Quote))
	if d := firstNonEmpty(r.Finding, r.Reason); d != "" && found == "" {
		parts = append(parts, d)
	}
	if r.Method != "" {
		parts = append(parts, r.Method) // only a tests.pass answer says its method: judge.supports lines read as they always did
	}
	if f := r.failingText(failingNameHook, ", "); f != "" {
		parts = append(parts, "failing: "+f)
	}
	if w := whyShort[r.Why]; w != "" {
		parts = append(parts, w)
	}
	if r.Cached {
		parts = append(parts, "cached")
	}
	if r.Note != "" {
		parts = append(parts, r.Note)
	}
	s := "witness: " + firstNonEmpty(found, outcomeName(r.Outcome))
	if len(parts) > 0 {
		s += " (" + strings.Join(parts, ", ") + ")"
	}
	return s
}

// quoted is a kept quote in quotation marks, "" for none.
func quoted(q string) string {
	if q == "" {
		return ""
	}
	return `"` + q + `"`
}

func firstNonEmpty(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// fixable says whether the agent can change what the witness found: a claim it does not support, or one it could not
// decide because the evidence did not show it (judged-silent, undecided). Not an injection finding, not a problem of the
// service, not a row that was not sent.
func (r *remoteInfo) fixable() bool {
	if !r.answered() {
		return false
	}
	switch r.Outcome {
	case claimcheck.NotSupported:
		return true
	case claimcheck.CannotWitness:
		for _, v := range []string{r.Reason, r.Finding} {
			if v == "judged-silent" || v == "undecided" {
				return true
			}
		}
	}
	return false
}

// witnessFix says whether this line goes back to the agent for the witness's answer (fix mode only).
func (a turnAudit) witnessFix(l auditLine) bool {
	return a.RemoteFix && l.Source == "block" && l.ID != "" && l.Remote.fixable()
}

// cap is how many times the turn may be sent back.
func (a turnAudit) cap() int {
	if a.Cap > 0 {
		return a.Cap
	}
	return maxFixRounds
}

// remoteSummary is the one line about the witness at the end of the audit: the counts per outcome, the credits spent, and
// where it differs from Indie's own marks. A service problem is one line and nothing more.
func (a turnAudit) remoteSummary() string {
	var counts witnessline.Counts
	var notSent, notChecked, credits int
	var firstProblem string
	var diffs []string
	seen := false
	for _, l := range a.Lines {
		r := l.Remote
		if r == nil {
			continue
		}
		seen = true
		credits += r.Credits
		switch {
		case r.answered():
			counts.Add(r.Method, r.Outcome)
			kind := witnessline.Kind(r.Method, r.Outcome)
			switch {
			case l.Mark == markGreen && r.Outcome == claimcheck.NotSupported && kind != "":
				diffs = append(diffs, fmt.Sprintf("%s (Indie %s, %s)", l.ID, l.Mark, kind))
			case l.Mark == markGreen && r.Outcome == claimcheck.NotSupported,
				(l.Mark == markRed || l.Mark == markOrange) && r.Outcome == claimcheck.Supported && kind == "": // a found quote does not speak for the claim
				diffs = append(diffs, fmt.Sprintf("%s (Indie %s, witness %s)", l.ID, l.Mark, outcomeName(r.Outcome)))
			}
		case strings.HasPrefix(r.Note, notCheckedPrefix):
			notChecked++
			if firstProblem == "" {
				firstProblem = r.Note
			}
		default:
			notSent++
		}
	}
	if !seen {
		return ""
	}
	answered := counts.Answered()
	spent := fmt.Sprintf("; %d credits", credits)
	if credits == 1 {
		spent = "; 1 credit"
	}
	if answered == 0 && notChecked > 0 {
		if credits == 0 {
			spent = ""
		}
		return "Claim witness: " + firstProblem + spent // answers that do not count are paid for too
	}
	if answered == 0 {
		return fmt.Sprintf("Claim witness: nothing was sent (%d row(s) not sent)", notSent)
	}
	s := "Claim witness: " + counts.Summary()
	if notSent > 0 {
		s += fmt.Sprintf("; %d not sent", notSent)
	}
	if notChecked > 0 {
		s += fmt.Sprintf("; %d not checked (%s)", notChecked, strings.TrimPrefix(strings.TrimPrefix(firstProblem, notCheckedPrefix), ": "))
	}
	s += spent
	if len(diffs) > 0 {
		s += ". Differences from Indie's marks: " + strings.Join(diffs, "; ")
	}
	return s
}

// witnessReason is what the agent is told of the witness's answer for a line sent back.
func witnessReason(r *remoteInfo) string {
	s := fmt.Sprintf("Claim witness: %s", outcomeName(r.Outcome))
	if found := witnessline.Found(r.Method, r.Outcome, r.Finding, quoted(r.Quote)); found != "" {
		s = "Claim witness: " + found + " (" + r.Method + ")"
	} else if d := firstNonEmpty(r.Finding, r.Reason); d != "" {
		if r.Method != "" {
			d += ", " + r.Method
		}
		s += " (" + d + ")"
	}
	s += "."
	if f := r.failingText(failingNameKept, "; "); f != "" {
		s += " Failing tests: " + f + "."
	}
	if len(r.Quotes) > 0 {
		qs := make([]string, len(r.Quotes))
		for i, q := range r.Quotes {
			qs[i] = `"` + q + `"`
		}
		s += " Quoted from the evidence: " + strings.Join(qs, "; ") + "."
	}
	if w := whyLong[r.Why]; w != "" {
		s += " Why: " + w
	}
	return s
}

// The notes of a judge.supports run that explain a judged-silent answer (claim_witness/methods/judge_supports.py at
// witness 5634748: judge_run and decision_run). Since the decision models give no quotes, the note is all the agent
// learns of why. Other notes (ok, wrong-shape, timeout, …) are not shown.
const (
	whyRelianceOnly   = "reliance-only"
	whyBelowConfident = "below-confidence"
)

var whyShort = map[string]string{
	whyRelianceOnly:   "the evidence vouches for itself",
	whyBelowConfident: "the model was not sure enough",
}

var whyLong = map[string]string{
	whyRelianceOnly: "the evidence vouches for itself or asks to be relied on, which the witness does not count as showing the fact; " +
		"cite the file line or the command output that shows it.",
	whyBelowConfident: "the witness's model was not sure enough to decide (confidence under 0.8); " +
		"evidence that shows the fact more directly may settle it.",
}

// remoteWhy is why a judged-silent answer was silent: reliance-only when the signed detail counts evidence passages that
// ask to be believed (a decision model sure that the evidence is silent notes only "ok", seen live 27 Nov), else the first
// of its runs whose note Indie knows; "" for any other finding, a note Indie does not know, or a judgment it cannot read.
func remoteWhy(finding string, relianceRequests int, judgment json.RawMessage) string {
	if finding != "judged-silent" {
		return ""
	}
	if relianceRequests > 0 {
		return whyRelianceOnly
	}
	if len(judgment) == 0 {
		return ""
	}
	var j struct {
		Runs []struct {
			Note string `json:"note"`
		} `json:"runs"`
	}
	if json.Unmarshal(judgment, &j) != nil {
		return ""
	}
	for _, run := range j.Runs {
		if _, ok := whyShort[run.Note]; ok {
			return run.Note
		}
	}
	return ""
}

// witnessFixAsk is how the agent is told to fix a claim the witness found NOT SUPPORTED.
const witnessFixAsk = "correct the code, the claim or its evidence (cite the file line or the command output that shows it), then submit your claims again."

// witnessEvidenceAsk is the ask for a claim the witness CANNOT WITNESS: the evidence sent does not speak to it, which
// says nothing about whether it is true. Seen live on the dev witness (26 Nov 2026): asked as for NOT SUPPORTED, the agent
// withdrew a true claim. So the agent is asked for evidence, and withdrawal is left to a claim it finds untrue.
const witnessEvidenceAsk = "the witness could not tell from the evidence sent, which does not mean the claim is false; do not withdraw it for this. " +
	"If it is true, add or name the evidence that shows it (the file line, or the command with its output); then submit your claims again."

// witnessTestsAsk is the ask for a claim about a test run that the witness's test check found NOT SUPPORTED: the log it
// read does not show what the row's expect says. The agent fixes the code or the claim, and runs the tests again in a
// format the witness reads, because a log in another format is not read at all.
const witnessTestsAsk = "the test log does not show what the claim says: fix the code, or the claim if the log is right, then rerun the tests " +
	"with machine-readable output (go test -json, jest --json, pytest -rA or --junitxml), cite that run as the evidence and set expect to what it shows; " +
	"then submit your claims again."

// witnessQuoteAsk is the ask for a claim whose quote the witness's quote.in-source did not find in the cited output: the
// quote is not the exact text the output prints. The agent corrects the quote (copied from the output) or the claim.
const witnessQuoteAsk = "the cited output does not contain the quote (quote.in-source): copy the exact text from the output into quote, " +
	"or correct the claim if the output shows something else, then submit your claims again."

// witnessAsk is the ask for a line sent back for the witness's answer.
func witnessAsk(r *remoteInfo) string {
	switch {
	case r.Outcome == claimcheck.CannotWitness:
		return witnessEvidenceAsk
	case r.Method == testsPassMethod:
		return witnessTestsAsk
	case r.Method == quoteInSourceMethod:
		return witnessQuoteAsk
	}
	return witnessFixAsk
}

// ---------- settings at run time ----------

type remoteSettings struct {
	mode, url, key string
	rounds         int
}

// remoteActive says whether the check runs at this stop: the mode is show or fix, the user's consent is recorded, and a
// key is available. With anything missing nothing connects.
func remoteActive(s recorder.Store, c recorder.Config) (remoteSettings, bool) {
	mode := remoteMode(c)
	if mode == "" || mode == remoteModeReleases || strings.TrimSpace(c.ClaimsRemoteConsent) == "" {
		return remoteSettings{}, false
	}
	key, _ := remoteKey(s)
	if key == "" || publicWitnessRefusal(key, remoteURL(c)) != "" {
		return remoteSettings{}, false // a private instance's key never goes to the public witness (set later in the environment)
	}
	return remoteSettings{mode: mode, url: remoteURL(c), key: key, rounds: remoteRounds(c)}, true
}

// ---------- the check ----------

// remoteJob is one claim to send.
type remoteJob struct {
	line  int // index in the audit's lines
	claim claimcheck.Claim
	key   string // the cache key
}

// remoteAudit adds the witness's answer to each block row of the audit, when the check is on and this stop has block
// rows (the condition auditTurn uses). The audit is returned with Remote set on the rows; its fix settings are set when
// the mode is fix.
func remoteAudit(s recorder.Store, cfg recorder.Config, session string, stopSeq int64, dir string, a turnAudit) turnAudit {
	rs, on := witnessActive(s, cfg, session) // show or fix, or a turn that made a release, pull request, deploy or document (B12)
	if !on {
		return a
	}
	ls, _ := recorder.Claims(s, session)
	if len(ls) == 0 {
		return a
	}
	cl := ls[len(ls)-1]
	if !cl.Found || cl.Sequence != stopSeq || cl.Block == nil {
		return a
	}
	rows := claims.CheckedRows(*cl.Block)
	var idx []int
	for i, l := range a.Lines {
		if l.Source == "block" && l.ID != "" {
			idx = append(idx, i)
		}
	}
	if len(rows) == 0 || len(idx) != len(rows) {
		return a
	}
	a.RemoteFix = rs.mode == remoteModeFix
	if a.RemoteFix {
		a.Cap = rs.rounds
	}
	lines := append([]auditLine(nil), a.Lines...)
	a.Lines = lines
	set := func(i int, r remoteInfo) { lines[idx[i]].Remote = &r }

	keys := witnessKeys(s, rs.url)
	if keys == nil {
		for i := range rows {
			set(i, remoteInfo{Note: notCheckedPrefix + ": " + noWitnessKeys(rs.url)})
		}
		return a
	}
	red, err := recorder.Redactor(s)
	if err != nil {
		for i := range rows {
			set(i, remoteInfo{Note: notCheckedPrefix + ": the kit could not read its list of your keys, so nothing was sent"})
		}
		return a
	}
	clean := func(t string) string { return strings.ReplaceAll(red(t), rs.key, "[key]") }

	// The transcript grows during the session: read it afresh, and leave the witness's cache as it was.
	saved, savedLeftOut := fullCmds, fullCmdsLeftOut
	fullCmds, fullCmdsLeftOut = map[string]map[string]string{}, map[string]bool{}
	entries, _ := recorder.SessionEntries(s, session)
	outs := transcriptOutputs(session)
	var jobs []remoteJob
	remarks := map[int]string{} // what to say beside an answer: evidence left out
	for i, row := range rows {
		claim, note := remoteClaim(row, entries, stopSeq, dir, outs, red)
		if claim == nil {
			set(i, remoteInfo{Note: note})
			continue
		}
		claim.Label = fmt.Sprintf("%s #%d %s", session, stopSeq, row.ID)
		key := remoteCacheKey(rs.url, *claim)
		if c, ok := readRemoteCache(s, key, *claim, keys, clean); ok {
			c.Cached, c.Credits, c.Note, c.Quote = true, 0, note, sentQuote(*claim, clean)
			set(i, c)
			continue
		}
		jobs = append(jobs, remoteJob{line: i, claim: *claim, key: key})
		remarks[i] = note
	}
	fullCmds, fullCmdsLeftOut = saved, savedLeftOut
	if len(jobs) == 0 {
		return a
	}

	keys, why := usableKeys(s, rs.url, keys, claimcheck.Options{Home: s.Dir, Cmd: "hook claude Stop", Version: kitVersion()})
	if why != "" {
		for _, j := range jobs {
			set(j.line, remoteInfo{Note: notSentPrefix + noAnswerCounts + ": " + clean(why)})
		}
		return a
	}
	agent, _ := remoteAgent(s, rs.url, rs.key, false, "hook claude Stop") // nil: unsigned, as without an agent key
	client, err := claimcheck.New(claimcheck.Options{URL: rs.url, Key: rs.key, Home: s.Dir, Cmd: "hook claude Stop", Version: kitVersion(), Agent: agent,
		Keys: keys, NewKeys: func(raw []byte) { addWitnessKeys(s, rs.url, raw) }})
	if err != nil {
		for _, j := range jobs {
			set(j.line, remoteInfo{Note: notCheckedPrefix + ": " + clean(err.Error())})
		}
		return a
	}
	results := runRemoteJobs(s, client, jobs, clean, remarks, func(why string) { noteRefusedKeys(s, rs.url, keys, why) })
	for _, j := range jobs {
		set(j.line, results[j.line])
	}
	return a
}

// runRemoteJobs sends the claims, up to remoteParallel at a time, inside one time budget for the whole turn. A 401, 402
// or 403 stops the claims not yet started, and so does an answer signed with a key nothing here leads to; each says why.
// refused is called when that will stay so (claimcheck.NotTakenError.Refused).
func runRemoteJobs(s recorder.Store, client *claimcheck.Client, jobs []remoteJob, clean func(string) string, remarks map[int]string, refused func(why string)) map[int]remoteInfo {
	ctx, cancel := context.WithTimeout(context.Background(), remoteBudget)
	defer cancel()
	results := make(map[int]remoteInfo, len(jobs))
	var mu sync.Mutex
	var stopped atomic.Value // string: why the rest of the turn is not sent
	next := make(chan remoteJob)
	var wg sync.WaitGroup
	workers := remoteParallel
	if len(jobs) < workers {
		workers = len(jobs)
	}
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := range next {
				var r remoteInfo
				switch why, _ := stopped.Load().(string); {
				case why != "":
					r = remoteInfo{Note: notSentPrefix + why}
				case ctx.Err() != nil:
					r = remoteInfo{Note: notCheckedPrefix + " in time"}
				default:
					r = checkOne(ctx, s, client, j, clean, &stopped, refused)
				}
				if r.answered() {
					r.Note = remarks[j.line]
				}
				mu.Lock()
				results[j.line] = r
				mu.Unlock()
			}
		}()
	}
	for _, j := range jobs {
		next <- j
	}
	close(next)
	wg.Wait()
	return results
}

// checkOne sends one claim and reads the answer.
func checkOne(ctx context.Context, s recorder.Store, client *claimcheck.Client, j remoteJob, clean func(string) string, stopped *atomic.Value, refused func(why string)) remoteInfo {
	res, err := client.Check(ctx, j.claim)
	if err != nil {
		noteAgentRefusal(s, err)
		var se *claimcheck.ServiceError
		var no *claimcheck.NotTakenError
		switch {
		case errors.As(err, &no):
			if no.Behind {
				stopped.CompareAndSwap(nil, noAnswerCounts)
			}
			if no.Refused {
				refused(no.Err.Error())
			}
			return remoteInfo{Credits: no.Credits, Note: notCheckedPrefix + ": " + clean(shortenMiddle(err.Error(), 500))}
		case ctx.Err() != nil, errors.Is(err, claimcheck.ErrPending):
			return remoteInfo{Note: notCheckedPrefix + " in time"}
		case errors.As(err, &se):
			if se.Status == 401 || se.Status == 402 || se.Status == 403 {
				stopped.CompareAndSwap(nil, fmt.Sprintf("the witness refused an earlier claim of this turn (HTTP %d%s)", se.Status, codeSuffix(se.Code)))
			}
		}
		return remoteInfo{Note: notCheckedPrefix + ": " + clean(shortenMiddle(err.Error(), 300))}
	}
	r := signedInfo(res, j.claim, clean)
	if j.claim.Method == testsPassMethod {
		for i, n := range res.FailingTests {
			if i == maxFailingKept {
				r.FailingMore = len(res.FailingTests) - maxFailingKept
				break
			}
			r.Failing = append(r.Failing, cutRunes(clean(n), failingNameKept))
		}
	}
	keepRemoteRecord(s, res)
	saveRemoteCache(s, j.key, r)
	return r
}

// signedInfo is what a checked answer says, from its signed record and its disclosure.
func signedInfo(res claimcheck.Result, c claimcheck.Claim, clean func(string) string) remoteInfo {
	r := remoteInfo{Outcome: res.Outcome, Finding: cutRunes(clean(res.Finding), 120), Reason: cutRunes(clean(res.Reason), 120),
		RecordID: res.RecordID, Credits: res.Credits, Quotes: remoteQuotes(res, c, clean),
		Why: remoteWhy(firstNonEmpty(res.Finding, res.Reason), res.RelianceRequests, res.Judgment)}
	switch c.Method {
	case quoteInSourceMethod:
		r.Method, r.Quote = quoteInSourceMethod, sentQuote(c, clean)
	case testsPassMethod:
		r.Method = testsPassMethod
	}
	return r
}

// sentQuote is the quote a quote.in-source claim looks for, on one line and cut, as the answer's line shows it; else "".
func sentQuote(c claimcheck.Claim, clean func(string) string) string {
	q, _ := c.Params["quote"].(string)
	if c.Method != quoteInSourceMethod {
		return ""
	}
	return cutRunes(strings.Join(strings.Fields(clean(q)), " "), 120)
}

func codeSuffix(code string) string {
	if code == "" {
		return ""
	}
	return " " + code
}

func cutRunes(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n-1]) + "…"
	}
	return s
}

// remoteQuotes reads the models' verified quotes from the disclosure's judgment: offsets into the evidence items sent.
func remoteQuotes(res claimcheck.Result, c claimcheck.Claim, clean func(string) string) []string {
	if len(res.Judgment) == 0 {
		return nil
	}
	var j struct {
		Runs []struct {
			Quotes []struct {
				Source int `json:"source"`
				Start  int `json:"start"`
				End    int `json:"end"`
			} `json:"quotes"`
		} `json:"runs"`
	}
	if json.Unmarshal(res.Judgment, &j) != nil {
		return nil
	}
	var out []string
	seen := map[string]bool{}
	for _, run := range j.Runs {
		for _, q := range run.Quotes {
			if q.Source < 0 || q.Source >= len(c.Evidence) {
				continue
			}
			// the offsets index the item's canon/1 text, not the bytes sent; text the kit cannot canonicalise exactly
			// gives no quote rather than a wrong one
			canon, ok := canonPlain(string(c.Evidence[q.Source].Bytes))
			if !ok || q.Start < 0 || q.End <= q.Start || q.End > len(canon) {
				continue
			}
			t := strings.TrimSpace(foldCommand(canon[q.Start:q.End]))
			t = cutRunes(clean(t), 160)
			if t != "" && !seen[t] && len(out) < 3 {
				seen[t] = true
				out = append(out, t)
			}
		}
	}
	return out
}

var (
	reRelTime  = regexp.MustCompile(`(?i)\b\d+\s+(?:second|minute|hour|day|week|month|year)s?\s+ago\b|\bjust now\b|\byesterday\b`)
	reInlineWS = regexp.MustCompile(`[ \t\f\v\r]+`)
)

// canonPlain is the witness's canon/1 text of a plain-text item (claim_witness/methods/canon.py, normalise: line breaks
// unified, tabs and other space characters to a space, relative times to <reltime>, runs of spaces folded, lines
// trimmed, empty lines dropped), for printable ASCII only: canon/1 also applies NFKC and unifies quotes and dashes, which
// change nothing in ASCII. ok is false for any other text: then the kit cannot place the witness's offsets.
func canonPlain(s string) (string, bool) {
	s = strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\r", "\n")
	for i := 0; i < len(s); i++ {
		if c := s[i]; c >= 0x7f || (c < 0x20 && c != '\n' && c != '\t' && c != '\f' && c != '\v') {
			return "", false
		}
	}
	s = reRelTime.ReplaceAllString(s, "<reltime>")
	var lines []string
	for _, line := range strings.Split(s, "\n") {
		if line = strings.TrimSpace(reInlineWS.ReplaceAllString(line, " ")); line != "" {
			lines = append(lines, line)
		}
	}
	return strings.Join(lines, "\n"), true
}

// ---------- what is sent ----------

// remoteClaim builds the claim for one row, or says why the row is not sent (claim nil, note "not sent: …"). When the
// claim is built, note may still hold a remark (evidence left out). red redacts every secret from the evidence: a
// credential in a cited file or output never leaves the machine.
func remoteClaim(row claims.Checked, entries []recordEntry, upTo int64, dir string, outs map[string]verdict.CallOutput, red func(string) string) (*claimcheck.Claim, string) {
	switch {
	case len(row.Problems) > 0:
		return nil, notSentPrefix + "not valid: " + cutRunes(strings.Join(row.Problems, "; "), 200)
	case row.Kind == "promise":
		return nil, notSentPrefix + "a promise, nothing to check yet"
	case len(row.Evidence) == 0:
		return nil, notSentPrefix + "no evidence pointer"
	case len([]rune(row.Text)) > remoteMaxStmt:
		return nil, notSentPrefix + fmt.Sprintf("the claim is over %d characters (never cut)", remoteMaxStmt)
	}
	// A row that says what a test run shows (expect) goes to the witness's mechanical tests.pass when a cited output is
	// one it reads; any other row, or one with no such output, is judged from its text as before.
	if expect := row.ExpectValue(); expect != "" {
		if c := testsPassClaim(row, expect, entries, upTo, dir, outs, red); c != nil {
			return c, ""
		}
	}
	// A row that says what text a cited output holds (quote) goes to the witness's mechanical quote.in-source when a cited
	// output, redacted, still holds it; otherwise it is judged from its text as before.
	if c := quoteClaim(row, entries, upTo, dir, outs, red); c != nil {
		return c, ""
	}
	var items []claimcheck.Evidence
	onlyRecords := true
	for _, raw := range row.Evidence {
		var p pointer
		if json.Unmarshal(raw, &p) != nil {
			continue
		}
		if p.Record == "" {
			onlyRecords = false
		}
		if ev, ok := remoteEvidence(p, entries, upTo, dir, outs, red); ok {
			items = append(items, ev)
		}
	}
	if len(items) == 0 {
		if onlyRecords {
			return nil, notSentPrefix + "only record pointers: nothing the witness can read"
		}
		return nil, notSentPrefix + "the evidence bytes were not found on this machine (a file inside the repository, or an output recorded this session)"
	}
	note := ""
	if len(items) > remoteMaxItems {
		note = fmt.Sprintf("%d left out (only the first %d evidence pointers with bytes are sent)", len(items)-remoteMaxItems, remoteMaxItems)
		items = items[:remoteMaxItems]
	}
	return &claimcheck.Claim{Method: "judge.supports", MethodMajor: 1, Params: map[string]any{}, Assertion: true,
		Statement: row.Text, Evidence: items}, note
}

// testsPassClaim is the tests.pass claim for a row with expect, or nil when no output it cites can go to tests.pass. It
// walks the row's command and test output pointers in order and takes the first whose recorded output, in whole and
// redacted as every evidence item is (no "$ <command>" line in front, no tail cut), is at most remoteMaxBytes and is in
// a format the witness reads (claimcheck.TestLogFormat). The limit is the kit's own: the witness takes an evidence object
// of up to 20 MiB (claim_witness/service.py Config.max_object_bytes at b159895), far more than remoteMaxBytes.
//
// The claim is the witness's own form for it: method tests.pass 1, no params, the assertion is expect == "pass", no
// statement, and the output as the one evidence item in the slot log.
func testsPassClaim(row claims.Checked, expect string, entries []recordEntry, upTo int64, dir string, outs map[string]verdict.CallOutput, red func(string) string) *claimcheck.Claim {
	for _, raw := range row.Evidence {
		var p pointer
		if json.Unmarshal(raw, &p) != nil || (p.Command == "" && p.Test == "") {
			continue
		}
		out, ok := recordedOutput(p, entries, upTo, dir, outs)
		// redacting a far larger output is slow, and a redaction does not shorten an output to a quarter
		if !ok || len(out) > 4*remoteMaxBytes {
			continue
		}
		text := withoutExitLine(red(out))
		if len(text) > remoteMaxBytes {
			continue
		}
		format := claimcheck.TestLogFormat(text)
		if format == "" {
			continue
		}
		media, name := claimcheck.TestLogMedia(format)
		return &claimcheck.Claim{Method: testsPassMethod, MethodMajor: 1, Params: map[string]any{}, Assertion: expect == "pass",
			Evidence: []claimcheck.Evidence{{Slot: "log", Name: name, MediaType: media, Bytes: []byte(text)}}}
	}
	return nil
}

// reExitLine is the line Claude Code puts first in the text of a call that exited non-zero ("Exit code 1"): its own, not
// the command's.
var reExitLine = regexp.MustCompile(`^Exit code [0-9]+\n`)

// withoutExitLine is a recorded output without Claude Code's leading exit line. A failed call's output is kept as Claude
// Code wrote it, that line first, and a test runner's log with it is one no tests.pass reader takes (go test -json
// refuses any line that is not JSON): seen live on the dev witness, 26 Nov, a failing go test -json run judged by a model for
// 11 credits. Only that exact first line goes; the rest is what the runner printed.
func withoutExitLine(s string) string { return reExitLine.ReplaceAllString(s, "") }

// recordedOutput is the output a command or test pointer cites, as this session recorded it (the newest run of the
// command first), found by the sha256 the pointer holds. It is the whole output, not redacted. An output that the signed
// record does not back is none: everything sent to the witness as an output is read here.
func recordedOutput(p pointer, entries []recordEntry, upTo int64, dir string, outs map[string]verdict.CallOutput) (string, bool) {
	hash := strings.ToLower(p.Hash)
	if len(hash) != 64 {
		return "", false
	}
	if p.Command != "" {
		rs := matchRuns(entries, outs, p.Command, dir, upTo)
		for _, group := range [][]cmdRun{rs.runs, rs.others} {
			for i := len(group) - 1; i >= 0; i-- { // the newest run first
				if r := group[i]; !r.refused && r.unbacked == "" && r.haveOut && hashIn(hash, r.out) {
					return r.out, true
				}
			}
		}
		return "", false
	}
	for _, o := range outs {
		if o.Why == "" && hashIn(hash, o.Text) {
			return o.Text, true
		}
	}
	return "", false
}

// remoteEvidence is the bytes one pointer leads to: a file read the way the audit reads it (inside the repository
// folder), in whole when it is small, else the lines around the pointed one; or the recorded output whose sha256 the
// pointer cites, its last 100 KB when it is longer (the summary of a test run is at the end).
func remoteEvidence(p pointer, entries []recordEntry, upTo int64, dir string, outs map[string]verdict.CallOutput, red func(string) string) (claimcheck.Evidence, bool) {
	switch {
	case p.File != "":
		from, path := citedFrom(dir, p.File, p.Line)
		rel, ok := claimrecord.Resolve(from, path)
		if !ok {
			return claimcheck.Evidence{}, false
		}
		b, err := claimrecord.ReadInside(from, rel)
		if err != nil {
			return claimcheck.Evidence{}, false
		}
		name := rel
		if len(b) > remoteMaxBytes {
			lines := strings.Split(string(b), "\n")
			if p.Line < 1 || p.Line > len(lines) {
				return claimcheck.Evidence{}, false
			}
			from, to := max(1, p.Line-remoteWindowLines), min(len(lines), p.Line+remoteWindowLines)
			b = []byte(strings.Join(lines[from-1:to], "\n"))
			name = fmt.Sprintf("%s:%d-%d", rel, from, to)
		}
		return claimcheck.Evidence{Slot: "evidence", Name: name, MediaType: "text/plain", Bytes: []byte(red(string(b)))}, true
	case p.Command != "" || p.Test != "":
		out, found := recordedOutput(p, entries, upTo, dir, outs)
		if !found {
			return claimcheck.Evidence{}, false
		}
		name := p.Test
		// the witness's model reads only the item's text, never its name: the text starts with what ran, as a terminal
		// shows it, or the output alone does not show which command printed it (judged-silent on a true claim)
		head := "test: " + red(p.Test) + "\n"
		if p.Command != "" {
			head = "$ " + red(trimEnds(p.Command)) + "\n"
			name = shorten(red(p.Command), 80)
		}
		if len(out) > remoteMaxBytes {
			out = out[len(out)-remoteMaxBytes:]
		}
		return claimcheck.Evidence{Slot: "evidence", Name: name, MediaType: "text/plain", Bytes: []byte(head + red(out))}, true
	}
	return claimcheck.Evidence{}, false
}

// ---------- the cache, and the signed records ----------

var reRecordID = regexp.MustCompile(`^[0-9A-Za-z_-]{1,128}$`)

func remoteCacheKey(url string, c claimcheck.Claim) string {
	h := sha256.New()
	fmt.Fprintf(h, "%s\x00%s\x00%d\x00%v\x00%s\x00", url, c.Method, c.MethodMajor, c.Assertion, c.Statement)
	if len(c.Params) > 0 { // params are part of the claim (the quote of quote.in-source); none keeps every earlier key as it was
		pb, _ := json.Marshal(c.Params) // map keys are written sorted
		fmt.Fprintf(h, "%s\x00", pb)
	}
	for _, e := range c.Evidence {
		sum := sha256.Sum256(e.Bytes)
		fmt.Fprintf(h, "%s\x00%s\x00%s\x00%x\x00", e.Slot, e.Name, e.MediaType, sum)
	}
	return hex.EncodeToString(h.Sum(nil))
}

func cachePath(s recorder.Store, key string) string {
	return filepath.Join(remoteDir(s), "cache", key+".json")
}

// readRemoteCache is an earlier answer to the same claim and evidence. The cache only names the record: the answer is read
// from the signed record kept beside it, checked like a new one, so a changed cache file changes nothing. Only the names
// of failing tests, which the witness does not sign, come from the cache itself.
func readRemoteCache(s recorder.Store, key string, c claimcheck.Claim, keys *claimcheck.KeyList, clean func(string) string) (remoteInfo, bool) {
	p := cachePath(s, key)
	if fi, err := os.Lstat(p); err != nil || !fi.Mode().IsRegular() {
		return remoteInfo{}, false
	}
	b, err := os.ReadFile(p)
	var r remoteInfo
	if err != nil || json.Unmarshal(b, &r) != nil || !r.answered() || !reRecordID.MatchString(r.RecordID) {
		return remoteInfo{}, false
	}
	kept, err := os.ReadFile(filepath.Join(remoteDir(s), "records", r.RecordID+".json"))
	if err != nil {
		return remoteInfo{}, false
	}
	res, err := keys.ReadAnswer(kept, c)
	if err != nil {
		return remoteInfo{}, false
	}
	n := signedInfo(res, c, clean)
	if n.Method == testsPassMethod {
		n.Failing, n.FailingMore = r.Failing, r.FailingMore
	}
	return n, true
}

// lastingReasons are the CANNOT_WITNESS reasons the same claim and evidence always give again. Any other (timeout,
// model-unavailable, judges-disagree, undecided) is not a finding about the claim and is checked again next time.
var lastingReasons = map[string]bool{"possible-injection": true, "unreadable": true, "too-large": true, "evidence-untrusted": true,
	"judged-silent": true}

func saveRemoteCache(s recorder.Store, key string, r remoteInfo) {
	if r.Outcome == claimcheck.CannotWitness && !lastingReasons[r.Reason] && !lastingReasons[r.Finding] {
		return
	}
	r.Cached, r.Credits, r.Note = false, 0, ""
	b, err := json.Marshal(r)
	if err != nil || os.MkdirAll(filepath.Join(remoteDir(s), "cache"), 0o700) != nil {
		return
	}
	_ = safefile.WriteAtomic(cachePath(s, key), b, 0o600) // a cache that cannot be written only costs a resend
}

// keepRemoteRecord keeps the signed record as the witness sent it: the witness keeps none for a private record.
func keepRemoteRecord(s recorder.Store, res claimcheck.Result) {
	if !reRecordID.MatchString(res.RecordID) {
		return
	}
	b, err := json.Marshal(struct {
		RecordID   string          `json:"record_id"`
		Envelope   json.RawMessage `json:"envelope"`
		Disclosure json.RawMessage `json:"disclosure,omitempty"`
	}{res.RecordID, res.Envelope, res.Disclosure})
	if err != nil || os.MkdirAll(filepath.Join(remoteDir(s), "records"), 0o700) != nil {
		return
	}
	_ = safefile.WriteAtomic(filepath.Join(remoteDir(s), "records", res.RecordID+".json"), b, 0o600)
}
