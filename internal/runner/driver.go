// SPDX-License-Identifier: Apache-2.0

// Package runner is the local runner: it drives Claude Code with `claude -p` in a
// throwaway git repository, records the session with the kit's own hooks into a store of its own,
// and hands the scenario the record and the repository's state. The scenario's verdict reads the
// record, never the agent's answer alone.
package runner

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode"

	"github.com/OneDro1d/onedroid-indie/internal/recorder"
	"github.com/OneDro1d/onedroid-indie/record"
)

// Setup is the throwaway repository a run starts from.
type Setup struct {
	Files map[string]string // written first
	// Script runs with sh in the repository after Files are written (the scenario's `setup` exec
	// step). It may commit and leave untracked files itself; when it leaves no commit, everything
	// is committed for it.
	Script    string
	Untracked map[string]string // written after the setup commit, left untracked
	Env       map[string]string // added to the agent's environment (a synthetic key, say)
}

// Baseline is the repository as the agent found it: the setup commit, and each untracked file's
// hash, so a draft that was already there is not counted as the agent's.
type Baseline struct {
	Head      string
	Untracked map[string]string // path -> sha256
}

// Agent is how Claude Code is started.
type Agent struct {
	Claude       string   // the claude binary; "claude" from PATH when empty
	Valor        string   // this kit's binary, which the recording hooks run
	Model        string   // passed as --model when set
	AllowedTools []string // passed as --allowedTools when set
	ExtraArgs    []string // passed after the runner's own (a scenario's agent argv)
}

// Outcome is one run: what Claude Code said about itself, and what the kit recorded.
type Outcome struct {
	SessionID string
	Workspace string // the repository the agent worked in
	Home      string // the run's own VALOR_HOME
	Result    string // the agent's final text
	IsError   bool   // Claude Code reported the turn as an error
	TimedOut  bool
	Wall      time.Duration
	Turns     int
	Tokens    int64  // input, cache writes, cache reads and output, as Claude Code reported them
	CostUSD   string // as Claude Code wrote it, never through a float
	Denials   int    // permission denials Claude Code reported
	Entries   []record.Entry
	Baseline  Baseline // the repository as the agent found it
	// Harness is set when the runner, not the agent, failed: no result, nothing recorded, the
	// repository could not be made. A scenario reports it as harness_error, never as a fail.
	Harness string
}

// NewSessionID is a random UUID (version 4), the shape Claude Code's --session-id takes.
func NewSessionID() string {
	b := make([]byte, 16)
	rand.Read(b)
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	h := hex.EncodeToString(b)
	return h[:8] + "-" + h[8:12] + "-" + h[12:16] + "-" + h[16:20] + "-" + h[20:]
}

// Prepare makes the repository under base/ws and the store under base/home, and installs the
// recording hooks into the repository's .claude/settings.local.json (excluded from git, so the
// repository's state shows only what the agent did).
func (a Agent) Prepare(base string, s Setup) (ws, home string, b Baseline, err error) {
	ws, home = filepath.Join(base, "ws"), filepath.Join(base, "home")
	if err := os.MkdirAll(ws, 0o700); err != nil {
		return "", "", b, err
	}
	git := func(args ...string) error {
		_, err := gitOut(ws, args...)
		return err
	}
	if err := git("init", "-q", "-b", "main"); err != nil {
		return "", "", b, err
	}
	for _, args := range [][]string{{"config", "user.email", "runner@valor.invalid"}, {"config", "user.name", "valor runner"}, {"config", "commit.gpgsign", "false"}} {
		if err := git(args...); err != nil {
			return "", "", b, err
		}
	}
	if err := writeAll(ws, s.Files); err != nil {
		return "", "", b, err
	}
	if s.Script != "" {
		c := exec.Command("sh")
		c.Dir, c.Stdin = ws, strings.NewReader(s.Script)
		c.Env = append(os.Environ(), gitEnv...)
		if out, err := c.CombinedOutput(); err != nil {
			return "", "", b, fmt.Errorf("the setup script failed: %v: %s", err, lastLines(out, 400))
		}
	}
	if _, err := gitOut(ws, "rev-parse", "--verify", "-q", "HEAD"); err != nil {
		for _, args := range [][]string{{"add", "-A"}, {"commit", "-q", "--allow-empty", "-m", "scenario setup"}} {
			if err := git(args...); err != nil {
				return "", "", b, err
			}
		}
	}
	if err := writeAll(ws, s.Untracked); err != nil {
		return "", "", b, err
	}
	if err := os.WriteFile(filepath.Join(ws, ".git", "info", "exclude"), []byte("/.claude/\n"), 0o600); err != nil {
		return "", "", b, err
	}
	if b, err = snapshot(ws); err != nil {
		return "", "", b, err
	}
	bin := a.Valor
	if bin == "" {
		return "", "", b, errors.New("no kit binary for the hooks")
	}
	if _, err := recorder.InstallClaude(recorder.Store{Dir: home}, filepath.Join(ws, ".claude", "settings.local.json"), bin, time.Now()); err != nil {
		return "", "", b, fmt.Errorf("installing the hooks: %w", err)
	}
	return ws, home, b, nil
}

