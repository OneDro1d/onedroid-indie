package prices

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"testing"
)

// The price entries the list ships with are pinned by their hash, so a change to the list's
// descriptive text (seeded_from, notes) can be shown not to have changed what is priced. A deliberate price change
// updates it: 2026-11-23 added claude-fable-5-2 and claude-mythos-5-2 (and their :fast rows); the seed hash before
// that was 94ac087500c68e7bcf23dc665c8ae84cb915282658c53a510732af97ff0fb64e.
const seedModelsSHA256 = "7d19925d510e7bd0d0331bc6d7971c213ac9932812fa223cf1bf8dc63b2925f3"

func TestSeedListEntriesAreUnchanged(t *testing.T) {
	l := Default()
	b, err := json.Marshal(l.Models)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(b)
	if got := hex.EncodeToString(sum[:]); got != seedModelsSHA256 {
		t.Errorf("the priced entries changed: sha256 %s (%d models), want %s", got, len(l.Models), seedModelsSHA256)
	}
	if l.Format != 2 || l.Currency != "USD" || l.Per != "1M tokens" {
		t.Errorf("list header: %d %s %s", l.Format, l.Currency, l.Per)
	}
}
