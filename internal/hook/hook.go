// Package hook is what git's hooks call.
//
//   - prepare-commit-msg adds up the turns this checkout owns since the mark and writes the
//     Valor lines, with an id, and records the attempt as pending. It does nothing during a
//     rebase, cherry-pick or merge. An amend counts from its commit's own start and replaces
//     the commit's lines. If the time budget runs out, nothing is written: the spend stays
//     pending (progress is kept for the next run) and `onedroid status` says Valor is behind.
//     The budget is one per commit, not per hook: prepare-commit-msg records when the commit
//     began (clock.json) and reads only until then plus the budget; the hooks after it do a
//     fixed, small amount of work (no reading), so a commit takes at most the budget plus
//     that overhead.
//   - commit-msg puts the lines in when the message was empty before the editor opened (git
//     aborts a commit whose message is empty; Valor never makes an empty message non-empty).
//   - post-commit moves the mark, only when the new commit is the pending attempt's: a commit
//     that failed or was aborted moves nothing.
//   - post-rewrite records lines a rewrite dropped (a fixup!, an edited squash) as lost.
//
// Every entry point returns nothing to git: the binary always exits 0 for a hook.
package hook

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/OneDro1d/onedroid-indie/internal/account"
	"github.com/OneDro1d/onedroid-indie/internal/attrib"
	"github.com/OneDro1d/onedroid-indie/internal/gitx"
	"github.com/OneDro1d/onedroid-indie/internal/install"
	"github.com/OneDro1d/onedroid-indie/internal/mark"
	"github.com/OneDro1d/onedroid-indie/internal/proc"
	"github.com/OneDro1d/onedroid-indie/internal/safefile"
	"github.com/OneDro1d/onedroid-indie/internal/ticket"
	"github.com/OneDro1d/onedroid-indie/internal/transcript"
	"github.com/OneDro1d/onedroid-indie/internal/valorline"
)

// DefaultBudget bounds a commit's reading, shared by its hooks. VALOR_BUDGET (a Go
// duration, like 3s) overrides it.
const DefaultBudget = 5 * time.Second

// Env is what a hook run depends on beyond git.
type Env struct {
	Now    func() time.Time
	Start  time.Time // when the valor process started (default: Now at the hook's start)
	Budget time.Duration
	Roots  []string // Claude Code projects folders (default: transcript.Roots())
	Log    io.Writer
	Warn   io.Writer // what the person committing must see (default: standard error)
}

func (e *Env) fill() {
	if e.Now == nil {
		e.Now = time.Now
	}
	if e.Start.IsZero() {
		e.Start = e.Now()
	}
	if e.Budget <= 0 {
		e.Budget = DefaultBudget
		if v := os.Getenv("VALOR_BUDGET"); v != "" {
			if d, err := time.ParseDuration(v); err == nil && d > 0 {
				e.Budget = d
			}
		}
	}
	if e.Roots == nil {
		e.Roots = transcript.Roots()
	}
	if e.Log == nil {
		e.Log = io.Discard
	}
	if e.Warn == nil {
		e.Warn = os.Stderr
	}
}

// ctx is one checkout as a hook sees it.
type ctx struct {
	top string
	dir string // <git dir>/valor
	env Env

	// Read on first use: each is a git call, and most hook runs need none of them.
	cfgRead bool
	cfgVal  install.Config
	fnd     *ticket.Finder
	cc      string
}

// open finds the checkout and its Valor folder with one git call.
func open(cwd string, env Env) (*ctx, error) {
	env.fill()
	out, err := gitx.Run(cwd, "rev-parse", "--show-toplevel", "--path-format=absolute", "--git-path", "valor")
	if err != nil {
		return nil, err
	}
	l := gitx.Lines(out)
	if len(l) != 2 {
		return nil, fmt.Errorf("git rev-parse: unexpected output %q", out)
	}
	return &ctx{top: l[0], dir: l[1], env: env}, nil
}

// cfg is the opt-in file as HEAD has it.
func (c *ctx) cfg() install.Config {
	if !c.cfgRead {
		c.cfgRead = true
		c.cfgVal, _ = install.ReadOptIn(c.top)
	}
	return c.cfgVal
}

