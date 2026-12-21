// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"bufio"
	"errors"
	"flag"
	"fmt"
	"io"
	neturl "net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/OneDro1d/onedroid-indie/internal/claimcheck"
	"github.com/OneDro1d/onedroid-indie/internal/recorder"
	"github.com/OneDro1d/onedroid-indie/internal/safefile"
)

// `onedroid claims remote`: the remote claims check (experimental; the default address is OneDroid's production witness).
//
//	onedroid claims remote [status]
//	onedroid claims remote key [--remove]            one line on standard input; never printed
//	onedroid claims remote agent-key [init [--force]] the agent's own signing key, optional (agentkeycmd.go)
//	onedroid claims remote show|fix [--url U] [--rounds N] [--yes]
//	onedroid claims remote off
//
// It is not `onedroid witness`, which is the person's own sign-off and stays as it was. Off by default: nothing is sent
// until a key is stored and the user has agreed to what is sent (the consent text below, with the time recorded).

const (
	remoteModeOff  = "off"
	remoteModeShow = "show"
	remoteModeFix  = "fix"

	defaultRemoteRounds = 3
	maxRemoteRounds     = 10

	// keyEnv, when not empty, is the key at run time and wins over the file.
	keyEnv = "ONEDROID_WITNESS_KEY"
)

func remoteDir(s recorder.Store) string     { return filepath.Join(s.Dir, "claims-remote") }
func remoteKeyPath(s recorder.Store) string { return filepath.Join(remoteDir(s), "key") }

// remoteMode is the mode in force: show, fix, or "" (off, whatever else the config holds).
func remoteMode(c recorder.Config) string {
	switch c.ClaimsRemote {
	case remoteModeShow, remoteModeFix, remoteModeReleases:
		return c.ClaimsRemote
	}
	return ""
}

func remoteRounds(c recorder.Config) int {
	switch {
	case c.ClaimsRemoteRounds <= 0:
		return defaultRemoteRounds
	case c.ClaimsRemoteRounds > maxRemoteRounds:
		return maxRemoteRounds
	}
	return c.ClaimsRemoteRounds
}

func remoteURL(c recorder.Config) string {
	if strings.TrimSpace(c.ClaimsRemoteURL) == "" {
		return claimcheck.DefaultURL
	}
	return c.ClaimsRemoteURL
}

// remoteKey is the key to use and where it comes from ("environment" or "file"); "" when there is none. The file is read
// only when it is a regular file (never through a link) and holds one non-empty line.
func remoteKey(s recorder.Store) (key, source string) {
	if v := strings.TrimSpace(os.Getenv(keyEnv)); v != "" {
		return v, "environment"
	}
	p := remoteKeyPath(s)
	fi, err := os.Lstat(p)
	if err != nil || !fi.Mode().IsRegular() || fi.Size() > 4096 {
		return "", ""
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return "", ""
	}
	line := strings.TrimSpace(strings.SplitN(string(b), "\n", 2)[0])
	if line == "" {
		return "", ""
	}
	return line, "file"
}

// odkKey: a key of OneDroid's own witness (evidence.onedroid.ai): odk_ and more, no space.
func odkKey(k string) bool {
	return strings.HasPrefix(k, "odk_") && len(k) > len("odk_") && !strings.ContainsAny(k, " \t\r\n")
}

// privateInstanceKey: the shape of a private Evidence instance's API key: 43 base64url characters (32 random bytes, no
// padding), never odk_ (onedroid-witness tools/private_keys.py, secrets.token_urlsafe(32)).
func privateInstanceKey(k string) bool {
	if len(k) != 43 || strings.HasPrefix(strings.ToLower(k), "odk_") {
		return false
	}
	for _, r := range k {
		if !(r >= 'A' && r <= 'Z' || r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-' || r == '_') {
			return false
		}
	}
	return true
}

