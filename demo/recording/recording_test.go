// SPDX-License-Identifier: Apache-2.0

package main

import (
	"encoding/xml"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// The recording can be made with this version of onedroid, and still tells the same story: a false claim is sent back,
// and the corrected one is proven. It does not compare with docs/recording.svg, which shows a released version.
func TestTheRecordingCanBeMade(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Indie does not run natively on Windows yet")
	}
	bin := filepath.Join(t.TempDir(), "onedroid")
	if out, err := exec.Command("go", "build", "-o", bin, "../../cmd/onedroid").CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, out)
	}
	scenes, version, err := run(bin)
	if err != nil {
		t.Fatal(err)
	}
	var indie []string
	for _, s := range scenes {
		if s.who == "indie" {
			indie = append(indie, s.text)
		}
	}
	if len(indie) != 2 || !strings.Contains(indie[0], `🔴 "`+falseSay+`"`) || !strings.Contains(indie[1], "🟢 All tests pass.") {
		t.Fatalf("the replay no longer shows a false claim sent back and a proven one: %q", indie)
	}
	svg := draw(scenes, version)
	checkPicture(t, svg)
	for _, s := range scenes {
		for _, w := range strings.Fields(s.title + " " + s.text) {
			if !strings.Contains(textOf(t, svg), w) {
				t.Errorf("the picture leaves out %q", w)
			}
		}
	}
}

func TestTheSavedRecordingHoldsNoPathOfTheMachine(t *testing.T) {
	b, err := os.ReadFile("../../docs/recording.svg")
	if err != nil {
		t.Fatal(err)
	}
	checkPicture(t, string(b))
}

// checkPicture: well-formed XML that names no folder of the machine it was made on.
func checkPicture(t *testing.T, svg string) {
	t.Helper()
	text := textOf(t, svg)
	for _, p := range []string{"/tmp", "/home", "/Users", "/var", "onedroid-recording."} {
		if strings.Contains(text, p) {
			t.Errorf("the picture shows a path (%s)", p)
		}
	}
}

func textOf(t *testing.T, svg string) string {
	t.Helper()
	var b strings.Builder
	d := xml.NewDecoder(strings.NewReader(svg))
	for {
		tok, err := d.Token()
		if errors.Is(err, io.EOF) {
			return b.String()
		}
		if err != nil {
			t.Fatalf("not well-formed: %v", err)
		}
		if c, ok := tok.(xml.CharData); ok {
			b.Write(c)
		}
	}
}
