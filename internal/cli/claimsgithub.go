// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"bufio"
	"flag"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/OneDro1d/onedroid-indie/internal/recorder"
)

// `onedroid claims github`: the GitHub check of claims about remote state (D73).
//
//	onedroid claims github [status]
//	onedroid claims github on [--yes]
//	onedroid claims github off
//
// Off by default. It has its own consent, separate from the claim witness's (`onedroid claims remote`): it goes to
// another place (GitHub, with the user's own gh sign-in or token, at every turn end) and sends other data (owner/repo,
// branch, commit; never a claim's text). With it on, each turn end asks GitHub whether a branch a push claim names holds
// the commit, and the claim's line says what GitHub answered, or why GitHub was not consulted.

const githubCheckOnValue = "on"

// githubCheckOn says whether the stop asks GitHub: "on" AND a recorded consent time. Anything else asks nothing.
func githubCheckOn(c recorder.Config) bool {
	return c.ClaimsGitHub == githubCheckOnValue && strings.TrimSpace(c.ClaimsGitHubConsent) != ""
}

const githubConsentText = `The claims GitHub check asks GitHub about claims of remote state.

What happens: at every turn end where the agent says it pushed, the kit asks GitHub whether the branch it names holds
the commit it names, and the claim's line says what GitHub answered (or why GitHub was not consulted).
Where it goes: GitHub (api.github.com, or $GH_HOST), with your own sign-in: gh when it is installed, else GH_TOKEN or
GITHUB_TOKEN from the environment. The kit never stores a token.
What is sent: owner/repo, the branch name and the commit id. There is no claim text in it, no file, no output.
Every call is written to the egress log (onedroid egress). It costs no credits.
Turn it off at any time: onedroid claims github off
`

// claimsRemoteOrGitHub runs `onedroid claims remote …` or `onedroid claims github …` (args[0] names which).
func claimsRemoteOrGitHub(s recorder.Store, args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	if args[0] == "github" {
		return claimsGitHub(s, args[1:], stdin, stdout, stderr)
	}
	return claimsRemote(s, args[1:], stdin, stdout, stderr)
}

func claimsGitHub(s recorder.Store, args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	usage := "usage: onedroid claims github [status] | on [--yes] | off"
	if len(args) == 0 || (args[0] == "status" && len(args) == 1) {
		return githubStatus(s, stdout)
	}
	switch args[0] {
	case "on":
		return githubOn(s, args[1:], stdin, stdout, stderr)
	case "off":
		if len(args) != 1 {
			fmt.Fprintln(stderr, usage)
			return 2
		}
		c := recorder.LoadConfig(s)
		c.ClaimsGitHub, c.ClaimsGitHubConsent = "", ""
		if err := recorder.SaveConfig(s, c); err != nil {
			fmt.Fprintln(stderr, "onedroid claims github:", err)
			return 1
		}
		fmt.Fprintln(stdout, "Claims GitHub check: off. Nothing is asked of GitHub. Turn it on again: onedroid claims github on")
		return 0
	}
	fmt.Fprintln(stderr, usage)
	return 2
}

func githubStatus(s recorder.Store, stdout io.Writer) int {
	c := recorder.LoadConfig(s)
	if githubCheckOn(c) {
		fmt.Fprintln(stdout, "Claims GitHub check: on. At each turn end GitHub is asked whether a pushed branch holds the commit the agent names.")
	} else {
		fmt.Fprintln(stdout, "Claims GitHub check: off. Nothing is asked of GitHub.")
	}
	if c.ClaimsGitHubConsent != "" {
		fmt.Fprintf(stdout, "consent: given %s\n", c.ClaimsGitHubConsent)
	} else {
		fmt.Fprintln(stdout, "consent: never given")
	}
	return 0
}

func githubOn(s recorder.Store, args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("claims github on", flag.ContinueOnError)
	fs.SetOutput(stderr)
	yes := fs.Bool("yes", false, "agree to what is asked of GitHub, without asking")
	if err := fs.Parse(args); err != nil || fs.NArg() != 0 {
		fmt.Fprintln(stderr, "usage: onedroid claims github on [--yes]")
		return 2
	}
	if !*yes {
		fmt.Fprint(stdout, githubConsentText)
		if !isTerminal(stdin) {
			fmt.Fprintln(stderr, "onedroid claims github on: not turned on. Agree to the above with --yes: onedroid claims github on --yes")
			return 1
		}
		fmt.Fprint(stdout, "Turn it on? [y/N] ")
		ans, _ := bufio.NewReader(stdin).ReadString('\n')
		if a := strings.ToLower(strings.TrimSpace(ans)); a != "y" && a != "yes" {
			fmt.Fprintln(stderr, "onedroid claims github: not turned on")
			return 1
		}
	}
	c := recorder.LoadConfig(s)
	c.ClaimsGitHub = githubCheckOnValue
	c.ClaimsGitHubConsent = time.Now().UTC().Format(time.RFC3339)
	if err := recorder.SaveConfig(s, c); err != nil {
		fmt.Fprintln(stderr, "onedroid claims github:", err)
		return 1
	}
	if *yes {
		fmt.Fprint(stdout, githubConsentText)
	}
	fmt.Fprintf(stdout, "Claims GitHub check: on (consent recorded %s). Turn it off: onedroid claims github off\n", c.ClaimsGitHubConsent)
	return 0
}
