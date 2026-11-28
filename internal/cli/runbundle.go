// SPDX-License-Identifier: Apache-2.0

package cli

// runbundle.go — a remote run's bundle: when the runner's organisation keeps bytes (settings keep_bytes), the
// runner tars what reproduces and proves the run — the signed request, the signed set and its scenario files, each
// run's session record (hash-only: summaries and hashes, no prompt or tool text), and the signed pass list — uploads it
// as chunks, and names it (sha256, size, chunks) on the result. The plane checks every chunk is held and that they
// hash to the bundle, so the bundle is retrievable from the centre by hash.

import (
	"archive/tar"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"time"

	"github.com/OneDro1d/onedroid-indie/internal/plane"
	"github.com/OneDro1d/onedroid-indie/internal/runner"
	"github.com/OneDro1d/onedroid-indie/record"
)

// maxBundleBytes bounds a bundle; a larger one is not uploaded (the result goes without it, and the runner says so).
const maxBundleBytes = 64 << 20

type bundler struct {
	files map[string][]byte
	size  int
}

func newBundler() *bundler { return &bundler{files: map[string][]byte{}} }

func (b *bundler) add(name string, data []byte) {
	if old, ok := b.files[name]; ok {
		b.size -= len(old)
	}
	b.files[name] = data
	b.size += len(data)
}

// collectRun takes a run's session record (its kit store's sessions/*.jsonl) before the run's directory is removed.
func (b *bundler) collectRun(scenario string, run int, rr runner.RunResult) {
	if rr.Home == "" {
		return
	}
	paths, _ := filepath.Glob(filepath.Join(rr.Home, "sessions", "*.jsonl"))
	sort.Strings(paths)
	for _, p := range paths {
		if data, err := os.ReadFile(p); err == nil {
			b.add("runs/"+scenario+"/"+strconv.Itoa(run)+"/"+filepath.Base(p), data)
		}
	}
}

// tar writes the bundle deterministically: names sorted, fixed time and modes, so the same files give the same hash.
func (b *bundler) tar() ([]byte, error) {
	names := make([]string, 0, len(b.files))
	for n := range b.files {
		names = append(names, n)
	}
	sort.Strings(names)
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	for _, n := range names {
		data := b.files[n]
		if err := tw.WriteHeader(&tar.Header{Name: n, Mode: 0o644, Size: int64(len(data)), ModTime: time.Unix(0, 0).UTC(),
			Typeflag: tar.TypeReg, Format: tar.FormatPAX}); err != nil {
			return nil, err
		}
		if _, err := tw.Write(data); err != nil {
			return nil, err
		}
	}
	if err := tw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// uploadBundle sends the tar as chunks of at most record.MaxChunkBytes, in order, and names it.
func uploadBundle(home string, o plane.Options, data []byte) (*plane.Bundle, error) {
	if len(data) > maxBundleBytes {
		return nil, fmt.Errorf("the bundle is %d bytes, more than %d", len(data), maxBundleBytes)
	}
	sum := sha256.Sum256(data)
	bnd := &plane.Bundle{SHA256: hex.EncodeToString(sum[:]), Size: int64(len(data))}
	for off := 0; off < len(data); off += record.MaxChunkBytes {
		end := off + record.MaxChunkBytes
		if end > len(data) {
			end = len(data)
		}
		c := sha256.Sum256(data[off:end])
		h := hex.EncodeToString(c[:])
		if err := plane.PutChunk(home, o, h, data[off:end]); err != nil {
			return nil, fmt.Errorf("chunk %d: %w", len(bnd.Chunks)+1, err)
		}
		bnd.Chunks = append(bnd.Chunks, h)
	}
	return bnd, nil
}