// publicWitnessRefusal is why a key may not go to the address: a key that is not odk_ belongs to a private instance and
// is never sent to OneDroid's public witness, whatever the spelling of its address. "" when it may.
func publicWitnessRefusal(key, addr string) string {
	if strings.HasPrefix(key, "odk_") || !onPublicWitnessHost(addr) {
		return ""
	}
	host := witnessHost(claimcheck.DefaultURL)
	return fmt.Sprintf("the key is not an odk_ key, so it is a private Evidence instance's, and the address is on OneDroid's public witness (%s): give the instance's address with --url (the key is never sent to %s)", host, host)
}

// onPublicWitnessHost says whether addr is on the host of OneDroid's public witness (claimcheck.DefaultURL), by host,
// not by string: a trailing slash or dot, another path, a port or upper case is still that host. An address that does
// not parse counts as on it: the caller then refuses, it never sends.
func onPublicWitnessHost(addr string) bool {
	h := witnessHost(addr)
	return h == "" || h == witnessHost(claimcheck.DefaultURL)
}

// witnessHost is addr's host in lower case, without port, brackets or trailing dots; "" when addr does not parse.
func witnessHost(addr string) string {
	u, err := neturl.Parse(strings.TrimSpace(addr))
	if err != nil {
		return ""
	}
	return strings.TrimRight(strings.ToLower(u.Hostname()), ".")
}

func keyStatus(s recorder.Store) string {
	switch _, src := remoteKey(s); src {
	case "environment":
		return "key: set (environment)"
	case "file":
		return "key: set (file)"
	}
	return "key: not set"
}

// consentText is what the user agrees to when turning the check on. It names no model, vendor, host or per-model price,
// so it stays true when the witness's model list or prices change (product decision, 27 Nov 2026: "make sure the consent text is
// universal ... so we don't have to change the text for each model"); the same wording is on the site and in the docs.
// The price list it points to answers without a key.
func consentText(url string) string {
	return fmt.Sprintf(`When a turn ends, Indie sends each claim of the claims block, with the files and command outputs it cites,
to the OneDroid claim witness at %s.
A claim about a test run, with a test log the witness can read, is checked by the witness itself,
with no AI model: 1 credit.
Any other claim is sent with its evidence, through OpenRouter, to one or more AI models the witness has selected:
commercial, publicly available or open-weight models, run by their makers or by hosting providers.
It costs 1 credit plus the listed price of each model run. Each record is also sealed in a batch anchored on Base mainnet: at least 1 credit more.
The models in use and their prices are at https://evidence.onedroid.ai/api/witness/price.
The records are private and the witness keeps no copy of the evidence.
Turn it off at any time: onedroid claims remote off
`, url)
}

func claimsRemote(s recorder.Store, args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	if len(args) == 0 || args[0] == "status" {
		if len(args) > 1 {
			fmt.Fprintln(stderr, "usage: onedroid claims remote [status]")
			return 2
		}
		return remoteStatus(s, stdout)
	}
	switch args[0] {
	case "key":
		return remoteKeyCmd(s, args[1:], stdin, stdout, stderr)
	case "agent-key":
		return agentKeyCmd(s, args[1:], stdout, stderr)
	case remoteModeShow, remoteModeFix, remoteModeReleases:
		return remoteOn(s, args[0], args[1:], stdin, stdout, stderr)
	case remoteModeOff:
		if len(args) != 1 {
			fmt.Fprintln(stderr, "usage: onedroid claims remote off")
			return 2
		}
		c := recorder.LoadConfig(s)
		c.ClaimsRemote, c.ClaimsRemoteConsent = remoteModeOff, ""
		if err := recorder.SaveConfig(s, c); err != nil {
			fmt.Fprintln(stderr, "onedroid claims remote:", err)
			return 1
		}
		fmt.Fprintln(stdout, "Claims remote check: off. Nothing is sent. Turn it on again: onedroid claims remote show|fix")
		return 0
	}
	fmt.Fprintln(stderr, "usage: onedroid claims remote [status] | key [--remove] | agent-key [init [--force]] | show|fix|releases [--url URL] [--rounds N] [--yes] | off")
	return 2
}

