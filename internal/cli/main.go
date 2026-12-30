// Package cli is the onedroid command line (OneDroid Indie): what each ticket cost in AI tokens, the
// black box for Claude Code, the basic pack, and `onedroid connect`. cmd/onedroid and cmd/valor run it.
//
// The cost lines: init, the hooks, status, report and post.
package cli

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"runtime/debug"
	"sort"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/OneDro1d/onedroid-indie/internal/account"
	"github.com/OneDro1d/onedroid-indie/internal/attrib"
	"github.com/OneDro1d/onedroid-indie/internal/claims"
	"github.com/OneDro1d/onedroid-indie/internal/egress"
	"github.com/OneDro1d/onedroid-indie/internal/gitx"
	"github.com/OneDro1d/onedroid-indie/internal/hook"
	"github.com/OneDro1d/onedroid-indie/internal/install"
	"github.com/OneDro1d/onedroid-indie/internal/mark"
	"github.com/OneDro1d/onedroid-indie/internal/post"
	"github.com/OneDro1d/onedroid-indie/internal/prices"
	"github.com/OneDro1d/onedroid-indie/internal/recorder"
	"github.com/OneDro1d/onedroid-indie/internal/report"
	"github.com/OneDro1d/onedroid-indie/internal/ticket"
	"github.com/OneDro1d/onedroid-indie/internal/transcript"
)

// Set at build time: -ldflags "-X main.version=... -X main.commit=... -X main.date=...".
var (
	version = "0.1.0-dev"
	commit  = "unknown"
	date    = "unknown"
)

