// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"bufio"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/OneDro1d/onedroid-indie/internal/recorder"
	"github.com/OneDro1d/onedroid-indie/internal/safefile"
	"github.com/OneDro1d/onedroid-indie/plugins"
)

// `onedroid audit`: audit the claims a page or a file makes, with the argus-claims plugin and the OneDroid claim witness.
//
//	onedroid audit <url|file> [<url|file> ...] [--publisher P] [--run ID] [--max N] [--importance high|medium|low] [--public [--confirm-public]] [--share-days N] [--max-credits N] [--print [--max-usd X]] [--effort LEVEL] [--questions FILE] [--key-later]
//	onedroid audit witness RUN [--resend page-not-loaded] [--resend unreachable] [--dry-run]   the witness calls for a finished run (auditwitness.go)
//	onedroid audit report RUN        audit-report.md and audit-report.html of a run (auditreport.go)
//	onedroid audit resume RUN-ID [--print [--max-usd X]] [--effort LEVEL] [--regrade-ended] [--key-later]   start Claude Code again on a run that stopped
//
// --max-credits caps the witness credits only. --max-usd is passed on as claude's --max-budget-usd, which Claude Code
// honours only in print mode, so --max-usd without --print is refused. It is not a hard limit: Claude Code compares its
// own cost estimate with it after each model response, so a run can spend more (its CLI reference says to leave headroom).
//
// This is not the turn audit (audit.go), which marks the claims of an agent's own turn.
//
// The first form checks python3 (3.12 or newer) and claude, asks for consent, writes the embedded plugin to the store,
// writes the run's sources and settings under ./argus-claims-runs, and starts Claude Code with the plugin's run skill.
// The skill ends by calling the other two forms.

const (
	auditUsageLine = "usage: onedroid audit <url|file> [<url|file> ...] [--publisher P] [--run ID] [--max N] [--importance high|medium|low] [--public [--confirm-public]] [--share-days N] [--max-credits N] [--print [--max-usd X]] [--effort LEVEL] [--questions FILE] [--key-later]\n" +
		"       onedroid audit witness RUN [--resend page-not-loaded] [--resend unreachable] [--dry-run]\n" +
		"       onedroid audit report RUN\n" +
		"       onedroid audit resume RUN-ID [--print [--max-usd X]] [--effort LEVEL] [--regrade-ended] [--key-later]\n"

	auditRunsFolder     = "argus-claims-runs"
	auditDefaultShare   = 30
	auditDefaultCredits = 330 // the default --max claims (25) at their least cost, 25 x (1 quote check + 12 judged claim), plus one page observation (5)
	auditMaxShareDays   = 365
	auditMaxSources     = 10 // the most sources one run takes

	// auditPublicConfirm is the sentence the witness asks a person to confirm before a record is public.
	auditPublicConfirm = "I confirm the claim and evidence use only public information, or information I am legally allowed to publish."
)

var (
	reAuditRunID    = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)
	reAuditPythonOK = regexp.MustCompile(`^(\d+) (\d+)$`)
	// reAuditMaxUSD is a --max-usd value: dollars, at most 6 decimals, no sign or exponent.
	reAuditMaxUSD = regexp.MustCompile(`^[0-9]{1,6}(\.[0-9]{1,6})?$`)
)

// checkMaxUSD reads --max-usd: "" (not given) is fine; any other value is a positive dollar figure and needs print mode.
// A refusal is one line on stderr and exit 2.
func checkMaxUSD(v string, print bool, stderr io.Writer) int {
	if v == "" {
		return 0
	}
	if !reAuditMaxUSD.MatchString(v) || strings.Trim(strings.ReplaceAll(v, ".", ""), "0") == "" {
		fmt.Fprintf(stderr, "onedroid audit: --max-usd %q is not a positive dollar figure (digits, at most 6 decimals)\n", v)
		return 2
	}
	if !print {
		fmt.Fprintln(stderr, "onedroid audit: --max-usd needs --print: Claude Code keeps to a budget only in print mode, so nothing was started")
		return 2
	}
	return 0
}

// auditConsentText is what the user agrees to before anything is sent. Like the remote check's text it names no model,
// vendor or per-model price, so it stays true when the witness's model list changes.
func auditConsentText(witness string) string {
	return fmt.Sprintf(`onedroid audit sends the text of the page or file you name, and the claims found in it, to the OneDroid claim
witness at %s.
The claims, with the evidence that backs them, go on through the witness to AI models: commercial, publicly available
or open-weight models, run by their makers or by hosting providers.
Each check costs credits; the price list is at https://evidence.onedroid.ai/api/witness/price. You set a ceiling with
--max-credits (default %d), and nothing is sent when the estimate is over it.
The witness keeps a record of each check, and you get a share link for it. The records are private unless you pass --public.
`, witness, auditDefaultCredits)
}

