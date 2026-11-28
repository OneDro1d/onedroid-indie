// SPDX-License-Identifier: Apache-2.0

package recorder

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/OneDro1d/onedroid-indie/record"
)

// A file with a line over the scanner's limit is not read again while it does not change (round 2 of the
// #17 check, nit N2: it was read again on every call), and is read again whole once it does.
func TestSessionCacheLongLineFileNotReadAgainUnchanged(t *testing.T) {
	s := store(t)
	dir := s.sessions()
	os.MkdirAll(dir, 0o700)
	p := filepath.Join(dir, "llll.jsonl")
	appendBytes(t, p, entryLine(t, "llll", 1, record.KindSessionStart, "start"))
	appendBytes(t, p, entryLine(t, "llll", 2, record.KindPrompt, "prompt: "+strings.Repeat("x", maxLine)))
	var c SessionCache
	cacheMatches(t, &c, s, "a whole line too long")
	c.mu.Lock()
	first := c.read(p)
	again := c.read(p)
	c.mu.Unlock()
	if first == nil || again != first {
		t.Fatalf("an unchanged file with a long line was read again (%p, %p)", first, again)
	}
	appendBytes(t, p, entryLine(t, "llll", 3, record.KindPrompt, "prompt: after"))
	cacheMatches(t, &c, s, "a line after the long one")
	c.mu.Lock()
	after := c.read(p)
	c.mu.Unlock()
	if after == first {
		t.Fatal("a changed file with a long line was not read again")
	}
}
