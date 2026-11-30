// SPDX-License-Identifier: Apache-2.0

package claimcheck

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
)

var recordIDRe = regexp.MustCompile(`^[0-9a-f]{64}$`)

// KeepState is the witness's answer to claim_keep: the state of a kept record.
type KeepState struct {
	RecordID    string
	Visibility  string // public | private, as the record was signed
	Link        string // {base}/r/{id}: the record's page (a private record's page shows commitments only)
	KeptAt      string
	AlreadyKept bool // the record was kept before: this answer is the first keep's state
	Credits     int  // what the keep cost, from the answer's price.credits; 0 when the answer names no price
}

// Share is a share link made with claim_share_create. The link carries the share token, a secret capability (whoever
// holds it reads the private record): the client never logs it and never puts it in an error, and Share prints without
// it (String).
type Share struct {
	TokenID   string
	Link      string
	ExpiresAt string
	Evidence  bool // the token also opens the record's kept evidence
	Credits   int  // what the share cost, from the answer's price.credits; 0 when the answer names no price
}

// String leaves the link out, so a Share that is printed by mistake does not give its token away.
func (s Share) String() string {
	return fmt.Sprintf("share %s (expires %s)", s.TokenID, s.ExpiresAt)
}

// GoString is String too, for %#v.
func (s Share) GoString() string { return s.String() }

// call opens a session and makes one tools/call, returning the tool's JSON payload. Every request goes through post, so
// it is in the egress log.
func (c *Client) call(ctx context.Context, tool string, args map[string]any) (json.RawMessage, error) {
	var payload json.RawMessage
	err := c.withRateRetry(ctx, func() error {
		sid, err := c.open(ctx)
		if err != nil {
			return err
		}
		raw, err := c.rpc(ctx, sid, 3, "tools/call", map[string]any{"name": tool, "arguments": args})
		if err != nil {
			return err
		}
		payload, err = toolPayload(raw)
		return err
	})
	return payload, err
}

// Keep keeps a record the witness signed (claim_keep), so it stays beyond the day the witness holds a fresh one. A
// private record (public false) is kept with its disclosure, which the witness checks against the record's commitments;
// a public record (public true, the record was made with Claim.Public) is kept with consent true, which the witness
// requires for it. Keeping twice is harmless: AlreadyKept is true the second time.
func (c *Client) Keep(ctx context.Context, rec Result, public bool) (KeepState, error) {
	if !recordIDRe.MatchString(rec.RecordID) {
		return KeepState{}, errors.New("keep: the record has no id (64 hex characters)")
	}
	if len(rec.Envelope) == 0 {
		return KeepState{}, errors.New("keep: the record has no signed envelope to send")
	}
	args := map[string]any{"record_id": rec.RecordID, "envelope": rec.Envelope}
	if public {
		args["consent"] = true
	} else {
		d := strings.TrimSpace(string(rec.Disclosure))
		if d == "" || d == "null" {
			return KeepState{}, errors.New("keep: a private record needs its disclosure, and this one has none")
		}
		args["disclosure"] = rec.Disclosure
	}
	payload, err := c.call(ctx, "claim_keep", args)
	if err != nil {
		return KeepState{}, err
	}
	var a struct {
		RecordID    string `json:"record_id"`
		Visibility  string `json:"visibility"`
		Link        string `json:"link"`
		KeptAt      string `json:"kept_at"`
		AlreadyKept bool   `json:"already_kept"`
		Price       struct {
			Credits int `json:"credits"`
		} `json:"price"`
	}
	if err := json.Unmarshal(payload, &a); err != nil {
		return KeepState{}, fmt.Errorf("the claim witness's keep answer is not readable: %v", err)
	}
	if a.RecordID != rec.RecordID {
		return KeepState{}, fmt.Errorf("the claim witness kept record %q, not the one sent", cut(a.RecordID, 70))
	}
	return KeepState{RecordID: a.RecordID, Visibility: a.Visibility, Link: a.Link, KeptAt: a.KeptAt, AlreadyKept: a.AlreadyKept,
		Credits: a.Price.Credits}, nil
}

// Share makes a share link for a kept record (claim_share_create) that works for days days (1 to 365). The witness answers
// the token once: it is a secret, so it is never logged or put in an error here, and Share does not hand it out apart
// from the link it is part of.
func (c *Client) Share(ctx context.Context, recordID string, days int) (Share, error) {
	if !recordIDRe.MatchString(recordID) {
		return Share{}, errors.New("share: the record id is not 64 hex characters")
	}
	if days < 1 || days > 365 {
		return Share{}, fmt.Errorf("share: %d days (1 to 365)", days)
	}
	payload, err := c.call(ctx, "claim_share_create", map[string]any{"record_id": recordID, "days": days})
	if err != nil {
		return Share{}, err
	}
	var a struct {
		TokenID   string `json:"token_id"`
		Token     string `json:"token"`
		Link      string `json:"link"`
		ExpiresAt string `json:"expires_at"`
		Evidence  bool   `json:"evidence"`
		Price     struct {
			Credits int `json:"credits"`
		} `json:"price"`
	}
	// the error texts below name no part of the answer: the token and the link that holds it never reach an error
	if err := json.Unmarshal(payload, &a); err != nil {
		return Share{}, errors.New("the claim witness's share answer is not readable")
	}
	if a.Token == "" || a.TokenID == "" || a.Link == "" {
		return Share{}, errors.New("the claim witness's share answer lacks a token, its id or a link")
	}
	return Share{TokenID: a.TokenID, Link: a.Link, ExpiresAt: a.ExpiresAt, Evidence: a.Evidence, Credits: a.Price.Credits}, nil
}