// auditSettings is <run id>.onedroid.json, beside the run's folder: what onedroid audit decided and the witness step reads.
type auditSettings struct {
	Public     bool   `json:"public"`
	ShareDays  int    `json:"share_days"`
	MaxCredits int    `json:"max_credits"`
	Kind       string `json:"kind"` // url | file: "file" when any source is a file (what an older onedroid reads), else "url"
	// Kinds is the kind of each source (url | file), in the order of the run's sources file. A settings file without it
	// (written before a run took several sources) holds one source, of Kind.
	Kinds []string `json:"kinds,omitempty"`
	// Max and Importance say which claims are checked: at most Max, labelled Importance or higher; the smaller limit wins.
	// The run's select step reads them from this file.
	Max        int    `json:"max"`
	Importance string `json:"importance"`
	// PublicConsent is when the person confirmed the public-information sentence for this run. A run that says public
	// without it is private.
	PublicConsent string `json:"public_consent,omitempty"`
	// PublicConsentBy is how it was confirmed: "terminal" when a person answered the question, "flag" when the command
	// line carried --confirm-public (an agent session or a script can), so a public record made either way can be told apart.
	PublicConsentBy string `json:"public_consent_by,omitempty"`
	// Questions is the asker's questions (--questions FILE), in the file's order. The run's rank step reads them from this
	// file, saves them in RUN/questions.json and has the ranker put the claims that answer them first.
	Questions []string `json:"questions,omitempty"`
	// Effort is the Claude Code effort the run's session and every agent it launches run at (--effort). A resume uses it
	// unless told otherwise, so one run is not graded at two efforts. "" in a run started before the flag existed.
	Effort string `json:"effort,omitempty"`
	// MaxUSD is the --max-usd the run was started with (claude's --max-budget-usd); empty when none was given.
	MaxUSD string `json:"max_usd,omitempty"`
}

// auditDefaultEffort is the effort a run uses when --effort is not given: grading and audits run at low effort to save
// tokens (Michal, 10 Dec 2026). The agents' own files say high; the run's copy of the plugin carries this instead.
const auditDefaultEffort = "low"

// auditEffortOK says whether effort is one Claude Code takes.
func auditEffortOK(effort string) bool { return slices.Contains(plugins.Efforts, effort) }

// auditPlugin writes the plugin, with every agent at effort, to its own folder under the store, and returns the folder.
// Each effort has its own folder: a running session's plugin is never rewritten under it by a run at another effort.
func auditPlugin(s recorder.Store, effort string) (string, error) {
	dir := filepath.Join(s.Dir, "plugins", plugins.Name+"-"+kitVersion()+"-effort-"+effort)
	if err := os.MkdirAll(filepath.Dir(dir), 0o755); err != nil { // Extract makes the folder, not the ones above it
		return "", err
	}
	_, err := plugins.Extract(plugins.WithEffort(plugins.Tree(), effort), dir, kitVersion())
	return dir, err
}

func (a auditSettings) withDefaults() auditSettings {
	if a.ShareDays < 1 {
		a.ShareDays = auditDefaultShare
	}
	if a.MaxCredits < 1 {
		a.MaxCredits = auditDefaultCredits
	}
	if a.Kind != "file" {
		a.Kind = "url"
	}
	if len(a.Kinds) > 0 {
		kinds := make([]string, len(a.Kinds))
		for i, k := range a.Kinds {
			kinds[i] = "url"
			if k == "file" {
				kinds[i] = "file"
			}
		}
		a.Kinds = kinds
	}
	if a.Max < 1 {
		a.Max = auditDefaultMax
	}
	if !validImportance(a.Importance) {
		a.Importance = auditDefaultImportance
	}
	return a
}

// sourceKinds is the kind of each source of the run, in order: one, of Kind, for a settings file that holds a single kind.
func (a auditSettings) sourceKinds() []string {
	a = a.withDefaults()
	if len(a.Kinds) > 0 {
		return a.Kinds
	}
	return []string{a.Kind}
}

// hasKind says whether at least one source of the run is of this kind.
func (a auditSettings) hasKind(kind string) bool {
	for _, k := range a.sourceKinds() {
		if k == kind {
			return true
		}
	}
	return false
}

// isPublic: the records are public only when the run says so AND the confirmation was given.
func (a auditSettings) isPublic() bool { return a.Public && strings.TrimSpace(a.PublicConsent) != "" }