func remoteStatus(s recorder.Store, stdout io.Writer) int {
	c := recorder.LoadConfig(s)
	mode := remoteMode(c)
	switch mode {
	case "":
		fmt.Fprintln(stdout, "Claims remote check: off. Nothing leaves the machine. (experimental)")
	case remoteModeShow:
		fmt.Fprintln(stdout, "Claims remote check: show. At each turn end the OneDroid claim witness's answer for each claim is shown, with how it differs from Indie's own marks. Nothing is sent back to the agent. (experimental)")
	case remoteModeReleases:
		fmt.Fprintln(stdout, "Claims remote check: releases. Only a turn that made a release, a pull request, a deploy or a document has its claims checked by the OneDroid claim witness at its end; nothing is sent back to the agent. (experimental)")
	case remoteModeFix:
		fmt.Fprintln(stdout, "Claims remote check: fix. At each turn end the claim witness's answers are shown, and a claim it does not support is sent back to the agent to fix. (experimental)")
	}
	fmt.Fprintf(stdout, "address: %s\n", remoteURL(c))
	fmt.Fprintf(stdout, "rounds: %d send-backs per prompt in fix mode\n", remoteRounds(c))
	fmt.Fprintln(stdout, keyStatus(s))
	fmt.Fprintln(stdout, agentKeyStatus())
	if c.ClaimsRemoteConsent != "" {
		fmt.Fprintf(stdout, "consent: given %s\n", c.ClaimsRemoteConsent)
	} else {
		fmt.Fprintln(stdout, "consent: never given")
	}
	if mode == remoteModeFix && c.ClaimsFixOff {
		fmt.Fprintln(stdout, "warning: `onedroid claims fix off` is set, so nothing is sent back to the agent, the witness's findings included: this is show mode in effect. Turn it on: onedroid claims fix on")
	}
	return 0
}

func remoteKeyCmd(s recorder.Store, args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("claims remote key", flag.ContinueOnError)
	fs.SetOutput(stderr)
	remove := fs.Bool("remove", false, "delete the stored key")
	if err := fs.Parse(args); err != nil || fs.NArg() != 0 {
		fmt.Fprintln(stderr, "usage: onedroid claims remote key [--remove]   (the key on one line of standard input)")
		return 2
	}
	p := remoteKeyPath(s)
	if *remove {
		switch err := os.Remove(p); {
		case err == nil:
			fmt.Fprintln(stdout, "Claim witness key removed.")
		case errors.Is(err, os.ErrNotExist):
			fmt.Fprintln(stdout, "No claim witness key was stored.")
		default:
			fmt.Fprintln(stderr, "onedroid claims remote key:", err)
			return 1
		}
		if os.Getenv(keyEnv) != "" {
			fmt.Fprintf(stdout, "%s is set in the environment and still used.\n", keyEnv)
		}
		return 0
	}
	if stdin == nil {
		stdin = strings.NewReader("")
	}
	line, err := bufio.NewReader(io.LimitReader(stdin, 4096)).ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		fmt.Fprintln(stderr, "onedroid claims remote key:", err)
		return 1
	}
	key := strings.TrimSpace(line)
	if !odkKey(key) && !privateInstanceKey(key) {
		// the key is never echoed, not even a wrong one
		fmt.Fprintln(stderr, "onedroid claims remote key: a key starts with odk_ (OneDroid's witness), or is a private Evidence instance's key (43 letters, digits, - and _); no spaces; write it on one line of standard input (nothing was stored)")
		return 1
	}
	if err := os.MkdirAll(remoteDir(s), 0o700); err != nil {
		fmt.Fprintln(stderr, "onedroid claims remote key:", err)
		return 1
	}
	if err := safefile.WriteAtomic(p, []byte(key+"\n"), 0o600); err != nil {
		fmt.Fprintln(stderr, "onedroid claims remote key:", err)
		return 1
	}
	fmt.Fprintf(stdout, "Claim witness key stored in %s (mode 0600). It is never printed or logged.\n", p)
	return 0
}

