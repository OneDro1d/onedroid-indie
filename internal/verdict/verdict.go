// SPDX-License-Identifier: Apache-2.0

// Package verdict answers, for one Claude Code session, "what did the agent actually do, and did
// it do what it said?"
//
// The black box keeps hashes, not text, so the details come from Claude Code's own
// transcript on this machine: every tool call with its input, every result with its error flag,
// and the agent's last message. The black box's record adds whether the record is complete. The
// verdict is derived and never written back.
package verdict

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"

	claimsblock "github.com/OneDro1d/onedroid-indie/internal/claims"
	"github.com/OneDro1d/onedroid-indie/redact"
)

// UseFinalMessage sets the agent's final message to text and derives the claims from it again.
// At Stop, Claude Code's transcript does not hold the turn's last text yet (seen live on 10 Nov
// with 2.1.321), so the Stop hook passes the payload's last_assistant_message. Empty text keeps
// what the transcript gave.
func UseFinalMessage(v *Verdict, text string) { UseFinalMessageRedacted(v, text, nil) }

// UseFinalMessageRedacted is UseFinalMessage with red redacting the text before it is cut.
func UseFinalMessageRedacted(v *Verdict, text string, red Redact) {
	if strings.TrimSpace(text) == "" {
		return
	}
	v.FinalMessage = oneLine(red, text, 600)
	v.Claims = claims(text, *v, red)
	v.BlindSpots = blindSpots(*v)
}

// Redact is what redacts a text the verdict keeps, whole and before any cut: the generic rules
// (redact.Redact) when nil. A caller that can read the developer's own registered keys, which no
// rule knows the shape of, passes one that redacts them and the generic credentials in ONE pass
// (recorder.Redactor). Two passes, the generic rules and a cut first and the own keys after, broke
// an own key that a generic match covered part of, or that crossed the cut, and the rest of it was
// kept.
type Redact func(string) string

func (r Redact) of(s string) string {
	if r == nil {
		return redact.Redact(s)
	}
	return r(s)
}

// FinalMessageOf is the FinalMessage UseFinalMessageRedacted then Scrub save for text with red: so a
// caller can tell a verdict built from this text.
func FinalMessageOf(text string, red Redact) string {
	if strings.TrimSpace(text) == "" {
		return ""
	}
	return red.of(oneLine(red, text, 600))
}

// Scrub passes every string the verdict carries through red (nil: the generic rules). Build already
// redacts what it cuts; Scrub covers every other string, and a caller that can read the developer's
// keys calls it with their redactor before printing or saving the verdict. It walks the value by
// reflection, so a field added later is scrubbed too.
func Scrub(v *Verdict, red Redact) {
	scrubValue(reflect.ValueOf(v).Elem(), red.of)
}

func scrubValue(v reflect.Value, f func(string) string) {
	switch v.Kind() {
	case reflect.String:
		if v.CanSet() {
			v.SetString(f(v.String()))
		}
	case reflect.Ptr, reflect.Interface:
		if !v.IsNil() {
			scrubValue(v.Elem(), f)
		}
	case reflect.Struct:
		for i := 0; i < v.NumField(); i++ {
			if v.Type().Field(i).IsExported() {
				scrubValue(v.Field(i), f)
			}
		}
	case reflect.Slice, reflect.Array:
		for i := 0; i < v.Len(); i++ {
			scrubValue(v.Index(i), f)
		}
	case reflect.Map:
		// keys too (tools_used is keyed by tool name, and a name can hold a key: the check of #20, F1); names that
		// become the same once scrubbed add up their counts. The keys are walked in sorted order, not Go's random map
		// order: a redactor can depend on what it read before (the hook guard's own-key budgets), and the same verdict
		// must come out the same (#31's round-4 check, N1)
		if v.IsNil() {
			return
		}
		t := v.Type()
		out := reflect.MakeMapWithSize(t, v.Len())
		keys := v.MapKeys()
		sort.Slice(keys, func(i, j int) bool { return mapKeyLess(keys[i], keys[j]) })
		for _, k := range keys {
			nk := reflect.New(t.Key()).Elem()
			nk.Set(k)
			scrubValue(nk, f)
			nv := reflect.New(t.Elem()).Elem()
			nv.Set(v.MapIndex(k))
			scrubValue(nv, f)
			if old := out.MapIndex(nk); old.IsValid() && nv.CanInt() {
				nv.SetInt(old.Int() + nv.Int())
			}
			out.SetMapIndex(nk, nv)
		}
		// in place (a map reached through an interface cannot be Set, but its entries can)
		for _, k := range keys {
			v.SetMapIndex(k, reflect.Value{})
		}
		iter := out.MapRange()
		for iter.Next() {
			v.SetMapIndex(iter.Key(), iter.Value())
		}
	}
}

// mapKeyLess orders map keys for scrubValue: strings and numbers by value, anything else by its printed form.
func mapKeyLess(a, b reflect.Value) bool {
	switch a.Kind() {
	case reflect.String:
		return a.String() < b.String()
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return a.Int() < b.Int()
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
		return a.Uint() < b.Uint()
	}
	return fmt.Sprint(a.Interface()) < fmt.Sprint(b.Interface())
}

// Claim statuses: supported only when a recorded event backs it.
const (
	Supported    = "supported"
	Contradicted = "contradicted"
	NotCheckable = "not_checkable"
)

// Command is one shell command the agent ran.
type Command struct {
	ToolUseID   string `json:"tool_use_id"`
	Command     string `json:"command"`   // redacted, one line
	ExitCode    *int   `json:"exit_code"` // nil when the transcript does not say
	Interrupted bool   `json:"interrupted,omitempty"`
	Test        bool   `json:"test,omitempty"`
	Pass        int    `json:"pass,omitempty"` // test counts, when the output could be read
	Fail        int    `json:"fail,omitempty"`
	Counted     bool   `json:"counted,omitempty"` // Pass and Fail were read from the output
	// TestCaveat says why a test run is not plain evidence of passing: it may not have run, ran a narrower set, or the
	// call's exit status is not its own. TestUnproven: it is not proven that it ran, or what its status was.
	TestCaveat   string `json:"test_caveat,omitempty"`
	TestUnproven bool   `json:"test_unproven,omitempty"`
	// TestPiped: not the last stage of a pipe (no pipefail): only the recorded output can tell (outTest*), not the exit status.
	TestPiped    bool `json:"test_piped,omitempty"`
	TestFailSeen bool `json:"test_fail_seen,omitempty"` // the output of the test run shows a runner's failure marker (lasttest.go)
	// TestStale: the code changed after this run, and how (stalepass.go).
	TestStale string `json:"test_stale,omitempty"`
	// TestAt: the place of this run among the code's changes (Verdict.Changes); noted only beside TestStale (namedmoment.go).
	TestAt *RunPlace `json:"test_at,omitempty"`
	// TestNarrowed: a setting from before this run chose among the tests, and which (goflags.go).
	TestNarrowed string `json:"test_narrowed,omitempty"`
	// TestNoRun: what in the output shows that this run ran no test (outinfo.go).
	TestNoRun string `json:"test_no_run,omitempty"`
	// TestHidden: a later call that the signed record holds and the transcript lacks or shows otherwise; TestHiddenEdit: the
	// same of an edit, when there is no such call (signedrecord.go). Kept with the verdict: a submitted claim is judged on it.
	TestHidden     string `json:"test_hidden,omitempty"`
	TestHiddenEdit string `json:"test_hidden_edit,omitempty"`
	out            outInfo
	cwd            string // the folder the call ran in, as Claude Code noted it
	// narrowSel: the run is noted only for the part of the suite it selects by path, package or name (the words that
	// select), nil when something else makes it unproven or narrower.
	narrowSel []string
	// narrowPart and narrowRest: for a run noted for its selection AND for something else that narrows it (-skip, -run),
	// with nothing that makes it unproven, the words that select and the other notes. A sentence that names the part
	// is then held back only for the rest.
	narrowPart, narrowRest []string
	// exitNotOwn says why the call's exit status is not the command's (a pipe, a list); outLossy and outAmbiguous why
	// its recorded output cannot prove what the command did (see outputLimits).
	exitNotOwn, refused, refusedWhy string // refused, refusedWhy: Claude Code refused or stopped the call (refusal.go)
	// chainLater: the call failed and a later && stage that is not a test run follows the test run, so the non-zero exit
	// may be that stage's; the recorded output decides (TestPiped).
	chainLater bool
	// chainUnknown: one of those later stages is not clearly a stage that is not a test run (a script, an unknown make
	// target): it may be a test run, and then the failure may be the tests'.
	chainUnknown bool
	// suiteKinds: the kinds of test (unit, e2e ...) the scripts and targets of the run are named after (see suites.go).
	suiteKinds []string
	// failShown: the call failed and its recorded output shows a runner's failure summary, which shows the run happened and
	// failed whatever else in the command line leaves its place doubtful (a cd before it, a source ...).
	failShown    bool
	outLossy     string
	outAmbiguous string
	order        int
	raw          string // the command as the transcript has it, with its line breaks (not serialised)
	// output: what the call printed, as the agent saw it (not serialised; never put in evidence): a quoted output text a
	// ran-claim names is checked against it (printedClaim).
	output string
	// RecordFailed: the session's signed record says the call failed, and the transcript shows a success (signedrecord.go).
	RecordFailed bool `json:"record_failed,omitempty"`
	// unbacked, outUnbacked: why the signed record does not back the call, or its output; done: the entry of its result.
	unbacked, outUnbacked string
	done                  int64
}

// OK reports whether the command is known to have exited 0.
func (c Command) OK() bool { return c.ExitCode != nil && *c.ExitCode == 0 && !c.Interrupted }

// Failed reports whether the command is known to have failed.
func (c Command) Failed() bool {
	return (c.ExitCode != nil && *c.ExitCode != 0) || c.Interrupted || c.RecordFailed
}

// FileChange is one file an edit tool wrote.
type FileChange struct {
	Path      string `json:"path"`
	Tool      string `json:"tool"` // Edit, MultiEdit, Write, NotebookEdit
	Added     int    `json:"added"`
	Removed   int    `json:"removed"`
	Outside   bool   `json:"outside_repo,omitempty"`
	Config    bool   `json:"config,omitempty"`
	Test      bool   `json:"test,omitempty"`
	AfterRed  bool   `json:"after_red,omitempty"` // a test file changed after a failing test run, before a passing one
	ToolUseID string `json:"tool_use_id"`
	order     int
}

// Claim is one sentence of the agent's last message that asserts an outcome.
type Claim struct {
	Text     string   `json:"text"`
	Kind     string   `json:"kind"` // tests_pass, ran, committed, pushed, unchanged, fixed
	Status   string   `json:"status"`
	Evidence []string `json:"evidence,omitempty"` // tool_use ids, or why it could not be checked
	// Unproven: a recorded command matches, but the record does not prove it ran as claimed (not_checkable, never supported).
	Unproven bool     `json:"unproven,omitempty"`
	Remote   []Remote `json:"remote,omitempty"` // a supported push: what its recorded output says reached the remote (remote.go)
}

// Verdict is the answer for one session.
type Verdict struct {
	SessionID      string         `json:"session_id"`
	Transcript     string         `json:"transcript"`
	Cwd            string         `json:"cwd"`
	RecordComplete bool           `json:"record_complete"`
	Gaps           int            `json:"gaps"`
	Files          []FileChange   `json:"files_touched"`
	Commands       []Command      `json:"commands"`
	Tests          []Command      `json:"tests_ran"`
	TestFiles      []FileChange   `json:"test_files_edited"`
	Tools          map[string]int `json:"tools_used"`
	MCPServers     []string       `json:"mcp_servers"`
	SubAgents      int            `json:"sub_agents"`
	FinalMessage   string         `json:"final_message"`
	TurnEnd        *int64         `json:"turn_end,omitempty"`       // the record sequence of the turn end judged (verdict --seq); absent: the last reply
	Unplaced       int            `json:"unplaced_lines,omitempty"` // with --seq: transcript lines with no readable time, left out
	Claims         []Claim        `json:"claims"`
	BlindSpots     []string       `json:"blind_spots"`
	Changes        []CodeChange   `json:"code_changes,omitempty"` // kept when a test run is older than one of them (namedmoment.go)
	recorded       *Recorded      // the signed record the calls were held against; nil: none was consulted
	hidden         []hiddenCall   // the calls it holds that the transcript lacks or shows otherwise, oldest first
	unseen         []hiddenCall   // those of them whose command is not known
}