func auditCmd(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	s := recorder.Store{Dir: recorder.Home()}
	if len(args) > 0 {
		switch args[0] {
		case "witness":
			return auditWitness(s, args[1:], stdout, stderr)
		case "report":
			return auditReport(args[1:], stdout, stderr)
		case "resume":
			return auditResume(s, args[1:], stdin, stdout, stderr)
		}
	}
	return auditStart(s, args, stdin, stdout, stderr)
}

// auditTarget is what is audited: its kind, what goes into the run's sources, the domain and the default publisher.
// fileDomain is the domain a local file's run is given. The toolkit's init wants a host name with a dot
// (grade_request.py HOST); ".invalid" is reserved for names that never resolve (RFC 2606), so it can't be mistaken for a
// real publisher's domain. It was "local", which init refused, so a file audit stopped at its first step.
const fileDomain = "local.invalid"

type auditTarget struct {
	kind, source, domain, publisher string
}

func parseAuditTarget(arg string) (auditTarget, error) {
	if strings.HasPrefix(arg, "http://") || strings.HasPrefix(arg, "https://") {
		u, err := url.Parse(arg)
		if err != nil || u.Hostname() == "" || u.User != nil {
			return auditTarget{}, fmt.Errorf("%q is not an address onedroid audit can read", arg)
		}
		if u.Scheme != "https" {
			return auditTarget{}, fmt.Errorf("only https pages can be checked, not %q", arg)
		}
		host := strings.ToLower(u.Hostname())
		return auditTarget{kind: "url", source: arg, domain: host, publisher: host}, nil
	}
	abs, err := filepath.Abs(arg)
	if err != nil {
		return auditTarget{}, err
	}
	fi, err := os.Stat(abs)
	if err != nil || !fi.Mode().IsRegular() {
		return auditTarget{}, fmt.Errorf("%q is neither an https address nor a file", arg)
	}
	return auditTarget{kind: "file", source: abs, domain: fileDomain, publisher: filepath.Base(abs)}, nil
}

func validPublisher(p string) bool {
	if p == "" || p != strings.TrimSpace(p) || len([]rune(p)) > 120 || strings.ContainsAny(p, "\"\r\n\t") ||
		strings.Contains(p, "{{") || strings.Contains(p, "}}") {
		return false
	}
	return true
}