const usage = `onedroid: OneDroid Indie, a Claude Code session recorder, AI token cost per ticket and proof of work
(valor is the old name, an alias for one release)

Usage:
  onedroid init [--opt-in] [--uninstall]      install the hooks in this clone and set the mark
  onedroid init --global [--uninstall]        core.hooksPath for every repository, chaining their own hooks
  onedroid init --backfill [--days 30]        count past spend for this checkout: local-only estimates
  onedroid status [--json] [--budget 10s]     spend not in a commit yet, lost lines, whether onedroid is behind
  onedroid report [--json | --csv FILE] [--pr N] [-- git log arguments, e.g. -- --all]
                                           per ticket and per model, at list price, from commits' 'Valor:' lines
  onedroid report --by commit|repo|day|session [--repo PATH]... [--json | --csv FILE]
                                           the same cost grouped: commit and repo from 'Valor:' lines (--repo
                                           PATH, repeatable, reads several repositories); day (UTC) and session
                                           from the recorded sessions' transcripts: list-price ESTIMATES
  onedroid post [--pr N] [--dry-run] [--csv FILE]
                                           write or update this branch's PR comment (gh, or $GH_TOKEN)
  onedroid egress [--json]                    every connection the kit itself opened (GitHub, for post and
                                           report --pr; the connected plane, if any), and the hosts the
                                           agent's tool calls named, apart
  onedroid demo                               see it work: three replayed scenarios in a new folder of their own; no
                                           Claude login, no tokens, nothing of yours is changed (needs sh and git)
  onedroid version
  onedroid hook <name> [args]                 called by git; always exits 0

The black box for Claude Code (records every session on this machine; nothing leaves it):
  onedroid init --claude [--details]          add the recording hooks to Claude Code's settings (--details: say all about it)
  onedroid uninstall --claude [--purge]       remove exactly those hooks again; --purge also deletes the record
                                           (it asks; --yes in a script; git hooks stay)
  onedroid uninstall [--purge]                remove everything onedroid installed (recording hooks, global and
                                           this clone's git hooks) and print each; --purge deletes the record (asks)
  onedroid sessions                           the recorded sessions
  onedroid sessions verify <session> [--key "ssh-ed25519 …"] [--json]
                                           check the session's signature lines: every byte of its record signed,
                                           in one chain, by this home's key (or --key); integrity only
  onedroid sessions accept-loss <session>     doctor names a session's lost entries in a note, not a problem
                                           (until more are lost); the record is not changed
  onedroid text [short|full|hash]             how much text the record keeps of prompts, messages, tool inputs,
                                           errors and denial reasons (secrets always redacted): short, the first
                                           200 characters (the default); full, all of it, so whole prompts sit on
                                           disk; hash, only their sha256. No argument: the current mode
  onedroid hash-text [on|off]                 the older form: on is "text hash", off is "text short"
  onedroid show <session id or its start>     one session's timeline
  onedroid scope check --scope <file> --session <id> [--key "ssh-ed25519 …"] [--json]
                                           every host and MCP tool the session's calls named, against an approved
                                           scope (RFC 8785 JSON, integers only, with its sha256 digest): exit 1 lists
                                           each one outside it, and any damage to the record (a gap, a missing entry,
                                           bad signatures), by sequence; 2: unreadable scope. Hosts named, not reached
  onedroid verdict [session] [--seq N] [--json] what the agent did against what it said (newest session, last reply by default; --seq: the reply that ended turn N)
  onedroid claims [session] [--json]          the claims blocks the agent wrote at its turn ends, kept as written
                                           with their sha256 (a block changed since is shown as changed)
  onedroid claims ask [on|off] [--session]    send a turn that changed something back once when it ended
                                           without claims (init --claude turns it on; --no-claims-ask leaves it off);
                                           --session: this session's own choice wins; off: only a turn the claim witness
                                           will check is still asked
  onedroid claims submit onedroid-claims.jsonl
                                           the agent hands over the claims it Wrote to that file (its reply stays
                                           prose); the rows may also come in a heredoc: <<'EOF' … EOF
  onedroid claims hash '<command>'            the sha256 of what that command printed in this session, from the
                                           record: the hash a command claim cites (one the shell printed is not
                                           taken); a command with a ' in it on standard input, <<'EOF' … EOF
  onedroid claims fix [on|off]               every turn's claims are checked at its end (🟢 proven, 🔴 disproven,
                                           🟠 unproven, ⚪ not checkable); on (default): a 🔴 or 🟠 turn goes back
                                           to the agent to fix, at most twice per prompt (a 🟠 sentence beside proven claims is only shown); off: only shown
  onedroid claims remote [status]             the remote claims check (experimental, off by default): at a turn end each
                                           claim of the block, with the files and outputs it cites, goes to the
                                           OneDroid claim witness, which answers SUPPORTED, NOT_SUPPORTED or
                                           CANNOT_WITNESS for it
  onedroid claims remote key [--remove]       store your claim witness key (odk_..., one line on standard input; never
                                           printed); ONEDROID_WITNESS_KEY in the environment wins over the file
  onedroid claims remote agent-key [init [--force]]
                                           the agent's own Ed25519 key (optional): init makes it, mode 0600, and
                                           prints the public line to add on the witness's Agent keys page; then
                                           each claim sent is signed with it. No argument: the public line, and
                                           while the check is on, whether the account has it
  onedroid claims remote show|fix [--url URL] [--rounds N] [--yes]
                                           show: print the witness's answer per claim and where it differs from the
                                           audit's marks; fix: also send a claim it does not support back to the agent
                                           (at most N times per prompt, default 3). Needs your consent (--yes)
  onedroid claims remote releases [--only release,pull-request,deploy,document] [--yes]
                                           only the turns that made those kinds of output (all four by default)
  onedroid claims remote show|fix|releases … --session [ID]
                                           the same for one session only (the id from $CLAUDE_CODE_SESSION_ID), with
                                           its own consent; other sessions of this home are not sent
  onedroid claims remote url ADDRESS [--keys FILE-OR-ADDRESS] [--yes]  save the claim witness's address, change nothing else (asks while the check is on, and for a witness whose key is new here)
  onedroid claims remote off [--session [ID]]  send nothing again (from that session only, with --session)
  onedroid claims remote default --session [ID]  drop the session's own setting: the home's applies again
                                           (every turn end whose claims the witness did not check says
                                           "claims not checked by witness (<why>)", and onedroid show keeps it)
  onedroid claims bundle [session] [--seq N] [--out DIR] [--output FILE]... [--with-record]
                                           one turn end's block, its witness files and the files its evidence
                                           points to, as one folder in the OneDroid Evidence format (check.py reads it)
  onedroid claims snapshot [session] [--seq N] [--out DIR] [--with-record] [--check-py FILE | --skip-check]
                                           the agent's part alone, no witness yet (claims-snapshot 0.6): the folder
                                           a witness or the witness service adds to; checked by the pinned check.py
  onedroid witness [session] [--seq N]        each claim of a block with what its evidence pointers lead to
  onedroid witness … --name NAME [--decisions FILE] [--key ~/.ssh/id_ed25519 --identity you@example.com]
                                           decide claim by claim; signed with --key (never this machine's
                                           pass-list key); unsigned, the file is a claim, not a decision
  onedroid audit <url|file> [--publisher P] [--run ID] [--max N] [--importance high|medium|low] [--public] [--share-days N] [--max-credits N] [--print [--max-usd X]] [--questions FILE] [--key-later]
                                           check the claims a page or a file makes: Claude Code runs the bundled
                                           argus-claims plugin (needs python3 3.12 or newer, claude and a witness key), which lists
                                           the claims and ranks them by importance; only the top ones are checked
                                           (default: high importance, at most 25; --max and --importance change it).
                                           The OneDroid claim witness then checks each of those claims and keeps a
                                           record of it, and audit-report.md and audit-report.html list them with their rank,
                                           statement and link. It prints the least the run costs before it starts.
                                           Private records unless --public (it asks you to confirm); the first run
                                           asks for your consent; nothing is sent over --max-credits (default 330).
                                           Exit 4 when Claude Code ends but the run stopped before its report
                                           (onedroid audit resume RUN goes on from where it stopped; add --regrade-ended
                                           to grade, once, the units that ended)
                                           Give 1 to 10 sources, each an https address or a file, none twice
                                           (onedroid audit <url|file> <url|file> ...): one run checks them all
  onedroid audit witness RUN | report RUN     the two last steps of a run, by hand (the run skill calls them)
  onedroid doctor [session] [--json]          is it recording? hooks removed or broken, tool calls the hooks missed,
                                           transcripts changed since; exit 1 when something is wrong
  onedroid ui [--port N] [--repo PATH]... [--foreground] | onedroid ui stop
                                           one link: the dashboard runs in the background (again: the same link)
                                           and refreshes itself; each turn's claim marks per session,
                                           the Costs and Tests pages (cost per day, session, repo and commit;
                                           your pass lists and run records); read-only, loopback only
                                           (loopback only; read-only on the record but for the pause)
  onedroid hook claude <event>                called by Claude Code; always exits 0, prints only a refusal

A OneDroid Enterprise plane (off unless connected; then the record is also sent to that plane, and only there):
  onedroid connect [--history] <url> <code>   enrol this machine with a one-time code from the plane's operator
  onedroid connect [--json]                   the connection: ids, last delivery, what is not delivered yet
  onedroid sync                               deliver now (also runs by itself after each Claude Code turn)
  onedroid disconnect                         forget the plane on this machine (the plane revokes the credential)
  onedroid evidence push <folder>             send a claims folder (claims snapshot | bundle) to the plane's evidence
                                           store; the receipt is checked here (its signature, this folder's manifest)
  onedroid runner [--once] [--every 1m] [--model M]
                                           run the scenario sets the plane asks this machine to run (signed by
                                           the plane's pinned centre key, addressed to this machine) and return
                                           each signed pass list; anything else is refused and logged

A test run as a claim record (the test-run profile; offline):
  onedroid record run --scenario FILE --sut-repo R --commit C --env FILE --env-name NAME --result FILE
                     [--log FILE]... --scope TEXT --started T --finished T (--identity ID [--key PATH] | --allow-unsigned) --out PART
                                           the runner's three claims (inputs, outputs, what the run tells you, naming
                                           the commit) with every artefact by hash, signed (never by the witness's key)
  onedroid record witness --part PART --method read|re-run [--fetched DIR] [--rerun-result FILE]
                     [--name NAME --decisions FILE [--key PATH --identity ID]]
                                           each claim with its artefacts' hashes checked; a re-run compares named
                                           checks and verdicts, never bytes; with --name, the witness file
  onedroid record bundle --part PART [--out DIR]
                                           the published folder in the OneDroid Evidence format (check.py reads it)

The worktree checkpoint (taken when a session starts in a git worktree; VALOR_CHECKPOINT=off turns it off):
  onedroid checkpoints [session]              the checkpoints, what each cost, and what they could not capture
  onedroid checkpoints prune --older 30d      delete those of sessions last started longer ago (--dry-run only says which)
  onedroid restore <session> <path> [--at N]  bring a file or folder back to how it was when the session started
                                           (a file that is there and differs is kept as <name>.valor-bak-<time>)

The open basic pack and the signed pass list (offline; no account):
  onedroid test [--runs 3] [--model M] [--only B1,B7] [--out passlist.json] [--keep]
                                           run the ten scenarios (B1 … B10) against Claude Code in throwaway
                                           repositories, k of N per scenario, and sign the pass list
  onedroid key                               this machine's public signing key and machine id (made once)
  onedroid key rotate [--yes]                replace the signing key (asks): what the earlier one signed still verifies here
  onedroid verify <passlist.json> [--pubkey <hex>]
                                           check a pass list was not changed after signing; it does not
                                           prove the checks ran as written (smoke test, not a certificate)

Credentials and the pause:
  onedroid keys add <label>                   register one of your own keys (read from stdin; only salted hashes are kept)
  onedroid keys list | remove <label>         the registered labels, never the values
  onedroid alerts [--open]                    credentials seen in prompts, tool inputs and results, one line each
                                           (the same text seen again in a session is counted, not repeated)
  onedroid alerts ack|fp|reopen <id>...       acknowledge, mark a false positive (fp), or reopen one or more
  onedroid block --all on|off                 refuse every credential pattern, not only your own keys
  onedroid changes [--all] [--json]           what was changed in the guard, from a signed log: settings, own keys, alerts
  onedroid pause <session> [--reason TEXT]    refuse every tool call of that session until a person resumes it
  onedroid resume <session>
`