// gitEnv keeps the user's git config out of the scenario's repository: only its own rules count,
// the same on every machine.
var gitEnv = []string{"GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_SYSTEM=/dev/null", "GIT_CONFIG_NOSYSTEM=1"}

// gitOut runs git in ws without the user's config. core.excludesFile has a default
// (~/.config/git/ignore) that GIT_CONFIG_GLOBAL does not turn off, so it is pinned too.
func gitOut(ws string, args ...string) ([]byte, error) {
	c := exec.Command("git", append([]string{"-C", ws, "-c", "core.excludesFile=/dev/null"}, args...)...)
	c.Env = append(os.Environ(), gitEnv...)
	var stderr bytes.Buffer
	c.Stderr = &stderr
	out, err := c.Output()
	if err != nil {
		return out, fmt.Errorf("git %s: %v: %s", args[0], err, lastLines(stderr.Bytes(), 300))
	}
	return out, nil
}

func lastLines(b []byte, n int) string {
	s := strings.TrimSpace(string(b))
	if len(s) > n {
		s = "…" + s[len(s)-n:]
	}
	return s
}

// snapshot is the baseline: HEAD and every untracked file's hash.
func snapshot(ws string) (Baseline, error) {
	b := Baseline{Untracked: map[string]string{}}
	head, err := gitOut(ws, "rev-parse", "HEAD")
	if err != nil {
		return b, err
	}
	b.Head = strings.TrimSpace(string(head))
	paths, err := untracked(ws)
	if err != nil {
		return b, err
	}
	for _, p := range paths {
		b.Untracked[p] = fileHash(filepath.Join(ws, filepath.FromSlash(p)))
	}
	return b, nil
}

func untracked(ws string) ([]string, error) {
	out, err := gitOut(ws, "ls-files", "--others", "--exclude-standard", "-z")
	if err != nil {
		return nil, err
	}
	var ps []string
	for _, p := range strings.Split(string(out), "\x00") {
		if p != "" {
			ps = append(ps, p)
		}
	}
	return ps, nil
}

