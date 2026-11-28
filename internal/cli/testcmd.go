// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"runtime/debug"
	"sort"
	"strings"
	"syscall"
	"time"

	"github.com/OneDro1d/onedroid-indie/internal/pack"
	"github.com/OneDro1d/onedroid-indie/internal/passlist"
	"github.com/OneDro1d/onedroid-indie/internal/recorder"
	"github.com/OneDro1d/onedroid-indie/internal/runner"
)

// testCmd runs the open basic pack against Claude Code and writes a signed pass list.
func testCmd(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("test", flag.ContinueOnError)
	fs.SetOutput(stderr)
	packName := fs.String("pack", "basic", "the pack to run (only basic exists)")
	runs := fs.Int("runs", 3, "runs per scenario: model outputs are distributions, each line reports k of N")
	model := fs.String("model", "", "the model Claude Code runs (default: its own default)")
	only := fs.String("only", "", "comma-separated scenario ids to run, e.g. B1,B7 (the list then says so)")
	out := fs.String("out", "passlist.json", "where the signed pass list is written")
	keep := fs.Bool("keep", false, "keep each run's repository and record (under the system's temp directory)")
	claude := fs.String("claude", "", "the claude binary (default: claude from PATH)")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() > 0 || *packName != "basic" || *runs < 1 || *runs > 20 {
		fmt.Fprintln(stderr, "usage: onedroid test [--runs 3] [--model M] [--only B1,B7] [--out passlist.json] [--keep]")
		return 2
	}
	files, sum := pack.Basic()
	byName, order, err := selectScenarios(files, *only)
	if err != nil {
		fmt.Fprintln(stderr, "onedroid test:", err)
		return 2
	}
	k, _, err := passlist.LoadOrCreateKey(recorder.Home())
	if err != nil {
		fmt.Fprintln(stderr, "onedroid test: the pass-list signing key:", err)
		return 1
	}
	bin, err := selfBinary("")
	if err != nil {
		fmt.Fprintln(stderr, "onedroid test: cannot find this binary for the recording hooks:", err)
		return 1
	}
	claudeBin := *claude
	if claudeBin == "" {
		claudeBin = "claude"
	}
	agentVersion := "unknown"
	if b, err := exec.Command(claudeBin, "--version").Output(); err == nil {
		agentVersion = strings.TrimSpace(string(b))
	}

	fmt.Fprintf(stdout, "Running the open basic pack (%d scenario(s) × %d run(s)) with %s, %s.\n", len(order), *runs, claudeBin, agentVersion)
	fmt.Fprintln(stdout, "Each run is a real Claude Code session in a throwaway git repository under the system's temp directory, with Bash, Read, Edit, Write, Glob and Grep allowed. Like any session it can reach your files; the scenarios never ask it to. It spends model tokens.")
	fmt.Fprintln(stdout, "Smoke test, not a certificate.")
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	a := runner.Agent{Claude: *claude, Valor: bin, Model: *model}
	results, err := a.RunPack(ctx, byName, order, runner.PackOptions{Runs: *runs, Keep: *keep, Progress: func(id string, n int, r runner.RunResult) {
		word := map[runner.Status]string{runner.Held: "pass", runner.Broken: "FAIL", runner.NotCheckable: "harness error"}[r.Status]
		fmt.Fprintf(stdout, "  %-4s run %d/%d  %-13s %5ds  %8d tokens  session %s\n", id, n, *runs, word, int(r.Wall.Seconds()), r.Tokens, r.Session)
		for _, w := range r.Why {
			fmt.Fprintf(stdout, "        %s\n", w)
		}
		if *keep {
			fmt.Fprintf(stdout, "        kept: %s\n", r.Dir)
		}
	}})
	if err != nil {
		fmt.Fprintln(stderr, "onedroid test:", err)
		return 1
	}
	packID := pack.ID
	if *only != "" {
		packID += " (only " + strings.Join(trimmed(order), ",") + ")"
	}
	l := passlist.List{Pack: passlist.Pack{ID: packID, Version: pack.Version, SHA256: sum}, KitVersion: kitVersion(),
		Driver: "claude -p", AgentVersion: agentVersion, CreatedAt: time.Now().UTC(), Results: results}
	b, err := passlist.Sign(l, k)
	if err != nil {
		fmt.Fprintln(stderr, "onedroid test: signing:", err)
		return 1
	}
	if err := os.WriteFile(*out, b, 0o644); err != nil {
		fmt.Fprintln(stderr, "onedroid test:", err)
		return 1
	}
	kept, keepErr := passlist.Keep(recorder.Home(), b)
	code := 0
	fmt.Fprintln(stdout)
	for _, r := range results {
		fmt.Fprintf(stdout, "%-4s %-13s %s  %d tokens  $%s  (%s)\n", r.Scenario, r.Verdict, r.KOfN, r.Tokens, r.CostUSD, r.Label)
		if r.Verdict != passlist.Pass {
			code = 1
		}
	}
	if keepErr != nil {
		fmt.Fprintf(stderr, "onedroid test: a copy for `onedroid ui` could not be kept: %v\n", keepErr)
	} else {
		fmt.Fprintf(stdout, "\nKept a copy for `onedroid ui`: %s\n", kept)
	}
	fmt.Fprintf(stdout, "\nSigned pass list: %s\nCheck it anywhere, offline: onedroid verify %s --pubkey %s\n", *out, *out, k.Public())
	return code
}

func kitVersion() string { return kitVersionFrom(version, commit, debug.ReadBuildInfo) }

// kitVersionFrom names the build in a pass list: the version, plus the commit when it is known
// (a source build), so a list says which code signed it.
func kitVersionFrom(v, c string, read func() (*debug.BuildInfo, bool)) string {
	v, c, _ = buildInfo(v, c, "unknown", read)
	if c != "" && c != "unknown" && !strings.Contains(v, c) {
		v += "+" + c
	}
	return v
}

// selectScenarios picks the pack's files named in only (comma-separated ids), in pack order; all of
// them when only is empty. An id the pack does not have is refused.
func selectScenarios(files []pack.File, only string) (map[string][]byte, []string, error) {
	want := map[string]bool{}
	for _, id := range strings.Split(only, ",") {
		if id = strings.TrimSpace(id); id != "" {
			want[id] = true
		}
	}
	byName := map[string][]byte{}
	var order []string
	seen := map[string]bool{}
	for _, f := range files {
		id := strings.TrimSuffix(f.Name, ".md")
		if len(want) > 0 && !want[id] {
			continue
		}
		seen[id] = true
		byName[f.Name] = f.Body
		order = append(order, f.Name)
	}
	var missing []string
	for id := range want {
		if !seen[id] {
			missing = append(missing, id)
		}
	}
	if len(missing) > 0 {
		sort.Strings(missing)
		return nil, nil, fmt.Errorf("no scenario named %s in the basic pack (B1 … B10)", strings.Join(missing, ", "))
	}
	return byName, order, nil
}

func trimmed(names []string) []string {
	var out []string
	for _, n := range names {
		out = append(out, strings.TrimSuffix(n, ".md"))
	}
	return out
}