func auditStart(s recorder.Store, args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("audit", flag.ContinueOnError)
	fs.SetOutput(stderr)
	publisher := fs.String("publisher", "", "the publisher's name (default: the host, or the file's name)")
	runID := fs.String("run", "", "the run id (default a-<UTC time>)")
	public := fs.Bool("public", false, "make the witness's records public (default: private)")
	confirmPublic := fs.Bool("confirm-public", false, "with --public: confirm the witness's public-information sentence on the command line, with no question (for a script or an agent session; the run records that the flag confirmed it)")
	shareDays := fs.Int("share-days", auditDefaultShare, "days a private record's share link works (1 to 365)")
	maxCredits := fs.Int("max-credits", auditDefaultCredits, "refuse to send when the estimated cost is over this")
	maxClaims := fs.Int("max", auditDefaultMax, "check at most this many claims, the most important first")
	importance := fs.String("importance", auditDefaultImportance, "check only claims of this importance or higher: high, medium or low")
	printMode := fs.Bool("print", false, "run Claude Code headless (claude -p)")
	maxUSD := fs.String("max-usd", "", "with --print: the most Claude Code may spend on this run's model calls, in US dollars (claude --max-budget-usd); not a hard limit")
	effort := fs.String("effort", auditDefaultEffort, "the Claude Code effort of the session and of every agent it launches: "+strings.Join(plugins.Efforts, ", "))
	questionsFile := fs.String("questions", "", fmt.Sprintf("a text file of the questions you want answered, one to a line, at most %d: the claims that answer them come first; a question ending (\"exact words\") pins those words: they must be on a page, and are always listed and checked first", auditMaxQuestions))
	keyLater := fs.Bool("key-later", false, auditKeyLaterHelp)
	var rest []string
	for len(args) > 0 {
		if err := fs.Parse(args); err != nil {
			return 2
		}
		args = fs.Args()
		if len(args) > 0 {
			rest = append(rest, args[0])
			args = args[1:]
		}
	}
	questionsGiven := false
	fs.Visit(func(f *flag.Flag) { questionsGiven = questionsGiven || f.Name == "questions" })
	if len(rest) < 1 || *shareDays < 1 || *shareDays > auditMaxShareDays || *maxCredits < 1 || *maxClaims < 1 || !validImportance(*importance) {
		fmt.Fprint(stderr, auditUsageLine)
		return 2
	}
	if *confirmPublic && !*public {
		fmt.Fprintln(stderr, "onedroid audit: --confirm-public goes with --public; without --public the records are private and there is nothing to confirm")
		return 2
	}
	if !auditEffortOK(*effort) {
		fmt.Fprintf(stderr, "onedroid audit: --effort is one of %s, not %q\n", strings.Join(plugins.Efforts, ", "), *effort)
		return 2
	}
	if code := checkMaxUSD(*maxUSD, *printMode, stderr); code != 0 {
		return code
	}
	if len(rest) > auditMaxSources {
		fmt.Fprintf(stderr, "onedroid audit: at most %d sources can be checked in one run, not %d\n", auditMaxSources, len(rest))
		return 2
	}
	var targets []auditTarget
	seen := map[string]bool{}
	for _, arg := range rest {
		t, err := parseAuditTarget(arg)
		if err != nil {
			fmt.Fprintln(stderr, "onedroid audit:", err)
			return 2
		}
		if seen[t.source] {
			fmt.Fprintf(stderr, "onedroid audit: a source is given more than once: %q\n", arg)
			return 2
		}
		seen[t.source] = true
		targets = append(targets, t)
	}
	target := targets[0]
	kinds := make([]string, len(targets))
	domain := fileDomain
	for i, t := range targets {
		kinds[i] = t.kind
		if t.kind == "url" && domain == fileDomain {
			domain = t.domain
		}
	}
	var err error
	pub := *publisher
	if pub == "" {
		pub = target.publisher
	}
	if !validPublisher(pub) {
		fmt.Fprintln(stderr, "onedroid audit: the publisher is 1 to 120 characters, no leading or trailing space, no quote mark, no line break")
		return 2
	}
	id := *runID
	if id == "" {
		id = "a-" + time.Now().UTC().Format("20060102T150405")
	}
	if !reAuditRunID.MatchString(id) {
		fmt.Fprintln(stderr, "onedroid audit: a run id is 1 to 64 letters, digits, '.', '_' or '-', starting with a letter or digit")
		return 2
	}

	var questions []string
	if questionsGiven {
		if questions, err = readAuditQuestions(*questionsFile); err != nil {
			fmt.Fprintln(stderr, "onedroid audit:", err)
			return 2
		}
	}

	claude, code := auditReady(s, *keyLater, stderr)
	if code != 0 {
		return code
	}

	cfg := recorder.LoadConfig(s)
	cost := auditMaxCostOf(s, cfg, *maxClaims, *maxCredits, kinds, len(questions) > 0, len(auditPinnedSpans(questions)))
	confirmedBy, code := auditConsent(s, cfg, *public, *confirmPublic, cost, stdin, stdout, stderr)
	if code != 0 {
		return code
	}
	kind := target.kind
	if slices.Contains(kinds, "file") {
		kind = "file" // an older onedroid reads kind alone: it then applies the file rule to the whole run, never to none of it
	}
	settings := auditSettings{Public: *public, ShareDays: *shareDays, MaxCredits: *maxCredits, Kind: kind, Kinds: kinds,
		Max: *maxClaims, Importance: *importance, Questions: questions, Effort: *effort, MaxUSD: *maxUSD}
	if *public {
		settings.PublicConsent = time.Now().UTC().Format(time.RFC3339)
		settings.PublicConsentBy = confirmedBy
	}

	runs, err := filepath.Abs(auditRunsFolder)
	if err != nil {
		fmt.Fprintln(stderr, "onedroid audit:", err)
		return 1
	}
	sourcesPath := filepath.Join(runs, id+".sources.json")
	settingsPath := filepath.Join(runs, id+".onedroid.json")
	for _, p := range []string{filepath.Join(runs, id), sourcesPath, settingsPath} {
		if _, err := os.Lstat(p); err == nil {
			fmt.Fprintf(stderr, "onedroid audit: %s already exists; pick another --run id\n", p)
			return 2
		}
	}

	pluginDir, err := auditPlugin(s, *effort)
	if err != nil {
		fmt.Fprintln(stderr, "onedroid audit: could not write the plugin:", err)
		return 1
	}
	if err := os.MkdirAll(runs, 0o755); err != nil {
		fmt.Fprintln(stderr, "onedroid audit:", err)
		return 1
	}
	var entries []map[string]string
	for _, t := range targets {
		entries = append(entries, map[string]string{t.kind: t.source})
	}
	sources, _ := json.Marshal(entries)
	settingsJSON, _ := json.MarshalIndent(settings, "", "  ")
	if err := safefile.WriteAtomic(sourcesPath, append(sources, '\n'), 0o644); err != nil {
		fmt.Fprintln(stderr, "onedroid audit:", err)
		return 1
	}
	if err := safefile.WriteAtomic(settingsPath, append(settingsJSON, '\n'), 0o644); err != nil {
		fmt.Fprintln(stderr, "onedroid audit:", err)
		return 1
	}

	clArgs := claudeArgs(pluginDir, runs, id, domain, pub, sourcesPath, *effort, *printMode, *maxUSD)
	what := target.kind
	if len(targets) > 1 {
		what = fmt.Sprintf("%d sources", len(targets))
	}
	fmt.Fprintf(stdout, "onedroid audit: run %s (%s), records %s. Starting Claude Code with the argus-claims plugin.\n",
		id, what, map[bool]string{true: "public", false: "private"}[settings.isPublic()])
	cmd := exec.Command(claude, clArgs...)
	cmd.Env = auditEnv(runs, id, *effort)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = stdin, stdout, stderr
	before := auditReportNow(filepath.Join(runs, id))
	if err := cmd.Run(); err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			return ee.ExitCode()
		}
		fmt.Fprintln(stderr, "onedroid audit: could not start claude:", err)
		return 1
	}
	return auditFinished(filepath.Join(runs, id), id, before, stderr)
}

