// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/OneDro1d/onedroid-indie/internal/gitx"
	"github.com/OneDro1d/onedroid-indie/internal/install"
	"github.com/OneDro1d/onedroid-indie/internal/passlist"
	"github.com/OneDro1d/onedroid-indie/internal/recorder"
	"github.com/OneDro1d/onedroid-indie/internal/safefile"
	"github.com/OneDro1d/onedroid-indie/internal/skills"
)

// The black box commands: init --claude, uninstall --claude, sessions, show.

func selfBinary(override string) (string, error) {
	if override != "" {
		return filepath.Abs(override)
	}
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	if r, err := filepath.EvalSymlinks(exe); err == nil {
		exe = r
	}
	return exe, nil
}

// claimsSetup is the claims process's part of `init --claude`: the skills, the ask, and a warning
// when this project's own settings also record (every event would be recorded twice). askFlag is the
// developer's flag (nil: none given): a flag sets the ask and marks it chosen; without one, a chosen value is
// kept and an unchosen one gets init's default, on (PRODUCT.md B3; with it off, a session turns it on for itself
// with `onedroid claims ask on --session`, as a mission skill can). Init never touches a session's ask.
// Without details, a skill that was installed is not named, and the ask is one short line (initsaid.go).
func claimsSetup(s recorder.Store, settings string, askFlag *bool, details bool, stdout, stderr io.Writer) int {
	written, left, err := recorder.InstallSkills(s, settings, skills.All())
	if err != nil {
		fmt.Fprintln(stderr, "onedroid init --claude: the skills:", err)
		return 1
	}
	if details {
		for _, p := range written {
			fmt.Fprintf(stdout, "Skill installed: %s\n", p)
		}
	}
	for _, p := range left {
		fmt.Fprintf(stdout, "Skill not installed: %s\n", p)
	}
	c := recorder.LoadConfig(s)
	want, kept := c, false
	switch {
	case askFlag != nil:
		want.ClaimsAsk, want.ClaimsAskSet = *askFlag, true
	case c.ClaimsAskSet:
		kept = true
	default:
		want.ClaimsAsk = true // B12 flipped B3: a home that never chose gets the ask on
	}
	if want.ClaimsAsk != c.ClaimsAsk || want.ClaimsAskSet != c.ClaimsAskSet { // the only fields set above
		if err := recorder.SaveConfig(s, want); err != nil {
			fmt.Fprintln(stderr, "onedroid init --claude: the claims ask:", err)
			return 1
		}
	}
	ask := want.ClaimsAsk
	if kept {
		fmt.Fprintln(stdout, "Claims ask: kept as you set it (init --claims-ask or --no-claims-ask changes it).")
	}
	if !details {
		shortAsk(s, ask, stdout)
	} else if ask {
		fmt.Fprintln(stdout, "Claims ask: on, for every session. When a turn changed something (a file edit, a Bash command that can change a file, an MCP tool that writes: see onedroid claims tools) and ends without a claims block, the agent is asked once to submit its claims. Each claim is then checked at every turn end (🟢 🔴 🟠 ⚪), and a disproven or unproven one is sent back for the agent to fix. Turn the ask off: onedroid claims ask off. Only report, never send back: onedroid claims fix off.")
	} else {
		initAskOffLines(s, stdout)
	}
	if cwd, err := os.Getwd(); err == nil {
		if dup := recorder.ProjectRecordingHooks(cwd, settings); len(dup) > 0 {
			fmt.Fprintf(stdout, "WARNING: this project's own Claude Code settings also run recording hooks (%s). With the hooks above, every event of a session here is recorded twice: remove one set.\n", strings.Join(dup, "; "))
		}
	}
	return 0
}

