// SPDX-License-Identifier: Apache-2.0

package shellcmd

import "testing"

// Round 3 (B, C): a pipeline's exit status is the last stage's, unless pipefail is set. `a && b | c` that succeeded
// still ran b.
func TestPipeIsNotAnAndChainBreaker(t *testing.T) {
	for _, line := range []string{
		"cd repo && go test ./... 2>&1 | tail -20",
		"bash -lc \"cd repo && go test ./... 2>&1 | tail -20\"",
		"go build ./... && go test ./... | tail -5",
		"go test ./... | tail -3 && echo done",
	} {
		if got := status(line, "go test ./...", true); got != "plain" {
			t.Errorf("%q with exit 0: %s, want plain", line, got)
		}
		if got := status(line, "go test ./...", false); got == "plain" && line != "go test ./... | tail -3 && echo done" {
			t.Errorf("%q without a success record: plain", line)
		}
	}
}

func TestPipeNotLastIsReported(t *testing.T) {
	for line, want := range map[string]bool{
		"go test ./... | tail -3":                   true,
		"go test ./... 2>&1 | tail -3":              true,
		"cd r && go test ./... | tee out | tail -1": true,
		"echo x | go test ./...":                    false,
		"go test ./...":                             false,
		"set -o pipefail; go test ./... | tail -3":  false,
		"set -eo pipefail; go test ./... | tail -3": false,
		"go test ./... | tail -3; set -o pipefail":  true,
		"bash -c 'go test ./... | tail -3'":         true,
		"go test ./... || true":                     false,
	} {
		h, ok := Best(Find(line, "go test ./..."), true)
		if !ok || h.PipeNotLast != want {
			t.Errorf("%q: PipeNotLast %v (found %v), want %v", line, h.PipeNotLast, ok, want)
		}
	}
}
