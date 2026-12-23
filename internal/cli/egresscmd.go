// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"sort"
	"text/tabwriter"

	"github.com/OneDro1d/onedroid-indie/internal/egress"
	"github.com/OneDro1d/onedroid-indie/internal/recorder"
)

type agentHost struct {
	Host     string `json:"host"`
	Calls    int    `json:"calls"`
	Sessions int    `json:"sessions"`
}

// egressCmd shows every connection the kit itself opened, and, in their own rows, the
// hosts the agent's tool calls named, as the hooks recorded them.
func egressCmd(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("egress", flag.ContinueOnError)
	fs.SetOutput(stderr)
	asJSON := fs.Bool("json", false, "machine-readable")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	home := recorder.Home()
	kit, err := egress.Read(home)
	if err != nil {
		fmt.Fprintln(stderr, "onedroid egress:", err)
		return 1
	}
	agent, err := agentHosts(recorder.Store{Dir: home})
	if err != nil {
		fmt.Fprintln(stderr, "onedroid egress:", err)
		return 1
	}
	runs, err := egress.ReadRuns(home)
	if err != nil {
		fmt.Fprintln(stderr, "onedroid egress:", err)
		return 1
	}
	cfg := recorder.LoadConfig(recorder.Store{Dir: home})
	mode, witnessURL := remoteMode(cfg), remoteURL(cfg)
	on := mode != ""
	if *asJSON {
		if kit == nil {
			kit = []egress.Conn{}
		}
		if agent == nil {
			agent = []agentHost{}
		}
		out := map[string]any{"kit": kit, "agent": agent}
		if len(runs) > 0 {
			out["programs"] = runs
		}
		if on {
			out["claim_witness"] = map[string]string{"mode": mode, "url": witnessURL}
		}
		if n := sessionsWithOwnRemote(recorder.Store{Dir: home}); n > 0 {
			out["claim_witness_sessions"] = map[string]any{"sessions": n, "url": witnessURL} // B14: sessions turned on for themselves
		}
		if githubCheckOn(cfg) {
			out["claims_github"] = map[string]string{"state": "on", "consent": cfg.ClaimsGitHubConsent}
		}
		b, _ := json.MarshalIndent(out, "", "  ")
		fmt.Fprintf(stdout, "%s\n", b)
		return 0
	}
	if len(kit) == 0 {
		fmt.Fprintln(stdout, "The kit opened no connections. It reaches only GitHub, for `onedroid post` and `onedroid report --pr`, and an Enterprise plane once `onedroid connect` connects one; the price list and the basic pack are built in.")
	} else {
		fmt.Fprintf(stdout, "The kit's own connections (%d), from %s:\n", len(kit), egress.Path(home))
		tw := tabwriter.NewWriter(stdout, 0, 0, 2, ' ', 0)
		fmt.Fprintln(tw, "TIME\tCOMMAND\tVIA\tHOST\tMETHOD\tPATH\tBYTES OUT\tBYTES IN\tMS\tERROR")
		for _, c := range kit {
			fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\t%d\t%d\t%d\t%s\n", c.TS.Local().Format("2006-01-02 15:04:05"), c.Cmd, c.Via, c.Dest, c.Method, c.Path, c.BytesOut, c.BytesIn, c.Millis, c.Err)
		}
		tw.Flush()
	}
	if on {
		fmt.Fprintf(stdout, "Also, because you turned it on (onedroid claims remote %s), the kit calls the OneDroid claim witness at %s at the end of %s, with each claim and the evidence it cites. Turn it off: onedroid claims remote off\n", mode, witnessURL, witnessedTurnsText(mode))
	}
	if n := sessionsWithOwnRemote(recorder.Store{Dir: home}); n > 0 {
		fmt.Fprintf(stdout, "Also, %d session(s) turned the claim witness on for themselves (onedroid claims remote … --session): the kit calls it at %s at their turn ends, as their own setting says. Turn one off: onedroid claims remote off --session ID\n", n, witnessURL)
	}
	if githubCheckOn(cfg) {
		fmt.Fprintln(stdout, "Also, because you turned it on (onedroid claims github on), the kit asks GitHub at the end of a turn where the agent says it pushed: owner/repo, the branch and the commit, with your own gh sign-in or token (logged above as \"stop github\"). Turn it off: onedroid claims github off")
	}
	printPrograms(stdout, runs)
	fmt.Fprintln(stdout)
	if len(agent) == 0 {
		fmt.Fprintln(stdout, "The agent's connections: none named in its recorded tool calls.")
		return 0
	}
	fmt.Fprintln(stdout, "The agent's connections, as hosts named in its tool calls (recorded by the hooks; not the kit's):")
	tw := tabwriter.NewWriter(stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "HOST\tCALLS\tSESSIONS")
	for _, h := range agent {
		fmt.Fprintf(tw, "%s\t%d\t%d\n", h.Host, h.Calls, h.Sessions)
	}
	tw.Flush()
	return 0
}

// agentHosts counts, per host, the recorded tool calls that named it and the sessions they were in.
func agentHosts(s recorder.Store) ([]agentHost, error) {
	list, err := recorder.Sessions(s)
	if err != nil {
		return nil, err
	}
	calls := map[string]int{}
	sessions := map[string]map[string]bool{}
	for _, ss := range list {
		es, err := recorder.Entries(ss)
		if err != nil {
			return nil, err
		}
		for _, e := range es {
			for _, h := range e.Hosts {
				calls[h]++
				if sessions[h] == nil {
					sessions[h] = map[string]bool{}
				}
				sessions[h][e.SessionID] = true
			}
		}
	}
	out := make([]agentHost, 0, len(calls))
	for h, n := range calls {
		out = append(out, agentHost{Host: h, Calls: n, Sessions: len(sessions[h])})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Calls != out[j].Calls {
			return out[i].Calls > out[j].Calls
		}
		return out[i].Host < out[j].Host
	})
	return out, nil
}