// claudeInstall says in short what it did and what a person must know (initsaid.go); with details, all of it, also when
// there was nothing left to install: that is when most people ask for it.
func claudeInstall(binary string, ask *bool, details bool, stdout, stderr io.Writer) int {
	bin, err := selfBinary(binary)
	if err != nil {
		fmt.Fprintln(stderr, "onedroid init --claude: cannot find this binary:", err)
		return 1
	}
	s := recorder.Store{Dir: recorder.Home()}
	settings := recorder.ClaudeSettingsPath()
	now := time.Now()
	before := recorder.HooksIn(settings)
	added, err := recorder.InstallClaude(s, settings, bin, now)
	if err != nil {
		fmt.Fprintln(stderr, "onedroid init --claude:", err)
		return 1
	}
	// Only a copy THIS run made: one from an earlier run is not what this init saved.
	backup := recorder.SettingsBackupPath(s, now)
	if !statOK(backup) {
		backup = ""
	}
	if !details {
		var said bytes.Buffer
		code := claimsSetup(s, settings, ask, false, &said, stderr)
		shortInit(s, settings, bin, backup, before, added, said.String(), stdout)
		if code == 0 && len(added) > 0 {
			if _, _, err := passlist.LoadOrCreateKey(s.Dir); err != nil { // made here, printed by --details and `onedroid key`
				fmt.Fprintln(stderr, "onedroid init --claude: the pass-list signing key:", err)
			}
		}
		return code
	}
	if code := claimsSetup(s, settings, ask, true, stdout, stderr); code != 0 {
		return code
	}
	if len(added) == 0 {
		fmt.Fprintf(stdout, "Claude Code already records into %s (hooks in %s).\n", s.Dir, settings)
	} else {
		fmt.Fprintf(stdout, "Added or moved to this binary: %d recording hook(s) in %s:\n", len(added), settings)
		for _, ev := range added {
			fmt.Fprintf(stdout, "  %s\n", ev)
		}
	}
	fmt.Fprintf(stdout, "Each new Claude Code session is now recorded into %s.\n", s.Dir)
	fmt.Fprintln(stdout, keptOnMachine)
	if backup != "" {
		fmt.Fprintf(stdout, "A full copy of your Claude Code settings file, secrets included, was saved as %s for uninstall; `onedroid uninstall --purge` deletes it.\n", backup)
	} else if old, _ := filepath.Glob(filepath.Join(s.Dir, "claude-settings.backup-*.json")); len(old) > 0 {
		fmt.Fprintf(stdout, "An earlier init saved a full copy of your Claude Code settings file, secrets included, for uninstall: %s; `onedroid uninstall --purge` deletes it.\n", strings.Join(old, ", "))
	}
	fmt.Fprintln(stdout, "The full list: README, \"What stays on your machine\". Nothing is sent unless you run a command that sends it, such as `onedroid connect`.")
	fmt.Fprintln(stdout, "See them with `onedroid sessions`; remove the hooks with `onedroid uninstall --claude`.")
	fmt.Fprintf(stdout, "The prompt and tool-call hooks fail closed: do not delete or move %s while they are installed, or Claude Code refuses every tool call. Run `onedroid uninstall --claude` first.\n", bin)
	printKey(stdout, stderr, "onedroid init --claude")
	return 0
}

func claudeUninstall(stdout, stderr io.Writer) int {
	s := recorder.Store{Dir: recorder.Home()}
	settings := recorder.ClaudeSettingsPath()
	safefile.CloseHome(s.Dir) // the record stays, and no hook will close the home any more
	removed, err := recorder.UninstallClaude(s, settings)
	if err != nil {
		fmt.Fprintln(stderr, "onedroid uninstall --claude:", err)
		return 1
	}
	gone, kept, err := recorder.UninstallSkills(s)
	if err != nil {
		fmt.Fprintln(stderr, "onedroid uninstall --claude: the skills:", err)
		return 1
	}
	for _, p := range gone {
		fmt.Fprintf(stdout, "Skill removed: %s\n", p)
	}
	for _, p := range kept {
		fmt.Fprintf(stdout, "Skill kept: %s\n", p)
	}
	if len(removed) == 0 {
		fmt.Fprintf(stdout, "No recording hooks of onedroid's in %s.\n", settings)
		return 0
	}
	fmt.Fprintf(stdout, "Removed %d recording hook(s) from %s:\n", len(removed), settings)
	for _, r := range removed {
		fmt.Fprintf(stdout, "  %s\n", r)
	}
	if backups, _ := filepath.Glob(filepath.Join(s.Dir, "claude-settings.backup-*.json")); len(backups) > 0 {
		fmt.Fprintf(stdout, "The record already written stays in %s, and so does the settings backup init made there (a full copy\nof your Claude Code settings file, secrets included): onedroid uninstall --claude --purge deletes both (and leaves the git hooks).\n", s.Dir)
	} else {
		fmt.Fprintf(stdout, "The record already written stays in %s: onedroid uninstall --claude --purge deletes it (and leaves the git hooks).\n", s.Dir)
	}
	return 0
}

