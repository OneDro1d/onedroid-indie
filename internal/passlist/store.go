// SPDX-License-Identifier: Apache-2.0

package passlist

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/OneDro1d/onedroid-indie/internal/safefile"
)

// Dir is where `onedroid test` keeps a copy of each list it signs: <home>/passlists/.
func Dir(home string) string { return filepath.Join(home, "passlists") }

// maxListBytes bounds a list read back for display.
const maxListBytes = 4 << 20

// Keep stores a copy of a signed list under the record home (0600), named by the list's time and a
// hash of its bytes, so the same list is kept once. It refuses bytes that are no pass list.
func Keep(home string, raw []byte) (string, error) {
	var head struct {
		Format    string    `json:"format"`
		CreatedAt time.Time `json:"created_at"`
	}
	if err := json.Unmarshal(raw, &head); err != nil || head.Format != Format {
		return "", fmt.Errorf("not a %s list", Format)
	}
	if err := os.MkdirAll(Dir(home), 0o700); err != nil {
		return "", err
	}
	sum := sha256.Sum256(raw)
	p := filepath.Join(Dir(home), head.CreatedAt.UTC().Format("20060102T150405Z")+"-"+hex.EncodeToString(sum[:4])+".json")
	if err := safefile.WriteAtomic(p, raw, 0o600); err != nil {
		return "", err
	}
	return p, nil
}

// PublicOf is this home's public signing key, or "" when it has none: unlike LoadOrCreateKey it
// never makes one, so a read-only page can call it.
func PublicOf(home string) string {
	if _, err := os.Stat(filepath.Join(home, machineFile)); err != nil {
		return ""
	}
	seedHex, err := os.ReadFile(filepath.Join(home, keyFile))
	if err != nil {
		return ""
	}
	k, _, err := LoadOrCreateKey(home) // both files exist: this only reads
	if err != nil || len(strings.TrimSpace(string(seedHex))) == 0 {
		return ""
	}
	return k.Public()
}

// SavedList is a list found in the home, checked.
type SavedList struct {
	Path    string
	Source  string // "onedroid test" or "runner"
	Created time.Time
	Report  Report // Verify against the list's own header key
	OwnKey  bool   // the header key is this machine's
}

// Saved lists the pass lists the home holds: the copies `onedroid test` kept and the lists the
// runner kept under plane/runs, newest first. Each is verified offline; one that cannot be read or
// does not verify is listed with its problems, never left out. own is this machine's public key
// (PublicOf), "" when there is none.
func Saved(home, own string) []SavedList {
	var out []SavedList
	add := func(source string, paths []string) {
		for _, p := range paths {
			s := SavedList{Path: p, Source: source}
			raw, err := readBounded(p)
			if err != nil {
				s.Report.Problems = []string{err.Error()}
			} else {
				s.Report = Verify(raw, "")
				s.Created = s.Report.List.CreatedAt
				s.OwnKey = own != "" && strings.EqualFold(s.Report.List.PublicKey, own)
			}
			out = append(out, s)
		}
	}
	a, _ := filepath.Glob(filepath.Join(Dir(home), "*.json"))
	b, _ := filepath.Glob(filepath.Join(home, "plane", "runs", "*.passlist.json"))
	add("onedroid test", a)
	add("runner", b)
	sort.SliceStable(out, func(i, j int) bool {
		if !out[i].Created.Equal(out[j].Created) {
			return out[i].Created.After(out[j].Created)
		}
		return out[i].Path > out[j].Path
	})
	return out
}

func readBounded(p string) ([]byte, error) {
	fi, err := os.Lstat(p)
	if err != nil {
		return nil, err
	}
	if !fi.Mode().IsRegular() {
		return nil, fmt.Errorf("%s is not a regular file", filepath.Base(p))
	}
	if fi.Size() > maxListBytes {
		return nil, fmt.Errorf("%s is larger than %d bytes", filepath.Base(p), maxListBytes)
	}
	return os.ReadFile(p)
}