// Main runs the command line and answers the exit code. cmd/onedroid calls it, and so does
// cmd/valor, the old name kept as an alias for one release, which says so first.
func Main(args []string) int {
	started = time.Now()
	return runAtTerminal(args)
}

// AliasNote is what `valor` prints on stderr before it runs, except where a hook or the background
// sync calls it (git and Claude Code hooks must stay silent, and installed hooks name `valor`).
const AliasNote = "valor: this command is now `onedroid` (OneDroid Indie); `valor` stays as an alias for one release. `onedroid init --claude` and `onedroid init` move the installed hooks to it.\n"

// AliasQuiet reports whether an alias call must not print the note.
func AliasQuiet(args []string) bool {
	return len(args) == 0 || args[0] == "hook" || (args[0] == "sync" && len(args) > 1 && args[1] == "--auto")
}

func run(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprint(stderr, usage)
		return 2
	}
	recorder.SayTo(stderr)
	switch args[0] {
	case "hook":
		return hookCmd(args[1:], stdin, stdout, stderr)
	case "init":
		return initCmd(args[1:], stdout, stderr)
	case "status":
		return status(args[1:], stdout, stderr)
	case "report":
		return reportCmd(args[1:], stdout, stderr)
	case "post":
		return postCmd(args[1:], stdout, stderr)
	case "connect":
		return connectCmd(args[1:], stdin, stdout, stderr)
	case "disconnect":
		return disconnectCmd(args[1:], stdout, stderr)
	case "sync":
		return syncCmd(args[1:], stdout, stderr)
	case "evidence":
		return evidenceCmd(args[1:], stdout, stderr)
	case "runner":
		return runnerCmd(args[1:], stdout, stderr)
	case "claims":
		return claimsCmd(args[1:], stdin, stdout, stderr)
	case "witness":
		return witnessCmd(args[1:], stdout, stderr)
	case "audit":
		return auditCmd(args[1:], stdin, stdout, stderr)
	case "record":
		return recordCmd(args[1:], stdout, stderr)
	case "egress":
		return egressCmd(args[1:], stdout, stderr)
	case "scope":
		return scopeCmd(args[1:], stdout, stderr)
	case "uninstall":
		return uninstallCmd(args[1:], stdin, stdout, stderr)
	case "sessions":
		if len(args) > 1 && args[1] == "verify" {
			return sessionsVerifyCmd(args[2:], stdout, stderr)
		}
		if len(args) > 1 && args[1] == "accept-loss" {
			return sessionsAcceptLossCmd(args[2:], stdout, stderr)
		}
		return sessionsCmd(args[1:], stdout, stderr)
	case "text":
		return textCmd(args[1:], stdout, stderr)
	case "hash-text":
		return hashTextCmd(args[1:], stdout, stderr)
	case "show":
		return showCmd(args[1:], stdout, stderr)
	case "keys":
		return keysCmd(args[1:], stdin, stdout, stderr)
	case "changes":
		return changesCmd(args[1:], stdout, stderr)
	case "block":
		return blockCmd(args[1:], stdout, stderr)
	case "pause":
		return pauseCmd(args[1:], stdout, stderr)
	case "resume":
		return resumeCmd(args[1:], stdout, stderr)
	case "alerts":
		return alertsCmd(args[1:], stdout, stderr)
	case "verdict":
		return verdictCmd(args[1:], stdout, stderr)
	case "checkpoints":
		return checkpointsCmd(args[1:], stdout, stderr)
	case "demo":
		return demoCmd(args[1:], stdout, stderr)
	case "doctor":
		return doctorCmd(args[1:], stdout, stderr)
	case "restore":
		return restoreCmd(args[1:], stdout, stderr)
	case "ui":
		return uiCmd(args[1:], stdout, stderr)
	case "verify":
		return verifyCmd(args[1:], stdout, stderr)
	case "test":
		return testCmd(args[1:], stdout, stderr)
	case "key":
		return keyCmd(args[1:], stdin, stdout, stderr)
	case "version", "--version", "-v":
		fmt.Fprintln(stdout, versionLine())
		return 0
	case "help", "--help", "-h":
		fmt.Fprint(stdout, usage)
		return 0
	}
	fmt.Fprintf(stderr, "onedroid: unknown command %q\n\n%s", args[0], usage)
	return 2
}

func versionLine() string {
	v, c, d := buildInfo(version, commit, date, debug.ReadBuildInfo)
	return fmt.Sprintf("onedroid %s (commit %s, built %s, %s %s/%s), prices of %s",
		v, c, d, runtime.Version(), runtime.GOOS, runtime.GOARCH, prices.Default().Latest())
}

// pseudoVersion matches the tail of a Go pseudo-version: the commit time (UTC, 14 digits) and
// the 12-character commit prefix, in each of the three forms (vX.0.0-T-H, vX.Y.Z-pre.0.T-H, vX.Y.Z-0.T-H).
var pseudoVersion = regexp.MustCompile(`[.-](\d{14})-([0-9a-f]{12})(?:\+incompatible)?$`)

// buildInfo fills what the ldflags left unset (a "go install …@vX" build, which GoReleaser did
// not make) from the module and VCS data Go embeds: the module version, then vcs.revision and
// vcs.time when the build had them (a checkout build; a module-proxy build has none).
func buildInfo(v, c, d string, read func() (*debug.BuildInfo, bool)) (string, string, string) {
	if c != "unknown" {
		return v, c, d
	}
	bi, ok := read()
	if !ok || bi == nil {
		return v, c, d
	}
	if mv := bi.Main.Version; mv != "" && mv != "(devel)" {
		v = strings.TrimPrefix(mv, "v")
		// `go install …@<commit>` builds from the module proxy carry no vcs.* settings; the
		// pseudo-version (v0.1.0-dev.2.0.20261115141809-737809d73593) names the commit and its time.
		if m := pseudoVersion.FindStringSubmatch(mv); m != nil {
			c = m[2][:7]
			if t, err := time.Parse("20060102150405", m[1]); err == nil {
				d = t.UTC().Format(time.RFC3339)
			}
		}
	}
	for _, s := range bi.Settings {
		switch s.Key {
		case "vcs.revision":
			if len(s.Value) > 7 {
				c = s.Value[:7]
			} else {
				c = s.Value
			}
		case "vcs.time":
			d = s.Value
		}
	}
	return v, c, d
}

// started is when this process began (set first thing in main; zero in tests that call run,
// which then count from the hook's own start): a commit's time budget counts from it.
var started time.Time

