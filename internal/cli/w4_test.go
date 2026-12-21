// SPDX-License-Identifier: Apache-2.0

package cli

// A removed claims line is named, a withheld block is
// said, the auditor part's problems are shown before a witness decides.

import (
	"bufio"
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func w4Session(t *testing.T) string {
	t.Helper()
	home := filepath.Join(t.TempDir(), "valor")
	t.Setenv("VALOR_HOME", home)
	t.Setenv("VALOR_CHECKPOINT", "off")
	cliHook(t, "SessionStart", map[string]any{"source": "startup"})
	for _, msg := range []string{"First.", "Second.\n```onedroid-claims\n" + cliClaims + "\n```", "Third."} {
		cliHook(t, "UserPromptSubmit", map[string]any{"prompt": "go"})
		cliHook(t, "Stop", map[string]any{"last_assistant_message": msg})
	}
	return home
}

func TestClaimsNamesARemovedLine(t *testing.T) {
	home := w4Session(t)
	var out, errb bytes.Buffer
	if code := run([]string{"claims"}, nil, &out, &errb); code != 0 || strings.Contains(out.String(), "MISSING") {
		t.Fatalf("an intact session: %d\n%s%s", code, out.String(), errb.String())
	}
	// remove the second turn end's line from the claims file
	files, _ := filepath.Glob(filepath.Join(home, "claims", "*.jsonl"))
	if len(files) != 1 {
		t.Fatal(files)
	}
	b, _ := os.ReadFile(files[0])
	var kept []string
	var removedSeq string
	sc := bufio.NewScanner(bytes.NewReader(b))
	sc.Buffer(make([]byte, 0, 1<<20), 1<<20)
	for n := 0; sc.Scan(); n++ {
		if n == 1 {
			removedSeq = sc.Text()
			continue
		}
		kept = append(kept, sc.Text())
	}
	os.WriteFile(files[0], []byte(strings.Join(kept, "\n")+"\n"), 0o600)
	out.Reset()
	errb.Reset()
	code := run([]string{"claims"}, nil, &out, &errb)
	if code != 1 || !strings.Contains(out.String(), "MISSING: Stop #") {
		t.Fatalf("a removed line (%s): %d\n%s", removedSeq, code, out.String())
	}
	out.Reset()
	errb.Reset()
	if code := run([]string{"claims", "--json"}, nil, &out, &errb); code != 1 || !strings.Contains(errb.String(), "MISSING: Stop #") || !strings.HasPrefix(strings.TrimSpace(out.String()), "[") {
		t.Fatalf("--json with a removed line: %d\nstdout %s\nstderr %s", code, out.String(), errb.String())
	}
}

func TestWitnessSaysAWithheldBlock(t *testing.T) {
	home := filepath.Join(t.TempDir(), "valor")
	t.Setenv("VALOR_HOME", home)
	t.Setenv("VALOR_CHECKPOINT", "off")
	cliHook(t, "SessionStart", map[string]any{"source": "startup"})
	cliHook(t, "UserPromptSubmit", map[string]any{"prompt": "go"})
	secret := "AKIA" + "QX7Z3R9K2M4P6T8V"
	block := `{"id":"C-001","text":"used ` + secret + `","kind":"other","evidence":[{"file":"a.go","line":1}]}`
	cliHook(t, "Stop", map[string]any{"last_assistant_message": "Done.\n```onedroid-claims\n" + block + "\n```"})
	var out, errb bytes.Buffer
	code := run([]string{"witness"}, nil, &out, &errb)
	if code == 0 || !strings.Contains(errb.String(), "withheld") || !strings.Contains(errb.String(), "credential") || strings.Contains(errb.String(), secret) {
		t.Fatalf("witness of a withheld block: %d\n%s%s", code, out.String(), errb.String())
	}
}

// A session can end with no claims block (the claims ask is off by default). Witness then says
// so, and says how to turn claims on.
func TestWitnessWithNoBlockSaysHowToTurnClaimsOn(t *testing.T) {
	home := filepath.Join(t.TempDir(), "valor")
	t.Setenv("VALOR_HOME", home)
	t.Setenv("VALOR_CHECKPOINT", "off")
	cliHook(t, "SessionStart", map[string]any{"source": "startup"})
	cliHook(t, "UserPromptSubmit", map[string]any{"prompt": "go"})
	cliHook(t, "Stop", map[string]any{"last_assistant_message": "Done, no block."})
	var out, errb bytes.Buffer
	code := run([]string{"witness"}, nil, &out, &errb)
	e := errb.String()
	if code != 1 || !strings.Contains(e, "holds no kept claims block") || !strings.Contains(e, "asked for only while the ask is on") ||
		!strings.Contains(e, "onedroid claims ask on") || !strings.Contains(e, "--session") {
		t.Fatalf("witness of a session with no block: %d\n%s%s", code, out.String(), e)
	}
}

func TestWitnessShowsTheAuditorPartsProblems(t *testing.T) {
	home := filepath.Join(t.TempDir(), "valor")
	t.Setenv("VALOR_HOME", home)
	t.Setenv("VALOR_CHECKPOINT", "off")
	cliHook(t, "SessionStart", map[string]any{"source": "startup"})
	cliHook(t, "UserPromptSubmit", map[string]any{"prompt": "go"})
	block := cliClaims + "\n" + `{"id":"C-003","text":"a claim with no pointer","kind":"rule","evidence":[]}`
	cliHook(t, "Stop", map[string]any{"last_assistant_message": "Done.\n```onedroid-claims\n" + block + "\n```"})
	var out, errb bytes.Buffer
	if code := run([]string{"witness"}, nil, &out, &errb); code != 0 {
		t.Fatalf("witness view: %d %s", code, errb.String())
	}
	o := out.String()
	view := strings.Index(o, "The block as written: 3 row(s), 2 valid.")
	prob := strings.Index(o, "problem: line 3: no evidence pointer")
	first := strings.Index(o, "C-001 [process]")
	if view < 0 || prob < 0 || first < 0 || prob > first {
		t.Fatalf("the auditor part's problems before the claims:\n%s", o)
	}
}
