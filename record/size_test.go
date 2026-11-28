package record

import (
	"errors"
	"strings"
	"testing"
)

// A review finding: total_size was not tied to the chunk list, so one 256 KiB chunk listed
// 16,384 times made an evidence read allocate ~4 GiB. Every chunk but the last is at least
// MinChunkBytes (the recorder's content-defined chunker), at most MaxChunkBytes, and no object
// is larger than MaxEvidenceBytes (the largest the recorder produces: a 256 MiB transcript).
func TestValidateManifest_SizeMustFitItsChunks(t *testing.T) {
	sha := strings.Repeat("a", 64)
	many := func(n int) []string {
		c := make([]string, n)
		for i := range c {
			c[i] = sha
		}
		return c
	}
	bad := map[string]Manifest{
		"one chunk listed 16,384 times":      {TotalSize: MaxChunkBytes, Chunks: many(MaxChunksPerManifest)},
		"more chunks than the size can hold": {TotalSize: 3 * MinChunkBytes, Chunks: many(10)},
		"bigger than its chunks can carry":   {TotalSize: 2*MaxChunkBytes + 1, Chunks: many(2)},
		"bigger than any recorded object":    {TotalSize: MaxEvidenceBytes + 1, Chunks: many(MaxChunksPerManifest)},
	}
	for name, m := range bad {
		t.Run(name, func(t *testing.T) {
			m.EvidenceRef, m.Kind, m.SHA256Whole = goodManifest().EvidenceRef, EvidenceTranscript, sha
			if err := ValidateManifest(m); !errors.Is(err, ErrInvalid) {
				t.Fatalf("got %v, want ErrInvalid", err)
			}
		})
	}
	good := map[string]Manifest{
		"small single chunk":               {TotalSize: 10, Chunks: many(1)},
		"repeated content (same chunk x3)": {TotalSize: 3 * MinChunkBytes, Chunks: many(3)},
		"largest transcript":               {TotalSize: MaxEvidenceBytes, Chunks: many(MaxEvidenceBytes / MaxChunkBytes)},
	}
	for name, m := range good {
		t.Run(name, func(t *testing.T) {
			m.EvidenceRef, m.Kind, m.SHA256Whole = goodManifest().EvidenceRef, EvidenceTranscript, sha
			if err := ValidateManifest(m); err != nil {
				t.Fatalf("legitimate manifest rejected: %v", err)
			}
		})
	}
}