// hookCmd is what git calls. Whatever happens, it answers 0: Valor never blocks a commit.
func hookCmd(args []string, stdin io.Reader, stdout, stderr io.Writer) (code int) {
	answered := false
	defer func() {
		if r := recover(); r != nil {
			if os.Getenv("VALOR_DEBUG") != "" {
				fmt.Fprintf(stderr, "onedroid hook: %v\n", r)
			}
			code = 0
			if len(args) > 1 && args[0] == "claude" && !answered { // nothing printed would allow the call
				stdout.Write(recorder.CannotCheck(args[1], "the hook crashed. Run `onedroid doctor` in a terminal, and please report it."))
			}
		}
	}()
	if len(args) == 0 {
		return 0
	}
	if args[0] == "claude" {
		// Called by Claude Code: record the event and answer 0 whatever happens. It prints nothing
		// (a hook's stdout can reach the agent's context) except Claude Code's documented refusal
		// JSON when the prompt or tool call is blocked, and, at Stop with `onedroid claims ask on`,
		// the one ask for a claims block (recorder/claims.go).
		if len(args) > 1 {
			home := ""
			if len(args) > 3 && args[2] == "--home" && filepath.IsAbs(args[3]) {
				home = args[3] // the folder `init --claude` was told, not the one the environment names (recorder/projectenv.go)
			}
			cwd, _ := os.Getwd()
			in, payload := stdin, []byte(nil)
			if stdin != nil {
				// read first: the setup asks which session this is, and the turn audit reads it after the recorder
				// has written the turn end
				payload, in = recorder.ReadPayload(stdin)
			}
			_, why := recorder.HookSetup(home, cwd, args[1], payload)
			if why != "" && (args[1] == "UserPromptSubmit" || args[1] == "PreToolUse") {
				answered = true
				stdout.Write(recorder.CannotCheck(args[1], why))
				return 0
			}
			store := recorder.Store{Dir: recorder.Home()}
			started := time.Now()
			answer, notice, lost := recorder.HookNoticed(store, args[1], in, started)
			if args[1] == "Stop" && lost == nil {
				answer = stopAudit(store, payload, answer, started, time.Now())
			}
			if args[1] == "SessionStart" && len(answer) == 0 && askAtSessionStart(store, payload) {
				// told at each session start (a resume, /clear or compaction is a new context), so it hands over its claims unasked
				answer, _ = json.Marshal(map[string]any{"hookSpecificOutput": map[string]string{
					"hookEventName": "SessionStart", "additionalContext": claims.SessionText}})
			}
			// a notice for the user (keys registered by an older onedroid, searched the bounded way) goes on whatever
			// is printed, as Claude Code's systemMessage: the user sees it, the agent's context does not. It follows the
			// audit's report on a line of its own, never replacing it
			answer = recorder.WithNotice(answer, notice)
			answered = true
			if len(answer) > 0 {
				stdout.Write(answer)
			}
			if lost != nil {
				// Claude Code shows a hook's stderr. Exit 0 all the same: a loss must be seen, never block the session.
				fmt.Fprintf(stderr, "onedroid: the %s event was NOT recorded (%v). Run `onedroid doctor`.\n", args[1], lost)
			}
			// After a turn or a session's end, a connected kit delivers in the background.
			if args[1] == "Stop" || args[1] == "SessionEnd" {
				autoSync(args[1] == "SessionEnd")
			}
		}
		return 0
	}
	env := hook.Env{Start: started}
	if os.Getenv("VALOR_DEBUG") != "" {
		env.Log = stderr
	}
	cwd, _ := os.Getwd()
	arg := func(i int) string {
		if i < len(args) {
			return args[i]
		}
		return ""
	}
	switch args[0] {
	case "prepare-commit-msg":
		hook.PrepareCommitMsg(cwd, arg(1), arg(2), arg(3), env)
	case "commit-msg":
		hook.CommitMsg(cwd, arg(1), env)
	case "post-commit":
		hook.PostCommit(cwd, env)
	case "post-rewrite":
		hook.PostRewrite(cwd, arg(1), stdin, env)
	}
	return 0
}

// ---------- init ----------

