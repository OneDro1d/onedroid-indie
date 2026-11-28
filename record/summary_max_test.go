// SPDX-License-Identifier: Apache-2.0

package record

import (
	"errors"
	"strings"
	"testing"
	"time"
)

// The wire rule stays 512 characters; ValidateEntryMax lets a local file hold a longer summary (the
// "full" text mode) while every other rule applies unchanged.
func TestValidateEntryMax(t *testing.T) {
	e := Entry{Agent: "claude-code", SessionID: "s", Kind: KindPrompt, TSAgent: time.Now(), Summary: strings.Repeat("a", 5000)}
	if err := ValidateEntry(e); !errors.Is(err, ErrInvalid) {
		t.Errorf("ValidateEntry accepted 5000 characters: %v", err)
	}
	if err := ValidateEntryMax(e, 8000); err != nil {
		t.Errorf("ValidateEntryMax(8000): %v", err)
	}
	if err := ValidateEntryMax(e, 4000); !errors.Is(err, ErrInvalid) {
		t.Errorf("ValidateEntryMax(4000) accepted 5000 characters: %v", err)
	}
	e.Summary = "a\x00b"
	if err := ValidateEntryMax(e, 8000); !errors.Is(err, ErrInvalid) {
		t.Errorf("a NUL was accepted: %v", err)
	}
	e.Summary = "ok"
	e.Kind = "nope"
	if err := ValidateEntryMax(e, 8000); !errors.Is(err, ErrInvalid) {
		t.Errorf("an unknown kind was accepted: %v", err)
	}
}