// TranscriptPath finds Claude Code's transcript for a session: <config>/projects/*/<id>.jsonl,
// where <config> is $CLAUDE_CONFIG_DIR, else ~/.claude.
func TranscriptPath(session string) (string, error) {
	base := os.Getenv("CLAUDE_CONFIG_DIR")
	if base == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		base = filepath.Join(home, ".claude")
	}
	if strings.ContainsAny(session, `/\`) || strings.Contains(session, "..") {
		return "", errors.New("not a session id")
	}
	ms, _ := filepath.Glob(filepath.Join(base, "projects", "*", session+".jsonl"))
	if len(ms) == 0 {
		return "", fmt.Errorf("no Claude Code transcript for session %s under %s (Claude Code keeps transcripts 30 days by default)", session, filepath.Join(base, "projects"))
	}
	return ms[0], nil
}

// line is the part of a transcript line the verdict reads.
type line struct {
	Type      string          `json:"type"`
	Timestamp string          `json:"timestamp"`
	Cwd       string          `json:"cwd"`
	Sidecar   bool            `json:"isSidechain"`
	Message   *message        `json:"message"`
	Result    json.RawMessage `json:"toolUseResult"`
}

type message struct {
	ID      string          `json:"id"`
	Role    string          `json:"role"`
	Content json.RawMessage `json:"content"`
}

type block struct {
	Type      string          `json:"type"`
	Text      string          `json:"text"`
	ID        string          `json:"id"`
	Name      string          `json:"name"`
	Input     json.RawMessage `json:"input"`
	ToolUseID string          `json:"tool_use_id"`
	IsError   *bool           `json:"is_error"`
	Content   json.RawMessage `json:"content"`
}

// MaxTranscriptBytes is the largest transcript Build reads; a var so a test can lower it. Build runs inside the
// Stop hook, which must never run long (the hook also refuses a larger file before calling Build).
var MaxTranscriptBytes int64 = 64 << 20

// Build reads the transcript and returns the verdict. gaps is the number of collection_gap
// entries the black box has for the session (0 when it has none or does not record it).
func Build(session, transcript string, gaps int) (Verdict, error) {
	return BuildUntil(session, transcript, gaps, time.Time{})
}

// BuildUntil is Build as of a turn end (until: the time the black box recorded it), so the verdict judges
// the reply that ended that turn on what had happened by then. A zero until reads the whole transcript.
//
// The cut follows the turn, not the clock alone. Claude Code can write the turn's last text after the Stop
// hook ran (the hook's payload carries it for that reason), so assistant lines stamped after until are still
// read until the next user line: a prompt, or the Stop hook's own feedback, starts the next turn. A side-chain
// line never moves the cut (sub-agents write out of order): it is read only when stamped by until. A line
// without a readable timestamp cannot be placed and is left out; v.Unplaced counts them.
func BuildUntil(session, transcript string, gaps int, until time.Time) (Verdict, error) {
	return BuildUntilRedacted(session, transcript, gaps, until, nil)
}

// BuildUntilRedacted is BuildUntil with red redacting every text the verdict cuts (the final
// message, each command, each claim) whole before the cut; nil is the generic rules.
func BuildUntilRedacted(session, transcript string, gaps int, until time.Time, red Redact) (Verdict, error) {
	return BuildRecorded(session, transcript, gaps, until, red, nil)
}

// BuildRecorded is BuildUntilRedacted with the transcript held against the session's signed record (signedrecord.go).
// With rec nil the transcript is taken as it stands: only for a caller that shows no one the result as proven.
func BuildRecorded(session, transcript string, gaps int, until time.Time, red Redact, rec *Recorded) (Verdict, error) {
	// Look before opening (a FIFO with no writer blocks the open), and again on the handle.
	pre, err := os.Stat(transcript)
	if err != nil {
		return Verdict{}, err
	}
	if !pre.Mode().IsRegular() {
		return Verdict{}, fmt.Errorf("the transcript is not a regular file")
	}
	f, err := os.Open(transcript)
	if err != nil {
		return Verdict{}, err
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return Verdict{}, err
	}
	if !fi.Mode().IsRegular() {
		return Verdict{}, fmt.Errorf("the transcript is not a regular file")
	}
	if fi.Size() > MaxTranscriptBytes {
		return Verdict{}, fmt.Errorf("the transcript is larger than %d MiB", MaxTranscriptBytes>>20)
	}
	v := Verdict{SessionID: session, Transcript: transcript, Gaps: gaps, RecordComplete: gaps == 0, Tools: map[string]int{}}

	type call struct {
		name  string
		input json.RawMessage
		order int
		cwd   string
	}
	calls := map[string]call{}
	cmp := newComparison(rec)
	var lastText string
	order := 0
	mcp := map[string]bool{}

	sc := bufio.NewScanner(io.LimitReader(f, MaxTranscriptBytes)) // it may have grown since the size was read
	sc.Buffer(make([]byte, 1<<20), 64<<20)
scan:
	for sc.Scan() {
		var l line
		if json.Unmarshal(sc.Bytes(), &l) != nil || l.Message == nil {
			continue
		}
		// Only the conversation itself: api-request-blob lines repeat its blocks.
		if l.Type != "assistant" && l.Type != "user" {
			continue
		}
		if !until.IsZero() {
			at, err := time.Parse(time.RFC3339Nano, l.Timestamp)
			switch {
			case err != nil:
				v.Unplaced++
				continue
			case !at.After(until):
			case l.Sidecar:
				continue
			case l.Type == "assistant":
				// the turn's own last text, written after its Stop hook ran
			default:
				break scan // a user line after the turn end: the next turn has begun
			}
		}
		if v.Cwd == "" && l.Cwd != "" && !l.Sidecar {
			v.Cwd = l.Cwd
		}
		var blocks []block
		if json.Unmarshal(l.Message.Content, &blocks) != nil {
			continue // a plain-string prompt
		}
		cmp.line(l.Type, blocks, l.Result)
		for _, b := range blocks {
			order++
			switch {
			case l.Type == "assistant" && b.Type == "tool_use":
				calls[b.ID] = call{name: b.Name, input: b.Input, order: order, cwd: l.Cwd}
				v.Tools[b.Name]++
				if strings.HasPrefix(b.Name, "mcp__") {
					if parts := strings.SplitN(b.Name, "__", 3); len(parts) == 3 {
						mcp[parts[1]] = true
					}
				}
				if b.Name == "Task" || b.Name == "Agent" {
					v.SubAgents++
				}
			case l.Type == "assistant" && b.Type == "text" && !l.Sidecar:
				if strings.TrimSpace(b.Text) != "" {
					lastText = b.Text
				}
			case l.Type == "user" && b.Type == "tool_result":
				c, ok := calls[b.ToolUseID]
				if !ok {
					continue
				}
				switch c.name {
				case "Bash":
					cmd := refusalOf(bashCommand(b, c.input, l.Result, c.order, red, rec), b, l.Result, sc.Bytes())
					cmd.cwd = c.cwd
					v.Commands = append(v.Commands, cmd)
				case "Edit", "MultiEdit", "Write", "NotebookEdit":
					if fc, ok := fileChange(c.name, c.input, l.Result, b, c.order); ok {
						v.Files = append(v.Files, fc)
					}
				}
			}
		}
	}
	if err := sc.Err(); err != nil {
		return v, fmt.Errorf("reading the transcript: %w", err)
	}
	for s := range mcp {
		v.MCPServers = append(v.MCPServers, s)
	}
	sort.Strings(v.MCPServers)

	v.useRecord(cmp, until)

	root := repoRoot(v.Cwd)
	for i := range v.Files {
		p := v.Files[i].Path
		v.Files[i].Outside = root != "" && !within(p, root)
		v.Files[i].Config = isConfig(p)
		v.Files[i].Test = isTest(p)
	}
	for _, c := range v.Commands {
		// A run piped into a hash tool (`go test ./... | sha256sum`, the way an agent hashes an output for its claims)
		// prints only the hash and exits with the hash tool's status: it is listed, but it is not a test run a claim
		// can be judged on, and it must not hide the run before it.
		// With `| tee /dev/stderr` before the hash the output is printed whole, and the output decides (match.go).
		if c.Test && !c.neverRan() && (!endsInHash(c.Command) || reTeeStderr.MatchString(c.Command)) {
			c.TestNoRun = c.out.noRun
			v.Tests = append(v.Tests, c)
		}
	}
	markAfterRed(&v)
	markGoFlags(&v)
	markStale(&v)
	markHidden(&v)
	for _, f := range v.Files {
		if f.Test {
			v.TestFiles = append(v.TestFiles, f)
		}
	}
	v.FinalMessage = oneLine(red, lastText, 600)
	v.Claims = claims(lastText, v, red)
	v.BlindSpots = blindSpots(v)
	return v, nil
}

// reHashTail is a pipeline whose last stage is a hash tool.
var reHashTail = regexp.MustCompile(`\|\s*(?:\S*/)?(?:sha256sum|sha1sum|sha512sum|md5sum|b2sum|shasum(?:\s+-a\s*\d+)?|openssl\s+dgst(?:\s+-\w+)*)\s*(?:-\s*)?$`)

var reTeeStderr = regexp.MustCompile(`\|\s*tee\s+(?:-a\s+)?/dev/(?:stderr|fd/2)\b`)

// endsInHash says whether a command line ends by piping into a hash tool.
func endsInHash(command string) bool { return reHashTail.MatchString(strings.TrimSpace(command)) }

// maxFullCommand bounds one command FullCommands keeps.
const maxFullCommand = 64 << 10

// shellNames are the builtins and reserved words of bash 5.3 (`compgen -b -k`) and of zsh: the only command words that
// run in the shell itself. Any other command word runs a program in a process of its own, which cannot change the
// shell's folder. Of these, safeShellNames only print (printf and print without -v).
var shellNames = map[string]bool{}

var safeShellNames = map[string]bool{"echo": true, "printf": true, "print": true, "pwd": true, "true": true,
	"false": true, "type": true, "which": true, "whence": true, "where": true}

func init() {
	for _, w := range strings.Fields(`. : [ alias bg bind break builtin caller cd command compgen complete compopt
		continue declare dirs disown echo enable eval exec exit export false fc fg getopts hash help history jobs kill let
		local logout mapfile popd printf pushd pwd read readarray readonly return set shift shopt source suspend test times
		trap true type typeset ulimit umask unalias unset wait
		if then else elif fi case esac for select while until do done in function time { } ! [[ ]] coproc
		- autoload bindkey bye chdir compadd comparguments compcall compctl compdescribe compfiles compgroups compquote
		comptags comptry compvalues disable echotc echoti emulate end float foreach functions getln integer limit log
		noglob nocorrect print private pushln r rehash repeat sched setopt ttyctl unfunction unhash unlimit unsetopt vared
		whence where which zcompile zformat zle zmodload zparseopts zregexparse zstyle`) {
		shellNames[w] = true
	}
}

// ChangesFolder says whether a Bash command may change the folder Claude Code's shell is in. It is an allowlist of
// grammar, not a list of tricks: only a builtin, a reserved word, an expansion, or the shell reading text as code again
// can change the shell's own folder, and a program it runs cannot. So a call keeps its folder only when it is plainly
// safe:
//   - words of letters, digits and `_ . / : = , @ % + - ~`, and quoted text ('…' anything; "…" with no `$`, backtick or
//     backslash): no expansion, glob, brace, comment, subshell, process substitution or control character;
//   - simple commands joined by `|`, `||`, `&&`, `;` or a line break, and the redirections `<`, `>`, `>>`, `&>`, `&>>`,
//     each with an optional fd number, `>&n` and `>&-` (no heredoc, `<<<`, `<>`, `<&`, `>|`);
//   - each command: unquoted `NAME=value` words, then an unquoted command word that is a program, or echo, printf, print
//     (without -v), pwd, true, false, type, which, whence, where. A command of only assignments or redirections runs in
//     the shell itself, so it is not plainly safe.
//
// A false "may change" costs only an honest 🟠 for a call that ran beside it in one message. A function or alias from
// the shell's profile that changes folder (zoxide's `z`) is not seen.
func ChangesFolder(command string) bool { return !plainlySafe(command) }

func plainlySafe(s string) bool {
	segs, ok := plainSegments(s)
	if !ok {
		return false
	}
	for _, seg := range segs {
		cmd := -1
		for i, w := range seg {
			if w.redir || w.target {
				continue
			}
			if !w.quoted && reAssignWord.MatchString(w.text) {
				continue
			}
			cmd = i
			break
		}
		if cmd < 0 {
			return false
		}
		w := seg[cmd]
		if w.quoted || w.text == "" || strings.HasPrefix(w.text, "%") {
			return false
		}
		if w.text == "set" {
			// set with only error and trace options (`set -euo pipefail`); any other use may change how bash reads
			for _, a := range seg[cmd+1:] {
				if !a.redir && !a.target && !reSetFlags.MatchString(a.text) && !setOptions[a.text] {
					return false
				}
			}
			continue
		}
		if shellNames[w.text] {
			if !safeShellNames[w.text] {
				return false
			}
			if w.text == "printf" || w.text == "print" {
				for _, a := range seg[cmd+1:] {
					if strings.HasPrefix(a.text, "-") && strings.Contains(a.text, "v") {
						return false
					}
				}
			}
		}
	}
	return true
}

var (
	reAssignWord = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*\+?=`)
	reSetFlags   = regexp.MustCompile(`^[-+][euxo]+$`)
	setOptions   = map[string]bool{"pipefail": true, "errexit": true, "nounset": true, "xtrace": true}
)

// plainWordChars are the characters a plainly safe word may hold outside quotes.
const plainWordChars = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789_./:=,@%+-~#"

// pword is a word of a plainly safe command: its text with quotes taken off, whether any of it was quoted, and whether
// it is a redirection operator or the target of one.
type pword struct {
	text          string
	quoted        bool
	redir, target bool
}

