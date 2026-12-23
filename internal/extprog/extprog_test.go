// SPDX-License-Identifier: Apache-2.0

package extprog

import (
	"strings"
	"testing"
)

func TestAtLeast(t *testing.T) {
	for v, want := range map[string]bool{"v2.6.6": true, "v2.6.5": false, "v2.2.4": false, "v3.1.7": true, "v2.10.0": true,
		"3.0.0-rc1": true, "v2.6": false, "dev": false, "v2.6.6-rc1": false, "v2.6.7-rc1": true, "v2.6.6+build.1": true,
		"(devel)": false, "": false} {
		if got := AtLeast(v, MinCosign); got != want {
			t.Errorf("AtLeast(%q) = %v", v, got)
		}
	}
	for v, want := range map[string]bool{"v2.6.6": true, "2.6.6-rc1": true, "(devel)": false, "devel": false, "v2.6": false, "": false} {
		if got := Readable(v); got != want {
			t.Errorf("Readable(%q) = %v", v, got)
		}
	}
}

func TestParseCosignVersion(t *testing.T) {
	v, err := ParseCosignVersion([]byte("  ______\nGitVersion:    v2.6.6\nGitCommit:     x\n"))
	if err != nil || v != "v2.6.6" {
		t.Errorf("%q %v", v, err)
	}
	if _, err := ParseCosignVersion([]byte("nothing")); err == nil {
		t.Error("no GitVersion must be an error")
	}
}

func TestEnvs(t *testing.T) {
	env := []string{"HOME=/h", "PATH=/p", "SYFT_X=1", "syft_lower=1", "COSIGN_PASSWORD=pw", "COSIGN_REPOSITORY=r", "SIGSTORE_ID_TOKEN=t", "X=y"}
	// Syft never sees Cosign's settings or COSIGN_PASSWORD; Cosign never sees Syft's.
	if got := strings.Join(SyftEnv(env), " "); got != "HOME=/h PATH=/p X=y SYFT_CHECK_FOR_APP_UPDATE=false" {
		t.Errorf("syft env: %s", got)
	}
	// Cosign keeps the user's HOME: a KMS key's client reads its credentials there.
	if got := strings.Join(CosignEnv(env), " "); got != "HOME=/h PATH=/p COSIGN_PASSWORD=pw X=y" {
		t.Errorf("cosign env: %s", got)
	}
}

// Every Syft switch that can reach the network is written as false (Syft 1.58.0's `syft config` lists them). An unset
// switch is Syft's own default: with `go` on PATH, golang.use-packages-lib asked proxy.golang.org.
func TestSyftConfigTurnsEveryNetworkSwitchOff(t *testing.T) {
	for _, want := range []string{
		"check-for-app-update: false\n",
		"enrich: []\n",
		"golang:\n  use-packages-lib: false\n  search-remote-licenses: false\n",
		"java:\n  use-network: false\n",
		"javascript:\n  search-remote-licenses: false\n",
		"python:\n  search-remote-licenses: false\n",
		"cpp:\n  vcpkg-allow-git-clone: false\n",
	} {
		if !strings.Contains(SyftConfig, want) {
			t.Errorf("SyftConfig lacks %q:\n%s", want, SyftConfig)
		}
	}
	if strings.Contains(SyftConfig, "true") {
		t.Errorf("SyftConfig turns something on:\n%s", SyftConfig)
	}
}

func TestOnlyTheThreePrograms(t *testing.T) {
	if _, err := Find("git"); err == nil {
		t.Error("only syft, cosign and semgrep may be found")
	}
}