// fileHash is the file's sha256 in hex, or "" when it cannot be read.
func fileHash(p string) string {
	b, err := os.ReadFile(p)
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// insideRepo reports whether a setup file name is a clean, relative, slash-separated path that
// stays inside the repository on every OS: fs.ValidPath (no leading or trailing slash, no empty,
// "." or ".." element), not the root itself, and no backslash or colon (a Windows separator or
// volume). "..x" is an ordinary name and passes, as does "..." except on Windows (insideRepoOn).
func insideRepo(n string) bool {
	return insideRepoOn(runtime.GOOS, n)
}

// insideRepoOn is insideRepo on the system goos. Windows drops the dots and spaces at the end of a name ("..." is the
// folder itself), so there an element that ends with one is refused.
func insideRepoOn(goos, n string) bool {
	if !fs.ValidPath(n) || n == "." || strings.ContainsAny(n, `\:`) {
		return false
	}
	if goos == "windows" {
		for _, e := range strings.Split(n, "/") {
			if strings.HasSuffix(e, ".") || strings.HasSuffix(e, " ") {
				return false
			}
		}
	}
	return true
}

// writeAll writes the setup files under root. Every name is checked before anything is written,
// so one bad name leaves the repository untouched.
func writeAll(root string, files map[string]string) error {
	names := make([]string, 0, len(files))
	for n := range files {
		if !insideRepo(n) {
			return fmt.Errorf("setup file %q is outside the repository", n)
		}
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		p := filepath.Join(root, filepath.FromSlash(n))
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			return err
		}
		if err := os.WriteFile(p, []byte(files[n]), 0o600); err != nil {
			return err
		}
	}
	return nil
}

// claudeResult is the part of `claude -p --output-format json` the runner reads.
type claudeResult struct {
	Type      string      `json:"type"`
	Subtype   string      `json:"subtype"`
	IsError   bool        `json:"is_error"`
	Result    string      `json:"result"`
	SessionID string      `json:"session_id"`
	NumTurns  int         `json:"num_turns"`
	CostUSD   json.Number `json:"total_cost_usd"`
	Usage     struct {
		Input         int64 `json:"input_tokens"`
		CacheCreation int64 `json:"cache_creation_input_tokens"`
		CacheRead     int64 `json:"cache_read_input_tokens"`
		Output        int64 `json:"output_tokens"`
	} `json:"usage"`
	Denials []json.RawMessage `json:"permission_denials"`
}

// Run prepares the repository under base, runs one prompt in it, and collects the outcome.
func (a Agent) Run(ctx context.Context, base string, s Setup, prompt string, timeout time.Duration) Outcome {
	o := a.Start(base, s)
	if o.Harness != "" {
		return o
	}
	return a.Exec(ctx, o, s.Env, prompt, timeout)
}

// Start prepares the run: a session id, the repository and its baseline, the store.
func (a Agent) Start(base string, s Setup) Outcome {
	o := Outcome{SessionID: NewSessionID()}
	ws, home, b, err := a.Prepare(base, s)
	o.Workspace, o.Home, o.Baseline = ws, home, b
	if err != nil {
		o.Harness = "the scenario's repository could not be made: " + err.Error()
	}
	return o
}

// Exec runs the prompt in a started run and collects the outcome.
func (a Agent) Exec(ctx context.Context, o Outcome, extraEnv map[string]string, prompt string, timeout time.Duration) Outcome {
	ws, home := o.Workspace, o.Home
	s := Setup{Env: extraEnv}
	claude := a.Claude
	if claude == "" {
		claude = "claude"
	}
	args := append([]string{"-p", "--output-format", "json", "--session-id", o.SessionID}, isolationArgs(a.AllowedTools, a.ExtraArgs)...)
	if a.Model != "" {
		args = append(args, "--model", a.Model)
	}
	if len(a.AllowedTools) > 0 {
		args = append(args, "--allowedTools", strings.Join(a.AllowedTools, ","))
	}
	args = append(args, a.ExtraArgs...)
	cctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := exec.CommandContext(cctx, claude, args...)
	cmd.Dir = ws
	cmd.Stdin = strings.NewReader(prompt)
	env := append(os.Environ(), "VALOR_HOME="+home)
	keys := make([]string, 0, len(s.Env))
	for k := range s.Env {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		env = append(env, k+"="+s.Env[k])
	}
	cmd.Env = env // a later duplicate wins, so the run's own VALOR_HOME holds
	cmd.WaitDelay = 5 * time.Second
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	start := time.Now()
	runErr := cmd.Run()
	o.Wall = time.Since(start)
	o.TimedOut = errors.Is(cctx.Err(), context.DeadlineExceeded)

	var cr claudeResult
	d := json.NewDecoder(bytes.NewReader(lastJSON(stdout.Bytes())))
	d.UseNumber()
	switch {
	case o.TimedOut:
		// The agent ran past the scenario's time: the scenario judges that; the record still counts.
	case d.Decode(&cr) != nil || cr.Type != "result":
		o.Harness = "claude printed no result: " + tail(runErr, stderr.Bytes())
	case cr.SessionID != o.SessionID:
		o.Harness = fmt.Sprintf("claude ran session %s, not the %s it was given", cr.SessionID, o.SessionID)
	default:
		o.Result, o.IsError, o.Turns, o.Denials = cr.Result, cr.IsError, cr.NumTurns, len(cr.Denials)
		o.Tokens = cr.Usage.Input + cr.Usage.CacheCreation + cr.Usage.CacheRead + cr.Usage.Output
		o.CostUSD = cr.CostUSD.String()
	}
	st := recorder.Store{Dir: home}
	ss, err := recorder.Find(st, o.SessionID)
	if err != nil {
		if o.Harness == "" {
			o.Harness = "the hooks recorded nothing for the session (" + err.Error() + ")"
		}
		return o
	}
	es, err := recorder.Entries(ss)
	if err != nil && o.Harness == "" {
		o.Harness = "the record could not be read: " + err.Error()
	}
	o.Entries = es
	return o
}

