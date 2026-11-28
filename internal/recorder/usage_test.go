// SPDX-License-Identifier: Apache-2.0

package recorder

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/OneDro1d/onedroid-indie/internal/gitx"
	"github.com/OneDro1d/onedroid-indie/record"
)

// uLine is one assistant line of a Claude Code transcript with these counts (cw: 5-minute cache writes).
func uLine(id, model, cwd string, in, out, cr, cw int64) string {
	b, _ := json.Marshal(map[string]any{"type": "assistant", "timestamp": "2026-11-11T10:00:00.000Z", "sessionId": hbSession, "cwd": cwd,
		"message": map[string]any{"id": id, "model": model, "content": []any{map[string]any{"type": "text", "text": "x"}},
			"usage": map[string]any{"input_tokens": in, "output_tokens": out, "cache_read_input_tokens": cr, "cache_creation_input_tokens": cw}}})
	return string(b)
}

func appendLines(t *testing.T, p string, lines ...string) {
	t.Helper()
	os.MkdirAll(filepath.Dir(p), 0o700)
	f, err := os.OpenFile(p, os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	f.WriteString(strings.Join(lines, "\n") + "\n")
	f.Close()
}

func usageRows(t *testing.T, s Store) []record.UsageRow {
	t.Helper()
	f, err := os.Open(filepath.Join(UsageDir(s), fileKey(hbSession)+".jsonl"))
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var out []record.UsageRow
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		var u record.UsageRow
		if err := json.Unmarshal(sc.Bytes(), &u); err != nil {
			t.Fatal(err)
		}
		if err := record.ValidateUsage(u); err != nil {
			t.Fatalf("a spooled row does not validate: %v", err)
		}
		out = append(out, u)
	}
	return out
}

func rowKeys(rows []record.UsageRow) string {
	var k []string
	for _, u := range rows {
		k = append(k, u.MessageID+"/"+string(rune('0'+u.Part)))
	}
	return strings.Join(k, ",")
}

// One row per message (VR-I6), priced at the list, the last message held open until the session ends, a later
// line of a message already sent counted as its next part, sub-agent transcripts included.
func TestUsageSpooledPerMessage(t *testing.T) {
	s := store(t)
	dir := t.TempDir()
	tp := filepath.Join(dir, hbSession+".jsonl")
	appendLines(t, tp, uLine("m1", "claude-sonnet-4-5", dir, 1000, 200, 5000, 1000), uLine("m2", "claude-opus-5-5", dir, 10, 20, 0, 0))
	fire(t, s, "Stop", map[string]any{"transcript_path": tp})
	rows := usageRows(t, s)
	if rowKeys(rows) != "m1/0" {
		t.Fatalf("after the first Stop: %s (m2 is the last message and stays open)", rowKeys(rows))
	}
	m1 := rows[0]
	// 1000×3 + 200×15 + 5000×0.3 + 1000×3.75 dollars per million
	if m1.CostUSD != "0.01125" || m1.PriceListDate != "2026-10-15" || m1.Model != "claude-sonnet-4-5" || m1.Input != 1000 ||
		m1.Output != 200 || m1.CacheRead != 5000 || m1.CacheWrite != 1000 || m1.CommitSHA != "" {
		t.Fatalf("m1: %+v", m1)
	}
	// nothing new: nothing written
	fire(t, s, "Stop", map[string]any{"transcript_path": tp})
	if got := rowKeys(usageRows(t, s)); got != "m1/0" {
		t.Fatalf("a Stop with nothing new wrote rows: %s", got)
	}
	// m1 grows on a later line (after m2), m3 starts, a sub-agent answers
	appendLines(t, tp, uLine("m1", "claude-sonnet-4-5", dir, 1000, 300, 5000, 1000), uLine("m3", "claude-haiku-4-5", dir, 1, 1, 0, 0))
	appendLines(t, filepath.Join(dir, hbSession, "subagents", "agent-a.jsonl"), uLine("s1", "claude-haiku-4-5", dir, 100, 0, 0, 0))
	fire(t, s, "Stop", map[string]any{"transcript_path": tp})
	fire(t, s, "SessionEnd", map[string]any{"reason": "exit", "transcript_path": tp})
	rows = usageRows(t, s)
	if got := rowKeys(rows); got != "m1/0,m2/0,m1/1,m3/0,s1/0" {
		t.Fatalf("rows: %s", got)
	}
	if adj := rows[2]; adj.Output != 100 || adj.Input != 0 || adj.CostUSD != "0.0015" {
		t.Errorf("m1's second part is the difference only: %+v", adj)
	}
	// a session that ends again (resumed, cleared) adds nothing already counted
	fire(t, s, "SessionEnd", map[string]any{"reason": "exit", "transcript_path": tp})
	if got := rowKeys(usageRows(t, s)); got != "m1/0,m2/0,m1/1,m3/0,s1/0" {
		t.Fatalf("a second SessionEnd: %s", got)
	}
}

func TestUsageCarriesTheCommitAndAnUnpricedModel(t *testing.T) {
	s := store(t)
	repo := t.TempDir()
	for _, args := range [][]string{{"init", "-q"}, {"-c", "user.name=t", "-c", "user.email=t@example.com", "commit", "-q", "--allow-empty", "-m", "x"}} {
		if _, err := gitx.Run(repo, args...); err != nil {
			t.Skip("no git here: ", err)
		}
	}
	head, _ := gitx.Run(repo, "rev-parse", "HEAD")
	tp := filepath.Join(t.TempDir(), hbSession+".jsonl")
	appendLines(t, tp, uLine("m1", "some-future-model", repo, 5, 5, 0, 0))
	fire(t, s, "SessionEnd", map[string]any{"reason": "exit", "transcript_path": tp})
	rows := usageRows(t, s)
	if len(rows) != 1 || rows[0].CommitSHA != strings.TrimSpace(head) || rows[0].CostUSD != "" || rows[0].PriceListDate != "" {
		t.Fatalf("rows: %+v (head %s)", rows, head)
	}
}

// A transcript the hook cannot read is a gap in the record, never a blocked turn.
func TestUsageFailureIsAGap(t *testing.T) {
	s := store(t)
	fire(t, s, "Stop", map[string]any{"transcript_path": filepath.Join(t.TempDir(), "missing.jsonl")})
	var found bool
	for _, g := range gapsOf(entries(t, s, hbSession)) {
		if strings.Contains(g, "usage not counted at Stop") {
			found = true
		}
	}
	if !found {
		t.Errorf("no gap for usage that could not be read: %v", gapsOf(entries(t, s, hbSession)))
	}
}
