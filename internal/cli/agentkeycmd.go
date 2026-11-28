// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"net/url"

	"github.com/OneDro1d/onedroid-indie/internal/agentkey"
	"github.com/OneDro1d/onedroid-indie/internal/claimcheck"
	"github.com/OneDro1d/onedroid-indie/internal/recorder"
)

// `onedroid claims remote agent-key [init [--force]]`: the agent's own signing key (SPEC M-20261128-SIGNER-KEYS A2).
// Optional: with no key, checks are tied to the account's key only, exactly as before.
//
//	onedroid claims remote agent-key               the public line and where to add it
//	onedroid claims remote agent-key init [--force] make the key (~/.config/onedroid/agent_ed25519, mode 0600)

// agentKeyPage is the witness account page where a person adds an agent key, for the witness at mcpURL ("" for an
// address that is not a OneDroid witness).
func agentKeyPage(mcpURL string) string {
	if mcpURL == "" {
		mcpURL = claimcheck.DefaultURL
	}
	u, err := url.Parse(mcpURL)
	if err != nil {
		return ""
	}
	switch u.Hostname() {
	case "evidence.onedroid.ai", "evidence-dev.onedroid.ai":
		return "https://" + u.Hostname() + "/account/agent-keys"
	}
	return ""
}

func agentKeyCmd(s recorder.Store, args []string, stdout, stderr io.Writer) int {
	path, err := agentkey.DefaultPath()
	if err != nil {
		fmt.Fprintln(stderr, "onedroid claims remote agent-key:", err)
		return 1
	}
	page := agentKeyPage(remoteURL(recorder.LoadConfig(s)))
	if page == "" {
		page = "the Agent keys page of your claim witness account"
	}
	if len(args) == 0 {
		k, err := agentkey.Load(path)
		switch {
		case errors.Is(err, agentkey.ErrNoKey):
			fmt.Fprintf(stdout, "No agent key. It is optional: without one, checks are tied to your account's key only.\nMake one: onedroid claims remote agent-key init\n")
			return 0
		case err != nil:
			fmt.Fprintln(stderr, "onedroid claims remote agent-key:", err)
			return 1
		}
		fmt.Fprintf(stdout, "Agent key: %s\nPublic key (add it at %s):\n%s\n", path, page, k.PublicLine())
		// the account is asked only while the check is on (key and consent): off means nothing leaves the machine
		rs, on := remoteActive(s, recorder.LoadConfig(s))
		if !on {
			fmt.Fprintln(stdout, "Account: not asked while the remote check is off (it is asked at the first check once it is on).")
			return 0
		}
		_, e := remoteAgent(s, rs.url, rs.key, true, "claims remote agent-key")
		switch {
		case e.Err != "":
			fmt.Fprintf(stdout, "Account: could not be asked (%s). Claims go unsigned until it can.\n", e.Err)
		case e.KeyID == "":
			fmt.Fprintf(stdout, "Account: this key is not added at %s yet. Claims go unsigned until it is.\n", rs.url)
		default:
			fmt.Fprintf(stdout, "Account: added as %s (witness %s). Each claim is signed with it.\n", e.KeyID, e.WitnessID)
		}
		return 0
	}
	if args[0] != "init" {
		fmt.Fprintln(stderr, "usage: onedroid claims remote agent-key [init [--force]]")
		return 2
	}
	fs := flag.NewFlagSet("claims remote agent-key init", flag.ContinueOnError)
	fs.SetOutput(stderr)
	force := fs.Bool("force", false, "replace an existing agent key")
	if err := fs.Parse(args[1:]); err != nil || fs.NArg() != 0 {
		fmt.Fprintln(stderr, "usage: onedroid claims remote agent-key init [--force]")
		return 2
	}
	k, err := agentkey.Init(path, *force)
	if err != nil {
		fmt.Fprintln(stderr, "onedroid claims remote agent-key init:", err)
		return 1
	}
	fmt.Fprintf(stdout, `Agent key made: %s (mode 0600). The private key stays in this file: it is never printed or sent.
Add this public key at %s (optional: it lets the witness tie each check to this agent, not only to your account):
%s
`, path, page, k.PublicLine())
	return 0
}

// agentKeyStatus is the status line for the agent key.
func agentKeyStatus() string {
	path, err := agentkey.DefaultPath()
	if err != nil {
		return "agent key: none (no home folder)"
	}
	switch _, err := agentkey.Load(path); {
	case errors.Is(err, agentkey.ErrNoKey):
		return "agent key: none (optional; make one: onedroid claims remote agent-key init)"
	case err != nil:
		return "agent key: unusable: " + err.Error()
	}
	return "agent key: " + path
}
