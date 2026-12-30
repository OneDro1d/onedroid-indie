// SPDX-License-Identifier: Apache-2.0

package checkpoint

import (
	"os"
	"testing"
)

// kitHome stands for the kit's home in these tests.
var kitHome string

func TestMain(m *testing.M) {
	d, err := os.MkdirTemp("", "kit-home-")
	if err != nil {
		panic(err)
	}
	kitHome = d
	code := m.Run()
	os.RemoveAll(d)
	os.Exit(code)
}
