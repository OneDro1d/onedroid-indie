// SPDX-License-Identifier: Apache-2.0

package passlist

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/OneDro1d/onedroid-indie/internal/safefile"
)

// nextkey.go: the key that replaces the present one (recorder/signingkeys.go) stands beside it until it takes its place.

// NextKeyFile holds it in the home.
const NextKeyFile = "passlist.key.next"

// MakeNext writes a new key beside the present one. It fails with os.ErrExist while another one is there.
func MakeNext(dir string) (Key, error) {
	k, _, err := LoadOrCreateKey(dir)
	if err != nil {
		return Key{}, err
	}
	seed := make([]byte, ed25519.SeedSize)
	if _, err := rand.Read(seed); err != nil {
		return Key{}, err
	}
	if err := writeNew(filepath.Join(dir, NextKeyFile), []byte(hex.EncodeToString(seed)+"\n")); err != nil {
		return Key{}, err
	}
	return Key{priv: ed25519.NewKeyFromSeed(seed), MachineID: k.MachineID}, nil
}

// Next reads the key that MakeNext wrote.
func Next(dir string) (Key, error) {
	p := filepath.Join(dir, NextKeyFile)
	fi, err := os.Lstat(p)
	if err != nil {
		return Key{}, err
	}
	if !fi.Mode().IsRegular() {
		return Key{}, fmt.Errorf("%s: %w", p, safefile.ErrNotRegular)
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return Key{}, err
	}
	seed, err := hex.DecodeString(strings.TrimSpace(string(b)))
	if err != nil || len(seed) != ed25519.SeedSize {
		return Key{}, fmt.Errorf("%s is not a key this kit wrote", p)
	}
	return Key{priv: ed25519.NewKeyFromSeed(seed)}, nil
}

// TakeNext puts the next key in the present one's place, which is gone then.
func TakeNext(dir string) error {
	from, to := filepath.Join(dir, NextKeyFile), filepath.Join(dir, keyFile)
	for end := time.Now().Add(2 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		err := os.Rename(from, to)
		if err == nil {
			safefile.SyncDir(dir)
			return nil
		}
		// Windows replaces no file that another process has open for a moment
		if runtime.GOOS != "windows" || errors.Is(err, os.ErrNotExist) || time.Now().After(end) {
			return err
		}
	}
}
