// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Run.json edited after the run to name an artefact "../../../tmp/escape-7f3a.log" (held elsewhere, so
// its bytes may be absent) is refused by the witness and the bundle, as BuildRun refuses it at write time.
func TestRecordRefusesAnEditedArtefactName(t *testing.T) {
	part := recPart(t, "--identity", "runner@example.com", "--held-by", "fleet", "--where", "https://plane.example/runs/r-1")
	rj := filepath.Join(part, "run.json")
	b, _ := os.ReadFile(rj)
	edited := strings.Replace(string(b), `"name": "corr-7f3a.log"`, `"name": "../../../tmp/escape-7f3a.log"`, 1)
	if edited == string(b) {
		t.Fatalf("run.json has no corr-7f3a.log artefact to edit:\n%s", b)
	}
	os.WriteFile(rj, []byte(edited), 0o644)
	os.Remove(filepath.Join(part, "artefacts", "corr-7f3a.log"))
	code, out, errs := recCLI(t, "witness", "--part", part, "--method", "read")
	if code != 1 || !strings.Contains(errs, `names an artefact "../../../tmp/escape-7f3a.log"`) {
		t.Fatalf("witness: %d %s %s", code, out, errs)
	}
	outDir := t.TempDir()
	code, out, errs = recCLI(t, "bundle", "--part", part, "--out", outDir)
	if code != 1 || !strings.Contains(errs, "escape-7f3a.log") {
		t.Fatalf("bundle: %d %s %s", code, out, errs)
	}
	if ds, _ := filepath.Glob(filepath.Join(outDir, "*")); len(ds) != 0 {
		t.Fatalf("a folder was written: %v", ds)
	}
}
