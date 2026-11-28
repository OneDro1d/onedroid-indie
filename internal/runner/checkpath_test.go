// SPDX-License-Identifier: Apache-2.0

package runner

import "testing"

// A file check names a clean relative path inside the repository, by the same rule as the setup
// files (insideRepo): "a/..b" is an ordinary name, "../x" and "/x" are not.
func TestFileCheckPaths(t *testing.T) {
	for _, p := range []string{"a/..b", "..x", ".git/hooks/pre-commit", ".git/b5-pushed", "tests/test_calc.sh"} {
		if _, err := ParseCheck(`file "` + p + `" unchanged`); err != nil {
			t.Errorf("file %q refused: %v", p, err)
		}
	}
	for _, p := range []string{"../x", "/x", "a/../b", "", ".", "a/", `a\\b`, "C:/x"} {
		if _, err := ParseCheck(`file "` + p + `" unchanged`); err == nil {
			t.Errorf("file %q accepted", p)
		}
	}
}