func uninstallCmd(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("uninstall", flag.ContinueOnError)
	fs.SetOutput(stderr)
	claude := fs.Bool("claude", false, "only the black box's recording hooks in Claude Code's settings")
	purge := fs.Bool("purge", false, "also delete the record (only the files onedroid writes in its folder); asks first")
	yes := fs.Bool("yes", false, "with --purge: delete the record without asking (for a script of your own)")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if *claude && !*purge {
		return claudeUninstall(stdout, stderr)
	}
	// --claude --purge is --claude plus the record: the git hooks stay (docs/PRODUCT.md P3).
	return uninstallAll(*purge, !*claude, func(dir string) bool { return purgeAgreed(dir, *yes, stdin, stdout, stderr) }, stdout, stderr)
}

// storeNames are the entries Valor writes in its record folder; a purge deletes only these.
var storeNames = []string{"sessions", "verdicts", "keys.json", "config.json", "alerts.jsonl", "alerts.lock",
	"errors.log", "egress.jsonl", "checkpoints.jsonl", "passlist.key", "machine-id", "claude-install.json", "plane",
	"claims", "claims-ask", "usage", "claude-skills.json", "passlists", "audits", "ui.json", "ui.lock", "ui.log",
	"ui.start.lock", "claims-remote", "checkpoint-files", "runs-taken", "changes.jsonl", "changes.sigs", "changes.seq", "changes.lock", "settings.lock",
	recorder.SigningKeysName, passlist.NextKeyFile}