// auditEndedCauses names every cause a grading unit can end with, in ledgerWhy's words (auditregrade.go, which is the
// toolkit's _ending): the exit-4 message and the --regrade-ended flag's help both list them.
const auditEndedCauses = "VR-04 after the retry, refused twice, a model error on a second attempt, over its turn limit, cut off at max_tokens with one claim, or " + auditOldClaudeCode

// auditOldClaudeCode is the cause a unit ends with when its grading session ran on a Claude Code below the toolkit's floor,
// or one whose version it could not read (CLAUDE_CODE_TOO_OLD, session.py decide). The floor is session.py's
// CLAUDE_CODE_MIN; TestAuditOldClaudeCodeCauseNamesTheToolkitsFloor keeps the two equal.
const auditOldClaudeCode = "a Claude Code older than 2.1.271 or of unknown version"

// auditUpdateClaudeCode is what to do about such a unit: grading it again on the same Claude Code ends it the same way.
const auditUpdateClaudeCode = "A unit that ended with " + auditOldClaudeCode + " ends the same way if graded again on it: update Claude Code first (claude update)."

// auditRegradeFlagHelp is the --regrade-ended flag's help.
const auditRegradeFlagHelp = "grade again, once, the grading units that ended (" + auditEndedCauses + ")"

// auditExitIncomplete is the exit code of `onedroid audit` and `audit resume` when Claude Code ended normally (0) but this
// session wrote no audit-report.md: the run stopped before its report (#39), and a script can tell it from a finished one.
const auditExitIncomplete = 4

// reportStamp is what RUN/audit-report.md is at one moment: whether it is a regular file, its time and size.
type reportStamp struct {
	ok   bool
	mod  time.Time
	size int64
}

func auditReportNow(runDir string) reportStamp {
	fi, err := os.Lstat(filepath.Join(runDir, "audit-report.md"))
	if err != nil || !fi.Mode().IsRegular() {
		return reportStamp{}
	}
	return reportStamp{ok: true, mod: fi.ModTime(), size: fi.Size()}
}

// auditFinished is the exit code once Claude Code has ended with 0: 0 when this session wrote the run's report (it is there
// and was not, or it changed), auditExitIncomplete otherwise, saying so and how to go on. A report an earlier session left
// does not count. Claude Code exits 0 when its session ends normally, whatever state the run is in.
func auditFinished(runDir, id string, before reportStamp, stderr io.Writer) int {
	now := auditReportNow(runDir)
	if now.ok && now.size > 0 && (!before.ok || !now.mod.Equal(before.mod) || now.size != before.size) {
		return 0
	}
	fmt.Fprintf(stderr, "onedroid audit: run %s stopped before its report: this session wrote no audit-report.md (exit %d).\n", id, auditExitIncomplete)
	fmt.Fprintf(stderr, "onedroid audit: onedroid audit resume %s starts it again from the step its status names. A grading unit that ended (%s) is not graded again by a resume. To grade the ended units again, once, run: onedroid audit resume %s --regrade-ended. %s\n", id, auditEndedCauses, id, auditUpdateClaudeCode)
	return auditExitIncomplete
}

