// SPDX-License-Identifier: Apache-2.0

package extprog

import (
	"bytes"
	"errors"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
)

// B15: Semgrep, for the scan `onedroid claims bundle --scan` adds. The same rules as for Syft and Cosign: by name, with
// no shell, with its network features off.

// MinSemgrep is the oldest Semgrep tested.
const MinSemgrep = "1.60.0"

// SemgrepVersionArgs is the argv after `semgrep` that asks its version. Without --disable-version-check even
// `semgrep --version` contacts semgrep.dev (1.60.0 to 1.190.0, seen under a cut network).
func SemgrepVersionArgs() []string { return []string{"--version", "--disable-version-check"} }

// SemgrepArgs is the argv after `semgrep`; both paths are absolute.
func SemgrepArgs(rules, folder string) []string {
	return []string{"scan", "--config", rules, "--metrics", "off", "--disable-version-check", "--disable-nosem",
		"--no-rewrite-rule-ids", "--json", "--verbose", folder}
}

// NoProxy is the proxy Semgrep is given: port 9 of this machine, where nothing listens.
const NoProxy = "http://127.0.0.1:9"

// SemgrepEnv is environ without any SEMGREP_*, SYFT_*, COSIGN_* or SIGSTORE_* variable, plus the two files Semgrep
// writes and its temporary folder, all in tmp: some versions leave a copy of the rules there. Its proxies are NoProxy, with no exception, so that a rule which makes Semgrep
// fetch something (a join rule, internal/cli/joinrule.go) gets nothing.
func SemgrepEnv(environ []string, tmp string) []string {
	out := drop(environ, func(name string) bool {
		for _, p := range []string{"SEMGREP_", "SYFT_", "COSIGN_", "SIGSTORE_"} {
			if strings.HasPrefix(name, p) {
				return true
			}
		}
		return name == "HTTP_PROXY" || name == "HTTPS_PROXY" || name == "ALL_PROXY" || name == "NO_PROXY"
	})
	for _, name := range []string{"HTTP_PROXY", "HTTPS_PROXY", "ALL_PROXY"} {
		out = append(out, name+"="+NoProxy, strings.ToLower(name)+"="+NoProxy)
	}
	return append(out, "SEMGREP_SETTINGS_FILE="+filepath.Join(tmp, "settings.yml"), "SEMGREP_LOG_FILE="+filepath.Join(tmp, "semgrep.log"), "TMPDIR="+tmp)
}

var semgrepVersion = regexp.MustCompile(`^\d+\.\d+\.\d+[0-9A-Za-z.+-]*$`)

// SemgrepReadable reports whether v is one version and nothing else (1.190.0): it is written into the bundle.
func SemgrepReadable(v string) bool { return semgrepVersion.MatchString(v) }

// RunIn starts the program at path (from Find) with no shell in the folder dir and returns its stdout and exit code.
// Its stderr is left out: Semgrep's can quote source. err is set only when the program could not be started.
func RunIn(dir, path string, args, env []string) (stdout []byte, code int, err error) {
	cmd := exec.Command(path, args...)
	cmd.Dir, cmd.Env = dir, env
	var b bytes.Buffer
	cmd.Stdout = &b
	err = cmd.Run()
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		return b.Bytes(), ee.ExitCode(), nil
	}
	return b.Bytes(), 0, err
}