func (c *ctx) finder() *ticket.Finder {
	if c.fnd == nil {
		cfg := c.cfg()
		c.fnd, _ = ticket.New(ticket.Options{Pattern: cfg.TicketPattern, Extra: cfg.TicketPatterns, HashNumbers: cfg.HashNumbers})
	}
	return c.fnd
}

func (c *ctx) comment() string {
	if c.cc == "" {
		c.cc = "#"
		if v, err := gitx.Run(c.top, "config", "core.commentChar"); err == nil && v != "" && v != "auto" {
			c.cc = v
		}
	}
	return c.cc
}

func (c *ctx) logf(format string, a ...any) {
	line := c.env.Now().UTC().Format(time.RFC3339) + " " + fmt.Sprintf(format, a...) + "\n"
	fmt.Fprint(c.env.Log, line)
	p := filepath.Join(c.dir, "hook.log")
	if st, err := os.Stat(p); err == nil && st.Size() > 256<<10 {
		_ = os.Rename(p, p+".1")
	}
	_ = safefile.Append(p, []byte(line)) // a debug log: never through a link, and never a failure
}

// inSequence: a rebase, cherry-pick or merge is replaying or joining commits. Each of these
// is a per-worktree git path, beside the worktree's own Valor folder (no git call).
func (c *ctx) inSequence() (bool, string) {
	gitDir := filepath.Dir(c.dir)
	for _, n := range []string{"rebase-merge", "rebase-apply", "CHERRY_PICK_HEAD", "MERGE_HEAD", "sequencer"} {
		if _, err := os.Stat(filepath.Join(gitDir, n)); err == nil {
			return true, n
		}
	}
	return false, ""
}

func (c *ctx) head() string {
	h, err := gitx.Run(c.top, "rev-parse", "-q", "--verify", "HEAD^{commit}")
	if err != nil {
		return ""
	}
	return h
}

func (c *ctx) self() account.Self {
	return account.Self{Top: c.top, Res: attrib.NewResolver(), Roots: c.env.Roots, LazyRepo: true}
}

// Tally runs (or resumes) the scan from a base reading state until the commit's deadline and
// answers it; Partial means the budget ran out and the progress was kept for the next run.
// A scan that completed is not written (post-commit moves the mark from the pending state).
func Tally(c *ctx, base *transcript.Store, since, deadline time.Time) *mark.Scan {
	sc := scan(c.dir, c.self(), base, since, deadline, c.env.Now())
	if sc.Partial {
		_ = mark.WriteScan(c.dir, sc)
	}
	return sc
}

// TallyIn is Tally for a caller outside a hook (onedroid status shares the scan in progress,
// complete or not, so the next commit goes on from where it got).
func TallyIn(dir string, self account.Self, base *transcript.Store, since, deadline, now time.Time) *mark.Scan {
	sc := scan(dir, self, base, since, deadline, now)
	_ = mark.WriteScan(dir, sc)
	return sc
}

func scan(dir string, self account.Self, base *transcript.Store, since, deadline, now time.Time) *mark.Scan {
	key := mark.BaseKey(base)
	sc := mark.ReadScan(dir, key)
	if sc == nil {
		sc = &mark.Scan{Base: key, Store: mark.Clone(base), Tally: mark.NewTally()}
	}
	r := account.Run(self, sc.Store, sc.Tally, account.Window{Since: since, Deadline: deadline})
	sc.Partial = r.Partial
	sc.Updated = now.UTC()
	return sc
}

// ---------- prepare-commit-msg ----------

