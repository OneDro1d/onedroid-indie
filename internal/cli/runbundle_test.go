// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"archive/tar"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"sort"
	"strings"
	"testing"

	"github.com/OneDro1d/onedroid-indie/internal/plane"
)

// With keep_bytes on, the runner uploads its bundle as chunks and names it on the result; the chunks put back
// together hash to the name, and the tar holds the request, the set, its scenarios, each run's record and the pass list.
func TestRunnerSendsItsBundleWhenTheOrgKeepsBytes(t *testing.T) {
	centre := seed(1)
	p := newRunnerPlane(t, centre)
	p.keepBytes = true
	fakePack(t)
	setup(t, p, centre, centre, "", false)
	code, out, errs := runnerOnce(t)
	if code != 0 || !strings.Contains(out, "kept at the centre") {
		t.Fatalf("runner: %d\n%s\n%s", code, out, errs)
	}
	var b plane.Bundle
	if err := json.Unmarshal(p.bundles["req_1"], &b); err != nil || len(b.Chunks) == 0 {
		t.Fatalf("no bundle named on the result: %s %v", p.bundles["req_1"], err)
	}
	var whole []byte
	for _, c := range b.Chunks {
		data, ok := p.chunks[c]
		if !ok {
			t.Fatalf("chunk %s named but never PUT", c)
		}
		whole = append(whole, data...)
	}
	sum := sha256.Sum256(whole)
	if hex.EncodeToString(sum[:]) != b.SHA256 || int64(len(whole)) != b.Size {
		t.Fatalf("the chunks do not make the bundle: %d bytes, sha %s, named %+v", len(whole), hex.EncodeToString(sum[:]), b)
	}
	tr := tar.NewReader(bytes.NewReader(whole))
	got := map[string][]byte{}
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		data, _ := io.ReadAll(tr)
		got[h.Name] = data
	}
	var names, recs []string
	for n := range got {
		if strings.HasPrefix(n, "records/B1/") {
			recs = append(recs, strings.TrimPrefix(n, "records/B1/"))
			continue
		}
		if !strings.HasPrefix(n, "records/B2/") {
			names = append(names, n)
		}
	}
	sort.Strings(names)
	sort.Strings(recs)
	want := "passlist.json,request.json,runs/B1/1/s-B1.jsonl,runs/B1/2/s-B1.jsonl,runs/B2/1/s-B2.jsonl,runs/B2/2/s-B2.jsonl,scenarios/B1.md,scenarios/B2.md,set.json"
	if strings.Join(names, ",") != want {
		t.Fatalf("bundle holds %s", strings.Join(names, ","))
	}
	// SPEC 13: the run record's artefacts travel in the bundle when the organisation keeps bytes
	wantRec := "artefacts/B1.md,artefacts/environment.json,artefacts/passlist.json,artefacts/result.json,artefacts/sut.json,audit.jsonl,audit.jsonl.sig,run.json"
	if strings.Join(recs, ",") != wantRec {
		t.Fatalf("bundle holds record files %s", strings.Join(recs, ","))
	}
	if !strings.Contains(string(got["records/B1/run.json"]), `"held_by": "fleet"`) {
		t.Fatalf("run.json: %s", got["records/B1/run.json"])
	}
	// the bundle holds the runner's own bytes; the plane's copy came inside a JSON body, compacted (the signature is over
	// the canonical form, so both verify): compare compacted
	compact := func(b []byte) string {
		var buf bytes.Buffer
		if err := json.Compact(&buf, b); err != nil {
			t.Fatal(err)
		}
		return buf.String()
	}
	if compact(got["passlist.json"]) != compact(p.results["req_1"]) || compact(got["set.json"]) != compact(p.setRaw) {
		t.Error("the bundle's pass list or set is not what the plane got")
	}
}

func TestRunnerSendsNoBundleByDefault(t *testing.T) {
	centre := seed(1)
	p := newRunnerPlane(t, centre)
	fakePack(t)
	setup(t, p, centre, centre, "", false)
	if code, out, errs := runnerOnce(t); code != 0 || strings.Contains(out, "bundle") {
		t.Fatalf("runner: %d\n%s\n%s", code, out, errs)
	}
	if len(p.chunks) != 0 || len(p.bundles) != 0 {
		t.Errorf("content sent to a plane that keeps nothing: %d chunks, %d bundles", len(p.chunks), len(p.bundles))
	}
	if _, ok := p.results["req_1"]; !ok {
		t.Error("no result")
	}
}

// The same files make the same tar, byte for byte (the bundle's hash names its content).
func TestBundleTarIsDeterministic(t *testing.T) {
	mk := func(order []string) []byte {
		b := newBundler()
		for _, n := range order {
			b.add(n, []byte("content of "+n))
		}
		data, err := b.tar()
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	if !bytes.Equal(mk([]string{"b", "a", "c"}), mk([]string{"c", "a", "b"})) {
		t.Error("the tar depends on the order files were added")
	}
}