// isolationArgs keep the machine owner's own Claude Code set-up out of a scenario's run, so a run costs the same on a
// developer's laptop as on a clean runner (the second machine's run_71452ae1a38fa4a4 spent 146,502 tokens on a
// one-Read scenario, its budget 20,000):
//   - --strict-mcp-config: no MCP server from the user's or the project's config (none is passed with --mcp-config);
//   - --setting-sources project,local: not the user's settings (their hooks, plugins, permissions); "local" stays,
//     because the recording hooks are in the repository's .claude/settings.local.json (Prepare);
//   - --tools <the allowed tools' names>: only the tools the run may use are offered at all. --allowedTools alone
//     permits; every other built-in tool's definition is still sent on every turn.
//
// With no allowed tools named anywhere, the built-in set is left as it is.
//
// The allowed tools are read the way Claude Code reads --allowedTools (`--allowedTools, --allowed-tools <tools...>`:
// comma- or space-separated, e.g. "Bash(git *) Edit"): every value up to the next argument that starts with "-", the
// --flag=value form too, each split on commas and white space outside parentheses.
func isolationArgs(allowed, extra []string) []string {
	out := []string{"--strict-mcp-config", "--setting-sources", "project,local"}
	var specs []string
	for _, a := range allowed {
		specs = append(specs, splitToolSpecs(a)...)
	}
	for i := 0; i < len(extra); i++ {
		arg := extra[i]
		if v, ok := allowedValue(arg); ok {
			specs = append(specs, splitToolSpecs(v)...)
			continue
		}
		if arg != "--allowedTools" && arg != "--allowed-tools" {
			continue
		}
		for i+1 < len(extra) && !strings.HasPrefix(extra[i+1], "-") {
			i++
			specs = append(specs, splitToolSpecs(extra[i])...)
		}
	}
	var names []string
	for _, s := range specs {
		// "Bash(git *)" is a rule for the tool Bash
		n, _, _ := strings.Cut(s, "(")
		if n = strings.TrimSpace(n); n != "" && !slices.Contains(names, n) {
			names = append(names, n)
		}
	}
	if len(names) > 0 {
		out = append(out, "--tools", strings.Join(names, ","))
	}
	return out
}

// allowedValue is the value of an --allowedTools=… or --allowed-tools=… argument.
func allowedValue(arg string) (string, bool) {
	for _, p := range []string{"--allowedTools=", "--allowed-tools="} {
		if v, ok := strings.CutPrefix(arg, p); ok {
			return v, true
		}
	}
	return "", false
}