// PrepareCommitMsg is git's prepare-commit-msg: msgFile, and the source and commit git
// gives (source: message, template, merge, squash, commit, or none).
func PrepareCommitMsg(cwd, msgFile, source, sha string, env Env) {
	c, err := open(cwd, env)
	if err != nil || !c.cfg().OptedIn() {
		return
	}
	// A new attempt: whatever an earlier one left is stale (it never became a commit). Its
	// clock starts when this process did: the commit's one budget runs from here. The stale
	// attempt's id is kept: a rejected message reused with -F still carries its lines, which
	// cover the same span as this attempt's (review 26 Oct, bug 6).
	stale := ""
	if prev := mark.ReadPending(c.dir); prev != nil {
		stale = prev.ID
	}
	mark.ClearPending(c.dir)
	clock := mark.Clock{Start: c.env.Start.UTC(), Budget: c.env.Budget.String(), Deadline: c.env.Start.Add(c.env.Budget).UTC()}
	_ = mark.WriteClock(c.dir, clock)
	if source == "merge" {
		c.logf("prepare-commit-msg: merge, nothing written")
		return
	}
	if seq, what := c.inSequence(); seq {
		c.logf("prepare-commit-msg: %s in progress, nothing written", what)
		return
	}
	now := c.env.Now()
	m, err := mark.Read(c.dir)
	if errors.Is(err, mark.ErrUnreadable) {
		// Never reset in silence (review 26 Oct, bug 11): the spend since the last commit is
		// not counted, so say so here and in `onedroid status`.
		if r, rerr := mark.ResetUnreadable(c.dir, "prepare-commit-msg", now, c.env.Roots); rerr == nil {
			fmt.Fprintf(c.env.Warn, "onedroid: the mark file was unreadable and was set again; Claude Code spend since the last commit is not counted (old file kept as %s, see `onedroid status`)\n", r.KeptAs)
			c.logf("prepare-commit-msg: unreadable mark reset, kept as %s", r.KeptAs)
		}
		return
	}
	if err != nil {
		// Hooks without `onedroid init` here (a --global install): start the mark now.
		_, _, _ = mark.SetIfNone(c.dir, "first commit", now, c.env.Roots)
		c.logf("prepare-commit-msg: no mark yet; set it, nothing to count")
		return
	}
	head := c.head()

	amend := false
	if source == "commit" && sha != "" && head != "" {
		if full, err := gitx.Run(c.top, "rev-parse", "-q", "--verify", sha+"^{commit}"); err == nil && full == head {
			amend = true // --amend, or -c HEAD: the command line tells them apart when readable
		}
	}
	if source == "commit" || source == "message" || source == "" || source == "template" {
		// The message tells where a -m value ends on a command line read from `ps` (macOS).
		message, _ := os.ReadFile(msgFile)
		if a, found := proc.GitAmendMessage(proc.Ancestors(8), string(message)); found {
			amend = a && head != ""
		}
	}

	base, since, startFrom, startAt := m.Store, m.Origin, "mark", m.At
	id := valorline.NewID(now)
	knownStart := false
	if amend {
		if st, ok := mark.ReadStart(c.dir, head); ok {
			base, startFrom, startAt, id, knownStart = st.Store, head, st.At, st.ID, true
		}
	}
	sc := Tally(c, base, since, clock.Deadline)
	if sc.Partial {
		mark.SetBehind(c.dir, mark.Behind{At: now.UTC(), Hook: "prepare-commit-msg", Budget: c.env.Budget.String()})
		c.logf("prepare-commit-msg: time budget %s ran out after %d ms; nothing written, spend stays pending", c.env.Budget, c.env.Now().Sub(c.env.Start).Milliseconds())
		return
	}
	mark.ClearBehind(c.dir)

	raw, err := os.ReadFile(msgFile)
	if err != nil {
		return
	}
	msg := string(raw)
	// The stale attempt's lines: this attempt counts the same span again under its own id.
	// (An amend whose earlier attempt failed has the same id as this one: stripped below.)
	cleaned := false
	if stale != "" && stale != id && valorline.HasID(msg, stale) {
		msg, cleaned = valorline.StripID(msg, stale), true
	}
	branch, _ := gitx.Run(c.top, "symbolic-ref", "--short", "-q", "HEAD")
	key, from := c.finder().Of(branch, valorline.Strip(msg), "")
	if key == "" {
		if k := account.PromptKey(sc.Tally.TopSession(), c.finder().Key); k != "" {
			key, from = k, ticket.FromPrompt
		}
	}
	lines := valorline.Lines(id, key, sc.Tally.ByModel)
	p := &mark.Pending{
		ID: id, Created: now.UTC(), HeadBefore: head, Amend: amend, StartFrom: startFrom, StartAt: startAt,
		Store: sc.Store, Lines: lines, Ticket: key, TicketFrom: string(from),
	}
	if knownStart {
		p.AmendOf = head
	}
	if len(lines) > 0 && valorline.HasText(msg, c.comment(), source == "message") {
		if knownStart {
			// An amend replaces its own commit's lines, and only those: a squash commit's
			// message also carries the squashed commits' lines (review 26 Oct, bug 7).
			msg = valorline.StripID(msg, id)
		}
		if err := os.WriteFile(msgFile, []byte(valorline.Insert(msg, lines, c.comment())), 0o644); err == nil {
			p.Inserted = true
		}
	} else if cleaned {
		_ = os.WriteFile(msgFile, []byte(msg), 0o644)
	}
	_ = mark.WritePending(c.dir, p)
	c.logf("prepare-commit-msg: id=%s amend=%v start=%s lines=%d tokens=%d inserted=%v ms=%d", id, amend, startFrom, len(lines), sc.Tally.Total(), p.Inserted, c.env.Now().Sub(c.env.Start).Milliseconds())
}

