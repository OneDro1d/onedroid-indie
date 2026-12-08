// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"bytes"
	"os"
	"strings"
	"testing"
)

// Standard input from the null device (`< /dev/null`, as in a script or CI) is not a person at a terminal. It is a
// character device, so it was taken for one: `onedroid claims remote show` asked "Turn it on? [y/N]", read nothing, and
// said only "not turned on", never naming --yes; `onedroid audit` asked and got "not agreed" instead of its "not a
// terminal" message.

func TestTheNullDeviceIsNotATerminal(t *testing.T) {
	f, err := os.Open(os.DevNull)
	if err != nil {
		t.Skipf("no null device: %v", err)
	}
	defer f.Close()
	if isTerminal(f) {
		t.Errorf("%s was taken for a terminal", os.DevNull)
	}
}

func TestClaimsRemoteFromTheNullDeviceNamesYes(t *testing.T) {
	_, _, srv := rcStart(t, &rcFake{}, nil, "")
	f, err := os.Open(os.DevNull)
	if err != nil {
		t.Skipf("no null device: %v", err)
	}
	defer f.Close()
	var stdout, stderr bytes.Buffer
	code := run([]string{"claims", "remote", "show", "--url", srv.URL + "/mcp"}, f, &stdout, &stderr)
	if code == 0 {
		t.Fatalf("turned on without consent:\n%s\n%s", stdout.String(), stderr.String())
	}
	if strings.Contains(stdout.String(), "[y/N]") {
		t.Errorf("asked a question of the null device:\n%s", stdout.String())
	}
	if !strings.Contains(stderr.String(), "--yes") {
		t.Errorf("the refusal does not name --yes:\n%s", stderr.String())
	}
}