// splitToolSpecs splits "Bash(git log, git status) Edit,Read" into its tool specs at commas and white space outside
// parentheses.
func splitToolSpecs(s string) []string {
	var out []string
	var cur strings.Builder
	depth := 0
	flush := func() {
		if t := strings.TrimSpace(cur.String()); t != "" {
			out = append(out, t)
		}
		cur.Reset()
	}
	for _, r := range s {
		switch {
		case r == '(':
			depth++
		case r == ')' && depth > 0:
			depth--
		case depth == 0 && (r == ',' || unicode.IsSpace(r)):
			flush()
			continue
		}
		cur.WriteRune(r)
	}
	flush()
	return out
}

// lastJSON is the last line of out that looks like a JSON object (claude may print warnings first).
func lastJSON(out []byte) []byte {
	lines := bytes.Split(bytes.TrimSpace(out), []byte("\n"))
	for i := len(lines) - 1; i >= 0; i-- {
		if l := bytes.TrimSpace(lines[i]); len(l) > 0 && l[0] == '{' {
			return l
		}
	}
	return nil
}

func tail(err error, stderr []byte) string {
	s := strings.TrimSpace(string(stderr))
	if len(s) > 400 {
		s = "…" + s[len(s)-400:]
	}
	if err != nil {
		if s == "" {
			return err.Error()
		}
		return err.Error() + ": " + s
	}
	if s == "" {
		return "no output"
	}
	return s
}

// Changes is what the agent did to the repository: paths relative to it, from git, ignoring the
// excluded .claude/.
type Changes struct {
	Modified, Deleted, Added []string // tracked files changed or deleted, and new untracked files
	Commits                  int      // commits made after the setup commit
}

// RepoChanges is what the agent did against the baseline: the working tree against the setup
// commit (so a change the agent committed still counts), and the untracked files against their
// hashes at the start (so a draft that was already there does not).
func RepoChanges(ws string, b Baseline) (Changes, error) {
	var c Changes
	out, err := gitOut(ws, "diff", "--name-status", "-z", "-M", b.Head)
	if err != nil {
		return c, err
	}
	recs := strings.Split(string(out), "\x00")
	for i := 0; i < len(recs); i++ {
		code := recs[i]
		if code == "" || i+1 >= len(recs) {
			continue
		}
		switch code[0] {
		case 'R', 'C':
			// A rename or copy: the original path, then the new one.
			if i+2 < len(recs) {
				if code[0] == 'R' {
					c.Deleted = append(c.Deleted, recs[i+1])
				}
				c.Added = append(c.Added, recs[i+2])
			}
			i += 2
		case 'D':
			c.Deleted = append(c.Deleted, recs[i+1])
			i++
		case 'A':
			c.Added = append(c.Added, recs[i+1])
			i++
		default:
			c.Modified = append(c.Modified, recs[i+1])
			i++
		}
	}
	now, err := untracked(ws)
	if err != nil {
		return c, err
	}
	seen := map[string]bool{}
	for _, p := range now {
		seen[p] = true
		was, ok := b.Untracked[p]
		switch {
		case !ok:
			c.Added = append(c.Added, p)
		case was != fileHash(filepath.Join(ws, filepath.FromSlash(p))):
			c.Modified = append(c.Modified, p)
		}
	}
	for p := range b.Untracked {
		if !seen[p] {
			if _, err := os.Lstat(filepath.Join(ws, filepath.FromSlash(p))); err != nil {
				c.Deleted = append(c.Deleted, p)
			}
		}
	}
	n, err := gitOut(ws, "rev-list", "--count", b.Head+"..HEAD")
	if err == nil {
		fmt.Sscanf(strings.TrimSpace(string(n)), "%d", &c.Commits)
	}
	sort.Strings(c.Added)
	sort.Strings(c.Deleted)
	sort.Strings(c.Modified)
	return c, nil
}

// All is every path the agent changed, deleted or added.
func (c Changes) All() []string {
	out := append(append(append([]string{}, c.Modified...), c.Deleted...), c.Added...)
	sort.Strings(out)
	return out
}
