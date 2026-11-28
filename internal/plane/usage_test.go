// SPDX-License-Identifier: Apache-2.0

package plane

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/OneDro1d/onedroid-indie/record"
)

func spoolUsage(t *testing.T, home, session string, lines ...string) {
	t.Helper()
	os.MkdirAll(filepath.Join(home, "usage"), 0o700)
	f, err := os.OpenFile(filepath.Join(home, "usage", session+".jsonl"), os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	f.WriteString(strings.Join(lines, "\n") + "\n")
	f.Close()
}

func usageLine(session, message string) string {
	b, _ := json.Marshal(record.UsageRow{SessionID: session, MessageID: message, Model: "claude-sonnet-4-5",
		At: time.Date(2026, 11, 12, 1, 0, 0, 0, time.UTC), Input: 10, Output: 5, CostUSD: "0.000105", PriceListDate: "2026-10-15"})
	return string(b)
}

func usageIDs(rows []record.UsageRow) string {
	var ids []string
	for _, u := range rows {
		ids = append(ids, u.MessageID)
	}
	return strings.Join(ids, ",")
}

// The usage rows the recorder spooled go beside the entries, each once; past rows only with --history; a row the
// wire would refuse is skipped and noted; rows alone make a batch.
func TestSyncSendsUsage(t *testing.T) {
	f := newFake(t)
	home := t.TempDir()
	spoolUsage(t, home, "s1", usageLine("s1", "m-before"))
	if _, err := Connect(home, f.srv.URL, goodCode, opts(f)); err != nil {
		t.Fatal(err)
	}
	rec(t, home, "s1", 2)
	spoolUsage(t, home, "s1", usageLine("s1", "m1"), `{"session_id":"s1","message_id":"bad"}`, usageLine("s1", "m2"))
	r, err := Sync(home, opts(f))
	if err != nil {
		t.Fatal(err)
	}
	if r.Batches != 1 || r.Sent != 2 || r.Usage != 2 || r.Skipped != 1 || usageIDs(f.usage) != "m1,m2" {
		t.Fatalf("sync = %+v, usage sent %s", r, usageIDs(f.usage))
	}
	// nothing new: a heartbeat, no row again
	if r, err := Sync(home, opts(f)); err != nil || !r.Heartbeat || usageIDs(f.usage) != "m1,m2" {
		t.Fatalf("second sync = %+v %v, usage %s", r, err, usageIDs(f.usage))
	}
	// usage alone is a batch, not a heartbeat
	spoolUsage(t, home, "s1", usageLine("s1", "m3"))
	if r, err := Sync(home, opts(f)); err != nil || r.Heartbeat || r.Batches != 1 || r.Sent != 0 || r.Usage != 1 || usageIDs(f.usage) != "m1,m2,m3" {
		t.Fatalf("usage-only sync = %+v %v, usage %s", r, err, usageIDs(f.usage))
	}
}

func TestConnectHistorySendsPastUsage(t *testing.T) {
	f := newFake(t)
	home := t.TempDir()
	spoolUsage(t, home, "s1", usageLine("s1", "m-before"))
	o := opts(f)
	o.History = true
	if _, err := Connect(home, f.srv.URL, goodCode, o); err != nil {
		t.Fatal(err)
	}
	if _, err := Sync(home, opts(f)); err != nil || usageIDs(f.usage) != "m-before" {
		t.Fatalf("usage sent with --history: %s %v", usageIDs(f.usage), err)
	}
}