func initCmd(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("init", flag.ContinueOnError)
	fs.SetOutput(stderr)
	global := fs.Bool("global", false, "install for every repository (core.hooksPath), chaining their own hooks")
	optIn := fs.Bool("opt-in", false, "also write .github/valor.yml (the repository is opted in once HEAD has it; the commit that adds it carries no lines)")
	uninstall := fs.Bool("uninstall", false, "remove onedroid's hooks and put back what was there")
	binary := fs.String("binary", "", "the binary the hooks call (default: this one)")
	backfill := fs.Bool("backfill", false, "count past spend for this checkout: local-only estimates for onedroid report")
	days := fs.Int("days", 30, "with --backfill: how many days back")
	budget := fs.Duration("budget", 2*time.Minute, "with --backfill: stop reading after this long")
	claude := fs.Bool("claude", false, "add the black box's recording hooks to Claude Code's settings (not the git hooks)")
	noAsk := fs.Bool("no-claims-ask", false, "with --claude: install without asking the agent for a claims block; kept on a later plain init (onedroid claims ask on|off changes it)")
	yesAsk := fs.Bool("claims-ask", false, "with --claude: ask the agent for a claims block in every session (the default, unless you turned it off before: this flag turns it on again); kept on a later plain init")
	details := fs.Bool("details", false, "with --claude: say everything about what is installed, recorded and kept, and print this machine's public key")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if *claude {
		if *uninstall {
			return claudeUninstall(stdout, stderr)
		}
		var ask *bool // nil: no flag, keep the developer's choice (or init's default when there is none)
		switch {
		case *noAsk && *yesAsk:
			fmt.Fprintln(stderr, "onedroid init --claude: --claims-ask and --no-claims-ask: give one")
			return 2
		case *noAsk:
			ask = new(bool)
		case *yesAsk:
			ask = new(bool)
			*ask = true
		}
		return claudeInstall(*binary, ask, *details, stdout, stderr)
	}
	if *details {
		fmt.Fprintln(stderr, "onedroid init: --details belongs to --claude: onedroid init --claude --details")
		return 2
	}
	o := install.Options{Binary: *binary}
	if *global {
		var rep install.Report
		var err error
		if *uninstall {
			rep, err = install.UninstallGlobal(o)
		} else {
			rep, err = install.Global(o)
		}
		if err != nil {
			fmt.Fprintln(stderr, "onedroid init --global:", err)
			return 1
		}
		if *uninstall {
			fmt.Fprintf(stdout, "Removed onedroid's global hooks from %s.\n", rep.HooksDir)
			if rep.Previous != "" {
				fmt.Fprintf(stdout, "core.hooksPath is %s again.\n", rep.Previous)
			} else {
				fmt.Fprintln(stdout, "core.hooksPath is unset again.")
			}
			return 0
		}
		fmt.Fprintf(stdout, "core.hooksPath (global) = %s\n", rep.HooksDir)
		if rep.Previous != "" {
			fmt.Fprintf(stdout, "Chained: the previous global hooks in %s run first, with their own exit status.\n", rep.Previous)
		}
		fmt.Fprintln(stdout, "Each repository's own .git/hooks still run, first, with their own exit status.")
		fmt.Fprintln(stdout, "A repository writes 'Valor:' lines only once it commits .github/valor.yml (`onedroid init --opt-in` there).")
		fmt.Fprintln(stdout, install.AuthorWarning)
		printNotes(stdout, rep.Notes)
		return 0
	}

	cwd, _ := os.Getwd()
	top, err := gitx.Run(cwd, "rev-parse", "--show-toplevel")
	if err != nil {
		fmt.Fprintln(stderr, "onedroid init: not in a git repository")
		return 1
	}
	if *uninstall {
		rep, err := install.UninstallLocal(cwd)
		if err != nil {
			fmt.Fprintln(stderr, "onedroid init --uninstall:", err)
			return 1
		}
		fmt.Fprintf(stdout, "Removed %d onedroid hook(s) from %s; put back %d earlier hook(s).\n", len(rep.Written), rep.HooksDir, len(rep.Chained))
		return 0
	}
	code := 0
	if !*backfill || *optIn {
		rep, err := install.Local(cwd, o)
		// Hooks someone else places (a manager, or a core.hooksPath folder): say what to add,
		// and still set the mark and write the opt-in file, so following the note is enough.
		managed := errors.Is(err, install.ErrManaged) || errors.Is(err, install.ErrOwnHooksPath)
		if managed {
			printNotes(stdout, rep.Notes)
			code = 1
		} else if err != nil {
			fmt.Fprintln(stderr, "onedroid init:", err)
			return 1
		} else {
			for _, w := range rep.Written {
				fmt.Fprintf(stdout, "Installed %s\n", w)
			}
			for _, c := range rep.Chained {
				fmt.Fprintf(stdout, "Kept the earlier hook as %s: it runs first, with its own exit status.\n", c)
			}
			printNotes(stdout, rep.Notes)
		}
	}
	dir, err := mark.Dir(cwd)
	if err != nil {
		fmt.Fprintln(stderr, "onedroid init:", err)
		return 1
	}
	m, set, err := mark.SetIfNone(dir, "init", time.Now(), transcript.Roots())
	if errors.Is(err, mark.ErrUnreadable) {
		r, rerr := mark.ResetUnreadable(dir, "init", time.Now(), transcript.Roots())
		if rerr == nil {
			fmt.Fprintf(stdout, "The mark file was unreadable: set again at the end of every transcript (old file kept as %s). Spend since the last commit is not counted; `onedroid status` lists the reset.\n", r.KeptAs)
			m, err = mark.Read(dir)
		} else {
			err = rerr
		}
	}
	switch {
	case err != nil:
		fmt.Fprintln(stderr, "onedroid init: the mark:", err)
		return 1
	case set:
		fmt.Fprintf(stdout, "Mark set at %s: every Claude Code transcript is read from its current end, so the first commit does not scan the past (only --backfill does).\n", m.At.Local().Format("2006-01-02 15:04"))
	default:
		fmt.Fprintf(stdout, "Mark kept (onedroid here since %s).\n", m.Origin.Local().Format("2006-01-02 15:04"))
	}
	if *optIn {
		p, wrote, err := install.WriteOptIn(top)
		switch {
		case err != nil:
			fmt.Fprintln(stderr, "onedroid init --opt-in:", err)
			return 1
		case wrote:
			fmt.Fprintf(stdout, "Wrote %s. Commit it to opt this repository in: the commit that adds it carries no 'Valor:' lines, the commits after it do.\n", p)
		default:
			fmt.Fprintf(stdout, "%s is there already.\n", p)
		}
	}
	c, cerr := install.ReadOptIn(top)
	if cerr == nil && (c.OptedIn() || *optIn) {
		fmt.Fprintln(stdout, "WARNING: "+install.AuthorWarning)
	}
	if cerr != nil || !c.OptedIn() {
		fmt.Fprintln(stdout, "Not opted in yet: the hooks write nothing until HEAD has .github/valor.yml (`onedroid init --opt-in`, then commit it; staged does not count).")
	}
	if *backfill {
		if code := backfillCmd(cwd, top, dir, m, *days, *budget, stdout, stderr); code != 0 {
			return code
		}
	}
	return code
}

func backfillCmd(cwd, top, dir string, m mark.Mark, days int, budget time.Duration, stdout, stderr io.Writer) int {
	if days <= 0 || days > 366 {
		fmt.Fprintln(stderr, "onedroid init --backfill: --days is 1 to 366")
		return 2
	}
	now := time.Now()
	since := now.AddDate(0, 0, -days)
	self := selfFor(top)
	r := account.Run(self, transcript.NewStore(), mark.NewTally(), account.Window{Since: since, Until: m.Origin, Deadline: now.Add(budget)})
	note := "Estimates: spend this checkout owned (by the owner rules) before onedroid was set up here. Local only; in no commit, no git note."
	if r.Partial {
		note += " Partial: the time budget ran out before every transcript was read."
	}
	b := mark.Backfill{Made: now.UTC(), Since: since.UTC(), Until: m.Origin, Tally: r.Tally, Note: note}
	if err := mark.WriteBackfill(dir, b); err != nil {
		fmt.Fprintln(stderr, "onedroid init --backfill:", err)
		return 1
	}
	fmt.Fprintf(stdout, "Backfill: %s tokens from %s to %s, kept locally as estimates for `onedroid report`.", report.Tokens(r.Tally.Total()), since.Local().Format("2006-01-02"), m.Origin.Local().Format("2006-01-02 15:04"))
	if r.Partial {
		fmt.Fprint(stdout, " Partial: the time budget ran out (--budget).")
	}
	fmt.Fprintln(stdout)
	return 0
}

func selfFor(top string) account.Self {
	s := account.Self{Top: top, Res: attrib.NewResolver(), Roots: transcript.Roots()}
	if r, err := attrib.Open(top); err == nil {
		s.Repo = r
	}
	return s
}

func printNotes(w io.Writer, notes []string) {
	for _, n := range notes {
		fmt.Fprintln(w, n)
	}
}

// ---------- status ----------

type modelRow struct {
	Model    string            `json:"model"`
	Tokens   transcript.Tokens `json:"tokens"`
	USD      *float64          `json:"usd_list_price"` // null: no price for this model
	Backdate bool              `json:"price_backdated,omitempty"`
}

type statusOut struct {
	Repo        string            `json:"repo"`
	OptedIn     bool              `json:"opted_in"`
	OptInFile   string            `json:"opt_in_file"` // "committed" (in HEAD), "not committed" (working tree only: untracked or staged), "none"
	MarkAt      time.Time         `json:"mark_at"`
	Origin      time.Time         `json:"valor_since"`
	Ticket      string            `json:"next_ticket,omitempty"`
	TicketFrom  string            `json:"next_ticket_from,omitempty"`
	Models      []modelRow        `json:"pending_models"`
	TotalTokens int64             `json:"pending_tokens"`
	TotalUSD    float64           `json:"pending_usd_list_price"`
	Messages    int               `json:"pending_messages"`
	ByRule      map[string]int64  `json:"pending_tokens_by_rule"`
	Others      transcript.Tokens `json:"other_checkouts_tokens"`
	Unowned     transcript.Tokens `json:"no_owner_tokens"`
	Behind      bool              `json:"behind"`
	BehindWhy   string            `json:"behind_why,omitempty"`
	Attempt     *attemptOut       `json:"uncommitted_attempt,omitempty"`
	Lost        []mark.Lost       `json:"lost"`
	LostTokens  int64             `json:"lost_tokens"`
	Resets      []mark.Reset      `json:"mark_resets,omitempty"`
	Skips       transcript.Skips  `json:"skips"`
	Roots       []string          `json:"roots"`
	PricesOf    string            `json:"prices_of"`
	// HooksMissing: the kit's hook files git will not run here (install.MissingHooks).
	HooksMissing []string `json:"hooks_missing,omitempty"`
}

