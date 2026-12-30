// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"fmt"
	"io"

	"github.com/OneDro1d/onedroid-indie/internal/plane"
	"github.com/OneDro1d/onedroid-indie/internal/recorder"
)

// evidenceCmd: `onedroid evidence push <folder>` sends a claims folder (what `onedroid claims snapshot` or `bundle`
// wrote) to the connected plane's evidence store and checks the receipt it answers.
func evidenceCmd(args []string, stdout, stderr io.Writer) int {
	if len(args) != 2 || args[0] != plane.PushVerb {
		fmt.Fprintln(stderr, "usage: onedroid evidence push <folder>   (a claims folder, to the connected plane's evidence store)")
		return 2
	}
	r, err := plane.Push(recorder.Home(), args[1], planeOptions("evidence push"))
	for _, f := range r.Unnamed {
		fmt.Fprintf(stderr, "Sent too: %q (a file of the format itself: manifest.json does not name it, so its content was not checked).\n", f)
	}
	for _, f := range r.NotSent {
		fmt.Fprintf(stderr, "Not sent: %q (the folder's manifest.json does not name it).\n", f)
	}
	if err != nil {
		fmt.Fprintln(stderr, "onedroid evidence push:", err)
		return 1
	}
	if r.Existed {
		fmt.Fprintf(stdout, "The plane already kept this folder as %s: its first receipt follows.\n", r.RecordID)
	} else {
		fmt.Fprintf(stdout, "Kept by the plane as %s (%s; anchor: %s).\n", r.RecordID, r.Kind, r.Anchor)
	}
	fmt.Fprintf(stdout, "  receipt: %s\n  signed by the store key %s, verified here over this folder's manifest.json sha256 %s\n",
		r.Receipt.Line, r.Receipt.StoreKey, r.ManifestSHA)
	return 0
}