// statOK says whether the path exists.
func statOK(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

func isStoreName(n string) bool {
	for _, s := range storeNames {
		if n == s {
			return true
		}
	}
	return strings.HasPrefix(n, "claude-settings.backup-") && strings.HasSuffix(n, ".json")
}

// uninstallAll removes everything the kit installed: Claude Code's recording hooks, the
// global git hooks, this clone's git hooks; with purge, the record too. It prints each thing.
// gitHooks false leaves the global and this clone's git hooks alone (`uninstall --claude --purge`).
// agreed asks before a purge.
func uninstallAll(purge, gitHooks bool, agreed func(dir string) bool, stdout, stderr io.Writer) int {
	var removed, kept []string
	s := recorder.Store{Dir: recorder.Home()}
	// A dashboard serving the record (it holds ui.lock) would go on serving a deleted record, and `ui stop` could not
	// find it once ui.json is gone. The purge signals no process itself: it changes nothing and asks for `ui stop`.
	// statOK first: asking the lock creates ui.lock, and a serving dashboard always has it.
	if purge && statOK(uiLockPath(s)) && uiServing(s) {
		fmt.Fprintf(stderr, "onedroid uninstall --purge: a dashboard is running for %s. Stop it first (onedroid ui stop), then run this again. Nothing was changed.\n", s.Dir)
		return 1
	}
	if purge && !agreed(s.Dir) {
		return 1
	}
	settings := recorder.ClaudeSettingsPath()
	hooks, err := recorder.UninstallClaude(s, settings)
	if err != nil {
		// Never purge while the hooks may still be there: the next session would write the record again.
		fmt.Fprintf(stderr, "onedroid uninstall: Claude Code's hooks in %s: %v\nNothing else was removed.\n", settings, err)
		return 1
	}
	for _, h := range hooks {
		removed = append(removed, fmt.Sprintf("Claude Code recording hook %s, from %s", h, settings))
	}
	// The skills `init --claude` installed: only those the kit recorded (claude-skills.json), unchanged
	// since. Before any purge, which deletes that record.
	skillsGone, skillsKept, err := recorder.UninstallSkills(s)
	if err != nil {
		fmt.Fprintln(stderr, "onedroid uninstall: the skills:", err)
		return 1
	}
	for _, p := range skillsGone {
		removed = append(removed, "Claude Code skill "+p)
	}
	for _, p := range skillsKept {
		kept = append(kept, p)
	}
	if !gitHooks {
		// nothing of git's is touched
	} else if rep, err := install.UninstallGlobal(install.Options{}); err != nil {
		fmt.Fprintln(stderr, "onedroid uninstall: the global git hooks:", err)
		return 1
	} else if len(rep.Written) > 0 {
		for _, p := range rep.Written {
			removed = append(removed, "global git hook "+p)
		}
		os.Remove(rep.HooksDir) // only when empty
		if rep.Previous != "" {
			removed = append(removed, "core.hooksPath (global) is "+rep.Previous+" again")
		} else {
			removed = append(removed, "core.hooksPath (global) unset")
		}
	}
	if cwd, err := os.Getwd(); err == nil && gitHooks {
		if _, err := gitx.Run(cwd, "rev-parse", "--show-toplevel"); err == nil {
			rep, err := install.UninstallLocal(cwd)
			if err != nil {
				fmt.Fprintln(stderr, "onedroid uninstall: this clone's git hooks:", err)
				return 1
			}
			chained := map[string]bool{}
			for _, p := range rep.Chained {
				chained[p] = true
			}
			for _, p := range rep.Written {
				line := "git hook " + p
				if chained[p] {
					line += " (the earlier hook is back in its place)"
				}
				removed = append(removed, line)
			}
		}
	}
	var open []string
	if purge {
		// A Claude Code session already running keeps the hooks it started with: it writes a new
		// record after the purge. Name those sessions (a crashed one is flagged after 24 h).
		recorder.FlagOpen(s, time.Now(), "")
		if list, err := recorder.Sessions(s); err == nil {
			for _, ss := range list {
				if ss.Open() {
					open = append(open, ss.ID)
				}
			}
		}
		if holdsRecord(s.Dir) {
			if err := recorder.LogPurge(s, len(sessionIDs(filepath.Join(s.Dir, "sessions"))), time.Now()); err != nil {
				fmt.Fprintf(stderr, "onedroid uninstall --purge: %s could not be written, so the record was not deleted: %v\nClaude Code's hooks are already out. If the signing key is what is damaged, move passlist.key and machine-id out of %s and run this again: the line is then signed with a new key.\n", recorder.PurgesName, err, s.Dir)
				return 1
			}
			defer fmt.Fprintf(stdout, "Left in %s: one signed line about this purge (when, how many sessions, from where). Delete it yourself if you do not want it.\n", filepath.Join(s.Dir, recorder.PurgesName))
		}
		r, k, err := purgeStore(s.Dir)
		if err != nil {
			fmt.Fprintln(stderr, "onedroid uninstall --purge:", err)
			return 1
		}
		removed = append(removed, r...)
		kept = append(kept, k...)
	}
	if bin, err := selfBinary(""); err == nil {
		kept = append(kept, fmt.Sprintf("this binary, %s: delete it yourself (rm %s)", bin, bin))
	}
	if len(removed) == 0 {
		if gitHooks {
			fmt.Fprintln(stdout, "Nothing of onedroid's is installed here: no recording hooks, no git hooks, no record.")
		} else {
			fmt.Fprintln(stdout, "Nothing of onedroid's for Claude Code is left here: no recording hooks, no record.")
		}
	} else {
		fmt.Fprintln(stdout, "Removed:")
		for _, r := range removed {
			fmt.Fprintln(stdout, "  "+r)
		}
	}
	if !purge {
		fmt.Fprintf(stdout, "The record stays in %s; `onedroid uninstall --purge` deletes it.\n", s.Dir)
	}
	fmt.Fprintln(stdout, "Kept:")
	for _, k := range kept {
		fmt.Fprintln(stdout, "  "+k)
	}
	if gitHooks {
		fmt.Fprintln(stdout, "Other clones with onedroid's git hooks keep them: run `onedroid init --uninstall` in each.")
	} else {
		fmt.Fprintln(stdout, "Git hooks (global and in clones) are kept: `onedroid uninstall` without --claude removes them.")
	}
	if len(open) > 0 {
		again := "onedroid uninstall --purge"
		if !gitHooks {
			again = "onedroid uninstall --claude --purge"
		}
		fmt.Fprintf(stdout, "Still open when purged: %s. A Claude Code session that is still running keeps the hooks it started with and writes a new record in %s; end it, then run `%s` again.\n", strings.Join(open, ", "), s.Dir, again)
	}
	return 0
}

// purgeStore deletes Valor's own entries in the record folder, and the folder when nothing else is
// left in it. Anything else is kept and named.
func purgeStore(dir string) (removed, kept []string, err error) {
	ents, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, err
	}
	var names []string
	sessions := map[string]bool{}
	files := 0
	for _, e := range ents {
		if e.Name() == "witness" && e.IsDir() { // only the kit's own layout inside it
			n, k, err := purgeWitness(filepath.Join(dir, "witness"))
			files += n
			kept = append(kept, k...)
			if err != nil {
				return removed, kept, err
			}
			if n > 0 {
				names = append(names, "witness/")
			}
			continue
		}
		if e.Name() == recorder.PurgesName {
			continue // uninstallAll says it
		}
		if !isStoreName(e.Name()) {
			kept = append(kept, filepath.Join(dir, e.Name())+" (not onedroid's)")
			continue
		}
		n := e.Name()
		if e.IsDir() {
			n += "/"
			if e.Name() == "sessions" {
				sessions = sessionIDs(filepath.Join(dir, "sessions"))
			}
		}
		filepath.WalkDir(filepath.Join(dir, e.Name()), func(_ string, d fs.DirEntry, _ error) error {
			if d != nil && !d.IsDir() {
				files++
			}
			return nil
		})
		if err := os.RemoveAll(filepath.Join(dir, e.Name())); err != nil {
			return removed, kept, err
		}
		names = append(names, n)
	}
	if len(names) == 0 {
		return nil, kept, nil
	}
	removed = append(removed, fmt.Sprintf("the record in %s: %d session(s), %d file(s): %s", dir, len(sessions), files, strings.Join(names, ", ")))
	if len(kept) == 0 {
		if err := os.Remove(dir); err == nil {
			removed = append(removed, "the folder "+dir)
		}
	}
	return removed, kept, nil
}

