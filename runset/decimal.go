// SPDX-License-Identifier: Apache-2.0

package runset

import (
	"math/big"
	"strings"
)

// bigDecimal sums decimal money strings exactly (never a float). A string it cannot read (such as
// "<0.01") makes the sum "unknown".
type bigDecimal struct {
	sum     big.Rat
	unknown bool
}

func (d *bigDecimal) add(s string) {
	var r big.Rat
	if _, ok := r.SetString(strings.TrimSpace(s)); !ok {
		d.unknown = true
		return
	}
	d.sum.Add(&d.sum, &r)
}

func (d *bigDecimal) String() string {
	if d.unknown {
		return "unknown"
	}
	s := d.sum.FloatString(8) // the runner's precision (internal/runner/pack.go decimal)
	if strings.Contains(s, ".") {
		s = strings.TrimRight(strings.TrimRight(s, "0"), ".")
	}
	return s
}