// ---------- commit-msg ----------

// CommitMsg puts the pending lines in a message that was empty before the editor opened.
func CommitMsg(cwd, msgFile string, env Env) {
	c, err := open(cwd, env)
	if err != nil {
		return
	}
	p := mark.ReadPending(c.dir)
	if p == nil || p.Inserted || len(p.Lines) == 0 || c.head() != p.HeadBefore {
		return
	}
	raw, err := os.ReadFile(msgFile)
	if err != nil {
		return
	}
	msg := string(raw)
	if valorline.HasID(msg, p.ID) || !valorline.HasText(msg, c.comment(), false) {
		return // already there, or empty: git aborts, and the mark stays
	}
	if p.AmendOf != "" {
		msg = valorline.StripID(msg, p.ID) // the amended commit's own lines, not a squash's
	}
	// The message is written now: it comes before the first prompt in the ticket order.
	if p.TicketFrom != string(ticket.FromBranch) {
		if k := c.finder().Key(valorline.Strip(msg)); k != "" {
			p.Ticket, p.TicketFrom = k, string(ticket.FromMessage)
			for i := range p.Lines {
				p.Lines[i].Ticket = k
			}
		}
	}
	if os.WriteFile(msgFile, []byte(valorline.Insert(msg, p.Lines, c.comment())), 0o644) == nil {
		p.Inserted = true
		_ = mark.WritePending(c.dir, p)
		c.logf("commit-msg: id=%s lines written after the editor", p.ID)
	}
}

// ---------- post-commit ----------

