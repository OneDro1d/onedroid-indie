// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"fmt"
	"io"

	"github.com/OneDro1d/onedroid-indie/internal/recorder"
)

// printFooter prints a saved turn end's footer with the keys registered now taken out. The audit was cleaned at the turn
// end, so a key registered since then is still in it, and the footer goes into a public place. Without the list of keys
// nothing is printed. A text the audit had cut short can still hold the first part of such a key.
func printFooter(s recorder.Store, a turnAudit, stdout, stderr io.Writer) int {
	if _, err := recorder.Redactor(s); err != nil {
		fmt.Fprintln(stderr, "onedroid claims footer: nothing printed: could not read the list of your keys, so a key could not be taken out:", err)
		return 1
	}
	a = scrubAudit(s, a)
	clean := scrubber(s)
	for i := range a.Lines { // scrubAudit made these lines new; it leaves the ids
		a.Lines[i].ID = clean(a.Lines[i].ID)
	}
	fmt.Fprint(stdout, footerWithBundle(s, a))
	return 0
}

// hideKeys is the same for the bundle's lines: its folder's name is the person's own words.
func (r bundleExtrasRecord) hideKeys(s recorder.Store) bundleExtrasRecord {
	clean := scrubber(s)
	r.Name, r.SBOM, r.Scan, r.Signed = clean(r.Name), clean(r.SBOM), clean(r.Scan), clean(r.Signed)
	return r
}
