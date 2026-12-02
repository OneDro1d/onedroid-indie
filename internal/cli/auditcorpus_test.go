// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// awSentNothingWith fails when any call sent to the witness carries marker in its evidence.
func awSentNothingWith(t *testing.T, f *awFake, marker string) {
	t.Helper()
	for _, m := range []string{"match.text", "quote.in-source", "judge.supports"} {
		for _, c := range f.checksOf(m) {
			for _, ev := range c.Evidence {
				if bytes.Contains(ev.Bytes, []byte(marker)) {
					t.Fatalf("%s sent a file read through a link: %s %s", m, ev.Name, ev.MediaType)
				}
			}
		}
	}
}

// markLines is s with marker at the end of every line, so any window of it that is sent carries the marker.
func markLines(s, marker string) string {
	lines := strings.Split(s, "\n")
	for i, l := range lines {
		if l != "" {
			lines[i] = l + " " + marker
		}
	}
	return strings.Join(lines, "\n")
}

// awSaysNoCorpusText fails unless a line of witness.jsonl says the page has no corpus text.
func awSaysNoCorpusText(t *testing.T, e *awEnv, file string) {
	t.Helper()
	for _, l := range e.lines(t) {
		if strings.Contains(l.Note, "no corpus text for "+file) {
			return
		}
	}
	t.Fatalf("no line says %s has no corpus text:\n%s", file, readFile(t, filepath.Join(e.run, "witness.jsonl")))
}

// The corpus text is the run's, which the session writes, so a corpus file that is a link is never followed (#43, the
// class of #42's saved HTML): what it points at is never sent to the witness as a page's text, a quote's source or a
// window of the claim's own page. The page has no corpus text, and its calls say so.
func TestAuditWitnessACorpusFileThatIsALinkIsNeverFollowed(t *testing.T) {
	f := &awFake{}
	e := awStart(t, f, true, true)
	text := filepath.Join(e.run, "corpus", "example.com-index.html.txt")
	outside := filepath.Join(t.TempDir(), "outside.txt")
	if err := os.WriteFile(outside, []byte(markLines(readFile(t, text), "OUTSIDE-SECRET-4b2e")), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(text); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, text); err != nil {
		t.Skipf("no symlinks here: %v", err)
	}
	e.witness(t)
	awSentNothingWith(t, f, "OUTSIDE-SECRET-4b2e")
	awSaysNoCorpusText(t, e, "example.com-index.html")
}

// A corpus file linked to another corpus file inside the run is not read either: a corpus text is a regular file or
// nothing.
func TestAuditWitnessACorpusFileLinkedInsideTheRunIsNotRead(t *testing.T) {
	f := &awFake{}
	e := awStart(t, f, true, true)
	text := filepath.Join(e.run, "corpus", "example.com-index.html.txt")
	if err := os.Remove(text); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("example.com-pricing.html.txt", text); err != nil {
		t.Skipf("no symlinks here: %v", err)
	}
	e.witness(t)
	awSaysNoCorpusText(t, e, "example.com-index.html")
}

// A hard link is not seen by Lstat: a corpus file that is a hard link to a file outside the run would be read as the
// run's own (trilix's H8 on #44). On unix a run file with more than one link is refused, checked on the opened file.
func TestAuditWitnessACorpusFileThatIsAHardLinkIsNotRead(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the link count is not checked on Windows (known limit, readRunFile)")
	}
	f := &awFake{}
	e := awStart(t, f, true, true)
	text := filepath.Join(e.run, "corpus", "example.com-index.html.txt")
	outside := filepath.Join(t.TempDir(), "outside.txt")
	if err := os.WriteFile(outside, []byte(markLines(readFile(t, text), "OUTSIDE-SECRET-hl91")), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(text); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(outside, text); err != nil {
		t.Skipf("no hard links here: %v", err)
	}
	e.witness(t)
	awSentNothingWith(t, f, "OUTSIDE-SECRET-hl91")
	awSaysNoCorpusText(t, e, "example.com-index.html")
}

// The corpus folder itself may be a link to a folder outside the run: nothing is read through it, its index included,
// and the step stops saying so instead of judging the claims with text from elsewhere.
func TestAuditWitnessALinkedCorpusFolderIsNeverRead(t *testing.T) {
	f := &awFake{}
	e := awStart(t, f, true, true)
	outside := t.TempDir()
	corpus := filepath.Join(e.run, "corpus")
	entries, err := os.ReadDir(corpus)
	if err != nil {
		t.Fatal(err)
	}
	for _, en := range entries {
		b := readFile(t, filepath.Join(corpus, en.Name()))
		if strings.HasSuffix(en.Name(), ".txt") {
			b = markLines(b, "OUTSIDE-SECRET-61f7")
		}
		if err := os.WriteFile(filepath.Join(outside, en.Name()), []byte(b), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.RemoveAll(corpus); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, corpus); err != nil {
		t.Skipf("no symlinks here: %v", err)
	}
	code := e.witness(t)
	awSentNothingWith(t, f, "OUTSIDE-SECRET-61f7")
	if code == 0 || !strings.Contains(e.stderr.String(), "corpus") {
		t.Fatalf("exit %d, want a refusal naming the corpus folder; stderr:\n%s", code, e.stderr.String())
	}
}
