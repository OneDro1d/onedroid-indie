// SPDX-License-Identifier: Apache-2.0

// Package extprog runs the programs `onedroid claims bundle` can be asked to run: Syft, for the SBOM, Cosign, for the
// signature (B13), and Semgrep, for the scan (B15). Only this place starts them, and it starts only these three, by name,
// with no shell, with the network features of each switched off by the arguments and the environment built here
// (internal/egress/source_test.go lists this package as allowed for that reason: it runs only those three with
// network features off, and nothing else of the kit may start a program but git).
package extprog

import (
	"bytes"
	"errors"
	"fmt"
	"os/exec"
	"regexp"
	"strconv"
	"strings"

	"github.com/OneDro1d/onedroid-indie/internal/safefile"
)

// MinCosign is the first Cosign version tested to accept both --use-signing-config=false and --tlog-upload=false.
const MinCosign = "v2.6.6"

// SyftConfig is <Indie home>/syft.yaml. Syft reads a .syft.yaml from the folder it runs in; -c replaces that search.
// Every switch that lets Syft reach the network is set to false: an unset one is Syft's own choice, and with `go` on
// PATH golang.use-packages-lib runs the go tooling, which asks proxy.golang.org (Syft 1.58.0, seen under a cut network).
const SyftConfig = `check-for-app-update: false
enrich: []
golang:
  use-packages-lib: false
  search-remote-licenses: false
java:
  use-network: false
javascript:
  search-remote-licenses: false
python:
  search-remote-licenses: false
cpp:
  vcpkg-allow-git-clone: false
`

// TrustedRoot is <bundle>.trusted-root.json: a trusted root that trusts no authority, no log and no timestamp service.
const TrustedRoot = `{"mediaType":"application/vnd.dev.sigstore.trustedroot+json;version=0.1"}`

// SyftArgs is the argv after `syft`.
func SyftArgs(target, sbomPath, configPath string) []string {
	return []string{"scan", target, "-o", "spdx-json=" + sbomPath, "-c", configPath, "-q"}
}

// CosignArgs is the argv after `cosign`.
func CosignArgs(key, bundlePath, manifestPath string) []string {
	return []string{"sign-blob", "--key", key, "--new-bundle-format=true", "--use-signing-config=false", "--tlog-upload=false",
		"--bundle", bundlePath, "--yes", manifestPath}
}

// SyftEnv is environ without any SYFT_*, COSIGN_* or SIGSTORE_* variable, plus SYFT_CHECK_FOR_APP_UPDATE=false. Syft
// never sees Cosign's settings, and never COSIGN_PASSWORD.
func SyftEnv(environ []string) []string {
	out := drop(environ, func(name string) bool {
		return strings.HasPrefix(name, "SYFT_") || strings.HasPrefix(name, "COSIGN_") || strings.HasPrefix(name, "SIGSTORE_")
	})
	return append(out, "SYFT_CHECK_FOR_APP_UPDATE=false")
}

// CosignEnv is environ without any SYFT_*, COSIGN_* or SIGSTORE_* variable but COSIGN_PASSWORD. HOME stays the user's:
// a KMS key's client finds its credentials there, and sign-blob with CosignArgs writes nothing under it.
func CosignEnv(environ []string) []string {
	return drop(environ, func(name string) bool {
		if name == "COSIGN_PASSWORD" {
			return false
		}
		return strings.HasPrefix(name, "SYFT_") || strings.HasPrefix(name, "COSIGN_") || strings.HasPrefix(name, "SIGSTORE_")
	})
}

func drop(environ []string, bad func(upperName string) bool) []string {
	var out []string
	for _, kv := range environ {
		name := kv
		if i := strings.IndexByte(kv, '='); i >= 0 {
			name = kv[:i]
		}
		if bad(strings.ToUpper(name)) {
			continue
		}
		out = append(out, kv)
	}
	return out
}

// Find is the program's path on PATH. Only syft, cosign and semgrep.
func Find(prog string) (string, error) {
	if prog != "syft" && prog != "cosign" && prog != "semgrep" {
		return "", fmt.Errorf("extprog runs only syft, cosign and semgrep, not %q", prog)
	}
	return exec.LookPath(prog)
}

// Run starts the program at path (from Find) with no shell, in the folder Onedroid itself runs in, and returns its
// stdout and stderr together and its exit code. err is set only when the program could not be started.
func Run(path string, args, env []string) (out []byte, code int, err error) {
	cmd := exec.Command(path, args...)
	cmd.Env = env
	var b bytes.Buffer
	cmd.Stdout, cmd.Stderr = &b, &b
	err = cmd.Run()
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		return b.Bytes(), ee.ExitCode(), nil
	}
	return b.Bytes(), 0, err
}

// LastLine is the last non-empty line of a program's output.
func LastLine(out []byte) string {
	lines := strings.Split(strings.TrimSpace(string(out)), "\n")
	return strings.TrimSpace(lines[len(lines)-1])
}

var gitVersion = regexp.MustCompile(`(?m)^GitVersion:\s+(\S+)`)

// ParseCosignVersion reads GitVersion from the output of `cosign version`.
func ParseCosignVersion(out []byte) (string, error) {
	m := gitVersion.FindSubmatch(out)
	if m == nil {
		return "", errors.New("no GitVersion in the output of `cosign version`")
	}
	return string(m[1]), nil
}

var semver = regexp.MustCompile(`^v?(\d+)\.(\d+)\.(\d+)`)

// AtLeast reports whether version v (like v2.6.6 or 3.1.7-rc1) is min or newer, comparing numbers. A pre-release of
// min itself (v2.6.6-rc1) comes before min. A version that does not read (see Readable) is older.
func AtLeast(v, min string) bool {
	a, b := parts(v), parts(min)
	if a == nil || b == nil {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return a[i] > b[i]
		}
	}
	return !preRelease(v) || preRelease(min)
}

// Readable reports whether v starts with three numbers (v2.6.6, 3.1.7-rc1), so that AtLeast can compare it.
func Readable(v string) bool { return parts(v) != nil }

func preRelease(v string) bool {
	return strings.HasPrefix(v[len(semver.FindString(v)):], "-")
}

func parts(v string) []int {
	m := semver.FindStringSubmatch(v)
	if m == nil {
		return nil
	}
	out := make([]int, 3)
	for i := range out {
		out[i], _ = strconv.Atoi(m[i+1])
	}
	return out
}

// Home creates dir (0700), for the files Indie keeps for the programs.
func Home(dir string) error { return safefile.Home(dir) }
