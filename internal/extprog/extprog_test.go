// SPDX-License-Identifier: Apache-2.0

package extprog

import (
	"strings"
	"testing"
)

func TestAtLeast(t *testing.T) {
	for v, want := range map[string]bool{"v2.6.6": true, "v2.6.5": false, "v2.2.4": false, "v3.1.7": true, "v2.10.0": true,
		"3.0.0-rc1": true, "v2.6": false, "dev": false} {
		if got := AtLeast(v, MinCosign); got != want {
			t.Errorf("AtLeast(%q) = %v", v, got)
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
	if got := strings.Join(CosignEnv(env, "/ih/cosign-home"), " "); got != "PATH=/p COSIGN_PASSWORD=pw X=y HOME=/ih/cosign-home" {
		t.Errorf("cosign env: %s", got)
	}
}

func TestOnlySyftAndCosign(t *testing.T) {
	if _, err := Find("git"); err == nil {
		t.Error("only syft and cosign may be found")
	}
}
