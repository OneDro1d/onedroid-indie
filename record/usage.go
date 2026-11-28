// SPDX-License-Identifier: Apache-2.0

package record

// usage.go — tokens and cost on the wire. A usage row is one assistant message of a session, as the
// kit read it from the agent's transcript: its tokens, the price-list row it was priced at, and the commit the session's
// working tree stood at. Rows ride beside the entries in a Batch (Batch.Usage, omitted when empty, so a plane that does
// not know them decodes the batch as before). Entry is untouched: the canonical event and its seal stay as they are.
//
// One count per message (VR-I6): a row is keyed (session_id, message_id, part). Part 0 is the message as first read;
// when a later line of the same message carried more output after part 0 was sent, the difference is part 1, 2, …, so
// nothing is counted twice and nothing is dropped. No row carries text.

import (
	"regexp"
	"time"
)

// MaxUsagePerBatch bounds the usage rows of one batch.
const MaxUsagePerBatch = 2000

// UsageRow is one assistant message's usage.
type UsageRow struct {
	SessionID  string    `json:"session_id"`
	MessageID  string    `json:"message_id"`
	Part       int       `json:"part,omitempty"`
	Model      string    `json:"model"`
	Fast       bool      `json:"fast,omitempty"`
	At         time.Time `json:"at"`
	Input      int64     `json:"input"`
	Output     int64     `json:"output"`
	CacheRead  int64     `json:"cache_read"`
	CacheWrite int64     `json:"cache_write"`
	// CostUSD is a decimal string at list price (never a float on the wire); empty when the price list has no row for
	// the model, and then PriceListDate is empty too.
	CostUSD       string `json:"cost_usd,omitempty"`
	PriceListDate string `json:"price_list_date,omitempty"` // the effective_from of the price row used, YYYY-MM-DD
	CommitSHA     string `json:"commit_sha,omitempty"`      // HEAD of the session's working tree when the row was read
}

var (
	reDecimal = regexp.MustCompile(`^(0|[1-9][0-9]{0,11})(\.[0-9]{1,12})?$`)
	reDay     = regexp.MustCompile(`^[0-9]{4}-[0-9]{2}-[0-9]{2}$`)
	reCommit  = regexp.MustCompile(`^[0-9a-f]{40}([0-9a-f]{24})?$`)
)

const maxTokens = 1 << 40

// ValidateUsage applies a usage row's local rules.
func ValidateUsage(u UsageRow) error {
	switch {
	case u.SessionID == "" || len(u.SessionID) > maxIDLen:
		return invalid("usage: session_id is required, at most %d bytes", maxIDLen)
	case u.MessageID == "" || len(u.MessageID) > maxIDLen:
		return invalid("usage: message_id is required, at most %d bytes", maxIDLen)
	case u.Part < 0 || u.Part > 1000:
		return invalid("usage: part is 0 to 1000")
	case u.Model == "" || len(u.Model) > 128:
		return invalid("usage: model is required, at most 128 bytes")
	case u.At.IsZero():
		return invalid("usage: at is required")
	}
	for _, n := range []int64{u.Input, u.Output, u.CacheRead, u.CacheWrite} {
		if n < 0 || n > maxTokens {
			return invalid("usage: token counts are 0 to 2^40")
		}
	}
	if (u.CostUSD == "") != (u.PriceListDate == "") {
		return invalid("usage: cost_usd and price_list_date come together")
	}
	if u.CostUSD != "" && !reDecimal.MatchString(u.CostUSD) {
		return invalid("usage: cost_usd %q is not a decimal string", u.CostUSD)
	}
	if u.PriceListDate != "" {
		if _, err := time.Parse("2006-01-02", u.PriceListDate); err != nil || !reDay.MatchString(u.PriceListDate) {
			return invalid("usage: price_list_date %q is not YYYY-MM-DD", u.PriceListDate)
		}
	}
	if u.CommitSHA != "" && !reCommit.MatchString(u.CommitSHA) {
		return invalid("usage: commit_sha is a 40 or 64 hex commit id")
	}
	return nil
}

// validateUsageRows is ValidateBatch's part for usage: the bound, each row, and each key once.
func validateUsageRows(rows []UsageRow) error {
	if len(rows) > MaxUsagePerBatch {
		return invalid("batch too large: more than %d usage rows", MaxUsagePerBatch)
	}
	type key struct {
		session, message string
		part             int
	}
	seen := make(map[key]bool, len(rows))
	for _, u := range rows {
		if err := ValidateUsage(u); err != nil {
			return err
		}
		k := key{u.SessionID, u.MessageID, u.Part}
		if seen[k] {
			return invalid("duplicate (session_id, message_id, part) in batch usage")
		}
		seen[k] = true
	}
	return nil
}