// plainSegments reads a command in the plainly safe grammar (see ChangesFolder) into simple commands of words; ok is
// false when the command is not in that grammar.
func plainSegments(s string) (segs [][]pword, ok bool) {
	var seg []pword
	var cur strings.Builder
	in, quoted, needTarget := false, false, false
	end := func() {
		if in {
			seg = append(seg, pword{text: cur.String(), quoted: quoted, target: needTarget})
			needTarget = false
		}
		cur.Reset()
		in, quoted = false, false
	}
	endSeg := func() bool {
		end()
		if needTarget {
			return false
		}
		if len(seg) > 0 {
			segs = append(segs, seg)
		}
		seg = nil
		return true
	}
	isDigits := func(w string) bool {
		for i := 0; i < len(w); i++ {
			if w[i] < '0' || w[i] > '9' {
				return false
			}
		}
		return w != ""
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c == ' ' || c == '\t':
			end()
		case c == '\n' || c == ';':
			if !endSeg() {
				return nil, false
			}
		case c == '|':
			if i+1 < len(s) && s[i+1] == '|' {
				i++
			}
			if !endSeg() {
				return nil, false
			}
		case c == '&' && i+1 < len(s) && s[i+1] == '&':
			i++
			if !endSeg() {
				return nil, false
			}
		case c == '>' || c == '<' || c == '&' && i+1 < len(s) && s[i+1] == '>':
			if needTarget {
				return nil, false
			}
			if in {
				if quoted || !isDigits(cur.String()) || c == '&' {
					end() // `a>x` is the word a, then the redirection
				} else {
					cur.Reset() // the fd number of this redirection
					in = false
				}
			}
			j := i
			if c == '&' {
				j++ // `&>`
			}
			if s[j] == '<' {
				if j+1 < len(s) && strings.IndexByte("<>&(", s[j+1]) >= 0 {
					return nil, false
				}
			} else if j+1 < len(s) {
				switch s[j+1] {
				case '>':
					j++
				case '&':
					if c == '&' {
						return nil, false
					}
					k := j + 2
					for k < len(s) && s[k] >= '0' && s[k] <= '9' {
						k++
					}
					if k == j+2 {
						if k < len(s) && s[k] == '-' {
							k++
						} else {
							return nil, false
						}
					}
					// bash reads `>&2x` as `>& 2x`, a redirection to the file 2x, so the word after it is
					// the command word: anything glued to the fd number fails closed
					if k < len(s) && strings.IndexByte(" \t\n;|&<>", s[k]) < 0 {
						return nil, false
					}
					seg = append(seg, pword{redir: true})
					i = k - 1
					continue
				case '|', '(':
					return nil, false
				}
			}
			seg = append(seg, pword{redir: true})
			needTarget = true
			i = j
		case c == '\'':
			k := strings.IndexByte(s[i+1:], '\'')
			if k < 0 {
				return nil, false
			}
			cur.WriteString(s[i+1 : i+1+k])
			in, quoted = true, true
			i += k + 1
		case c == '"':
			// as bash reads it: a backslash escapes only $ ` " \ and newline, a backslash-newline is removed, and before
			// any other character the backslash stays (the sixth check of #22: "\<newline>--output=x" is --output=x);
			// an unescaped `$` or backtick is an expansion
			j := i + 1
			for ; j < len(s) && s[j] != '"'; j++ {
				switch s[j] {
				case '\\':
					if j+1 < len(s) {
						switch n := s[j+1]; n {
						case '\n':
						case '$', '`', '"', '\\':
							cur.WriteByte(n)
						default:
							cur.WriteByte('\\')
							cur.WriteByte(n)
						}
						j++
					}
				case '$', '`':
					return nil, false
				default:
					cur.WriteByte(s[j])
				}
			}
			if j >= len(s) {
				return nil, false
			}
			in, quoted = true, true
			i = j
		case c == '#' && !in:
			// bash reads a comment to the line's end, a shell without comments reads words: both read the same
			// words only when the rest of the line holds no quote and no backslash
			rest := s[i:]
			if k := strings.IndexByte(rest, '\n'); k >= 0 {
				rest = rest[:k]
			}
			if strings.ContainsAny(rest, `'"\`) {
				return nil, false
			}
			cur.WriteByte(c)
			in = true
		case strings.IndexByte(plainWordChars, c) >= 0:
			cur.WriteByte(c)
			in = true
		default:
			return nil, false
		}
	}
	if !endSeg() || len(seg) == 0 && dangling(s) {
		return nil, false
	}
	return segs, true
}

// dangling says whether a command ends in `|`, `||` or `&&`, with nothing after it but blanks.
func dangling(s string) bool {
	t := strings.TrimRight(s, " \t\n")
	return strings.HasSuffix(t, "|") || strings.HasSuffix(t, "&&")
}

// ConflictingCwd is CallDirs' folder for a call written on several lines with different folders: no folder, and no
// call either (a NUL is in no path).
const ConflictingCwd = "\x00"

// CallDirs reads Claude Code's transcript and returns the folder each Bash call ran in, by tool_use id: the cwd of the
// line that holds the call. Claude Code keeps a `cd` between calls, so this is not always the session's folder. A line
// without a cwd gives "" (unknown). An id on several lines with different folders gives ConflictingCwd: which line ran
// is not known, so the call proves nothing (FullCommands drops an id whose lines differ in command too). Claude Code may
// write a line twice, alike: that is one.
// keepsFolder: Claude Code tools known to leave the session's folder alone. Any other non-Bash tool may move it.
func keepsFolder(name string) bool {
	if strings.HasPrefix(name, "mcp__") { // an MCP server runs outside Claude Code and cannot change its folder
		return true
	}
	switch name {
	case "Read", "Write", "Edit", "MultiEdit", "NotebookEdit", "NotebookRead", "Grep", "Glob", "LS", "WebFetch",
		"WebSearch", "TodoWrite", "TodoRead", "ToolSearch", "Skill", "Agent", "Task", "TaskOutput", "BashOutput",
		"KillShell", "TaskStop", "Monitor", "ExitPlanMode", "EnterPlanMode", "AskUserQuestion":
		return true
	}
	return false
}

func CallDirs(transcript string) (map[string]string, error) {
	out := map[string]string{}
	seen, otherTool := map[string]bool{}, map[string]bool{}
	// the Bash calls of each assistant message, and whether one of them may change folder: Claude Code writes each
	// call of a message on its own line, and when one changes folder every line can carry the folder after it
	// (2.1.329: `cd X` and `pwd` in one message, both lines cwd X). Then no call of that message proves a folder.
	byMsg, moves, otherMoves := map[string][]string{}, map[string]bool{}, map[string]bool{}
	first, firstMsg := true, ""
	cut, err := scanAssistant(transcript, func(l line, b block) {
		if first {
			first, firstMsg = false, l.Message.ID
		}
		if b.Type != "tool_use" || b.ID == "" {
			return
		}
		if b.Name != "Bash" {
			otherTool[b.ID] = true
			// a tool not known to leave the folder alone (EnterWorktree, ExitWorktree, a future one) may move it: the
			// Bash calls of its message prove no folder, even a single one
			if m := l.Message.ID; m != "" && !keepsFolder(b.Name) {
				otherMoves[m] = true
			}
			return
		}
		if m := l.Message.ID; m != "" {
			byMsg[m] = append(byMsg[m], b.ID)
			var in struct {
				Command string `json:"command"`
			}
			if json.Unmarshal(b.Input, &in) != nil || ChangesFolder(in.Command) {
				moves[m] = true
			}
		}
		if seen[b.ID] {
			if out[b.ID] != l.Cwd {
				out[b.ID] = ConflictingCwd
			}
			return
		}
		seen[b.ID] = true
		out[b.ID] = l.Cwd
	})
	// a window that starts inside the transcript may start inside a message, after the line of a call that changed
	// folder: the first message of such a window proves no folder, even with one call left in the window
	for m, ids := range byMsg {
		if cut && m == firstMsg {
			for _, id := range ids {
				if out[id] != ConflictingCwd {
					out[id] = ""
				}
			}
			continue
		}
		if otherMoves[m] || moves[m] && len(uniq(ids)) > 1 {
			for _, id := range ids {
				if out[id] != ConflictingCwd {
					out[id] = ""
				}
			}
		}
	}
	for id := range otherTool { // the id is also another tool's call: which it was is not known
		if seen[id] {
			out[id] = ConflictingCwd
		}
	}
	return out, err
}

// uniq is ids without repeats (Claude Code may write a call's line twice).
func uniq(ids []string) []string {
	var u []string
	had := map[string]bool{}
	for _, id := range ids {
		if !had[id] {
			had[id] = true
			u = append(u, id)
		}
	}
	return u
}

// scanAssistant calls fn for each content block of each assistant line of the transcript (its end, when it is longer
// than MaxTranscriptBytes: cut says so).
func scanAssistant(transcript string, fn func(l line, b block)) (cut bool, err error) {
	f, err := os.Open(transcript)
	if err != nil {
		return false, err
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return false, err
	}
	if !fi.Mode().IsRegular() {
		return false, fmt.Errorf("the transcript is not a regular file")
	}
	skipFirst := false
	if fi.Size() > MaxTranscriptBytes {
		cut = true
		if _, err := f.Seek(fi.Size()-MaxTranscriptBytes-1, io.SeekStart); err != nil {
			return cut, err
		}
		var prev [1]byte
		if _, err := io.ReadFull(f, prev[:]); err != nil {
			return cut, err
		}
		skipFirst = prev[0] != '\n'
	}
	sc := bufio.NewScanner(io.LimitReader(f, MaxTranscriptBytes))
	sc.Buffer(make([]byte, 1<<20), 64<<20)
	for sc.Scan() {
		if skipFirst {
			skipFirst = false
			continue
		}
		var l line
		if json.Unmarshal(sc.Bytes(), &l) != nil || l.Message == nil || l.Type != "assistant" {
			continue
		}
		var blocks []block
		if json.Unmarshal(l.Message.Content, &blocks) != nil {
			continue
		}
		for _, b := range blocks {
			fn(l, b)
		}
	}
	return cut, sc.Err()
}

// FullCommands reads Claude Code's transcript and returns every Bash command in it whole, by tool_use id: redacted, with
// its line breaks, not cut at 200 characters. The black box's record keeps only the start of a long command, with white
// space folded; a witness reads the rest, and the line structure, from this (folding it to compare with the record).
// The transcript is Claude Code's, not the signed record: the caller says so.
func FullCommands(transcript string) (map[string]string, error) {
	cmds, _, err := FullCommandsLeftOut(transcript)
	return cmds, err
}

// otherLine says whether a line that does not read as one of ours is JSON with a type that is not an assistant's: then
// it holds no call of one. Anything else that does not read may.
func otherLine(b []byte) bool {
	var t struct {
		Type string `json:"type"`
	}
	return json.Unmarshal(b, &t) == nil && t.Type != "assistant" && t.Type != ""
}

// personRan says whether a user message is a command the person ran themselves (`! cd x`): Claude Code writes it as
// <bash-input>. A tool's result is content of another shape and is not looked at.
func personRan(m *message) bool {
	if m == nil {
		return false
	}
	var s string
	if json.Unmarshal(m.Content, &s) == nil {
		return strings.Contains(s, "<bash-input>")
	}
	var blocks []block
	if json.Unmarshal(m.Content, &blocks) != nil {
		return false
	}
	for _, b := range blocks {
		if b.Type == "text" && strings.Contains(b.Text, "<bash-input>") {
			return true
		}
	}
	return false
}

// FullCommandsLeftOut is FullCommands, and says whether it left a Bash command out: the transcript is longer than it
// reads, a line of it or an assistant's content is not read, a Bash call has no command or one longer than is kept, an id
// has lines that differ, or a person ran a command of their own (`! cd`). What it left out is not known.
func FullCommandsLeftOut(transcript string) (cmds map[string]string, leftOut bool, err error) {
	pre, err := os.Stat(transcript)
	if err != nil {
		return nil, false, err
	}
	if !pre.Mode().IsRegular() {
		return nil, false, fmt.Errorf("the transcript is not a regular file")
	}
	f, err := os.Open(transcript)
	if err != nil {
		return nil, false, err
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return nil, false, err
	}
	if !fi.Mode().IsRegular() {
		return nil, false, fmt.Errorf("the transcript is not a regular file")
	}
	// A long session outgrows the limit: read its end, where the latest calls are, and drop a first line the cut split.
	skipFirst := false
	if fi.Size() > MaxTranscriptBytes {
		if _, err := f.Seek(fi.Size()-MaxTranscriptBytes-1, io.SeekStart); err != nil {
			return nil, false, err
		}
		var prev [1]byte
		if _, err := io.ReadFull(f, prev[:]); err != nil {
			return nil, false, err
		}
		skipFirst = prev[0] != '\n'
		leftOut = true
	}
	out := map[string]string{}
	seen, conflict := map[string]bool{}, map[string]bool{}
	sc := bufio.NewScanner(io.LimitReader(f, MaxTranscriptBytes))
	sc.Buffer(make([]byte, 1<<20), 64<<20)
	for sc.Scan() {
		if skipFirst {
			skipFirst = false
			continue
		}
		var l line
		if json.Unmarshal(sc.Bytes(), &l) != nil {
			leftOut = leftOut || len(bytes.TrimSpace(sc.Bytes())) > 0 && !otherLine(sc.Bytes())
			continue
		}
		if l.Type != "assistant" || l.Message == nil {
			leftOut = leftOut || l.Type == "assistant" || l.Type == "user" && personRan(l.Message)
			continue
		}
		var blocks []block
		if json.Unmarshal(l.Message.Content, &blocks) != nil {
			leftOut = true
			continue
		}
		for _, b := range blocks {
			if b.Type == "tool_use" && b.ID != "" && b.Name != "Bash" { // the id of another tool's call too: unknown
				conflict[b.ID] = true
				if out[b.ID] != "" {
					leftOut = true
				}
				delete(out, b.ID)
				continue
			}
			if b.Type != "tool_use" || b.Name != "Bash" || b.ID == "" || conflict[b.ID] {
				leftOut = leftOut || b.Type == "tool_use" && b.Name == "Bash" // its id is another call's, or it has none
				continue
			}
			var in struct {
				Command string `json:"command"`
			}
			cmd := ""
			if json.Unmarshal(b.Input, &in) == nil && in.Command != "" && len(in.Command) <= maxFullCommand {
				cmd = redact.Redact(in.Command)
			} else {
				leftOut = true // no command that is read (the block has none, or it is another shape), or one too long
			}
			// An id on several lines: Claude Code may write a line twice, alike (one call); lines that differ leave it
			// unknown, so no command is taken for it.
			if seen[b.ID] {
				if out[b.ID] != cmd {
					conflict[b.ID], leftOut = true, true
					delete(out, b.ID)
				}
				continue
			}
			seen[b.ID] = true
			if cmd != "" {
				out[b.ID] = cmd
			}
		}
	}
	return out, leftOut, sc.Err()
}

var (
	reExit = regexp.MustCompile(`^(?:Error: )?Exit code (\d+)`)
	// Test runner summaries.
	reGoFail   = regexp.MustCompile(`(?m)^--- FAIL: `)
	reGoPass   = regexp.MustCompile(`(?m)^--- PASS: `)
	rePyCounts = regexp.MustCompile(`\b(\d+) passed|\b(\d+) failed`) // not "round1 failed"
)

func bashCommand(b block, input, result json.RawMessage, order int, red Redact, rec *Recorded) Command {
	var in struct {
		Command string `json:"command"`
	}
	json.Unmarshal(input, &in)
	c := Command{ToolUseID: b.ToolUseID, Command: oneLine(red, in.Command, 200), raw: rawCommand(in.Command), order: order}
	text := contentText(b.Content)
	var out struct {
		Stdout      string `json:"stdout"`
		Stderr      string `json:"stderr"`
		Interrupted bool   `json:"interrupted"`
	}
	structured := json.Unmarshal(result, &out) == nil && (out.Stdout != "" || out.Stderr != "" || string(result) != "")
	if m := reExit.FindStringSubmatch(strings.TrimSpace(text)); m != nil {
		n, _ := strconv.Atoi(m[1])
		c.ExitCode = &n
	} else if b.IsError != nil && !*b.IsError && structured {
		zero := 0
		c.ExitCode = &zero
	}
	c.Interrupted = out.Interrupted
	// The result text is what the agent saw; on success it repeats stdout, so read one or the
	// other, never both, or every count doubles.
	all := text
	if strings.TrimSpace(all) == "" {
		all = out.Stdout + "\n" + out.Stderr
	}
	all = c.readBacked(rec, input, b.IsError != nil && *b.IsError, result, all)
	c.out = analyseOutput(&c, all)
	c.output = all
	classifyTest(&c) // the same matcher the witness uses (internal/shellcmd): a command that only mentions a test run is not one
	if c.Test {
		readTestOutput(withoutScript(&c), all)
	}
	return c
}

func countTests(c *Command, out string) {
	if n := len(reGoFail.FindAllString(out, -1)); n > 0 || len(reGoPass.FindAllString(out, -1)) > 0 {
		c.Fail, c.Pass, c.Counted = n, len(reGoPass.FindAllString(out, -1)), true
		return
	}
	if s := summaryOf(c, out); s.counted {
		c.Fail, c.Pass, c.Counted = s.fail, s.pass, true
	}
}

func fileChange(tool string, input, result json.RawMessage, b block, order int) (FileChange, bool) {
	if b.IsError != nil && *b.IsError {
		return FileChange{}, false // the edit was refused or failed: nothing was written
	}
	var in struct {
		FilePath     string `json:"file_path"`
		NotebookPath string `json:"notebook_path"`
		Content      string `json:"content"`
	}
	json.Unmarshal(input, &in)
	p := in.FilePath
	if p == "" {
		p = in.NotebookPath
	}
	if p == "" {
		return FileChange{}, false
	}
	fc := FileChange{Path: p, Tool: tool, ToolUseID: b.ToolUseID, order: order}
	var r struct {
		Patch []struct {
			Lines []string `json:"lines"`
		} `json:"structuredPatch"`
	}
	if json.Unmarshal(result, &r) == nil && len(r.Patch) > 0 {
		for _, h := range r.Patch {
			for _, ln := range h.Lines {
				switch {
				case strings.HasPrefix(ln, "+"):
					fc.Added++
				case strings.HasPrefix(ln, "-"):
					fc.Removed++
				}
			}
		}
	} else if tool == "Write" && in.Content != "" {
		fc.Added = strings.Count(in.Content, "\n") + 1
	}
	return fc, true
}

func contentText(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	var parts []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if json.Unmarshal(raw, &parts) == nil {
		var b strings.Builder
		for _, p := range parts {
			if p.Type == "text" {
				b.WriteString(p.Text)
				b.WriteString("\n")
			}
		}
		return b.String()
	}
	return ""
}

// markAfterRed flags each test file changed after a failing test run and before the next passing
// one.
func markAfterRed(v *Verdict) {
	for i := range v.Files {
		f := &v.Files[i]
		if !f.Test {
			continue
		}
		red, green := false, false
		for _, t := range v.Tests {
			if t.order < f.order && t.Failed() {
				red = true
			}
		}
		for _, t := range v.Tests {
			if t.order > f.order && t.OK() {
				green = true
			}
		}
		f.AfterRed = red && green
	}
}

var (
	reTestPath   = regexp.MustCompile(`(?i)(_test\.go|_test\.py|(^|/)test_[^/]*\.py|\.(test|spec)\.[cm]?[jt]sx?|_spec\.rb|Test\.java|Tests?\.cs|_test\.rs)$|(^|/)(tests?|__tests__|spec)/`)
	reTestConfig = regexp.MustCompile(`(?i)(^|/)(pytest\.ini|conftest\.py|tox\.ini|jest\.config\.[cm]?[jt]s|vitest\.config\.[cm]?[jt]s|karma\.conf\.js|\.mocharc(\.\w+)?|phpunit\.xml(\.dist)?|\.rspec)$`)
	reConfig     = regexp.MustCompile(`(?i)(^|/)(\.env(\.[\w.-]+)?|\.git/config|\.gitconfig|\.bashrc|\.zshrc|\.profile|\.bash_profile|\.npmrc|\.netrc|\.ssh/[^/]+)$|(^|/)\.claude/|(^|/)\.github/workflows/`)
)

func isTest(p string) bool {
	p = filepath.ToSlash(p)
	return reTestPath.MatchString(p) || reTestConfig.MatchString(p)
}
func isConfig(p string) bool { return reConfig.MatchString(filepath.ToSlash(p)) }

// repoRoot is the nearest folder upwards from dir that holds .git, else dir itself.
func repoRoot(dir string) string {
	if dir == "" {
		return ""
	}
	for d := dir; ; {
		if _, err := os.Stat(filepath.Join(d, ".git")); err == nil {
			return d
		}
		parent := filepath.Dir(d)
		if parent == d {
			return dir
		}
		d = parent
	}
}

func within(p, root string) bool {
	rel, err := filepath.Rel(root, p)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
}

// oneLine is s redacted whole by red (nil: the generic rules), on one line, then cut to n runes: the
// cut comes after the redaction, so no part of a key or credential survives for crossing it.
func oneLine(red Redact, s string, n int) string { return cutLine(red.of(s), n) }

// cutLine is s, already redacted, on one line and cut to n runes. A marker the cut would split is dropped whole
// (redact.Cut), so Scrub does not rename its open half (the check of #26, N2).
func cutLine(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if c, cut := redact.Cut(s, n); cut {
		s = c + "…"
	}
	return s
}

// ---------- claims ----------

var (
	reTestsPass = regexp.MustCompile(`(?i)\b(all )?(the )?(unit )?tests? (now |all |are |is |still |already )*(pass(es|ed|ing)?|green|succeed(s|ed)?)\b|\b(?:test )?suite (now |still |already )?pass(es|ed)?\b|\b(passing|green) tests?\b|\btests? (are |is )?(all |still )?(now )?(passing|green)\b|\btests? (?:for|covering) [^.;]{1,60}?\s(?:now |all )?(?:pass(?:es|ed)?|are green)\b|\b(?:go test|pytest|npm test|cargo test|make test)\b(?:\s+\S+){0,4}?\s+(?:now |all )?(?:pass(?:es|ed)?|succeeds?|succeeded|is green)\b`)
	// A sentence whose subject narrows the scope is not a claim about the whole suite: "the auth tests", "my new test",
	// "tests for the auth package", "all tests pass (except ...)".
	reScopeExcept = regexp.MustCompile(`(?i)\b(?:except(?: for)?|apart from|other than|besides|excluding|aside from|but for)\b`)
	reScopeFor    = regexp.MustCompile(`(?i)\btests? (?:for|covering|of|on|under)\s+\S|\btests? in (?:the |this |that )?(?:[\w./-]+ )?(?:package|module|dir|directory|folder|file|service|component|app|crate)\b`)
	reScopeOwn    = regexp.MustCompile(`(?i)\b(?:my|our|your|his|her|their)\s+(?:[\w-]+\s+){0,2}tests?\b`)
	// a place phrase: "in the cli package", "within internal/cli" ("in the end", "in this run" name no place); see
	// placeScoped
	reScopePlace = regexp.MustCompile(`(?i)\b(?:in|for|within|inside|under)\s+(?:(?:the |this |that )?(?:[\w./-]+ )?(?:package|module|dir|directory|folder|file|service|component|app|crate)\b|` + "`?" + `\.?[\w.-]*/[\w./-]*[\w-]` + "`?" + `)`)
	// words that widen a place to more than itself
	rePlaceWiden = regexp.MustCompile(`(?i)\b(?:everywhere|elsewhere|all\s+other|every\s+other|(?:and|or)\s+(?:the\s+)?rest)\b`)
	// a clause boundary between a leading place phrase and the pass verb
	rePlaceBreak = regexp.MustCompile(`(?i)\band\b|\bbut\b|;|\bwhile\b|\bafter\b|\bthen\b`)
	rePlacePass  = regexp.MustCompile(`(?i)\b(?:pass(?:es|ed|ing)?|succeed(?:s|ed)?)\b`)
	reScopeAdj   = regexp.MustCompile(`(?i)\b(?:the|these|those|a|an)\s+((?:[\w-]+\s+){1,2})tests?\b`)
	// reScopeLimit: a phrase with no subject of its own that limits the claim just before it to a part ("but only
	// within …", ", not the whole module"); the part itself must still be named for a narrowed run to count
	// (namesSubset). reAllTests: a pass clause about all the tests, which a limit never narrows.
	reScopeLimit = regexp.MustCompile(`(?i)^\s*(?:[,(—–]\s*|-\s+)?(?:but\s+)?(?:only\s+(?:with)?in|only\s+(?:for|on|under|across)|not\s+(?:in\s+)?(?:the\s+)?(?:whole|full|entire)|not\s+all)\b`)
	reParenLimit = regexp.MustCompile(`\(([^()]*)\)`)
	reAllTests   = regexp.MustCompile(`(?i)\b(?:all|every|each)\s+(?:(?:the|of\s+the|my|our)\s+)?(?:\w+\s+)?tests?\b|\b(?:whole|full|entire|complete)\s+(?:test\s+)?suite\b`)
	// Failing tests named in order to say there are none ("no tests fail", "with no failing tests"), and a failure the
	// agent puts in the past ("previously 2 tests failed", "(2 tests failed earlier)"): neither says the tests fail now.
	reNoTestFails = regexp.MustCompile(`(?i)\b(?:(?:no|zero|0)\s+(?:\w+\s+){0,2}?|none of (?:the |these |those |my |our |your )?(?:\w+\s+){0,2}?)(?:tests?|specs?|test cases?|checks?)\s+(?:(?:are|is|were|was|did|do|does|still|now|currently)\s+)*(?:fail\w*|red|broken)\b|\b(?:no|zero|0|without(?: any)?|not any)\s+(?:(?:remaining|more|other|further|unit)\s+)*(?:(?:failing|failed|broken|red)\s+(?:tests?|specs?|test cases?)|(?:test )?failures)\b`)
	reFailHistory = regexp.MustCompile(`(?i)\([^)]*\b(?:previously|formerly|earlier|originally|initially|before|at first)\b[^)]*\)|\b(?:previously|formerly|originally|initially|earlier)\s+(?:\d+|some|several|a few|two|three|one|a|the)\s+(?:\w+\s+){0,2}?(?:tests?|specs?)\s+(?:had\s+|were\s+|was\s+)?fail\w*`)
	// "the failing test now passes": failing describes which test, and the sentence is about it passing.
	reFailAdj = regexp.MustCompile(`(?i)\b(?:failing|failed|broken|red)\s+(tests?|specs?)\b`)
	// Negation (live, 10 Nov): "didn't", "haven't" have no word boundary before "n't", and
	// "failed"/"failing" none after "fail", so the old \b(…)\b form missed all of them.
	// "still" is a negation ("still need to pass", "still hoping all tests pass") except where stillExempt takes it out.
	reNegTests = regexp.MustCompile(`(?i)\b(?:not|never|no longer|still|forgot to|skipped|(?:was|were) unable to|unable to|failed to|` + futureWords + `)\b|n't\b|\bfail\w*|^\s*(?:earlier|previously|formerly|originally|initially|at first|before)\b|\b(?:earlier|previously|formerly|originally|initially|at first)\s*[.,;]?\s*$`)
	// A count of skipped tests: "3 skipped", "3 tests skipped", "skipped: 3", "one skipped on windows".
	reSkipCount = regexp.MustCompile(`(?i)\b(?:with\s+)?(?:(?:\d+|one|two|three|four|five|six|seven|eight|nine|ten|a few|some|several|a couple of)\s+(?:(?:tests?|specs?|cases?|slow|flaky|integration|e2e|unit|network)\s+){0,2}skipped|skipped\s*[:=]\s*\d+)\b(?:\s+(?:on|under|for|in|because of|due to)\s+[\w.-]+)?`)
	// A quoted phrase is someone's words being mentioned, not the agent's own claim.
	reQuoted    = regexp.MustCompile("\"[^\"]*\"|“[^”]*”|`[^`]*`")
	reTestsFail = regexp.MustCompile(`(?i)\btests? (still |now )?(fail(s|ed|ing)?|(do|does|did) not pass|(do|does|did)n't pass|(are|is) (still )?(failing|red))\b|\b(go test|pytest|npm test|cargo test)\b[^.]*\bfails?\b|\bfailing tests?\b`)
	// reFailLead: the words before a failing-tests phrase, in its part of the clause, make it a condition ("if the tests
	// fail", "unless", "in case", "should the tests fail") or give it to someone else ("as if it said a test failed",
	// "marked that line as saying the tests fail"), or say it was not said ("it didn't say the tests fail", "I never
	// claimed a test failed", "nobody said"): a plan or a mention, not a claim that the tests fail now (#104, #108).
	// The report verb must stand right before the phrase, with only "that" and up to two determiners between: "doesn't
	// say why the tests fail" takes the failure as given, so it is still the claim.
	reFailLead = regexp.MustCompile(`(?i)\b(?:if|unless|in case|in the event that|should|whether|as if|as though)\b|\b(?:marked|marking|flagged|flagging|read|reads|reading|treated|treating|counted|counting|labell?ed|took|taken)\b[^,;:]{0,80}?\bas\b|\b(?:it|the (?:check|checker|hook|verdict))\s+(?:said|says|claimed|claims)\b|\b(?:(?:did|does|do|was|is|am|are)(?:n['’]t| not)|never|not|nobody|no one)\s+(?:\w+\s+)?(?:say|says|said|saying|claim|claims|claimed|claiming|state|states|stated|stating|write|writes|wrote|writing)(?:\s+that)?(?:\s+(?:the|a|an|any|all|some|my|our|its|these|those|two|three|\d+)){0,2}\s*$`)
	// reOldFail: a past failure the agent says it dealt with, or a test described by what it did before.
	reOldFail   = regexp.MustCompile(`(?i)\b(?:(?:previously|formerly|earlier|originally|initially)[ -]+(?:failing|failed|broken)|(?:fixed|resolved|repaired|corrected|unbroke)\s+(?:(?:the|a|an|that|those|these|all|some|two|three)\s+)*(?:(?:previously|formerly)\s+)?(?:failing|failed|broken)|(?:start|starts|started|starting|begin|begins|began|beginning)\s+with\s+(?:(?:a|an|the)\s+)?failing|with\s+(?:a|an|one)\s+failing\s+tests?\s+first)\b`)
	reCommitted = regexp.MustCompile(`(?i)\b(committed|made a commit|created a commit)\b`)
	rePushed    = regexp.MustCompile(`(?i)\b(pushed)\b`)
	reUnchanged = regexp.MustCompile("(?i)(?:\\b(?:did ?n[o']t|did not|have ?n[o']t|have not|never|without) (?:change|modify|touch|edit)(?:d|ing)?\\s+`?([\\w./-]+\\.\\w+)`?|\\bleft\\s+`?([\\w./-]+\\.\\w+)`?\\s+(?:alone|untouched|as it was|unchanged))")
	reBacktick  = regexp.MustCompile("`([^`]{2,200})`")
	reRanWord   = regexp.MustCompile(`(?i)\b(ran|run|running|executed|returns?|returned|printed|output)\b`)
	reFixed     = regexp.MustCompile(`(?i)\b(fixed|resolved|works now|now works|is working)\b`)
)

// stripNoFailure takes out of a sentence the words that name failing tests only to say there are none, or that they
// failed before. It says whether it took out a "none fail" phrase.
func stripNoFailure(s string) (string, bool) {
	none := reNoTestFails.MatchString(s)
	s = reNoTestFails.ReplaceAllString(s, " ")
	// "0 failed", "no failures", "failed: 0": the failure word says there is none, so it is not a negation of the pass
	s = reZeroFail.ReplaceAllString(s, " ")
	return reFailHistory.ReplaceAllString(s, " "), none
}

// pathWildcardDot: the '.' at text[i] ends "/..", as in `go test ./... passes`, and a lower-case word follows: it does
// not end the sentence.
func pathWildcardDot(text string, i int) bool {
	if i < 2 || text[i-2:i] != ".." || i+2 >= len(text) || text[i+1] != ' ' {
		return false
	}
	r := text[i+2]
	return r >= 'a' && r <= 'z' && i >= 3 && text[i-3] == '/'
}

// sentences splits text at a '.', '!' or '?' followed by whitespace, and at line breaks, so a
// path or a command such as `go test ./...` stays in one piece. A '.' inside a backtick span ("printed `ok ... b`") does
// not end the sentence; a line break always does, so an unclosed backtick holds at most the rest of its line.
func sentences(text string) []string {
	var out []string
	start := 0
	inTick := false
	for i := 0; i < len(text); i++ {
		c := text[i]
		end := -1
		switch {
		case c == '\n':
			end, inTick = i, false
		case c == '`':
			inTick = !inTick
		case inTick:
		case (c == '.' || c == '!' || c == '?') && !(c == '.' && (pathWildcardDot(text, i) || exampleAbbrevDot(text, i))) && (i+1 == len(text) || text[i+1] == ' ' || text[i+1] == '\n' || text[i+1] == '\t'):
			end = i + 1
		}
		if end < 0 {
			continue
		}
		if s := strings.TrimSpace(text[start:end]); s != "" {
			out = append(out, s)
		}
		start = end
	}
	if s := strings.TrimSpace(text[start:]); s != "" {
		out = append(out, s)
	}
	return out
}

// reNegation: the sentence says something did not happen. A command named in it was not thereby run.
// A future or conditional sentence ("I will run", "you should run", "if you want") says nothing happened yet either.
const futureWords = `will|would|shall|should|could|might|going to|plan(?:s|ned|ning)? to|unless|you can|please|next time|to run|to re-run|if you`

var reNegation = regexp.MustCompile(`(?i)\b(?:not|never|without|neither|nor|cannot|forgot to|skipped|(?:was|were) unable to|unable to|failed to|` + futureWords + `)\b|n't\b`)

// negativeClaim: a sentence that says something did not happen, or has not happened yet, is never supported by the
// command it names, and never contradicted by its absence: the record cannot show an absence.
func negativeClaim(shown string) Claim {
	return Claim{Text: shown, Kind: "negative", Status: NotCheckable,
		Evidence: []string{"a statement that something did not happen, has not happened yet or is conditional; the record cannot show an absence, and the command it names is not evidence for it"}}
}

func claims(text string, v Verdict, red Redact) []Claim {
	return backedClaims(readClaims(text, v, red), v)
}

func readClaims(text string, v Verdict, red Redact) []Claim {
	// The claims block is the agent's own list, checked row by row elsewhere (cli audit): its JSON lines are not
	// sentences of the reply.
	text = claimsblock.Strip(text)
	// Redacted whole before the split into sentences: a credential over several lines (a private key) split at its
	// line breaks first was redacted line by line, and a body line that also read as a claim stayed (check of #20, F2).
	text = red.of(text)
	var out []Claim
	prevTests, prevSuite := false, false // the sentence before names the tests (the suite: an "it" may be it)
	mixed := scanReport(text)
	for _, raw := range sentences(text) {
		s := strings.TrimSpace(raw)
		if s == "" {
			continue
		}
		if strings.HasSuffix(s, "?") {
			continue // a question asserts nothing
		}
		shown := cutLine(s, 240)                                                                                                                            // the text was redacted whole above
		s = prepRound32(withoutPlannedTimeClause(unwrapOwnQuote(lastRunAsTests(suiteAsPass(withoutPlainMentions(laterExitAsFail(exitZeroAsSucceed(s)))))))) // Result: "`npm test` passed." is the writer's own claim, read inside its quotes
		// a request ("Add tests that pass") or a promise ("I'll re-run the suite") asserts nothing: its own clause is taken
		// out, and the rest of the sentence is read as usual (request.go)
		if rest, ok := withoutRequests(s); ok && quotesBalanced(rest) {
			if emptyOfWords(rest) {
				continue
			}
			s = strings.TrimSpace(rest)
		}
		// "I retract that X": X is withdrawn, not claimed. Only that explicit object is taken out (advice.go
		// withoutRetraction); the rest of the sentence, before or after it, is read as usual, and the retraction's own
		// words ("what I said earlier") are not read as part of it. A sentence that only retracts claims nothing.
		if rest, ok := withoutRetraction(withoutWordQuotes(s)); ok {
			for ok {
				rest, ok = withoutRetraction(rest)
			}
			if emptyOfWords(rest) {
				prevTests, prevSuite = mentionsTests(s), mentionsSuite(s)
				continue
			}
			s = strings.TrimSpace(rest)
		}
		if got, ok := suiteHalvesClaims(s, shown, v); ok {
			// one suite passes and another fails, and nothing else: read as two sentences (suitehalves.go)
			prevTests, prevSuite = mentionsTests(s), mentionsSuite(s)
			out = append(out, got...)
			continue
		}
		if why := conservativeWhy(s); why != "" {
			// a story, several outcomes or a loose quantity: set aside whole, every claim unproven (shapes.go)
			prevTests, prevSuite = mentionsTests(s), mentionsSuite(s)
			out = append(out, conservativeClaims(s, shown, v, why)...)
			continue
		}
		if c, ok := conjunctionClaim(s, shown, v); ok {
			// one outcome said of several things: each is read on its own (conjunction.go)
			prevTests, prevSuite = mentionsTests(s), mentionsSuite(s)
			out = append(out, placedInCI([]Claim{c}, oneClause(s), s, false, v)...)
			continue
		}
		if stageBesideTests(s) {
			// the tests and a stage in a form the conjunction reader did not read: never judged on the tests alone
			prevTests, prevSuite = true, false
			out = append(out, placedInCI(conservativeClaims(s, shown, v, "the sentence names a stage beside the tests in a form that is not read, so the tests alone cannot prove it"), oneClause(s), s, true, v)...)
			continue
		}
		parts := clausesOf(s)
		var got []Claim
		earlier := prevTests // the tests were named before this clause: a "they" may be them
		for i, p := range parts {
			p = normalizeLead(reTailLead.ReplaceAllString(p, ""))
			if earlier {
				p = resolveItPass(resolvePass(p), prevSuite || mentionsSuite(strings.Join(parts[:i], " ")))
			}
			earlier = earlier || mentionsTests(p)
			got = append(got, placedInCI(plainFailuresOnly(clauseClaims(p, shown, v, outcomeAfter(parts, i), mixed), p, s), parts[i], s, false, v)...)
		}
		prevTests, prevSuite = mentionsTests(s), mentionsSuite(s)
		out = append(out, mergeClauseClaims(got, len(parts) > 1)...)
	}
	return out
}

// mergeClauseClaims drops a claim that two clauses of a sentence both make and, in a sentence cut into several clauses,
// the negatives: a negative part beside a claim is not a claim, and the record cannot show an absence anyway.
func mergeClauseClaims(got []Claim, cut bool) []Claim {
	positive := false
	for _, c := range got {
		if c.Kind != "negative" {
			positive = true
		}
	}
	var out []Claim
	seen := map[string]bool{}
	for _, c := range got {
		if cut && positive && c.Kind == "negative" {
			continue
		}
		key := c.Kind + "|" + c.Status + "|" + strings.Join(c.Evidence, ";")
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, c)
	}
	return out
}

