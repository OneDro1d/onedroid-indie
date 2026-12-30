// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"crypto/ed25519"
	"encoding/json"
	"flag"
	"fmt"
	"io"

	"github.com/OneDro1d/onedroid-indie/claimrecord"
	"github.com/OneDro1d/onedroid-indie/internal/passlist"
	"github.com/OneDro1d/onedroid-indie/internal/recorder"
)

// homeAuthorizedKey is the home's key as an SSH public key, "ssh-ed25519 <base64>".
func homeAuthorizedKey(k passlist.Key) string {
	return claimrecord.AuthorizedKey(k.Private().Public().(ed25519.PublicKey))
}

// sessionsAcceptLossCmd: onedroid sessions accept-loss <session>. Exit 0 when accepted, 1 when no single session with
// lost entries matches, 2 on usage.
func sessionsAcceptLossCmd(args []string, stdout, stderr io.Writer) int {
	if len(args) != 1 || args[0] == "" || args[0][0] == '-' {
		fmt.Fprintln(stderr, "usage: onedroid sessions accept-loss <session id, or the start of it>")
		return 2
	}
	l, err := recorder.AcceptLoss(recorder.Store{Dir: recorder.Home()}, args[0])
	if err != nil {
		fmt.Fprintln(stderr, "onedroid sessions accept-loss:", err)
		return 1
	}
	fmt.Fprintf(stdout, "Accepted: %d lost entr%s of session %s. doctor now names it in a note; a further loss is a problem again.\n",
		l.Lost, map[bool]string{true: "y", false: "ies"}[l.Lost == 1], l.Key)
	return 0
}

// sessionsVerifyCmd: onedroid sessions verify <session> [--key "ssh-ed25519 …"] [--json]
// It checks the session's signature lines (recorder/sign.go) against its record and manifests. Exit 0 when every byte
// is covered by a line that verifies in one unbroken chain, 1 otherwise, 2 on usage.
func sessionsVerifyCmd(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("sessions verify", flag.ContinueOnError)
	fs.SetOutput(stderr)
	key := fs.String("key", "", `the public key the record must be signed with, "ssh-ed25519 <base64>" (default: this home's key, as `+"`onedroid key`"+` prints it)`)
	asJSON := fs.Bool("json", false, "print the result as JSON")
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
		fmt.Fprintln(stderr, `usage: onedroid sessions verify <session id, or the start of it> [--key "ssh-ed25519 <base64>"] [--json]`)
		return 2
	}
	s := recorder.Store{Dir: recorder.Home()}
	ss, err := recorder.Find(s, rest[0])
	if err != nil {
		fmt.Fprintln(stderr, "onedroid sessions verify:", err)
		// a session whose record was lost is not listed at all: say what is left of it
		for _, l := range recorder.LostRecords(s) {
			if l.Matches(rest[0]) {
				fmt.Fprintln(stderr, "  "+l.Text)
			}
		}
		return 1
	}
	v, err := recorder.VerifySession(s, ss, *key)
	if err != nil {
		fmt.Fprintln(stderr, "onedroid sessions verify:", err)
		return 1
	}
	if *asJSON {
		problems := v.Problems
		if problems == nil {
			problems = []string{} // [] in the JSON, never null (a nil slice inside an `any` is not a nil `any`)
		}
		json.NewEncoder(stdout).Encode(map[string]any{"session": v.Session, "ok": v.OK(), "signature_lines": v.Lines, "key": v.Key, "keys": append([]string{}, v.Keys...),
			"record_bytes": v.RecordBytes, "signed_record_bytes": v.SignedRecord, "problems": problems, "problems_omitted": v.Omitted})
	} else {
		fmt.Fprintf(stdout, "Session %s: %d signature line(s), key %s\n", v.Session, v.Lines, v.Key)
		by, without := "by that key", "without that key"
		for i, k := range v.Keys {
			if i > 0 {
				fmt.Fprintf(stdout, "  then key %s\n", k)
				by, without = "by those keys, each until this home replaced it", "without those keys"
			}
		}
		fmt.Fprintf(stdout, "  record: %d of %d bytes signed from the start without a break\n", v.SignedRecord, v.RecordBytes)
		for _, p := range v.Problems {
			fmt.Fprintln(stdout, "  PROBLEM: "+p)
		}
		if v.Omitted > 0 {
			fmt.Fprintf(stdout, "  … and %d more problem(s), not listed\n", v.Omitted)
		}
		if v.OK() {
			fmt.Fprintln(stdout, "  OK: every byte of the record and its manifests is signed, in one chain, "+by+".")
			fmt.Fprintln(stdout, "  What this proves: nobody "+without+" changed the record after it was written. It does not show an end that was cut off, nor who held the key: the key is a file in this home, so the agent could have signed too (integrity only).")
		} else {
			fmt.Fprintln(stdout, "  Not verified: for the reasons above, this does not show that the record is as it was written.")
		}
	}
	if !v.OK() {
		return 1
	}
	return 0
}