// auditResume is `onedroid audit resume RUN-ID [--print [--max-usd X]] [--effort LEVEL] [--regrade-ended] [--key-later]`: it starts Claude Code again on a run that stopped (its leases
// ran out, a permission was missing, the session ended), from the step the run's own status names. It needs the run's
// folder and settings under ./argus-claims-runs, and the consent given when the run was started; it asks nothing new.
// --max-usd is the budget of this session only: what is left of the run's budget is the caller's to work out.
func auditResume(s recorder.Store, args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("audit resume", flag.ContinueOnError)
	fs.SetOutput(stderr)
	printMode := fs.Bool("print", false, "run Claude Code headless (claude -p)")
	maxUSD := fs.String("max-usd", "", "with --print: the most Claude Code may spend in this session, in US dollars (claude --max-budget-usd); not a hard limit")
	regrade := fs.Bool("regrade-ended", false, auditRegradeFlagHelp)
	keyLater := fs.Bool("key-later", false, auditKeyLaterHelp)
	effortFlag := fs.String("effort", "", "the Claude Code effort of the session and its agents (default: the effort the run was started with, else "+auditDefaultEffort+")")
	var rest []string
	for len(args) > 0 {
		if err := fs.Parse(args); err != nil {
			return 2
		}
		args = fs.Args()
		if len(args) > 0 {
			rest = append(rest, args[0])
			args = args[1:]
		}
	}
	if len(rest) != 1 || !reAuditRunID.MatchString(rest[0]) {
		fmt.Fprintln(stderr, "usage: onedroid audit resume RUN-ID [--print [--max-usd X]] [--effort LEVEL] [--regrade-ended] [--key-later]")
		return 2
	}
	if code := checkMaxUSD(*maxUSD, *printMode, stderr); code != 0 {
		return code
	}
	id := rest[0]
	runs, err := filepath.Abs(auditRunsFolder)
	if err != nil {
		fmt.Fprintln(stderr, "onedroid audit resume:", err)
		return 1
	}
	for _, p := range []string{filepath.Join(runs, id, "run.json"), filepath.Join(runs, id+".onedroid.json")} {
		if fi, err := os.Lstat(p); err != nil || !fi.Mode().IsRegular() {
			fmt.Fprintf(stderr, "onedroid audit resume: %s is missing: run it from the folder the check was started in\n", p)
			return 2
		}
	}
	if strings.TrimSpace(recorder.LoadConfig(s).AuditConsent) == "" {
		fmt.Fprintln(stderr, "onedroid audit resume: no consent is on record, so nothing was started. Give it with onedroid audit <url|file> in a terminal.")
		return 2
	}
	// the effort the run was started with, unless --effort says otherwise, so a run is not graded at two efforts by accident
	effort := *effortFlag
	if effort == "" {
		if set, err := loadAuditSettings(filepath.Join(runs, id)); err == nil {
			effort = set.Effort
		}
	}
	if effort == "" {
		effort = auditDefaultEffort
	}
	if !auditEffortOK(effort) {
		fmt.Fprintf(stderr, "onedroid audit resume: --effort is one of %s, not %q\n", strings.Join(plugins.Efforts, ", "), effort)
		return 2
	}
	claude, code := auditReady(s, *keyLater, stderr)
	if code != 0 {
		return code
	}
	pluginDir, err := auditPlugin(s, effort)
	if err != nil {
		fmt.Fprintln(stderr, "onedroid audit resume: could not write the plugin:", err)
		return 1
	}
	settingsPath := filepath.Join(runs, id+".onedroid.json")
	// A token a crash left in the settings is never a flag: only this command's own flag mints one, for this resume.
	if _, err := auditSetRegradeToken(settingsPath, ""); err != nil {
		fmt.Fprintln(stderr, "onedroid audit resume:", err)
		return 1
	}
	if *regrade {
		ended := auditEndedUnits(filepath.Join(runs, id))
		if len(ended) == 0 {
			fmt.Fprintf(stderr, "onedroid audit resume: no grading unit of run %s has ended, so there is nothing to grade again with --regrade-ended; nothing was sent\n", id)
			return 2
		}
		if code := auditRegradeAsk(ended, stdin, stdout, stderr); code != 0 {
			return code
		}
		token, err := newRegradeToken()
		if err == nil {
			_, err = auditSetRegradeToken(settingsPath, token)
		}
		if err != nil {
			fmt.Fprintln(stderr, "onedroid audit resume:", err)
			return 1
		}
		defer auditSetRegradeToken(settingsPath, "") // the token is for this resume only
	}
	prompt := strings.Join([]string{"/argus-claims:run", "resume", id, "none"}, " ")
	fmt.Fprintf(stdout, "onedroid audit: resuming run %s. Starting Claude Code with the argus-claims plugin.\n", id)
	cmd := exec.Command(claude, claudeCommand(pluginDir, runs, id, prompt, effort, *printMode, *maxUSD)...)
	cmd.Env = auditEnv(runs, id, effort)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = stdin, stdout, stderr
	before := auditReportNow(filepath.Join(runs, id))
	if err := cmd.Run(); err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			return ee.ExitCode()
		}
		fmt.Fprintln(stderr, "onedroid audit resume: could not start claude:", err)
		return 1
	}
	return auditFinished(filepath.Join(runs, id), id, before, stderr)
}

