// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"flag"
	"fmt"
	"io"
	"os"

	"github.com/OneDro1d/onedroid-indie/internal/passlist"
	"github.com/OneDro1d/onedroid-indie/internal/recorder"
)

// printKey makes this machine's pass-list key if needed and prints its public half.
func printKey(stdout, stderr io.Writer, who string) bool {
	k, created, err := passlist.LoadOrCreateKey(recorder.Home())
	if err != nil {
		fmt.Fprintln(stderr, who+": the pass-list signing key:", err)
		return false
	}
	made := ""
	if created {
		made = " (made now)"
	}
	fmt.Fprintf(stdout, "Pass-list public key%s: %s\nMachine id: %s\n", made, k.Public(), k.MachineID)
	fmt.Fprintf(stdout, "The same key as SSH (it signs the session record and claims; `onedroid sessions verify`): %s\n", homeAuthorizedKey(k))
	fmt.Fprintln(stdout, "Give this key to whoever checks your pass lists, by a channel other than the list itself: `onedroid verify passlist.json --pubkey <key>`.")
	return true
}

// keyCmd prints the pass-list public key and the machine id, or replaces the key.
func keyCmd(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	if len(args) > 0 && args[0] == "rotate" {
		return keyRotateCmd(args[1:], stdin, stdout, stderr)
	}
	if len(args) != 0 {
		fmt.Fprintln(stderr, "usage: onedroid key [rotate [--yes]]")
		return 2
	}
	if !printKey(stdout, stderr, "onedroid key") || !sayEarlierKeys(store(), stdout) {
		return 1
	}
	return 0
}

// verifyCmd checks a signed pass list offline.
func verifyCmd(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("verify", flag.ContinueOnError)
	fs.SetOutput(stderr)
	pub := fs.String("pubkey", "", "the signer's public key, hex, obtained from them by another channel")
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
	if len(rest) != 1 {
		fmt.Fprintln(stderr, "usage: onedroid verify <passlist.json> [--pubkey <hex>]")
		return 2
	}
	raw, err := os.ReadFile(rest[0])
	if err != nil {
		fmt.Fprintln(stderr, "onedroid verify:", err)
		return 1
	}
	r := passlist.Verify(raw, *pub)
	if !r.OK {
		fmt.Fprintf(stdout, "NOT VERIFIED: %s\n", rest[0])
		for _, p := range r.Problems {
			fmt.Fprintln(stdout, "  -", p)
		}
		return 1
	}
	l := r.List
	fmt.Fprintf(stdout, "VERIFIED: %s was signed by key %s (checked against %s) and not changed since.\n", rest[0], r.Key, r.KeyFrom)
	if r.KeyFrom != "--pubkey" {
		fmt.Fprintln(stdout, "  The key came from the list itself, so this shows only that whoever holds that key signed it. Get the signer's key another way and pass --pubkey.")
	}
	fmt.Fprintf(stdout, "  %s\n", l.Statement)
	fmt.Fprintf(stdout, "  pack %s v%s (sha256 %s), kit %s, driver %s, agent %s, machine %s, %s\n",
		l.Pack.ID, l.Pack.Version, l.Pack.SHA256, l.KitVersion, l.Driver, l.AgentVersion, l.MachineID, l.CreatedAt.Format("2006-01-02 15:04 MST"))
	for _, res := range l.Results {
		fmt.Fprintf(stdout, "  %-5s %-13s %s  (%s)\n", res.Scenario, res.Verdict, res.KOfN, res.Label)
	}
	return 0
}