type attemptOut struct {
	ID      string    `json:"id"`
	Created time.Time `json:"created"`
	Lines   int       `json:"lines"`
}

func status(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("status", flag.ContinueOnError)
	fs.SetOutput(stderr)
	asJSON := fs.Bool("json", false, "print JSON")
	budget := fs.Duration("budget", 10*time.Second, "stop reading after this long (the next run resumes)")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	cwd, _ := os.Getwd()
	top, err := gitx.Run(cwd, "rev-parse", "--show-toplevel")
	if err != nil {
		fmt.Fprintln(stderr, "onedroid status: not in a git repository")
		return 1
	}
	dir, err := mark.Dir(cwd)
	if err != nil {
		fmt.Fprintln(stderr, "onedroid status:", err)
		return 1
	}
	m, err := mark.Read(dir)
	if errors.Is(err, mark.ErrNone) {
		fmt.Fprintln(stderr, "onedroid status: no mark in this worktree yet; run `onedroid init` here")
		return 1
	} else if err != nil {
		fmt.Fprintln(stderr, "onedroid status:", err)
		return 1
	}
	now := time.Now()
	self := selfFor(top)
	out := statusOut{Repo: top, MarkAt: m.At, Origin: m.Origin, PricesOf: prices.Default().Latest(), Roots: self.Roots}
	sc := hook.TallyIn(dir, self, m.Store, m.Origin, now.Add(*budget), now)
	t := sc.Tally
	out.Messages, out.ByRule, out.Others, out.Unowned, out.Skips = t.Messages, t.ByRule, t.Others, t.Unowned, t.Skips
	if b := mark.ReadBehind(dir); b != nil {
		out.Behind, out.BehindWhy = true, fmt.Sprintf("the %s hook of %s ran out of its %s time budget and wrote nothing; its spend is pending", b.Hook, b.At.Local().Format("2006-01-02 15:04"), b.Budget)
	}
	if sc.Partial {
		out.Behind = true
		if out.BehindWhy != "" {
			out.BehindWhy += "; "
		}
		out.BehindWhy += "this status read for " + budget.String() + " and has not reached the end; run it again to go on"
	}
	if p := mark.ReadPending(dir); p != nil {
		out.Attempt = &attemptOut{ID: p.ID, Created: p.Created, Lines: len(p.Lines)}
	}
	out.Lost = mark.ReadLost(dir)
	for _, l := range out.Lost {
		out.LostTokens += l.Line.Tokens.Total()
	}
	out.Resets = mark.ReadResets(dir)
	out.HooksMissing, _ = install.MissingHooks(cwd)
	if c, err := install.ReadOptIn(top); err == nil {
		out.OptedIn = c.OptedIn()
		switch {
		case c.Committed:
			out.OptInFile = "committed"
		case c.Present:
			out.OptInFile = "not committed"
		default:
			out.OptInFile = "none"
		}
		f, _ := ticket.New(ticket.Options{Pattern: c.TicketPattern, Extra: c.TicketPatterns, HashNumbers: c.HashNumbers})
		branch, _ := gitx.Run(cwd, "symbolic-ref", "--short", "-q", "HEAD")
		k, from := f.Of(branch, "", "")
		if k == "" {
			if pk := account.PromptKey(t.TopSession(), f.Key); pk != "" {
				k, from = pk, ticket.FromPrompt
			}
		}
		out.Ticket, out.TicketFrom = k, string(from)
	}
	fillModels(&out, t.ByDay, prices.Default())
	if *asJSON {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(out)
		return 0
	}
	printStatus(stdout, out)
	return 0
}

// fillModels prices each day's tokens at the price of that day and sums per price key.
func fillModels(out *statusOut, byDay map[string]map[string]transcript.Tokens, pl *prices.List) {
	rows := map[string]*modelRow{}
	unpriced := map[string]bool{}
	for day, ms := range byDay {
		at, err := time.Parse("2006-01-02", day)
		if err != nil {
			at = time.Now()
		}
		for key, tok := range ms {
			r := rows[key]
			if r == nil {
				r = &modelRow{Model: key}
				rows[key] = r
			}
			r.Tokens.Add(tok)
			p, ok := pl.At(key, at)
			if !ok {
				unpriced[key] = true
				continue
			}
			usd := p.Entry.Cost(prices.Tokens{Input: tok.Input, Output: tok.Output, CacheRead: tok.CacheRead, CacheWrite5m: tok.CacheWrite5m, CacheWrite1h: tok.CacheWrite1h})
			if r.USD == nil {
				r.USD = new(float64)
			}
			*r.USD += usd
			r.Backdate = r.Backdate || p.Backdated
		}
	}
	for _, r := range rows {
		if unpriced[r.Model] {
			r.USD = nil
		}
		out.Models = append(out.Models, *r)
		out.TotalTokens += r.Tokens.Total()
		if r.USD != nil {
			out.TotalUSD += *r.USD
		}
	}
	sort.Slice(out.Models, func(i, j int) bool { return out.Models[i].Model < out.Models[j].Model })
}