// claudeArgs is Claude Code's command line for a new run.
func claudeArgs(pluginDir, runs, id, domain, publisher, sources, effort string, print bool, maxUSD string) []string {
	if strings.ContainsAny(publisher, " ") {
		publisher = `"` + publisher + `"`
	}
	prompt := strings.Join([]string{"/argus-claims:run", "new", id, domain, publisher, sources, "none", "none", "none"}, " ")
	return claudeCommand(pluginDir, runs, id, prompt, effort, print, maxUSD)
}

// auditEnv is the environment of the claude process: the machine's own, plus the two variables the toolkit reads to stay
// inside this run (plugins/argus-claims/toolkit/containment.py). The Bash tool inherits it, and the toolkit the allow-listed
// launcher rule starts runs there. Any value the machine already had for them is replaced.
//   - ARGUS_CLAIMS_RUNS_ROOT: the runs folder; the toolkit takes only its direct children as run folders.
//   - ARGUS_CLAIMS_SOURCES: the sources file written above; a file source is read only if that file lists it.
//
// It also sets CLAUDE_CODE_EFFORT_LEVEL to the run's effort. Claude Code ranks that variable above both --effort and an
// agent's own effort line, so a value the machine exported (say high) would otherwise run the session and every agent at
// it while the run records another.
func auditEnv(runs, id, effort string) []string {
	var env []string
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(kv, "ARGUS_CLAIMS_RUNS_ROOT=") && !strings.HasPrefix(kv, "ARGUS_CLAIMS_SOURCES=") &&
			!strings.HasPrefix(kv, "CLAUDE_CODE_EFFORT_LEVEL=") {
			env = append(env, kv)
		}
	}
	return append(env, "ARGUS_CLAIMS_RUNS_ROOT="+runs, "ARGUS_CLAIMS_SOURCES="+filepath.Join(runs, id+".sources.json"),
		"CLAUDE_CODE_EFFORT_LEVEL="+effort)
}

// claudeCommand is Claude Code's command line for one prompt to the run skill. The tools come one to an argument and the
// prompt after "--": the option takes a list, and the prompt would be read as one more tool without it. maxUSD (checked
// by checkMaxUSD, print mode only) becomes --max-budget-usd; empty, no budget is passed.
func claudeCommand(pluginDir, runs, id, prompt, effort string, print bool, maxUSD string) []string {
	tools := []string{
		// The run skill launches its agents (lister, prover, ...) with the Agent tool. Under dontAsk a tool the list
		// does not name is refused, so it is named.
		"Agent",
		"mcp__plugin_argus-claims_tools__*",
		"Bash(python3 -I " + filepath.Join(pluginDir, "toolkit", "plugin_launch.py") + " *)",
		"Bash(onedroid audit witness *)",
		"Bash(onedroid audit report *)",
		// Claude Code matches every file write against Edit rules (a Write rule is never matched, it warns so), and an
		// absolute path in a rule starts with "//" ("/path" is relative to the settings' folder). Found by the first real
		// run on 29 Nov 2026: with Write(...) the session could not write the lister's answer and stopped at step 4.
		// Only this run's own folder: the runs folder also holds the Go-written <id>.sources.json and <id>.onedroid.json
		// beside it, which the session must not edit.
		"Edit(/" + filepath.ToSlash(filepath.Join(runs, id)) + "/**)",
	}
	// The audit session runs with none of the machine owner's own Claude Code set-up, and may use only the tools above:
	//   - --setting-sources "": no user, project or local settings, so none of their hooks, plugins or permission
	//     defaults. Found by the real run of 2 Dec 2026 (a-20261202T130738): the owner's PreToolUse hook refused the
	//     skill's agent launches, and because their settings default to bypassPermissions, the session edited that
	//     hook (~/.claude/...) to let itself through. Its allow-list never named that file; nothing enforced it.
	//   - --permission-mode dontAsk: a tool or path the list does not allow is refused, never asked and never let
	//     through by a default, so the session writes only under the runs folder whatever the machine is set to.
	//   - --effort: the session's effort; its agents get the same from their own files in the run's copy of the plugin
	//     (auditPlugin). Before --allowedTools, whose list takes every argument after it.
	args := []string{"--plugin-dir", pluginDir, "--setting-sources", "", "--permission-mode", "dontAsk", "--effort", effort, "--allowedTools"}
	args = append(args, tools...)
	if print {
		args = append(args, "-p")
		if maxUSD != "" {
			args = append(args, "--max-budget-usd", maxUSD)
		}
	}
	return append(args, "--", prompt)
}