// PostCommit moves the mark when HEAD is the pending attempt's commit.
func PostCommit(cwd string, env Env) {
	c, err := open(cwd, env)
	if err != nil {
		return
	}
	if seq, _ := c.inSequence(); seq {
		return
	}
	p := mark.ReadPending(c.dir)
	if p == nil {
		return
	}
	// HEAD, its parents and its message in one git call.
	info, err := gitx.Run(c.top, "show", "-s", "--format=%H%n%P%n%B", "HEAD")
	if err != nil {
		return
	}
	head, rest, _ := strings.Cut(info, "\n")
	parentLine, body, _ := strings.Cut(rest, "\n")
	head = strings.TrimSpace(head)
	if head == "" || head == p.HeadBefore {
		return
	}
	parents := strings.Fields(parentLine)
	first := ""
	if len(parents) > 0 {
		first = parents[0]
	}
	beforeParent := func() string {
		if p.HeadBefore == "" {
			return ""
		}
		bp, _ := gitx.Run(c.top, "rev-parse", "-q", "--verify", p.HeadBefore+"^")
		return bp
	}
	want := p.HeadBefore
	if p.Amend {
		want = beforeParent()
	} else if first != want {
		// An amend prepare-commit-msg could not tell (its command line was unreadable): the
		// reflog says so. Its lines cover the mark to now; an old line it dropped is lost
		// (post-rewrite), never counted twice.
		if bp := beforeParent(); first == bp {
			if gs, err := gitx.Run(c.top, "reflog", "-1", "--format=%gs", "HEAD"); err == nil && strings.HasPrefix(gs, "commit (amend)") {
				want = bp
			}
		}
	}
	if first != want {
		c.logf("post-commit: HEAD %s is not the pending attempt's commit (id=%s); mark kept", short(head), p.ID)
		return
	}
	if len(p.Lines) > 0 && !valorline.HasID(body, p.ID) && !p.Inserted {
		// The lines never reached the message: the message was written in the editor and
		// commit-msg, which puts them in after it, did not run (`git commit --no-verify`).
		// The spend stays pending for the next commit rather than being lost.
		mark.ClearPending(c.dir)
		mark.ClearClock(c.dir)
		c.logf("post-commit: %s id=%s carries no 'Valor:' lines (commit-msg did not run: --no-verify?); mark kept, the spend stays pending for the next commit", short(head), p.ID)
		return
	}
	if len(p.Lines) > 0 && !valorline.HasID(body, p.ID) {
		var lost []mark.Lost
		for _, l := range p.Lines {
			lost = append(lost, mark.Lost{Line: l, Commit: head, Reason: "not in the commit message (removed before the commit, or the commit-msg hook was skipped)", At: c.env.Now().UTC()})
		}
		_ = mark.AddLost(c.dir, lost)
	}
	var start *transcript.Store
	if p.StartFrom == "mark" {
		if m, err := mark.Read(c.dir); err == nil {
			start = m.Store
		}
	} else if st, ok := mark.ReadStart(c.dir, p.StartFrom); ok {
		start = st.Store
	}
	if start != nil {
		_ = mark.WriteStart(c.dir, head, mark.Start{ID: p.ID, At: p.StartAt, Store: start})
	}
	m, err := mark.Read(c.dir)
	if err != nil {
		return
	}
	m.At = c.env.Now().UTC()
	m.SetBy = "post-commit " + short(head)
	m.Store = p.Store
	if mark.Write(c.dir, m) == nil {
		mark.ClearPending(c.dir)
		mark.ClearScan(c.dir)
		took := ""
		if cl := mark.ReadClock(c.dir); cl != nil {
			took = fmt.Sprintf("; commit hooks took %d ms (budget %s)", c.env.Now().Sub(cl.Start).Milliseconds(), cl.Budget)
		}
		c.logf("post-commit: %s id=%s mark moved%s", short(head), p.ID, took)
	}
	mark.ClearClock(c.dir)
}

func short(sha string) string {
	if len(sha) > 10 {
		return sha[:10]
	}
	return sha
}

// ---------- post-rewrite ----------

// PostRewrite records the Valor lines of rewritten commits that their new commits no
// longer carry. kind is "amend" or "rebase"; stdin holds "<old> <new> [extra]" lines.
func PostRewrite(cwd, kind string, stdin io.Reader, env Env) {
	c, err := open(cwd, env)
	if err != nil || !c.cfg().OptedIn() {
		return
	}
	type pair struct{ old, new string }
	var pairs []pair
	sc := bufio.NewScanner(stdin)
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) >= 2 {
			pairs = append(pairs, pair{f[0], f[1]})
		}
	}
	if len(pairs) == 0 {
		return
	}
	body := func(sha string) string {
		b, _ := gitx.Run(c.top, "show", "-s", "--format=%B", sha)
		return b
	}
	kept := map[string]bool{}
	seenNew := map[string]bool{}
	for _, p := range pairs {
		if seenNew[p.new] {
			continue
		}
		seenNew[p.new] = true
		for _, l := range valorline.Parse(body(p.new)) {
			kept[l.Key()] = true
		}
	}
	reason := "dropped by a rebase (a fixup!, or a squash whose message was edited)"
	if kind == "amend" {
		reason = "dropped by an amend"
	}
	var lost []mark.Lost
	for _, p := range pairs {
		for _, l := range valorline.Dedupe(valorline.Parse(body(p.old))) {
			if !kept[l.Key()] {
				lost = append(lost, mark.Lost{Line: l, Commit: p.old, Reason: reason, At: c.env.Now().UTC()})
			}
		}
	}
	_ = mark.AddLost(c.dir, lost)
	c.logf("post-rewrite %s: %d commit(s), %d line(s) lost", kind, len(pairs), len(lost))
}