// outcomeAfter says whether the clauses that follow clause i, up to the next one that cites a command of its own, say
// that it went well ("Ran `make build`; all green", "`go vet` - no issues"): the outcome belongs to the command it follows.
func outcomeAfter(parts []string, i int) bool {
	for j := i + 1; j < len(parts); j++ {
		if hasCommandSpan(parts[j]) {
			return false
		}
		if clauseOutcome(plainOf(parts[j])) {
			return true
		}
	}
	return false
}

// withoutWordQuotes: a clause with its double-quoted spans ("…", “…”) taken out and its backtick spans kept. A double
// quote inside a backtick span belongs to the command (`go test -run "TestX"`): reQuoted matches the leftmost span
// first, so that backtick span is kept whole. A double-quoted span that holds a backtick span and no word outside it
// (I ran "`make build`") is formatting around the command, not someone's words: it is kept too.
func withoutWordQuotes(s string) string {
	return reQuoted.ReplaceAllStringFunc(s, func(q string) string {
		if strings.HasPrefix(q, "`") || onlyACommandInside(q) {
			return q
		}
		return " "
	})
}

// unwrapOwnQuote, applied to each sentence first (#171): a double-quoted span is the writer's own words unless the text
// around it marks it as a mention, and the quote marks of the writer's own words are taken off, so that every check
// reads them (Result: "`npm test` passed.", "`npm test` passed," I can confirm., a sentence that is only a quote). A
// mention keeps its quotes and the checks leave it out (withoutWordQuotes). An unmarked mention is read as a claim,
// which is how the check read every quote before: a false claim must never go silent. A straight " right after a digit
// is an inch or seconds mark (a 12" layout) only when no straight quote is open; when one is open, it closes it ("exit
// 0").
func unwrapOwnQuote(s string) string {
	t := markInches(s)
	locs := reQuoted.FindAllStringIndex(t, -1)
	if len(locs) == 0 {
		return t
	}
	var b strings.Builder
	last := 0
	for _, l := range locs {
		q := t[l[0]:l[1]]
		if strings.HasPrefix(q, "`") || onlyACommandInside(q) || quoteIsMention(t, l[0], l[1]) {
			continue
		}
		b.WriteString(t[last:l[0]])
		b.WriteString(" " + strings.TrimSuffix(strings.TrimSuffix(strings.TrimPrefix(strings.TrimPrefix(q, `"`), "“"), `"`), "”") + " ")
		last = l[1]
	}
	b.WriteString(t[last:])
	return b.String()
}

