// SPDX-License-Identifier: Apache-2.0

package report

import "testing"

// A small but real cost never prints as $0.00 (stranger run, 10 Nov).
func TestUSDNeverShowsARealCostAsZero(t *testing.T) {
	for _, c := range []struct {
		g    Group
		want string
	}{
		{Group{USD: 0}, "$0.00"},
		{Group{USD: 0.0015}, "<$0.01"},
		{Group{USD: 0.0049}, "<$0.01"},
		{Group{USD: 0.006}, "$0.01"},
		{Group{USD: 4}, "$4.00"},
		{Group{USD: 0.0015, Unpriced: true}, "<$0.01 +unpriced"},
		{Group{USD: 0, Unpriced: true}, "$0.00 +unpriced"},
	} {
		if got := usd(c.g); got != c.want {
			t.Errorf("usd(%+v) = %q, want %q", c.g, got, c.want)
		}
	}
}