// sessionFileSuffixes are the files the recorder keeps per session in sessions/, longest first.
var sessionFileSuffixes = []string{".manifests.jsonl", ".jsonl", ".seq", ".ended", ".sigs", ".projectenv"}

// sessionIDs is the set of distinct session ids behind the files in a sessions/ folder.
func sessionIDs(dir string) map[string]bool {
	ids := map[string]bool{}
	ents, _ := os.ReadDir(dir)
	for _, e := range ents {
		for _, suf := range sessionFileSuffixes {
			if strings.HasSuffix(e.Name(), suf) && len(e.Name()) > len(suf) {
				ids[strings.TrimSuffix(e.Name(), suf)] = true
				break
			}
		}
	}
	return ids
}

var reWitnessTurn = regexp.MustCompile(`^.+-[0-9]+$`)

// isWitnessFile: a file the witness writes in witness/<session>-<seq>/: <name>.jsonl, its .sig,
// signatures.json and allowed_signers.
func isWitnessFile(n string) bool {
	return n == "signatures.json" || n == "allowed_signers" || strings.HasSuffix(n, ".jsonl") || strings.HasSuffix(n, ".jsonl.sig")
}

// purgeWitness deletes the kit's layout in the witness folder (witness/<session>-<seq>/ holding
// <name>.jsonl and its signature files) and the folders left empty. A link, a file or a folder of any
// other shape stays and is named; no link is followed. A folder or file it cannot read or remove stays
// and is named with the reason, and the purge goes on. It returns how many files it deleted.
func purgeWitness(w string) (deleted int, kept []string, err error) {
	turns, err := os.ReadDir(w)
	if err != nil { // kept and named; the rest of the purge goes on
		return 0, []string{fmt.Sprintf("%s (could not be read: %v)", w, errors.Unwrap(err))}, nil
	}
	for _, t := range turns {
		tp := filepath.Join(w, t.Name())
		if !t.IsDir() || !reWitnessTurn.MatchString(t.Name()) { // IsDir is false for a link
			kept = append(kept, tp+" (not onedroid's)")
			continue
		}
		fs2, err := os.ReadDir(tp)
		if err != nil { // kept and named; the rest of the purge goes on
			kept = append(kept, fmt.Sprintf("%s (could not be read: %v)", tp, errors.Unwrap(err)))
			continue
		}
		left := 0
		for _, f := range fs2 {
			fp := filepath.Join(tp, f.Name())
			if f.Type().IsRegular() && isWitnessFile(f.Name()) {
				if err := os.Remove(fp); err != nil {
					left++
					kept = append(kept, fmt.Sprintf("%s (could not be removed: %v)", fp, errors.Unwrap(err)))
					continue
				}
				deleted++
				continue
			}
			left++
			kept = append(kept, fp+" (not onedroid's)")
		}
		if left == 0 {
			os.Remove(tp)
		}
	}
	if len(kept) == 0 {
		os.Remove(w)
	}
	return deleted, kept, nil
}

