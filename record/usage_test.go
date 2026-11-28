// SPDX-License-Identifier: Apache-2.0

package record

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
)

func goodUsage() UsageRow {
	return UsageRow{SessionID: "s1", MessageID: "msg_1", Model: "claude-sonnet-4-5", At: time.Date(2026, 11, 12, 1, 0, 0, 0, time.UTC),
		Input: 10, Output: 5, CostUSD: "0.000105", PriceListDate: "2026-10-15", CommitSHA: strings.Repeat("a", 40)}
}

func TestValidateUsage(t *testing.T) {
	if err := ValidateUsage(goodUsage()); err != nil {
		t.Fatal(err)
	}
	unpriced := goodUsage()
	unpriced.CostUSD, unpriced.PriceListDate = "", ""
	if err := ValidateUsage(unpriced); err != nil {
		t.Fatalf("a row for a model the list does not price: %v", err)
	}
	for name, mut := range map[string]func(*UsageRow){
		"no session":          func(u *UsageRow) { u.SessionID = "" },
		"no message":          func(u *UsageRow) { u.MessageID = "" },
		"negative part":       func(u *UsageRow) { u.Part = -1 },
		"no model":            func(u *UsageRow) { u.Model = "" },
		"no time":             func(u *UsageRow) { u.At = time.Time{} },
		"negative tokens":     func(u *UsageRow) { u.Output = -1 },
		"cost as a float":     func(u *UsageRow) { u.CostUSD = "1e-4" },
		"cost with no date":   func(u *UsageRow) { u.PriceListDate = "" },
		"date with no cost":   func(u *UsageRow) { u.CostUSD = "" },
		"date not a day":      func(u *UsageRow) { u.PriceListDate = "2026-13-40" },
		"commit not a commit": func(u *UsageRow) { u.CommitSHA = "main" },
	} {
		u := goodUsage()
		mut(&u)
		if err := ValidateUsage(u); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestBatchUsage(t *testing.T) {
	b := Batch{BatchID: "00000000-0000-4000-8000-000000000001", Entries: []Entry{}, Manifests: []Manifest{}}
	// no usage: the batch's bytes are what an older plane already knows (no "usage" key)
	raw, _ := json.Marshal(b)
	if strings.Contains(string(raw), "usage") {
		t.Fatalf("an empty usage list is on the wire: %s", raw)
	}
	b.Usage = []UsageRow{goodUsage()}
	if err := ValidateBatch(b); err != nil {
		t.Fatal(err)
	}
	second := goodUsage()
	second.Part = 1
	b.Usage = append(b.Usage, second)
	if err := ValidateBatch(b); err != nil {
		t.Fatalf("a message's second part: %v", err)
	}
	b.Usage = append(b.Usage, goodUsage())
	if err := ValidateBatch(b); !errors.Is(err, ErrInvalid) {
		t.Errorf("one message's part twice in a batch: %v", err)
	}
}