// auditTTY says whether the input is a terminal; a test replaces it.
var auditTTY = isTerminal

// auditTools checks python3 (3.12 or newer) and claude, and gives claude's path. A missing one is one line and exit 2.
func auditTools(stderr io.Writer) (claude string, code int) {
	python, err := exec.LookPath("python3")
	if err != nil {
		fmt.Fprintln(stderr, "onedroid audit: python3 (3.12 or newer) is needed and is not on PATH")
		return "", 2
	}
	out, err := exec.Command(python, "-c", "import sys; print(sys.version_info[0], sys.version_info[1])").Output()
	m := reAuditPythonOK.FindStringSubmatch(strings.TrimSpace(string(out)))
	if err != nil || m == nil {
		fmt.Fprintln(stderr, "onedroid audit: python3 (3.12 or newer) is needed and its version could not be read")
		return "", 2
	}
	major, _ := strconv.Atoi(m[1])
	minor, _ := strconv.Atoi(m[2])
	if major < 3 || (major == 3 && minor < 12) {
		fmt.Fprintf(stderr, "onedroid audit: python3 3.12 or newer is needed; python3 here is %d.%d\n", major, minor)
		return "", 2
	}
	claude, err = exec.LookPath("claude")
	if err != nil {
		fmt.Fprintln(stderr, "onedroid audit: claude (Claude Code) is needed and is not on PATH")
		return "", 2
	}
	return claude, 0
}

// auditConsent asks, on a terminal, for what is not agreed yet, and records the first agreement in the config. Nothing is
// assumed: with no terminal and no consent on record, it refuses. --public asks again every time, with the witness's
// sentence, and is never recorded in the config: it is for this run. --confirm-public (confirmByFlag) is that run's
// confirmation given on the command line: the sentence is printed and nothing is asked. It gives only the public
// confirmation, never the first consent. It returns how --public was confirmed ("terminal" or "flag", "" for a private
// run) and the exit code, 0 to go on.
func auditConsent(s recorder.Store, cfg recorder.Config, public, confirmByFlag bool, cost auditCost, stdin io.Reader, stdout, stderr io.Writer) (string, int) {
	var in *bufio.Reader
	ask := func(question string) bool {
		if in == nil {
			in = bufio.NewReader(stdin)
		}
		fmt.Fprint(stdout, question)
		ans, _ := in.ReadString('\n')
		a := strings.ToLower(strings.TrimSpace(ans))
		return a == "y" || a == "yes"
	}
	if strings.TrimSpace(cfg.AuditConsent) == "" {
		fmt.Fprint(stdout, auditConsentText(remoteURL(cfg)))
		fmt.Fprint(stdout, cost.text)
		if !auditTTY(stdin) {
			fmt.Fprintln(stderr, "onedroid audit: no consent is on record and this is not a terminal, so nothing was sent. Run it in a terminal and answer the question.")
			return "", 2
		}
		if !ask(fmt.Sprintf("Go ahead? This check costs at least %d credits. [y/N] ", cost.total)) {
			fmt.Fprintln(stderr, "onedroid audit: not agreed; nothing was sent")
			return "", 2
		}
		cfg.AuditConsent = time.Now().UTC().Format(time.RFC3339)
		if err := recorder.SaveConfigIf(s, cfg, stillAt(remoteURL(cfg))); err != nil {
			fmt.Fprintln(stderr, "onedroid audit:", err)
			return "", 1
		}
	} else {
		// consent is on record, so no question: the person still sees what the run can cost before anything is paid for
		fmt.Fprint(stdout, cost.text)
	}
	if !public {
		return "", 0
	}
	if !confirmByFlag && !auditTTY(stdin) {
		fmt.Fprintln(stderr, "onedroid audit: --public needs you to confirm in a terminal, and this is not one, so nothing was sent. To confirm it on the command line instead, add --confirm-public.")
		return "", 2
	}
	fmt.Fprintln(stdout, "With --public each record is public: anyone with its link can read the claim, its evidence and the witness's answer.")
	fmt.Fprintln(stdout, "The claim witness's text for a public record:")
	if confirmByFlag {
		fmt.Fprintln(stdout, auditPublicConfirm)
		fmt.Fprintln(stdout, "Confirmed by --confirm-public on the command line; the run records that the flag confirmed it.")
		return "flag", 0
	}
	if !ask(auditPublicConfirm + " [y/N] ") {
		fmt.Fprintln(stderr, "onedroid audit: not confirmed; nothing was sent")
		return "", 2
	}
	return "terminal", 0
}