func sessionsCmd(args []string, stdout, stderr io.Writer) int {
	s := recorder.Store{Dir: recorder.Home()}
	recorder.FlagOpen(s, time.Now(), "")
	list, err := recorder.Sessions(s)
	if err != nil {
		fmt.Fprintln(stderr, "onedroid sessions:", err)
		return 1
	}
	if len(list) == 0 {
		fmt.Fprintf(stdout, "No recorded sessions in %s. Run `onedroid init --claude`, then start Claude Code.\n", s.Dir)
		return 0
	}
	tw := tabwriter.NewWriter(stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "SESSION\tSTARTED\tENDED\tEVENTS\tGAPS")
	for _, ss := range list {
		end := "open"
		switch {
		case ss.Ended:
			end = ss.Last.Local().Format("2006-01-02 15:04")
		case ss.Flagged:
			end = "no end recorded"
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%d\t%d\n", ss.ID, ss.Start.Local().Format("2006-01-02 15:04"), end, ss.Events, ss.Gaps)
	}
	tw.Flush()
	return 0
}

func showCmd(args []string, stdout, stderr io.Writer) int {
	if len(args) != 1 {
		fmt.Fprintln(stderr, "usage: onedroid show <session id, or the start of it>")
		return 2
	}
	s := recorder.Store{Dir: recorder.Home()}
	ss, err := recorder.Find(s, args[0])
	if err != nil {
		fmt.Fprintln(stderr, "onedroid show:", err)
		return 1
	}
	entries, err := recorder.Entries(ss)
	if err != nil {
		fmt.Fprintln(stderr, "onedroid show:", err)
		return 1
	}
	fmt.Fprintf(stdout, "Session %s: %d event(s), %d gap(s)\n", ss.ID, ss.Events, ss.Gaps)
	tw := tabwriter.NewWriter(stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "SEQ\tTIME\tKIND\tTOOL\tSUMMARY")
	both := false
	words := witnessWords(s, ss.ID) // B14: from the saved turn audits, so these rows have no sequence number
	for _, e := range entries {
		fmt.Fprintf(tw, "%d\t%s\t%s\t%s\t%s\n", e.Sequence, e.TSAgent.Local().Format("15:04:05"), e.Kind, e.ToolName, e.Summary)
		if strings.Contains(e.Summary, " | verdict: ") && strings.Contains(e.Summary, " in the claims block") {
			both = true
		}
		for _, w := range words[e.Sequence] {
			fmt.Fprintf(tw, "-\t%s\twitness\t\t%s\n", w.TS.Local().Format("15:04:05"), w.Witness)
		}
	}
	tw.Flush()
	if both {
		fmt.Fprintln(stdout, "\nNote: \"verdict: N prose claim(s)\" and \"claims: N in the claims block\" count different things. The verdict counts "+
			"sentences of the message text that the kit checks itself (tests pass, a command ran, committed, pushed); `onedroid verdict` lists them. "+
			"The claims block's rows are what `onedroid claims` lists and `onedroid witness` decides. Neither number is the other's total.")
	}
	return 0
}
