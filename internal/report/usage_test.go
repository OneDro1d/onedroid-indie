package report

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/OneDro1d/onedroid-indie/internal/prices"
)

// msgLine is one assistant line of a fake Claude Code transcript: input tokens only, so the price
// is the model's input price per million.
func msgLine(sid, id, model, at string, in int64) string {
	b, _ := json.Marshal(map[string]any{"type": "assistant", "sessionId": sid, "timestamp": at, "cwd": "/w",
		"message": map[string]any{"id": id, "model": model, "usage": map[string]any{"input_tokens": in, "output_tokens": 0},
			"content": []any{map[string]any{"type": "text", "text": "never kept"}}}})
	return string(b)
}

func writeLines(t *testing.T, path string, lines ...string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
}

func usageFixture(t *testing.T) (roots, sessions []string) {
	root := filepath.Join(t.TempDir(), "projects")
	// S1: one message just before UTC midnight, one just after, and a sub-agent's on the second day.
	writeLines(t, filepath.Join(root, "-w", "S1.jsonl"),
		msgLine("S1", "m1", "claude-opus-5-5", "2026-11-01T23:30:00Z", 1e6),
		msgLine("S1", "m1", "claude-opus-5-5", "2026-11-01T23:30:00Z", 1e6), // a second line of m1: counted once
		msgLine("S1", "m2", "claude-opus-5-5", "2026-11-02T00:10:00Z", 2e6))
	writeLines(t, filepath.Join(root, "-w", "S1", "subagents", "agent-x.jsonl"),
		msgLine("S1", "s1", "claude-opus-5-5", "2026-11-02T09:00:00Z", 1e6))
	// S2: a model the price list does not know.
	writeLines(t, filepath.Join(root, "-v", "S2.jsonl"), msgLine("S2", "m3", "mystery-1", "2026-11-02T10:00:00Z", 5))
	// A transcript of a session nobody recorded.
	writeLines(t, filepath.Join(root, "-v", "OTHER.jsonl"), msgLine("OTHER", "m9", "claude-opus-5-5", "2026-11-02T10:00:00Z", 1e6))
	return []string{root}, []string{"S1", "S2", "S3"}
}

// Per day, in UTC: a message at 23:30Z and one at 00:10Z are on two days whatever the local zone.
func TestUsageByDayIsUTCAndCountsEachMessageOnce(t *testing.T) {
	roots, sessions := usageFixture(t)
	u := ReadUsage(sessions, roots, prices.Default())
	days := u.ByDay()
	if len(days) != 2 || days[0].Name != "2026-11-01" || days[1].Name != "2026-11-02" {
		t.Fatalf("days, oldest first: %+v", days)
	}
	if !near(days[0].USD, 4) || days[0].Tokens.Input != 1e6 {
		t.Errorf("11-01: %+v", days[0])
	}
	if !near(days[1].USD, 4*2+4) || days[1].Tokens.Input != 3e6+5 || !days[1].Unpriced {
		t.Errorf("11-02 holds m2, the sub-agent's message and the unpriced one: %+v", days[1])
	}
}

// Per session: the sub-agents' messages belong to their session; a transcript of a session that
// was not recorded is not read; a recorded session without a transcript is named.
func TestUsageBySessionAndWhatIsMissing(t *testing.T) {
	roots, sessions := usageFixture(t)
	u := ReadUsage(sessions, roots, prices.Default())
	ss := u.BySession()
	if len(ss) != 2 || ss[0].Name != "S1" || !near(ss[0].USD, 16) || ss[1].Name != "S2" || ss[1].USD != 0 || !ss[1].Unpriced {
		t.Fatalf("sessions, dearest first: %+v", ss)
	}
	if len(u.Missing) != 1 || u.Missing[0] != "S3" {
		t.Errorf("missing: %v", u.Missing)
	}
	if len(u.Unpriced) != 1 || u.Unpriced[0] != "mystery-1" {
		t.Errorf("unpriced models: %v", u.Unpriced)
	}
	if !near(u.Total.USD, 16) || !u.Total.Unpriced {
		t.Errorf("total %+v", u.Total)
	}
}

// A message is priced at its own day's price row, fast mode at the fast row.
func TestUsagePricesFastAtItsOwnRow(t *testing.T) {
	root := filepath.Join(t.TempDir(), "projects")
	b, _ := json.Marshal(map[string]any{"type": "assistant", "sessionId": "F", "timestamp": "2026-11-02T10:00:00Z",
		"message": map[string]any{"id": "f1", "model": "claude-opus-5-5", "usage": map[string]any{"input_tokens": 0, "output_tokens": 1000000, "speed": "fast"}}})
	writeLines(t, filepath.Join(root, "p", "F.jsonl"), string(b))
	u := ReadUsage([]string{"F"}, []string{root}, prices.Default())
	if got := u.BySession(); len(got) != 1 || !near(got[0].USD, 40) {
		t.Errorf("fast output at $40 per million: %s", fmt.Sprint(got))
	}
}
