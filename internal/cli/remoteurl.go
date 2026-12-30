// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"bufio"
	"errors"
	"flag"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"

	"github.com/OneDro1d/onedroid-indie/internal/claimcheck"
	"github.com/OneDro1d/onedroid-indie/internal/recorder"
)

// setInstanceURL ends every refusal of publicWitnessRefusal: what to do, and the command.
const setInstanceURL = "Save the instance's address, then run your command again: onedroid claims remote url https://..."

// remoteURLCmd is `onedroid claims remote url ADDRESS [--keys FILE-OR-ADDRESS] [--yes]`: it saves the claim witness's address and nothing else. The
// mode, its options and each session's own setting stay. While a check is on, claims would go to another witness than
// the one agreed to, so it asks like `show` does. A witness whose key is not known here is taken by a person only
// (acceptWitness). Any other word gets the usage of `claims remote`.
func remoteURLCmd(s recorder.Store, args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	if args[0] != "url" {
		fmt.Fprintln(stderr, remoteUsage)
		return 2
	}
	fs := flag.NewFlagSet("claims remote url", flag.ContinueOnError)
	fs.SetOutput(stderr)
	yes := fs.Bool("yes", false, "agree to what is sent to the new address, without asking (not to an unknown witness's key: that takes a person)")
	keys := fs.String("keys", "", "where the key list of a witness that is not OneDroid's own is: a file, or an https:// address")
	addr, rest := "", args[1:]
	if len(rest) > 0 && !strings.HasPrefix(rest[0], "-") {
		addr, rest = strings.TrimSpace(rest[0]), rest[1:]
	}
	if err := fs.Parse(rest); err != nil || addr == "" && fs.NArg() != 1 || addr != "" && fs.NArg() != 0 {
		fmt.Fprintln(stderr, "usage: onedroid claims remote url https://host/path [--keys FILE-OR-ADDRESS] [--yes]")
		return 2
	}
	if addr == "" {
		addr = strings.TrimSpace(fs.Arg(0))
	}
	if _, err := claimcheck.New(claimcheck.Options{URL: addr, Key: "odk_check"}); err != nil {
		fmt.Fprintf(stderr, "onedroid claims remote url: %v. Nothing was changed.\n", err)
		return 2
	}
	if key, _ := remoteKey(s); key != "" {
		if why := publicWitnessRefusal(key, addr); why != "" {
			fmt.Fprintf(stderr, "onedroid claims remote url: %s. Nothing was changed. %s\n", why, setInstanceURL)
			return 1
		}
	}
	in := bufio.NewReader(stdin)
	if code := acceptWitness(s, addr, strings.TrimSpace(*keys), stdin, in, stdout, stderr, "claims remote url"); code != 0 {
		return code
	}
	c := recorder.LoadConfig(s)
	mode, sessions := remoteMode(c), sessionsWithOwnRemote(s)
	if (mode != "" || sessions > 0) && addr != remoteURL(c) {
		text := consentText(addr)
		if mode != "" {
			text = consentFor(mode, addr, c.ClaimsRemoteOnly)
		}
		if sessions > 0 {
			text += fmt.Sprintf("%d session(s) with their own setting send to this address too.\n", sessions)
		}
		fmt.Fprint(stdout, text)
		if !*yes {
			if !witnessTTY(stdin) {
				fmt.Fprintf(stderr, "onedroid claims remote url: the check is on, so claims would go to this address. Nothing was changed. Agree to the above with --yes: onedroid claims remote url %s --yes\n", addr)
				return 1
			}
			fmt.Fprint(stdout, "Send to this address? [y/N] ")
			ans, _ := in.ReadString('\n')
			if a := strings.ToLower(strings.TrimSpace(ans)); a != "y" && a != "yes" {
				fmt.Fprintln(stderr, "onedroid claims remote url: nothing was changed")
				return 1
			}
		}
		if mode != "" {
			c.ClaimsRemoteConsent = time.Now().UTC().Format(time.RFC3339)
		}
	}
	c.ClaimsRemoteURL = addr
	if addr == claimcheck.DefaultURL {
		c.ClaimsRemoteURL = ""
	}
	same := func(now recorder.Config) error { // the question named the check that sends to the address
		if m := remoteMode(now); m != mode || !slices.Equal(now.ClaimsRemoteOnly, c.ClaimsRemoteOnly) || sessionsWithOwnRemote(s) > sessions {
			return errors.New("the claims check was changed by another command meanwhile, so nothing was changed. Run the command again")
		}
		return nil
	}
	if err := recorder.SaveConfigIf(s, c, same); err != nil {
		fmt.Fprintln(stderr, "onedroid claims remote url:", err)
		return 1
	}
	if mode == "" {
		mode = remoteModeOff
	}
	fmt.Fprintf(stdout, "Claim witness address: %s. Only the address changed; the remote claims check of this home stays: %s.\n", addr, mode)
	return 0
}