func remoteOn(s recorder.Store, mode string, args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("claims remote "+mode, flag.ContinueOnError)
	fs.SetOutput(stderr)
	url := fs.String("url", "", "the claim witness's address (https://host/path, or http:// to this machine)")
	rounds := fs.Int("rounds", 0, "fix: how many times a prompt's turn is sent back (1 to 10; default 3)")
	yes := fs.Bool("yes", false, "agree to what is sent, without asking")
	if err := fs.Parse(args); err != nil || fs.NArg() != 0 {
		fmt.Fprintln(stderr, "usage: onedroid claims remote show|fix [--url URL] [--rounds N] [--yes]")
		return 2
	}
	given := map[string]bool{}
	fs.Visit(func(f *flag.Flag) { given[f.Name] = true })
	c := recorder.LoadConfig(s)
	if given["url"] {
		if _, err := claimcheck.New(claimcheck.Options{URL: *url, Key: "odk_check"}); err != nil {
			fmt.Fprintln(stderr, "onedroid claims remote:", err)
			return 2
		}
		c.ClaimsRemoteURL = strings.TrimSpace(*url)
		if c.ClaimsRemoteURL == claimcheck.DefaultURL {
			c.ClaimsRemoteURL = ""
		}
	}
	if given["rounds"] {
		if *rounds < 1 || *rounds > maxRemoteRounds {
			fmt.Fprintf(stderr, "onedroid claims remote: --rounds is 1 to %d\n", maxRemoteRounds)
			return 2
		}
		c.ClaimsRemoteRounds = *rounds
	}
	key, _ := remoteKey(s)
	if key == "" {
		fmt.Fprintf(stderr, "onedroid claims remote %s: no claim witness key. Store yours first: run `onedroid claims remote key` and write the key (odk_...) on one line, or set %s. Make a key at https://evidence.onedroid.ai/account/api-keys (it asks you to sign in). A private Evidence instance's key comes from its operator: store it the same way and give the instance's address with --url. Nothing was changed.\n", mode, keyEnv)
		return 1
	}
	if why := publicWitnessRefusal(key, remoteURL(c)); why != "" {
		fmt.Fprintf(stderr, "onedroid claims remote %s: %s. Nothing was changed.\n", mode, why)
		return 1
	}
	text := consentFor(mode, remoteURL(c))
	if !*yes {
		fmt.Fprint(stdout, text)
		if !isTerminal(stdin) {
			fmt.Fprintf(stderr, "onedroid claims remote %s: not turned on. Agree to the above with --yes: onedroid claims remote %s --yes\n", mode, mode)
			return 1
		}
		fmt.Fprint(stdout, "Turn it on? [y/N] ")
		ans, _ := bufio.NewReader(stdin).ReadString('\n')
		if a := strings.ToLower(strings.TrimSpace(ans)); a != "y" && a != "yes" {
			fmt.Fprintln(stderr, "onedroid claims remote: not turned on")
			return 1
		}
	}
	c.ClaimsRemote = mode
	c.ClaimsRemoteConsent = time.Now().UTC().Format(time.RFC3339)
	if err := recorder.SaveConfig(s, c); err != nil {
		fmt.Fprintln(stderr, "onedroid claims remote:", err)
		return 1
	}
	if *yes {
		fmt.Fprint(stdout, text)
	}
	fmt.Fprintf(stdout, "Claims remote check: %s (consent recorded %s). Turn it off: onedroid claims remote off\n", mode, c.ClaimsRemoteConsent)
	if mode == remoteModeFix && c.ClaimsFixOff {
		fmt.Fprintln(stdout, "Note: `onedroid claims fix off` is set, so nothing is sent back to the agent. Turn it on: onedroid claims fix on")
	}
	return 0
}

// isTerminal says whether r is a terminal: a typed answer is taken as consent only from one. The null device
// (`< /dev/null` in a script) is a character device too, but no person types there: it is not a terminal.
func isTerminal(r io.Reader) bool {
	f, ok := r.(*os.File)
	if !ok {
		return false
	}
	fi, err := f.Stat()
	if err != nil || fi.Mode()&os.ModeCharDevice == 0 {
		return false
	}
	if f.Name() == os.DevNull {
		return false
	}
	if null, err := os.Stat(os.DevNull); err == nil && os.SameFile(fi, null) {
		return false
	}
	return true
}
