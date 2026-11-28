// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"runtime/debug"
	"testing"
)

// A pass list names the build that signed it: the version, plus the commit when the build knows it.
func TestKitVersionNamesTheBuild(t *testing.T) {
	src := func() (*debug.BuildInfo, bool) {
		return &debug.BuildInfo{Main: debug.Module{Version: "(devel)"}, Settings: []debug.BuildSetting{{Key: "vcs.revision", Value: "c40b79312345abcdef"}}}, true
	}
	proxy := func() (*debug.BuildInfo, bool) {
		return &debug.BuildInfo{Main: debug.Module{Version: "v0.1.0-dev.3"}}, true
	}
	none := func() (*debug.BuildInfo, bool) { return nil, false }
	for _, c := range []struct {
		v, c string
		read func() (*debug.BuildInfo, bool)
		want string
	}{
		{"0.1.0-dev", "unknown", src, "0.1.0-dev+c40b793"},  // go build in a checkout
		{"0.1.0-dev", "unknown", proxy, "0.1.0-dev.3"},      // go install …@v0.1.0-dev.3
		{"0.1.0-dev", "unknown", none, "0.1.0-dev"},         // no build info at all
		{"0.2.0", "abc1234", src, "0.2.0+abc1234"},          // ldflags set both
		{"0.2.0+abc1234", "abc1234", none, "0.2.0+abc1234"}, // never twice
	} {
		if got := kitVersionFrom(c.v, c.c, c.read); got != c.want {
			t.Errorf("kitVersionFrom(%q, %q) = %q, want %q", c.v, c.c, got, c.want)
		}
	}
}