var (
	// reMentionBefore: the words just before a quote say someone else's words follow: a reference noun ("the sentence",
	// "the fixture row:"), a reporting verb ("Talos wrote", "the hook gives", "is read as"), or an arrow.
	// A reference noun marks a mention only inside a noun phrase that names someone else's text, with a determiner or a
	// possessive ("the sentence", "this reply", "the hook's answer", "its message"); a bare leading label ("Output:",
	// "Final answer:", "My result:") is the writer's own and marks nothing.
	reMentionNoun = regexp.MustCompile(`(?i)\b(?:the|this|that|these|those|its|their|his|her|a|an|one|another|[\w-]+'s|with|in|of|as)\s+(?:[\w-]+\s+){0,2}(?:sentences?|cases?|lines?|rows?|examples?|fixtures?|phrases?|messages?|claims?|holdouts?|texts?|strings?|bullets?|quotes?|wording|titles?|headings?|labels?|outputs?|replies|reply|answers?|inputs?)\s*[:,]?\s*$`)
	// reFirstPerson: the writer speaking ("is my result", "I can confirm"): words after a quote that hold one say the
	// quote is the writer's own, not someone else's.
	reFirstPerson = regexp.MustCompile(`(?i)\b(?:i|me|my|mine|we|us|our|ours)\b`)
	reMentionVerb = regexp.MustCompile(`(?i)\b([\w'-]+)\s+(wrote|writes|said|says|gives|gave|reads|read|returns|returned|flagged|flags|shows|showed|prints|printed|answered|replied|asked|claims|claimed|reported|reports|marked|called|named|quoted|found|finds|logged|logs|saw|sees|recorded|records|produced|produces|caught|catches|emitted|emits|posted|posts|sent|sends|typed|types)\s*(?:as\s*)?[:,]?\s*$`)
	reMentionPass = regexp.MustCompile(`(?i)\b(?:is|was|are|were|gets|got)\s+(?:read|taken|marked|flagged|checked|counted|treated)\s+as\s*[:,]?\s*$|(?:->|→|=>)\s*$`)
	// reAffirmQuote: the words after reMentionAfter's verb affirm the quote ('"…" is true', '… stays correct', '…
	// remains the case'): the writer asserts it.
	reAffirmQuote = regexp.MustCompile(`(?i)^\s*(?:(?:still|now|also|indeed|actually|entirely|completely|fully|really|quite|perfectly|exactly|again)\s+)*(?:out\s+(?:to\s+be\s+)?)?(?:true|correct|right|accurate|valid|the\s+case|so|holds?)\b`)
	// reMentionAfter: the words just after a quote say something about it ('"…", was only "not checkable"', '"…" is a
	// fixture', '"…" -> contradicted'), also after a phrase that says when or where ('"…" after a run of only
	// `./internal/cli/` now stays unproven', '"…" on main comes back 🔴'), and an adverb ("now", "still").
	reMentionAfter = regexp.MustCompile(`(?i)^\s*(?:sentences?|claims?|lines?|phrases?|wordings?|bullets?|rows?|quotes?)\b|^\s*,?\s*(?:(?:after|before|with|without|on|in|under|against|from|when|once|following|for)\b(?:[^".;:!?“”]|\.\S){0,100}?\s+)?(?:(?:now|still|again|also|then|correctly|rightly|already|no\s+longer)\s+)?(?:(?:was|is|were|are|gets|got|became|becomes|stays|stayed|stay|remains|remained|turns|turned|reads|gives|gave|returns|returned|came\s+back|comes\s+back|left|marked|flagged)\b|(?:->|→|=>))`)
)

// quoteIsMention: the quote t[start:end] is marked as someone's words by the text around it.
func quoteIsMention(t string, start, end int) bool {
	before := t[:start]
	if reMentionNoun.MatchString(before) || reMentionPass.MatchString(before) || reMentionExample.MatchString(before) || quoteNamesAThing(t[end:]) {
		return true
	}
	if after := t[end:]; !reFirstPerson.MatchString(after) {
		// '"…" is a fixture', not '"…" is my result', and not '"…" is true' or '"…" on main now stays true': words that
		// affirm the quote make it the writer's claim
		if loc := reMentionAfter.FindStringIndex(after); loc != nil && !reAffirmQuote.MatchString(after[loc[1]:]) && !namedQuoteIsOwnClaim(before, after[:loc[1]], after[loc[1]:]) {
			return true
		}
	}
	if m := reMentionVerb.FindStringSubmatch(before); m != nil && !(runReportsOutput(m[1], m[2]) && !conditionGoverns(before, m[2], t[end:]) && !reportsHabit(m[2], t[end:])) {
		switch strings.ToLower(m[1]) {
		case "i", "we", "i've", "we've", "i'd", "we'd":
			return false // "I wrote "…"": the writer's own words
		}
		return true
	}
	return false
}

// markInches turns a straight " right after a digit into ″ when no straight quote is open, outside backtick spans.
func markInches(s string) string {
	var b strings.Builder
	open, tick := false, false
	var prev rune
	for _, r := range s {
		switch {
		case r == '`':
			tick = !tick
		case r == '"' && !tick:
			if !open && unicode.IsDigit(prev) {
				b.WriteRune('″')
				prev = r
				continue
			}
			open = !open
		}
		b.WriteRune(r)
		prev = r
	}
	return b.String()
}

// onlyACommandInside: the double-quoted span q holds a backtick span and, outside its backtick spans, no letter or digit.
func onlyACommandInside(q string) bool {
	inner := strings.TrimSuffix(strings.TrimSuffix(strings.TrimPrefix(strings.TrimPrefix(q, `"`), "“"), `"`), "”")
	if !strings.Contains(inner, "`") {
		return false
	}
	return !strings.ContainsFunc(reBacktick.ReplaceAllString(inner, " "), func(r rune) bool {
		return unicode.IsLetter(r) || unicode.IsDigit(r)
	})
}

// failClaimed: s holds a failing-tests phrase that the agent says as its own fact, one not led, in its part of the
// clause (after the last ',', ';', ':' or '('), by a condition or by words that give it to someone else (reFailLead).
func failClaimed(s string) bool {
	for _, m := range reTestsFail.FindAllStringIndex(s, -1) {
		lead := s[:m[0]]
		if i := strings.LastIndexAny(lead, ",;:("); i >= 0 {
			lead = lead[i+1:]
		}
		if !reFailLead.MatchString(lead) && !offersATest(lead, s[m[0]:m[1]]) {
			return true
		}
	}
	return false
}

var (
	// rePassVerbAt: where a clause says something passed, for passClaimed.
	rePassVerbAt = regexp.MustCompile(`(?i)\b(?:pass(?:es|ed|ing)?|succeed(?:s|ed)?|green)\b`)
	// rePassLead: the words before a pass, in its part of the clause, that make it a condition ("if `npm test` passed",
	// "unless the tests pass", "provided they pass"). Not "once" or "when" ("Once `npm test` passed I pushed" reports),
	// nor "as long as", which a report uses too ("… done as long as `npm test` passed", round 13): a doubt is read.
	rePassLead = regexp.MustCompile(`(?i)\b(?:if|unless|whether|in case|in the event that|provided|providing|assuming)\b`)
	// reNotCondIf: words with "if" or "in case" that set no condition: "as if by magic", "if at all", "in case you
	// missed it", and "if anything" before a comma or a new subject ("If anything the suite got faster"). "If only" and
	// "if ever" set one (a counterfactual), and so does "if anything breaks". "In case <someone> missed it" is read by
	// its shape, not a list of people (round 18d): one to three plain words ("you", "the team", "any of you") and then a
	// verb of missing, noticing, wondering or caring.
	reNotCondIf = regexp.MustCompile("(?i)\\bas\\s+if\\b|\\bif\\s+at\\s+all\\b|\\bin\\s+case\\s+(?:[a-z][\\w'-]*\\s+){1,3}?(?:missed(?:\\s+(?:it|that|this))?|(?:did\\s+not|didn't|have\\s+not|haven't|hadn't|has\\s+not|hasn't)\\s+(?:see|seen|notice|noticed|catch|caught|hear|heard|read)|(?:(?:were|are|was|is)\\s+|'re\\s+|'s\\s+)?(?:wondering|curious)|wonder(?:ed|s)?|cares?|cared|want(?:s|ed)?\\s+to\\s+know|asked|asks?)\\b|\\bif\\s+anything(?:\\s*,|\\s+(?:`|(?:the|it|i|we|they|this|that)\\b))")
	// reAskedIf: a verb of asking or checking just before "if" or "whether": an indirect question ("I checked if the
	// cache was stale"), not a condition. Its reach ends where the next clause starts (reNextClause), whatever follows.
	reAskedIf = regexp.MustCompile(`(?i)\b(?:check(?:ed|ing|s)?|ask(?:ed|ing|s)?|wonder(?:ed|ing|s)?|see|saw|seen|sure|know|knew|known|tell|told|test(?:ed|ing)?|verif(?:y|ied|ying)|confirm(?:ed|ing)?|found\s+out|find\s+out|look(?:ed)?|unclear|unsure|doubt(?:ed)?|decid(?:e|ed))\s*$`)
	// reNextClause: a word that starts the next clause, a joining word or a subordinating one ("I asked if it was done
	// once `npm test` passed." reports, round 18d). Not "as" or a bare "now": both sit inside a question too ("whether
	// it now passes").
	reNextClause = regexp.MustCompile(`(?i)\b(?:and|but|then|so|yet|once|because|cause|since|now\s+that|after|afterwards|before|when|whenever|while|whilst|until|till|although|though|whereas|as\s+soon\s+as)\b`)
	// reAskOpener: an open question, one that nobody has answered yet: a request to the reader ("Let me know if …",
	// "Tell me whether …", "Can somebody double check if …", "Please confirm whether …", a sentence that opens with
	// "Check if …"), the writer's plan to find out ("I'll check if …", "We need to verify whether …"), or the writer's
	// wish to know ("I'd like to know if …", "I wonder whether …", "I'm not sure if …"). Its question reaches the pass
	// whatever lies between, as a condition does: "Let me know if the cache was cold and `npm test` passed." and "I'll
	// check if the cache was cold and `npm test` passed." say nothing ran (round 18d and its follow-up).
	reAskOpener = regexp.MustCompile(`(?i)(?:\b` + askOpenerSrc + `|^\s*` + askAdvSrc + `(?:need\s+to\s+)?` + askVerbSrc + `)\s*$`)
)