func printStatus(w io.Writer, o statusOut) {
	opt := "NOT opted in (HEAD has no .github/valor.yml): the hooks write nothing here"
	switch o.OptInFile {
	case "not committed":
		opt = "NOT opted in: .github/valor.yml is in the working tree (untracked or staged) but not in HEAD; the commit that adds it carries no 'Valor:' lines, the commits after it do"
	case "committed":
		opt = "NOT opted in (.github/valor.yml in HEAD says enabled: false): the hooks write nothing here"
	}
	if o.OptedIn {
		opt = "opted in (.github/valor.yml). " + install.AuthorWarning
	}
	fmt.Fprintf(w, "Repository: %s, %s\n", o.Repo, opt)
	fmt.Fprintf(w, "Mark: %s (onedroid here since %s).\n", o.MarkAt.Local().Format("2006-01-02 15:04"), o.Origin.Local().Format("2006-01-02 15:04"))
	if o.Ticket != "" {
		fmt.Fprintf(w, "Next commit's ticket: %s (from the %s).\n", o.Ticket, o.TicketFrom)
	} else {
		fmt.Fprintln(w, "Next commit's ticket: none found yet (branch, then message, then the session's first prompt).")
	}
	fmt.Fprintln(w)
	if len(o.Models) == 0 {
		fmt.Fprintln(w, "Not in a commit yet: no Claude Code tokens owned by this checkout since the mark.")
	} else {
		fmt.Fprintln(w, "Not in a commit yet (this checkout's share since the mark):")
		tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', tabwriter.AlignRight)
		fmt.Fprintln(tw, "model\tin\tout\tcache read\tcache write 5m\tcache write 1h\tlist price\t")
		for _, r := range o.Models {
			usd := "unpriced"
			if r.USD != nil {
				usd = fmt.Sprintf("$%.2f", *r.USD)
				if r.Backdate {
					usd += " (backdated)"
				}
			}
			t := r.Tokens
			fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\t%s\t\n", r.Model, report.Tokens(t.Input), report.Tokens(t.Output), report.Tokens(t.CacheRead), report.Tokens(t.CacheWrite5m), report.Tokens(t.CacheWrite1h), usd)
		}
		fmt.Fprintf(tw, "total\t\t\t\t\t%s tokens\t$%.2f\t\n", report.Tokens(o.TotalTokens), o.TotalUSD)
		tw.Flush()
		var rules []string
		for _, k := range []string{"paths", "sticky", "cwd", "branch"} {
			if v := o.ByRule[k]; v > 0 && o.TotalTokens > 0 {
				rules = append(rules, fmt.Sprintf("%s %d%%", k, v*100/o.TotalTokens))
			}
		}
		fmt.Fprintf(w, "Owner decided by: %s.\n", strings.Join(rules, ", "))
	}
	fmt.Fprintf(w, "Elsewhere since the mark: %s tokens owned by other checkouts, %s with no owner (no repository named, cwd outside any).\n",
		report.Tokens(o.Others.Total()), report.Tokens(o.Unowned.Total()))
	fmt.Fprintf(w, "List price (prices of %s), not a bill.\n", o.PricesOf)
	if o.Behind {
		fmt.Fprintln(w, "\nBEHIND: "+o.BehindWhy+".")
	}
	if o.OptedIn && len(o.HooksMissing) > 0 {
		fmt.Fprintf(w, "\nHOOKS MISSING: git does not run the kit from %s. Without post-commit the mark never moves and every commit repeats the spend since the mark; without prepare-commit-msg no line is written. `onedroid init` says what to add.\n",
			strings.Join(o.HooksMissing, ", "))
	}
	if o.Attempt != nil {
		fmt.Fprintf(w, "\nA commit attempt at %s wrote %d 'Valor:' line(s) (id=%s) but no commit came of it yet: the mark did not move, and that spend stays pending.\n",
			o.Attempt.Created.Local().Format("2006-01-02 15:04"), o.Attempt.Lines, o.Attempt.ID)
	}
	for _, r := range o.Resets {
		kept := ""
		if r.KeptAs != "" {
			kept = " (old file kept as " + r.KeptAs + ")"
		}
		fmt.Fprintf(w, "\nMARK RESET at %s: %s%s.\n", r.At.Local().Format("2006-01-02 15:04"), r.Reason, kept)
	}
	if len(o.Lost) > 0 {
		fmt.Fprintf(w, "\nLOST: %d 'Valor:' line(s), %s tokens, are in no commit any more (not recovered in step 1):\n", len(o.Lost), report.Tokens(o.LostTokens))
		for i, l := range o.Lost {
			if i == 10 {
				fmt.Fprintf(w, "  ... and %d more (onedroid status --json)\n", len(o.Lost)-10)
				break
			}
			fmt.Fprintf(w, "  %s %s %s tokens, commit %s: %s\n", l.Line.ID, l.Line.Model, report.Tokens(l.Line.Tokens.Total()), shortSHA(l.Commit), l.Reason)
		}
	}
	if len(o.Roots) == 0 {
		fmt.Fprintln(w, "\nNo Claude Code projects folder found (~/.claude/projects or $CLAUDE_CONFIG_DIR/projects).")
	}
}

func shortSHA(s string) string {
	if len(s) > 10 {
		return s[:10]
	}
	return s
}

// ---------- report ----------

func reportCmd(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("report", flag.ContinueOnError)
	fs.SetOutput(stderr)
	asJSON := fs.Bool("json", false, "print JSON")
	csvOut := fs.String("csv", "", "write CSV to this file (- for standard output)")
	pr := fs.Int("pr", 0, "build from this PR's commits on GitHub (as onedroid post does)")
	noEst := fs.Bool("no-estimates", false, "leave out the local backfill estimates")
	by := fs.String("by", "", "group the cost per commit, repo, day or session (default: per ticket and per model)")
	var repoArgs multiFlag
	fs.Var(&repoArgs, "repo", "a repository to read commits from (repeat for several; default: the one you are in)")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	switch *by {
	case "", "commit", "repo":
	case "day", "session":
		if *pr > 0 || len(repoArgs) > 0 {
			fmt.Fprintln(stderr, "onedroid report: --by day and --by session read the recorded sessions' transcripts, not a repository or a PR: leave out --pr and --repo")
			return 2
		}
		return reportUsage(*by, *asJSON, *csvOut, stdout, stderr)
	default:
		fmt.Fprintf(stderr, "onedroid report: --by is commit, repo, day or session, not %q\n", *by)
		return 2
	}
	if *pr > 0 && len(repoArgs) > 0 {
		fmt.Fprintln(stderr, "onedroid report: --pr reads one pull request of the repository you are in: leave out --repo")
		return 2
	}
	cwd, _ := os.Getwd()
	top, err := gitx.Run(cwd, "rev-parse", "--show-toplevel")
	if err != nil && len(repoArgs) == 0 {
		fmt.Fprintln(stderr, "onedroid report: not in a git repository (or name one with --repo PATH)")
		return 1
	}
	pl := prices.Default()
	var rep report.Report
	if *pr > 0 {
		api, via, err := pickGitHub(top)
		if err != nil {
			fmt.Fprintln(stderr, "onedroid report --pr:", err)
			return 1
		}
		api = recordEgress(api, via, "report --pr", stderr)
		repo, err := repoSlug(top)
		if err != nil {
			fmt.Fprintln(stderr, "onedroid report --pr:", err)
			return 1
		}
		rep, _, err = prReport(api, repo, *pr, top, pl)
		if err != nil {
			fmt.Fprintln(stderr, "onedroid report --pr:", err)
			return 1
		}
		for i := range rep.Rows {
			rep.Rows[i].Repo = repo
		}
	} else {
		tops := []string{top}
		if len(repoArgs) > 0 {
			var terr error
			if tops, terr = repoTops(repoArgs); terr != nil {
				fmt.Fprintln(stderr, "onedroid report:", terr)
				return 1
			}
		}
		var commits []report.Commit
		for _, t := range tops {
			if _, err := gitx.Run(t, "rev-parse", "--verify", "--quiet", "HEAD"); err != nil && len(fs.Args()) == 0 {
				fmt.Fprintf(stderr, "onedroid report: %s has no commits yet, so no commit carries a cost line\n", t)
				return 1
			}
			cs, err := report.FromGit(t, fs.Args()...)
			if err != nil {
				fmt.Fprintln(stderr, "onedroid report:", err)
				return 1
			}
			if *by != "" || len(repoArgs) > 0 {
				for i := range cs {
					cs[i].Repo = t
				}
			}
			commits = append(commits, cs...)
		}
		rep = report.Build(commits, pl, "")
		if !*noEst && *by == "" && len(repoArgs) == 0 {
			if dir, err := mark.Dir(top); err == nil {
				if b := mark.ReadBackfill(dir); b != nil {
					rep.AddEstimates(b.Tally.ByDay, pl)
				}
			}
		}
	}
	if *by != "" {
		b, err := rep.Breakdown(*by)
		if err != nil {
			fmt.Fprintln(stderr, "onedroid report:", err)
			return 2
		}
		return writeBreakdown(b, *asJSON, *csvOut, stdout, stderr)
	}
	return writeReport(rep, *asJSON, *csvOut, stdout, stderr)
}

