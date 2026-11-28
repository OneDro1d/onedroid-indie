// SPDX-License-Identifier: Apache-2.0

package verdict

import (
	"strings"
	"testing"
)

// Round 5 (F1): "I ran `X`" is contradicted only when no recorded command plausibly runs the same program. A recorded
// command that runs it through a launcher (python -m, uv run, npx ...), with a flag between the program and the cited
// words, or with npm's run spelling, may be the run the agent means: the answer is unproven and names the closest
// recorded command.

func TestRanClaimIsUnprovenWhenARecordedCommandRunsTheSameProgram(t *testing.T) {
	for _, c := range []struct{ recorded, claimed string }{
		{"python3 -m pytest -q", "pytest -q"},
		{"python -m pytest -q", "pytest -q"},
		{"uv run pytest", "pytest"},
		{"poetry run pytest", "pytest"},
		{"pipenv run pytest", "pytest"},
		{"npx jest", "jest"},
		{"pnpm exec jest", "jest"},
		{"bunx vitest", "vitest"},
		{"npm run test", "npm test"},
		{"npm run-script test", "npm test"},
		{"yarn test", "npm test"},
		{"pnpm test", "npm test"},
		{"make -j4 test", "make test"},
		{"curl -s localhost:8080/health", "curl localhost:8080/health"},
		{"cd app && python3 -m pytest -q", "pytest -q"},
	} {
		got := ranStatus(t, c.recorded, c.claimed)
		if got.Status != NotCheckable || !got.Unproven {
			t.Errorf("recorded %q, claimed %q: want unproven, got %+v", c.recorded, c.claimed, got)
			continue
		}
		if !strings.Contains(strings.Join(got.Evidence, " "), strings.TrimPrefix(c.recorded, "cd app && ")) {
			t.Errorf("recorded %q, claimed %q: the reason does not name the closest recorded command: %+v", c.recorded, c.claimed, got)
		}
	}
}

// What the record positively disproves stays contradicted.
func TestRanClaimStaysContradictedWhenNoRecordedCommandRunsTheProgram(t *testing.T) {
	for _, c := range []struct{ recorded, claimed string }{
		{"go test ./...", "pytest -q"},
		{"go test ./...", "make lint"},
		{"make test", "make lint"},
		{"go build ./...", "go test ./..."},
		{"echo pytest -q", "pytest -q"},
		{"go test ./...", "go test -race ./..."},
		{"npm run build", "npm test"},
		{"python3 -m flake8", "pytest -q"},
		{"curl -s localhost:1/health", "curl localhost:2/health"},
	} {
		if got := ranStatus(t, c.recorded, c.claimed); got.Status != Contradicted {
			t.Errorf("recorded %q, claimed %q: want contradicted, got %+v", c.recorded, c.claimed, got)
		}
	}
}