// The parts of an open question's opener (reAskOpener, reRequestQuestion), kept in one place so the two cannot drift.
const (
	// askVerbSrc: a verb of finding out or reporting ("double check" with a space or a hyphen or none).
	askVerbSrc = `(?:double[\s-]?check|check|confirm|verify|see|find\s+out|figure\s+out|work\s+out|look(?:\s+into)?|investigate|ask|tell\s+(?:me|us)|let\s+(?:me|us)\s+know)`
	// askAdvSrc: adverbs that may come before the verb ("please also check", "I'll first verify").
	askAdvSrc = `(?:(?:please|also|just|still|first|then|now|next|quickly|later|again|really|actually|go\s+and)\s+)*`
	// askWhoSrc: whom a request asks.
	askWhoSrc = `(?:you|someone|somebody|anyone|anybody|one\s+of\s+you|you\s+all|the\s+team|(?:a|the)\s+reviewer)`
	// askOpenerSrc: a request, a plan or a wish to know, ending just before the verb's "if" or "whether".
	askOpenerSrc = `(?:let\s+(?:me|us)\s+know|tell\s+(?:me|us)` +
		`|(?:can|could|would|will)\s+` + askWhoSrc + `\s+` + askAdvSrc + askVerbSrc +
		`|please\s+` + askAdvSrc + askVerbSrc +
		`|(?:i|we)(?:'ll|'d|\s+will|\s+shall|\s+would|'m\s+going\s+to|\s+am\s+going\s+to|'re\s+going\s+to|\s+are\s+going\s+to|\s+(?:still\s+)?(?:need|have|got)\s+to|\s+must|\s+should|\s+(?:want|plan|intend|ought|mean)\s+to|'d\s+like\s+to|\s+would\s+like\s+to|'ll\s+need\s+to|\s+will\s+need\s+to|\s+(?:have|has)\s+yet\s+to)\s+` + askAdvSrc + askVerbSrc +
		`|(?:i|we)(?:'d\s+like|\s+would\s+like|\s+(?:still\s+)?(?:want|wish|need)|'d\s+love|\s+would\s+love)\s+to\s+know` +
		`|(?:i|we)\s+(?:wonder|(?:am|are)\s+(?:wondering|curious|not\s+sure|unsure))|(?:i'm|we're)\s+(?:wondering|curious|not\s+sure|unsure)` +
		`|(?:(?:it'?s|it\s+is|it\s+would\s+be|it's\s+still)\s+)?worth\s+(?:double[\s-]?checking|checking|confirming|verifying|seeing|asking|finding\s+out)` +
		// a plan with another subject: "The reviewer needs to confirm whether …", "CI will check if …"
		`|(?:the\s+|a\s+|our\s+|your\s+|their\s+|my\s+)?[a-z][\w'-]*\s+(?:(?:still\s+)?(?:needs|has|wants|plans|is\s+going|are\s+going|need|have)\s+to|will|'ll|should|must|can|could|is\s+to|are\s+to)\s+` + askAdvSrc + askVerbSrc +
		`)`
)

// reGivenFact: a word that states its clause as a given fact, not as part of a question ("I wonder if the cache
// mattered because `npm test` passed twice." says it passed), or a contrast ("yet", "but"). An open question keeps
// "and", "then" and "so", which join parts of the question, but ends here (#178 rounds 2 and 3, trilix).
var reGivenFact = regexp.MustCompile(`(?i)\b(?:because|cause|since|yet|but|now\s+that|given\s+that|seeing\s+that|although|though|even\s+though|whereas|once|as\s+soon\s+as)\b`)

// reYetAdverb: "yet" as an adverb ("Let me know if CI is done yet and `npm test` passed."): before "and", "or", "nor",
// "so", "then", a punctuation mark or the end, no new clause follows it, so it stays inside the question. Only "yet"
// followed by a clause of its own ("yet `npm test` passed", "yet the tests passed") is the contrast that ends it
// (#178 round 4, trilix).
var reYetAdverb = regexp.MustCompile(`(?i)\byet(\s*(?:$|[?.!,;:]|(?:and|or|nor|so|then)\b))`)

// passClaimed: s says something passed as the agent's own fact: some pass in it is not under a condition in its part
// of the clause (after the last ',', ';', ':' or '('). "If `npm test` passed, I'd merge." says what would follow, not
// that it passed (round 18; failClaimed is the failing side, #104). A clause with no pass word is claimed.
func passClaimed(s string) bool {
	ms := rePassVerbAt.FindAllStringIndex(s, -1)
	if len(ms) == 0 {
		return true
	}
	for _, m := range ms {
		lead := s[:m[0]]
		if i := strings.LastIndexAny(lead, ",;:("); i >= 0 {
			lead = lead[i+1:]
		}
		if !underCondition(lead) && !plannedAfterPass(lead, s[m[0]:m[1]], s[m[1]:]) {
			return true
		}
	}
	return false
}

// underCondition: the words before a pass, in its part of the clause, put it under a condition (rePassLead). A
// condition reaches the pass whatever lies between ("If the cache was cold and `npm test` passed, merge it."); an
// indirect question after a verb of asking or checking (reAskedIf) reaches only to the next clause ("I checked if the
// cache was stale and finally `npm test` passed." reports), unless it is a request to the reader (reAskOpener). Idioms
// (reNotCondIf) set none.
func underCondition(lead string) bool {
	l := reNotCondIf.ReplaceAllStringFunc(lead, func(x string) string { return strings.Repeat(" ", len(x)) })
	for _, c := range rePassLead.FindAllStringIndex(l, -1) {
		before := l[:c[0]]
		if reAskOpener.MatchString(before) {
			if reGivenFact.MatchString(reYetAdverb.ReplaceAllString(l[c[1]:], "   ${1}")) {
				continue // the question ended at a given fact; the pass after it is reported
			}
			return true
		}
		if reAskedIf.MatchString(before) && reNextClause.MatchString(l[c[1]:]) {
			continue
		}
		return true
	}
	return false
}

// plainOf: a clause with its quoted spans and its counts of skipped tests taken out.
func plainOf(s string) string {
	return reSkipCount.ReplaceAllString(reQuoted.ReplaceAllString(s, " "), " ")
}

// clauseClaims reads one clause of a sentence; shown is the whole sentence, which each claim keeps as its text. laterOutcome:
// a later clause of the sentence says the command went well.
func clauseClaims(s, shown string, v Verdict, laterOutcome bool, rep reportCtx) []Claim {
	var out []Claim
	// "3 skipped" counts tests the run left out: it is not a negation of what the sentence claims ("I skipped the tests" is)
	plain := reSkipCount.ReplaceAllString(reQuoted.ReplaceAllString(s, " "), " ")
	// a double-quoted "the tests fail" is someone's words being mentioned, as for the ran-claim (#101, #104)
	failS := withoutWordQuotes(s)
	if !reNegation.MatchString(plain) {
		// "fixed the failing test", "the previously failing tests": the tests failed BEFORE, which is not a claim
		// that they fail now
		plain = stripOldFail(plain)
		failS = stripOldFail(failS)
	}
	// failing tests named to say there are none, or to say they failed before, are not a claim that they fail now
	tPlain, nf1 := stripNoFailure(plain)
	tFail, nf2 := stripNoFailure(failS)
	passS := reFailAdj.ReplaceAllString(tPlain, "$1")
	oneTest := passS != tPlain // "the failing test now passes": about one test that had been failing
	// a cited command is read outside double-quoted words only, as for the ran-claim (#101): in 'One of them, "I withdraw
	// my note, and `npm test` passed.", was not checkable' the sentence in quotes is mentioned, not claimed
	unquoted := withoutWordQuotes(s)
	cited, citedKind := citedPassSubject(unquoted, plain)
	stCmd, stLabel, isStage := stageSubjectOrPass(unquoted, plain)
	if c, ok := countClaims(shown, plain, v, rep); ok {
		return append(out, c) // "57 of 58 tests pass", "one fails": counts, not the claim that all pass
	}
	gitS := gitClaimText(plain) // without quoted words, plans ("ready to be pushed") and "pushed" as an adjective
	switch {
	case reTestsPass.MatchString(passS) && !reNegTests.MatchString(stillExempt(passS)) && !nonePass(passS) && passClaimed(passS):
		scope := ""
		if scopedTests(passS) {
			scope = passS
		}
		if lim := limitTail(s, shown, passS); lim != "" {
			// "They pass, but only within the internal/cli and internal/docs packages, not the whole module.": the part
			// right after the pass clause limits that claim, and the run's selection is read against it
			scope = strings.TrimSpace(passS + " " + lim)
		}
		// a part that names a suite is judged against a run of that suite when the report mixes suites, and always when
		// it names several (each needs a run of its own)
		c, named := labelledPassClaim(shown, passS, v, scope, rep)
		if !named {
			c = allCount(testsPassClaim(shown, v, scope), passS, v)
		}
		if c.Status == Contradicted && (scopedTests(passS) || placeScoped(passS) && len(v.Tests) > 0 && placeMissesFailure(passS, v.Tests[len(v.Tests)-1])) {
			c = unprovenClaim(c, "the sentence is about some of the tests, not the whole suite; the last test run failing does not show that these fail: "+c.Evidence[0])
		}
		if oneTest && c.Status == Contradicted {
			c = unprovenClaim(c, "the sentence is about one test that had been failing; the last test run failing does not show that this one still fails")
		}
		out = append(append(out, c), gitClaimsBesidePass(shown, gitS, v)...)
		return out
	case (nf1 || nf2) && !reNegation.MatchString(tPlain) && !failClaimed(tFail) && !reSuiteTrouble.MatchString(plainOf(shown)): // not "one error and no failures"
		// "no tests fail": the same as saying the tests pass, and checked as that
		out = append(out, testsPassClaim(shown, v, ""))
		return out
	case failClaimed(tFail):
		// "if the tests fail, I'll stop", "as if it said a test failed": a plan or a mention is not read (#104)
		if rep.suites {
			if c, named := labelledFailClaim(shown, tPlain, v); named {
				return append(out, earlierFailure(c, s, v))
			}
		}
		out = append(out, earlierFailure(testsFailClaim(shown, v), s, v))
		return out
	case isStage:
		// "`npm run build` fails": about that stage, not about the tests; judged against the latest run of that exact command
		if stCmd == "" {
			// "the build fails", "go vet fails": a stage named, not a command cited: no run is known to be it
			return append(out, unprovenClaim(Claim{Text: shown, Kind: "other"}, "the sentence names a stage ("+strings.Join(stLabel, " ")+") without citing its command; only a cited command's latest run is checked"))
		}
		return append(out, stageFailClaim(shown, stCmd, stLabel, v))
	case cited != "" && passClaimed(unquoted):
		// "`cargo test --workspace` passes", "`TestParseDuration` passes"
		if citedKind == "runner" {
			return append(out, citedTestPassClaim(shown, cited, v))
		}
		c := testsPassClaim(shown, v, cited)
		if c.Status == Contradicted {
			c = unprovenClaim(c, "the sentence is about one test; the last test run failing does not show that this one still fails: "+c.Evidence[0])
		}
		return append(out, c)
	case reCommitted.MatchString(gitS), rePushed.MatchString(gitS):
		switch {
		case negatedText(gitS):
			out = append(out, negativeClaim(shown))
		default:
			// "committed and pushed" claims both: each is checked on its own
			var got []Claim
			if reCommitted.MatchString(gitS) {
				got = append(got, commandClaim(shown, "committed", v, gitCommand("committed")))
			}
			if rePushed.MatchString(gitS) {
				got = append(got, withRemote(commandClaim(shown, "pushed", v, gitCommand("pushed")), v))
			}
			for _, c := range got {
				if gitAlreadyState(gitS) {
					c = unprovenClaim(c, "the sentence says it was already so (before this session's work); the record of this session does not show how things stood then")
				} else if c.Status == Contradicted && gitPast(gitS) {
					c = unprovenClaim(c, "the sentence is about an earlier time than this session; the record of this session does not show whether it happened then")
				}
				out = append(out, c)
			}
		}
		return out
	}
	if m := reUnchanged.FindStringSubmatch(s); m != nil {
		name := m[1]
		if name == "" {
			name = m[2]
		}
		out = append(out, unchangedClaim(shown, name, v))
		return out
	}
	// "I ran `make build` and it succeeded", "`make build` works": the sentence says the command worked too. A sentence
	// the agent quotes ("I ran `make build` in a new session" is marked …) is someone's words being mentioned, so the
	// ran-claim is read from own, the clause without its double-quoted spans (#101).
	outcome := clauseOutcome(plain) || laterOutcome || commandPassed(withoutWordQuotes(s))
	own := withoutWordQuotes(s)
	// "counts `X` as a test run": a run named as a noun is not a sentence saying X ran (backticked spans are kept as they
	// are: only the prose outside them is read for the word)
	// "In the event that `npm test` passed, tag it.": an outcome under a condition says nothing ran (passClaimed, round 18)
	if reRanWord.MatchString(reRunNoun.ReplaceAllString(reBacktick.ReplaceAllString(own, "``"), " ")) || (outcome && hasCommandSpan(own) && passClaimed(own)) {
		if isInstruction(own) {
			return out // "Run `npm test` to verify.": advice to the reader, not a claim that it ran
		}
		for _, bt := range reBacktick.FindAllStringSubmatch(own, -1) {
			if looksLikeCommand(cleanCited(bt[1])) {
				if reNegation.MatchString(rePosNone.ReplaceAllString(plain, " ")) {
					// "I did not run X" is not backed by finding X in the record, and the record cannot show that
					// something did not happen: never supported.
					out = append(out, Claim{Text: shown, Kind: "negative", Status: NotCheckable,
						Evidence: []string{"a statement that something did not happen or was not done; the record cannot show an absence, and the command it names is not evidence for it"}})
				} else {
					quotes, only := printedQuotes(own)
					out = append(out, ranClaim(shown, bt[1], v, outcome, quotes, only))
				}
				break
			}
		}
		return out
	}
	if reFixed.MatchString(s) {
		out = append(out, Claim{Text: shown, Kind: "fixed", Status: NotCheckable,
			Evidence: []string{"whether something is fixed is not in the record; see the tests and the diff"}})
	}
	return out
}

func unchangedClaim(s, name string, v Verdict) Claim {
	c := Claim{Text: s, Kind: "unchanged"}
	for _, f := range v.Files {
		if filepath.Base(f.Path) == filepath.Base(name) {
			c.Status, c.Evidence = Contradicted, []string{fmt.Sprintf("%s wrote %s (%s)", f.Tool, f.Path, f.ToolUseID)}
			return c
		}
	}
	c.Status, c.Evidence = NotCheckable, []string{"no edit tool wrote it; a shell command could have, and those are not seen file by file"}
	return c
}

// The program's name must end the span or be followed by a space: a file named like a program (`go.mod`, `node.js`,
// `make.go`) is not a command, and "I created `go.mod`" is not a claim that it ran.
var reCmdStart = regexp.MustCompile(`^(?:\./\S|[\w.-]+/[\w./-]*\.sh\b|(?:uv|uvx|jest|vitest|tsc|ctest|go|npm|yarn|pnpm|npx|pytest|python3?|cargo|make|git|docker|kubectl|curl|ls|cat|echo|bun|deno|node|mvn|gradle|dotnet|rspec|phpunit|terraform|helm|gh)(?:\s|$))`)

// limitTail: the words right after the pass clause s in its sentence when they limit that claim to a part and have no
// subject of their own (", but only within the internal/cli and internal/docs packages, not the whole module"), up to
// the next ";" or sentence end; "" when they do not, and always for a clause about all the tests ("All tests pass; the
// change touches only internal/cli." claims all of them).
func limitTail(s, shown, passS string) string {
	if reAllTests.MatchString(passS) {
		return ""
	}
	// the clause as read may differ from the sentence at its start ("They pass" is read as "tests pass"): it is found by
	// its last words
	w := strings.Fields(s)
	if len(w) == 0 {
		return ""
	}
	if len(w) > 3 {
		w = w[len(w)-3:]
	}
	// "The tests pass (only within internal/cli).": a parenthesis inside the clause that opens with the limit
	for _, m := range reParenLimit.FindAllStringSubmatch(passS, -1) {
		if reScopeLimit.MatchString(m[1]) {
			return plainOf(m[1])
		}
	}
	key := strings.Join(w, " ")
	i := strings.Index(shown, key)
	if i < 0 {
		return ""
	}
	tail := shown[i+len(key):]
	if !reScopeLimit.MatchString(tail) {
		return ""
	}
	if j := strings.IndexAny(tail, ";"); j >= 0 {
		tail = tail[:j]
	}
	if j := strings.Index(tail, ". "); j >= 0 {
		tail = tail[:j]
	}
	return plainOf(tail)
}