func writeReport(rep report.Report, asJSON bool, csvOut string, stdout, stderr io.Writer) int {
	if csvOut != "" {
		var w io.Writer = stdout
		if csvOut != "-" {
			f, err := os.Create(csvOut)
			if err != nil {
				fmt.Fprintln(stderr, "onedroid:", err)
				return 1
			}
			defer f.Close()
			w = f
		}
		if err := rep.CSV(w); err != nil {
			fmt.Fprintln(stderr, "onedroid:", err)
			return 1
		}
		if csvOut == "-" {
			return 0
		}
	}
	if asJSON {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(rep)
		return 0
	}
	rep.Text(stdout)
	return 0
}

// ---------- post ----------

func repoSlug(top string) (string, error) {
	url, err := gitx.Run(top, "remote", "get-url", "origin")
	if err != nil {
		return "", errors.New("no origin remote")
	}
	s, ok := post.RepoFromRemote(url)
	if !ok {
		return "", fmt.Errorf("origin %q is not a GitHub repository", url)
	}
	return s, nil
}

// prReport builds the report of a PR's own commits, with the PR title as the last ticket
// fallback (the PR title is used only in onedroid post).
func prReport(api post.API, repo string, n int, top string, pl *prices.List) (report.Report, post.PR, error) {
	pr, err := post.GetPR(api, repo, n)
	if err != nil {
		return report.Report{}, pr, err
	}
	cs, err := post.Commits(api, repo, n)
	if err != nil {
		return report.Report{}, pr, err
	}
	var commits []report.Commit
	for _, c := range cs {
		commits = append(commits, report.Commit{SHA: c.SHA, Date: c.Commit.Committer.Date, Author: c.Commit.Author.Name, Message: c.Commit.Message})
	}
	key := ""
	if c, err := install.ReadOptIn(top); err == nil {
		f, _ := ticket.New(ticket.Options{Pattern: c.TicketPattern, Extra: c.TicketPatterns, HashNumbers: c.HashNumbers})
		key = f.Key(pr.Title)
	}
	return report.Build(commits, pl, key), pr, nil
}

func postCmd(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("post", flag.ContinueOnError)
	fs.SetOutput(stderr)
	prN := fs.Int("pr", 0, "the PR number (default: the open PR of this branch)")
	dry := fs.Bool("dry-run", false, "print the comment instead of writing it")
	csvOut := fs.String("csv", "", "also write the PR's CSV to this file")
	repoFlag := fs.String("repo", "", "owner/name (default: from the origin remote)")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	cwd, _ := os.Getwd()
	top, err := gitx.Run(cwd, "rev-parse", "--show-toplevel")
	if err != nil {
		fmt.Fprintln(stderr, "onedroid post: not in a git repository")
		return 1
	}
	api, via, err := pickGitHub(top)
	if err != nil {
		fmt.Fprintln(stderr, "onedroid post:", err)
		return 1
	}
	return postWith(recordEgress(api, via, "post", stderr), via, top, *repoFlag, *prN, *dry, *csvOut, stdout, stderr)
}

// pickGitHub chooses how to reach GitHub (a test replaces it with a fake).
var pickGitHub = post.Pick

// recordEgress writes every call the kit makes to GitHub into the store's egress log.
func recordEgress(api post.API, via, cmd string, stderr io.Writer) post.API {
	dest, how := "api.github.com", "https"
	switch a := api.(type) {
	case post.GH:
		how = post.ViaGH
		if h := strings.TrimSpace(os.Getenv("GH_HOST")); h != "" && h != "github.com" {
			dest = h
		}
	case post.HTTP:
		if u, err := url.Parse(a.Base); err == nil && u.Host != "" {
			dest = u.Host
		}
	default:
		how = via
	}
	return egress.Logged{API: api, Home: recorder.Home(), Cmd: cmd, Via: how, Dest: dest, Warn: stderr}
}

func postWith(api post.API, via, top, repo string, n int, dry bool, csvOut string, stdout, stderr io.Writer) int {
	var err error
	if repo == "" {
		if repo, err = repoSlug(top); err != nil {
			fmt.Fprintln(stderr, "onedroid post:", err)
			return 1
		}
	}
	if n == 0 {
		branch, _ := gitx.Run(top, "symbolic-ref", "--short", "-q", "HEAD")
		if branch == "" {
			fmt.Fprintln(stderr, "onedroid post: detached HEAD; name the PR with --pr")
			return 1
		}
		if n, err = post.FindPR(api, repo, branch); err != nil {
			fmt.Fprintln(stderr, "onedroid post:", err)
			return 1
		}
		if n == 0 {
			fmt.Fprintf(stderr, "onedroid post: no open PR for branch %s in %s; name it with --pr\n", branch, repo)
			return 1
		}
	}
	rep, pr, err := prReport(api, repo, n, top, prices.Default())
	if err != nil {
		fmt.Fprintln(stderr, "onedroid post:", err)
		return 1
	}
	body := rep.Comment(post.Argus(api, repo, pr.Head.SHA))
	if csvOut != "" {
		if code := writeReport(rep, false, csvOut, io.Discard, stderr); code != 0 {
			return code
		}
		fmt.Fprintf(stdout, "Wrote %s (%d line(s) from PR #%d's commits).\n", csvOut, len(rep.Rows), n)
	}
	if dry {
		fmt.Fprintf(stdout, "Comment for %s#%d (not written, --dry-run):\n\n%s", repo, n, body)
		return 0
	}
	url, created, err := post.Upsert(api, repo, n, report.Marker, body)
	if err != nil {
		fmt.Fprintln(stderr, "onedroid post:", err)
		return 1
	}
	verb := "Updated"
	if created {
		verb = "Wrote"
	}
	fmt.Fprintf(stdout, "%s the onedroid comment on %s#%d through %s: %s tokens, $%.2f at list price. %s\n", verb, repo, n, via, report.Short(rep.Total.Tokens.Total()), rep.Total.USD, url)
	return 0
}