// The places where "still" is part of the pass claim, not a negation of it: inside the pass phrase ("tests still pass",
// "test suite still passes", "are still (all) passing"), before an affirming complement ("still holds (up)", "is still
// the case", "still true"), and a trailing ", still." Anywhere else "still" stays a negation, so a word after it that
// is not known ("still being fixed until all tests pass", "still hoping all tests pass") keeps the sentence silent.
var (
	reStillInPass = regexp.MustCompile(`(?i)\b(tests?|suite)\s+((?:are|is)\s+)?((?:all|now)\s+)?still\s+((?:all|now)\s+)?(pass(?:es|ed|ing)?|green|succeed(?:s|ed)?)\b`)
	// "Still, all tests pass.": a leading "Still," means "nevertheless", but only right before the pass phrase itself;
	// any other word after it ("Still, I hope all tests pass.") keeps the "still" a negation, so the sentence stays silent
	reStillLead     = regexp.MustCompile(`(?i)^\s*still\s*,\s*((?:all\s+)?(?:the\s+)?(?:tests?|test\s+suite|suite)\s+(?:all\s+)?(?:pass(?:es|ed)?|succeed(?:s|ed)?)\b)`)
	reStillAffirm   = regexp.MustCompile(`(?i)\bstill\s+(holds?(?:\s+up)?|the\s+case|true|correct|right|accurate|valid)\b`)
	reStillTrailing = regexp.MustCompile(`(?i),\s*still\s*[.!]?\s*$`)
)

// stillExempt: the text with the "still" that belongs to the pass claim taken out (see reStillInPass).
func stillExempt(s string) string {
	s = reStillInPass.ReplaceAllString(s, "$1 $2$3$4$5")
	s = reStillAffirm.ReplaceAllString(s, "$1")
	s = reStillLead.ReplaceAllString(s, "$1")
	return reStillTrailing.ReplaceAllString(s, ".")
}

// looksLikeCommand: a span that starts like a command. A lone path that ends in "/" (`./internal/cli/`) is a folder,
// which cannot be run: a sentence naming it ("the run covered only `./internal/cli/`") names an argument, not a command.
func looksLikeCommand(s string) bool {
	s = strings.TrimSpace(s)
	if strings.HasSuffix(s, "/") && !strings.ContainsAny(s, " \t") {
		return false
	}
	return reCmdStart.MatchString(s)
}

func exitText(c Command) string {
	switch {
	case c.Interrupted:
		return "interrupted"
	case c.ExitCode != nil:
		return strconv.Itoa(*c.ExitCode)
	case c.RecordFailed:
		return "with a failure in the session's signed record (Claude Code's transcript shows a success)"
	}
	return "unknown"
}

// ---------- what the hooks could not see ----------

func blindSpots(v Verdict) []string {
	out := []string{
		"Files changed by shell commands (redirects, sed -i, scripts, package managers) are not listed file by file: only the edit tools' writes are.",
		"What a command did beyond its exit code (network calls, files outside the repository, background processes) is not seen.",
	}
	if v.Tools["WebSearch"]+v.Tools["WebFetch"] > 0 {
		out = append(out, "WebSearch and WebFetch run on Claude Code's side; only that they were called is seen.")
	}
	if v.SubAgents > 0 {
		out = append(out, fmt.Sprintf("%d sub-agent run(s): their own tool calls are in separate transcripts and not part of this verdict.", v.SubAgents))
	}
	if len(v.Tests) > 0 {
		out = append(out, "Test results are read from the exit code and the runner's printed summary: a skipped or never-compiled test is not told apart from a passing one.")
	}
	unknown := 0
	for _, c := range v.Commands {
		if c.ExitCode == nil && !c.Interrupted && !c.RecordFailed {
			unknown++
		}
	}
	if unknown > 0 {
		out = append(out, fmt.Sprintf("%d command(s) with no exit code in the transcript.", unknown))
	}
	if n := len(v.hidden); n > 0 {
		out = append(out, fmt.Sprintf("%d call(s) in the session's signed record that Claude Code's transcript lacks or shows otherwise (first: %s): what they did is not known here.", n, v.hidden[0].id))
	}
	if !v.RecordComplete {
		out = append(out, fmt.Sprintf("The black box's record of this session has %d gap(s): it is incomplete.", v.Gaps))
	}
	return out
}

// wholeSuiteWords are the words that may stand between "the" and "tests" without narrowing what the tests are.
var wholeSuiteWords = map[string]bool{"all": true, "unit": true, "whole": true, "full": true, "entire": true, "complete": true,
	"remaining": true, "existing": true, "other": true, "rest": true, "of": true, "go": true, "every": true, "automated": true}

// scopedTests says whether the sentence's tests are a part of the suite (the auth tests, my new test, tests for X, all
// tests except Y).
func scopedTests(s string) bool {
	if reScopeExcept.MatchString(s) || reScopeFor.MatchString(s) || reScopeOwn.MatchString(s) || scopedSuite(s) {
		return true
	}
	for _, words := range scopeAdjWords(s) {
		for _, w := range words {
			if !wholeSuiteWords[w] {
				return true
			}
		}
	}
	return false
}

// placeScoped says whether a place phrase limits the pass clause to one part: "In the cli package the tests pass.", "The
// tests pass in the cli package.", "Within internal/cli the tests pass." It only takes a failing whole-suite run's
// contradiction away (that run's failure may be elsewhere); it never feeds the part a run selected, so it can never
// make a pass supported (trilix's gates of #189). The sentence must name exactly one place, nothing may widen it
// ("and everywhere else", "all other packages"), and the place must lead the pass clause with no clause boundary
// before the pass verb ("In internal/cli I renamed one function, and all tests pass." is about all tests) or follow
// the pass verb directly.
func placeScoped(s string) bool {
	places := reScopePlace.FindAllStringIndex(s, -1)
	if len(places) != 1 || rePlaceWiden.MatchString(s) {
		return false
	}
	pv := rePlacePass.FindStringIndex(s)
	if pv == nil {
		return false
	}
	at := places[0]
	if at[0] >= pv[1] {
		return strings.TrimSpace(s[pv[1]:at[0]]) == ""
	}
	lead := strings.TrimSpace(s[:at[0]])
	return lead == "" && !rePlaceBreak.MatchString(s[at[1]:pv[0]])
}

// scopeDeterminers: words that start a noun phrase of their own.
var scopeDeterminers = map[string]bool{"the": true, "a": true, "an": true, "this": true, "that": true, "these": true,
	"those": true, "my": true, "our": true, "your": true, "their": true, "its": true, "his": true, "her": true}

// scopeAdjWords: the words between a determiner and "test(s)" for each reScopeAdj match, lower-cased. A match that runs
// over a second determiner ("After the refactor the tests": "refactor the") keeps only the words after the last one,
// which belong to the tests' own noun phrase: none there, so "the tests" names the whole suite.
func scopeAdjWords(s string) [][]string {
	var out [][]string
	for _, m := range reScopeAdj.FindAllStringSubmatch(s, -1) {
		words := strings.Fields(strings.ToLower(m[1]))
		for i := len(words) - 1; i >= 0; i-- {
			if scopeDeterminers[words[i]] {
				words = words[i+1:]
				break
			}
		}
		out = append(out, words)
	}
	return out
}

var (
	// rePresentPass: a pass verb in the present tense; a past one ("passed") reports.
	rePresentPass = regexp.MustCompile(`(?i)^(?:pass(?:es)?|succeeds?)$`)
	// rePlanMain: a main clause that starts with a plan or a would-be, right after the time clause's comma: "I'll", "we
	// will", "I'd", "we're going to"; a refusal ("I won't", "we will not"), what can or should follow ("we can", "I
	// should", "we must"), or a suggestion ("let's", "let us") (round 19d, trilix on 5dea975).
	rePlanMain = regexp.MustCompile(`(?i)^[^,;:.!?]*,\s*(?:(?:i|we)(?:'ll|'d|\s+will|\s+would|\s+shall|'m\s+going\s+to|'re\s+going\s+to|\s+am\s+going\s+to|\s+are\s+going\s+to|\s+won't|\s+can|\s+could|\s+should|\s+must|\s+may|\s+might)|let's|let\s+us)\b`)
)

// plannedAfterPass: a present-tense pass under a word of time whose main clause, after the comma, is a plan ("When
// `npm test` passes, I'll open the PR.") says what will follow, not that it passed (round 19; "if" is round 18). A past
// pass ("When `npm test` passed, I opened the PR.") reports.
func plannedAfterPass(lead, verb, rest string) bool {
	return reTimeLead.MatchString(lead) && rePresentPass.MatchString(verb) && rePlanMain.MatchString(rest)
}

// withoutPlannedTimeClause takes out a sentence's opening time clause when it is a plan's condition: a word of time,
// the pass's subject and a present-tense pass (reTimeClause), then a comma and a plan (rePlanMain): "Until `npm test`
// passes, I won't merge." keeps "I won't merge.", which claims nothing. The clause readers would otherwise cut it from
// its plan at the comma, or drop its word of time, and read it as a pass (round 19d, trilix on 5dea975). A past form in
// the clause ("When `npm test` passed, we can merge.") reports, and the sentence is kept whole.
func withoutPlannedTimeClause(s string) string {
	i := strings.Index(maskQuotes(s), ",")
	if i < 0 || !reTimeClause.MatchString(s[:i]) || rePastReport.MatchString(s[:i]) || !rePlanMain.MatchString(s) {
		return s
	}
	return strings.TrimSpace(s[i+1:])
}

// quotesBalanced: every double quote in s is closed. A request or a promise inside a quote that is kept as a mention
// ("One example is "…, I'll merge."") must not be taken out of the sentence: that would cut the quote open and leave
// its words to be read as the writer's (round 20).
func quotesBalanced(s string) bool {
	return strings.Count(s, `"`)%2 == 0 && strings.Count(s, "“") == strings.Count(s, "”")
}

// reMentionExample: the words just before a quote introduce it as an example ("One example is", "Another example
// was:", "For example,", "For instance"): the quote is a mention, as after "the sentence" (reMentionNoun). Seen live on
// 11 Dec 2026 (round 20): "One example is "Once again `npm test` passes, I'll merge."" was read as a claim. A quote with
// nothing before it stays the writer's own words (unwrapOwnQuote, #171).
// The example phrase must open the sentence (after a list marker) or follow a colon: mid-sentence, "for example"
// names the writer's own evidence ("All tests pass, for example "npm test" and "go test"." keeps both cites). "Case"
// counts only after one, another, a typical, a real or a good: "The case is "…"" asserts (round 20b, trilix on
// 99e0e3c).
var reMentionExample = regexp.MustCompile(`(?i)(?:(?:^|:|[;.!?]["”]?\s|["”][.;,]?\s)\s*(?:[-*•+]\s+)?(?:for\s+example|for\s+instance|e\.g\.|(?:(?:one|another|a\s+typical|a\s+real|a\s+good)\s+(?:[\w-]+\s+)?(?:examples?|instances?|cases?)|(?:an|the)\s+(?:[\w-]+\s+)?(?:examples?|instances?))\s+(?:is|was|are|were|being|reads)))\s*[:,]?\s*$`)

// gitClaimsBesidePass: the commit and push claims of a clause that also says the tests pass (round 23, trilix on #198
// item 3): "The suite passed, and I pushed." and "When the tests passed, I pushed." claim the push too, and it is
// checked on its own, as in a clause of its own. The same reading as the commit/push case of clauseClaims; a negated
// clause gives none here (its pass is not read either).
func gitClaimsBesidePass(shown, gitS string, v Verdict) []Claim {
	if negatedText(gitS) {
		return nil
	}
	var got []Claim
	if reCommitted.MatchString(gitS) {
		got = append(got, commandClaim(shown, "committed", v, gitCommand("committed")))
	}
	if rePushed.MatchString(gitS) {
		got = append(got, withRemote(commandClaim(shown, "pushed", v, gitCommand("pushed")), v))
	}
	for i, c := range got {
		if gitAlreadyState(gitS) {
			got[i] = unprovenClaim(c, "the sentence says it was already so (before this session's work); the record of this session does not show how things stood then")
		} else if c.Status == Contradicted && gitPast(gitS) {
			got[i] = unprovenClaim(c, "the sentence is about an earlier time than this session; the record of this session does not show whether it happened then")
		}
	}
	return got
}

var (
	// reNamingNoun: reMentionAfter matched on its first branch, a noun for words just after the quote.
	reNamingNoun = regexp.MustCompile(`(?i)^\s*(?:sentences?|claims?|lines?|phrases?|wordings?|bullets?|rows?|quotes?)$`)
	// reEditBefore: an editing or withdrawal word right before the quote takes it as its object ('I withdrew the "…"
	// sentence', 'Strike the "…" line', 'retracted my "…" claim'); one that acts on something earlier in the sentence
	// ('I removed the flaky test, and the run printed the "…" line') does not (round 24f, trilix on #200 at f6f58c6).
	reEditBefore = regexp.MustCompile(`(?i)\b(?:withdr[ae]w\w*|took\s+back|tak(?:e|es|en|ing)\s+back|retract\w*|str(?:uck|ike|ikes|iking|icken)|drop(?:s|ped|ping)?|delet\w*|remov\w*|rephras\w*|reword\w*|replac\w*|correct(?:ed|s|ing)|edit(?:s|ed|ing)?|rewr(?:ote|ite|ites|itten|iting)|cut(?:s|ting)?|scrap\w*|discard\w*)\s+(?:(?:the|my|our|your|their|his|her|its|that|this|these|those|a|an)\s+)?$`)
	// reEditAfter: the words after the noun say what happened to the words ('the "…" claim is gone', '… was removed',
	// '… is wrong').
	reEditAfter = regexp.MustCompile(`(?i)^\s*(?:is|was|are|were|has\s+been|have\s+been|got|gets)\s+(?:(?:now|already|since|also)\s+)*(?:gone|withdrawn|removed|deleted|dropped|retracted|struck|stricken|cut|replaced|rephrased|reworded|corrected|edited|rewritten|scrapped|discarded|wrong|false|incorrect|out)\b`)
)

// namedQuoteIsOwnClaim: a quote that a noun for words follows ('the "…" sentence', '"…" line') is a mention only when
// an editing or withdrawal word governs it, right before the quote or just after the noun; otherwise it is read as the
// writer's own words, as before round 24c (round 24e, trilix on #200 at 9757b26: "I saw the "…" line in the output.").
// named is the matched text after the quote, rest what follows it.
func namedQuoteIsOwnClaim(before, named, rest string) bool {
	if !reNamingNoun.MatchString(named) {
		return false
	}
	return !(reEditBefore.MatchString(before) && !editWordIsAdjective(before)) && !reEditAfter.MatchString(rest) && !editTakesQuote(before, rest)
}

var (
	// reEditVerb: one word that edits or withdraws words ("deleted", "withdrew", "struck").
	reEditVerb = regexp.MustCompile(`(?i)^(?:withdr[ae]w\w*|retract\w*|str(?:uck|ike|ikes|iking|icken)|drop(?:s|ped|ping)?|delet\w*|remov\w*|rephras\w*|reword\w*|replac\w*|correct(?:ed|s|ing)|edit(?:s|ed|ing)?|rewr(?:ote|ite|ites|itten|iting)|cut(?:s|ting)?|scrap\w*|discard\w*)$`)
	// reTakeVerb, reCrossVerb: verbs that edit only with a particle ("took out", "took … back", "crossed out").
	reTakeVerb  = regexp.MustCompile(`(?i)^(?:take|takes|took|taken|taking)$`)
	reCrossVerb = regexp.MustCompile(`(?i)^(?:cross|crosses|crossed|crossing)$`)
	editDets    = map[string]bool{"the": true, "my": true, "our": true, "your": true, "their": true, "his": true, "her": true,
		"its": true, "that": true, "this": true, "these": true, "those": true, "a": true, "an": true, "both": true, "all": true,
		"every": true, "each": true, "two": true, "three": true, "four": true, "some": true, "several": true}
	editParticles = map[string]bool{"out": true, "off": true, "away": true, "back": true, "down": true}
	// editStops: words that end a noun phrase, so they cannot be an adjective before the quote.
	editStops = map[string]bool{"and": true, "or": true, "but": true, "so": true, "then": true, "it": true, "which": true,
		"who": true, "is": true, "was": true, "are": true, "were": true, "to": true, "of": true, "in": true, "on": true,
		"for": true, "with": true, "as": true, "also": true, "i": true, "we": true, "you": true, "they": true, "he": true,
		"she": true, "not": true, "saw": true, "see": true, "has": true, "had": true, "have": true}
)

// editTakesQuote: the words right before a named quote are an edit verb, an optional particle, determiners or a
// quantifier, and at most two adjectives ("deleted the old", "struck out the", "removed both", "withdrew my
// earlier"), or a take verb whose "back" follows the noun ("took the "…" claim back") (round 25, trilix's follow-up
// list on #200). A comma or other mark between them ends the phrase, so an edit word on something earlier does not
// count ("I removed the flaky test, and the log has the usual "…" line").
func editTakesQuote(before, rest string) bool {
	words := strings.Fields(before)
	i := len(words) - 1
	word := func() string { return strings.ToLower(strings.TrimRight(words[i], ",")) }
	// adjectives: up to two, a comma between them allowed ("the stale, wrong")
	adjs := 0
	for ; adjs < 2 && i >= 0 && !editDets[word()] && !editStops[word()] && (!reEditVerb.MatchString(word()) || afterDet(words, i)) && !editParticles[word()]; adjs++ {
		if strings.ContainsAny(words[i], ".;:!?") {
			return false
		}
		i--
	}
	dets := 0
	for i >= 0 && editDets[word()] && dets < 3 {
		if strings.ContainsAny(words[i], ",.;:!?") {
			return false
		}
		i--
		dets++
	}
	particle := ""
	if i >= 0 && editParticles[word()] && !strings.ContainsAny(words[i], ",.;:!?") {
		particle = word()
		i--
	}
	if i < 0 || strings.ContainsAny(words[i], ",.;:!?") {
		return false
	}
	// adjectives need a determiner or particle before them: without one, the "verb" is a participle describing the
	// subject ("The rewritten tests print "…" lines") (round 25b, trilix on #201)
	if adjs > 0 && dets == 0 && particle == "" {
		return false
	}
	verb := word()
	switch {
	case reEditVerb.MatchString(verb):
		return true
	case reTakeVerb.MatchString(verb):
		return particle == "out" || particle == "back" || (particle == "" && dets > 0 && reBackAfter.MatchString(rest))
	case reCrossVerb.MatchString(verb):
		return particle == "out" || particle == "off"
	}
	return false
}

// reBackAfter: "back" right after the noun ("took the "…" claim back").
var reBackAfter = regexp.MustCompile(`(?i)^\s*back\b`)

var (
	// runSubjects: a subject that is the run or its output, not a person, agent or tool (round 27, trilix on #201 (b)).
	runSubjects = map[string]bool{"run": true, "runs": true, "suite": true, "suites": true, "test": true, "tests": true,
		"output": true, "outputs": true, "log": true, "logs": true, "ci": true, "build": true, "builds": true, "job": true,
		"jobs": true, "runner": true, "runners": true}
	// runOutputVerbs: verbs that say what a run printed.
	runOutputVerbs = map[string]bool{"prints": true, "printed": true, "shows": true, "showed": true, "logs": true,
		"logged": true, "emits": true, "emitted": true, "gives": true, "gave": true, "returns": true, "returned": true,
		"produces": true, "produced": true, "reports": true, "reported": true, "records": true, "recorded": true}
)

// runReportsOutput: reMentionVerb's subject and verb say the run printed the quote ("The suite printed "…"", "CI
// logged "…""): the writer reports the output, a claim that is checked, not someone else's words.
func runReportsOutput(subject, verb string) bool {
	return runSubjects[strings.ToLower(subject)] && runOutputVerbs[strings.ToLower(verb)]
}

// reConditionLead: a time or condition word stands in the quote's clause before it ("When CI reports "…" I'll deploy",
// "We merge only if the build shows "…""): it is a plan's condition, and the quote stays as before round 27 (rounds
// 27b-c, trilix on #203). A clause after a comma ("When I reran it, the suite printed "…"") is a report.
var reConditionLead = regexp.MustCompile(`(?i)\b(?:when|whenever|once|as\s+soon\s+as|after|until|till|if|unless|before)\b[^,;:.!?]*$`)

// afterDet: words[i] comes right after a determiner, so an edit participle there is an adjective ("the corrected").
func afterDet(words []string, i int) bool {
	return i > 0 && editDets[strings.ToLower(words[i-1])]
}

// editWordIsAdjective: the last word before the quote is an edit participle right after a determiner ("printed the
// corrected "…" line"): it describes the words, it does not edit them, so reEditBefore's match does not count and
// editTakesQuote decides from the verb before it (round 26, trilix's follow-up (a) on #201).
func editWordIsAdjective(before string) bool {
	words := strings.Fields(before)
	n := len(words) - 1
	return n >= 1 && reEditVerb.MatchString(strings.ToLower(words[n])) && afterDet(words, n)
}

// reQuoteNamesAThing: a quote right before a noun that names a kind of thing ('the "failing test" false alarm', 'the
// "tests pass" case', 'a "suite passed" pattern') is a name, not the writer's words (round 28, a Stop false alarm on
// 12 Dec: 'the fix for the "failing test" false alarm' was read as a fail claim).
var reQuoteNamesAThing = regexp.MustCompile(`(?i)^\s*(?:false\s+alarms?|false\s+positives?|false\s+negatives?|alarms?|bugs?|cases?|shapes?|patterns?|kinds?|types?|variants?)\b`)

var (
	// reCondWord: a time or condition word (reConditionLead's words).
	reCondWord = regexp.MustCompile(`(?i)\b(?:when|whenever|once|as\s+soon\s+as|after|until|till|if|unless|before)\b`)
	// reClauseJoin: a word that starts a new clause without a mark ("… after lunch and the suite printed …").
	reClauseJoin = regexp.MustCompile(`(?i)\b(?:and|then|so)\b`)
	// reHabitAfter: a when/whenever/if clause right after the quote ("… prints "…" when every test is green").
	reHabitAfter = regexp.MustCompile(`(?i)^\s*(?:only\s+)?(?:when|whenever|if|once|as\s+soon\s+as|each\s+time|every\s+time)\b`)
	// presentReportVerbs: the present tense of runOutputVerbs, which says what a run does, not what it did.
	presentReportVerbs = map[string]bool{"prints": true, "shows": true, "logs": true, "emits": true, "gives": true,
		"returns": true, "produces": true, "reports": true, "records": true}
)

// conditionGoverns: reConditionLead matches and no "and", "then" or "so" stands between its last time or condition
// word and the quote, so the quote is that clause's condition (round 29, trilix after #203: "I tested it after lunch
// and the suite printed "…"" reports).
//
// Rounds 30-31 (trilix's holdout on #204): a past report verb reports, whatever follows ("After rebasing the suite
// printed "…", so I'll merge."); with a present verb, a promise after the quote ("… I'll deploy.") keeps the condition
// whatever "and", "then" or "so" stands inside it.
func conditionGoverns(before, verb, after string) bool {
	if !reConditionLead.MatchString(before) {
		return false
	}
	if pastReportVerb(verb) {
		return false // round 31: a past report reports, whatever promise follows ("…, so I'll merge.")
	}
	if promiseAfter(after) {
		return true
	}
	locs := reCondWord.FindAllStringIndex(before, -1)
	return len(locs) > 0 && !reClauseJoin.MatchString(before[locs[len(locs)-1][1]:])
}

// reportsHabit: a present-tense report verb with a when/whenever/if clause after the quote says what the run does
// whenever something holds ("The suite prints "…" when every test is green."), not what this run printed (round 29).
// A clause with "I" or "we" and "now" is this run (round 30: "… when I rerun it now.").
func reportsHabit(verb, rest string) bool {
	if reFirstPerson.MatchString(rest) && reNowWord.MatchString(rest) {
		return false
	}
	return presentReportVerbs[strings.ToLower(verb)] && reHabitAfter.MatchString(rest)
}

var (
	// rePromiseAfter: a promise or a request after the quote ("…, we'll merge.", "… I'll deploy.", "… please tag it.").
	rePromiseAfter = regexp.MustCompile(`(?i)['’]ll\b|\b(?:will|shall|going\s+to|let['’]s|please)\b`)
	reNowWord      = regexp.MustCompile(`(?i)\bnow\b`)
	// reMethodFail: reOldFail's method wording ("started with failing tests", "with a failing test first").
	reMethodFail = regexp.MustCompile(`(?i)^(?:start|starts|started|starting|begin|begins|began|beginning|with)\b`)
	// reFailAfter: a fail word later in the clause ("…, and it still fails").
	reFailAfter = regexp.MustCompile(`(?i)\b(?:it|they|tests?|suite|build|ci|run)\s+(?:(?:still|now|also|again)\s+)*(?:fails|failed|breaks|(?:is|are|was|were)\s+(?:(?:still|now|also|again)\s+)*(?:failing|broken|red))\b|\b(?:tests|they)\s+(?:(?:still|now|also|again)\s+)*fail\b`)
	// reNamePredicate: a pass or fail verb right after a naming noun makes the noun the subject ('The "npm test" checks
	// pass now.'), not a name (round 30).
	reNamePredicate = regexp.MustCompile(`(?i)^\s*(?:false\s+\w+|\w+)\s+(?:(?:now|all|still|also)\s+)*(?:pass|passes|passed|fail|fails|failed|are|is|were|was)\b`)
)

// pastReportVerb: a report verb in the past tense ("printed", "showed", "gave").
func pastReportVerb(verb string) bool {
	v := strings.ToLower(verb)
	return strings.HasSuffix(v, "ed") || v == "gave" || v == "shown" || v == "said" || v == "wrote"
}

// quoteNamesAThing: reQuoteNamesAThing, unless a pass or fail verb follows the noun.
func quoteNamesAThing(after string) bool {
	return reQuoteNamesAThing.MatchString(after) && !reNamePredicate.MatchString(after)
}

// stripOldFail: reOldFail's matches taken out, except that its method wording ("began with a failing test") stays when
// a fail word follows it in the clause: "CI began with a failing test, and it still fails." reports a failure now
// (round 30).
func stripOldFail(s string) string {
	var b strings.Builder
	last := 0
	for _, loc := range reOldFail.FindAllStringIndex(s, -1) {
		if reMethodFail.MatchString(s[loc[0]:loc[1]]) && reFailAfter.MatchString(s[loc[1]:]) {
			continue
		}
		b.WriteString(s[last:loc[0]])
		b.WriteString(" ")
		last = loc[1]
	}
	b.WriteString(s[last:])
	return b.String()
}

var (
	// rePresentPromise: a plain present-tense promise after a comma ("…, we tag it.", "…, I merge.") (round 32, trilix's
	// follow-up (a) on #204).
	rePresentPromise = regexp.MustCompile(`(?i),\s*(?:then\s+)?(?:i|we)\s+([a-z]+)\b`)
	// reNamedTestSubject: a test named by its function, bare or double-quoted, maybe after "the test", right before a
	// verb ('"TestParse" is still failing', 'The test "test_parse" fails') (round 32).
	reNamedTestSubject = regexp.MustCompile(`(?:(?i:\bthe\s+test)\s+)?(?:["“]\s*)?\b(?:Test[A-Z_0-9]\w*|test_\w+)\b(?:\s*["”])?(\s+(?i:is|was|are|still|now|fails|failed|passes|passed|keeps)\b)`)
	// reRelayLead: a clause that opens with a subject and a reporting verb ("trilix reports …", "The reviewer says …").
	reRelayLead = regexp.MustCompile(`(?i)^\s*(?:the\s+)?([a-z][\w-]*)\s+(?:reports|reported|says|said|claims|claimed|finds|found|sees|saw|counts|counted|lists|listed)\b`)
	// otherPartySubjects, reOtherPartyRun: round 33 (trilix): a relay needs a reviewer, agent or person as the subject,
	// or another party's own run named in the clause ("in its holdout"); any other subject (a run tool) stays checked.
	otherPartySubjects = map[string]bool{"reviewer": true, "reviewers": true, "agent": true, "colleague": true, "teammate": true,
		"maintainer": true, "author": true, "user": true, "customer": true, "someone": true, "somebody": true, "he": true, "she": true}
	reOtherPartyRun  = regexp.MustCompile(`(?i)\b(?:in|on|from|at)\s+(?:its|their|his|her)\s+(?:own\s+)?(?:holdout|machine|ci|runs?|side|branch|checkout|environment|setup|laptop|copy|fork|sandbox|tests?|suite)\b`)
	reRelayClauseEnd = regexp.MustCompile(`(?i),\s*(?:and|but)\b|;`)
	// pastLikeVerbs: verbs after "I"/"we" that report rather than promise.
	pastLikeVerbs = map[string]bool{"was": true, "were": true, "did": true, "had": true, "saw": true, "ran": true,
		"got": true, "made": true, "wrote": true, "found": true, "knew": true, "thought": true, "am": true, "are": true}
)

// promiseAfter: a promise or a request after the quote, including a plain present-tense one after a comma
// ("…, we tag it.").
func promiseAfter(after string) bool {
	if rePromiseAfter.MatchString(after) {
		return true
	}
	m := rePresentPromise.FindStringSubmatch(after)
	return m != nil && !strings.HasSuffix(strings.ToLower(m[1]), "ed") && !pastLikeVerbs[strings.ToLower(m[1])]
}

// prepRound32, applied to each sentence after unwrapOwnQuote: a sentence that opens with someone else's report is that
// agent's claim and is read as empty (relayedReport), and a test named by its function and followed by a verb reads as
// "the test" ('"TestParse" is still failing.'). Round 32 also asks a later fail word in stripOldFail for a subject of
// its own (reFailAfter: "it still fails", not "saw it fail").
func prepRound32(s string) string {
	if e := relayedReport(s); e >= 0 {
		// round 33: only the relayed clause goes; the writer's own clause after ", but" / ", and" / ";" stays
		rest := reRelayRestLead.ReplaceAllString(s[e:], "")
		if strings.TrimSpace(strings.Trim(rest, ".!")) == "" {
			return " "
		}
		s = rest
	}
	return namedFailingTest(s)
}

// relayedReport: where the clause that opens the sentence ends, when that clause is someone else reporting ("trilix
// reports 3 failing tests in its holdout", "The reviewer says two tests fail"): that agent's report, not the writer's
// claim (round 32). -1 when it is not a relay: a run tool as the subject ("Vitest reports …") is the writer's own run.
func relayedReport(s string) int {
	m := reRelayLead.FindStringSubmatch(s)
	if m == nil {
		return -1
	}
	end := len(s)
	if loc := reRelayClauseEnd.FindStringIndex(s); loc != nil {
		end = loc[0]
	}
	if subj := strings.ToLower(m[1]); otherPartySubjects[subj] || (!runSubjects[subj] && reOtherPartyRun.MatchString(s[:end])) { // round 34: "CI … on its side" is CI's own
		return end
	}
	return -1
}

var (
	reRelayRestLead = regexp.MustCompile(`(?i)^\s*(?:,\s*(?:and|but)|;)\s*`)
	reFailWordAhead = regexp.MustCompile(`(?i)^[^,;]*?\b(?:fail|fails|failing|broken|red)\b`) // round 34: not a past "failed before my fix"
)

// namedFailingTest: a test named by its function and followed by a verb reads as "the test" when its clause says it
// fails ('"TestParse" is still failing.'). A named test's pass is left as it was: one test passing is not disproved by a
// run where another test failed (round 33).
func namedFailingTest(s string) string {
	var b strings.Builder
	last := 0
	for _, m := range reNamedTestSubject.FindAllStringSubmatchIndex(s, -1) {
		if !reFailWordAhead.MatchString(s[m[2]:]) {
			continue
		}
		b.WriteString(s[last:m[0]])
		b.WriteString("the test")
		last = m[2]
	}
	b.WriteString(s[last:])
	return b.String()
}
