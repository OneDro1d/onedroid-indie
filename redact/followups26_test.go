// SPDX-License-Identifier: Apache-2.0

package redact

// Follow-ups to #26 from its three independent checks: closing punctuation beside a kept marker (r2 N3), the redacted
// pieces of one match written as one marker (r3 N2), a PEM key cut before its END line (P1), and AWS / Slack tokens
// glued to the text before them (P2). Every value here is made up.

import (
	"os"
	"strings"
	"testing"
	"time"
)

// r2 N3: closing punctuation glued to a kept marker turned into a new marker ("token: [REDACTED:jwt])." ->
// "token: [REDACTED:jwt][REDACTED:secret-assignment]"). A piece with no letter or digit is text while the match's
// pieces stay under keptJoiners runes, the bound joiners already had: no rule calls a value that short a credential.
func TestRedactKeepsClosingPunctuationBesideAMarker(t *testing.T) {
	for _, in := range []string{
		"token: [REDACTED:jwt]).",
		"token: [REDACTED:jwt]!",
		"token: [REDACTED:jwt]|",
		"token: [REDACTED:jwt]`",
		"token: [REDACTED:jwt]?",
		"token: [REDACTED:jwt],",
		"(password=" + "[REDACTED:own-key]).",
		"| AWS_ACCESS_KEY_ID=[REDACTED:aws-access-key-id]` |",
		"password=" + "[REDACTED:own-key]" + "&*()_+|", // 7 symbols: the bound itself
	} {
		if out := Redact(in); out != in {
			t.Errorf("Redact(%q) = %q, want it unchanged", in, out)
		}
	}
	// one rune past the bound, or a letter or digit, is still redacted
	for _, c := range []struct{ in, gone string }{
		{"password=" + "[REDACTED:own-key]" + "&*()_+|<", "&*()_+|<"},
		{"token: [REDACTED:jwt]).!?|`,;", ").!?|`,;"},
		{"token: [REDACTED:jwt])x7", ")x7"},
		{"token: [REDACTED:jwt]" + ")." + "[REDACTED:jwt]" + "&*()_+", "&*()_+"}, // 2 + 6 runes in one match
	} {
		out := Redact(c.in)
		if strings.Contains(out, c.gone) {
			t.Errorf("Redact(%q) = %q keeps %q", c.in, out, c.gone)
		}
		if again := Redact(out); again != out {
			t.Errorf("Redact twice %q != once %q", again, out)
		}
	}
}

// r3 N2: once a match's pieces were past the bound, each piece became its own 28-byte marker, so a value of markers
// and joiners grew almost three times (4 MB -> 11.7 MB). The redacted pieces of one match are one marker now.
func TestRedactPiecesOfOneMatchAreOneMarker(t *testing.T) {
	const newMarker = "[REDACTED:secret-assignment]"
	in := "password=" + strings.Repeat("[REDACTED:jwt];", 1000)
	out := Redact(in)
	if strings.Contains(out, ";") {
		t.Errorf("a joiner of the value is kept: %q", out[:min(len(out), 200)])
	}
	if n := strings.Count(out, newMarker); n != 1 {
		t.Errorf("%d new markers for one match, want 1", n)
	}
	if len(out) > len(in)+len(newMarker) {
		t.Errorf("output %d bytes > input %d + one marker", len(out), len(in))
	}
	// a credential split by markers into short pieces: one marker over all of it
	split := "password=,;:" + "[REDACTED:jwt]" + "=-_" + "[REDACTED:jwt]" + "./,"
	if out := Redact(split); out != "password="+newMarker {
		t.Errorf("Redact(%q) = %q, want %q", split, out, "password="+newMarker)
	}
	// kept markers outside the redacted pieces keep their names
	edge := "token=" + "[REDACTED:aws-access-key-id]" + "Zq3Xw9" + "[REDACTED:jwt]"
	if out, want := Redact(edge), "token=[REDACTED:aws-access-key-id]"+newMarker+"[REDACTED:jwt]"; out != want {
		t.Errorf("Redact(%q) = %q, want %q", edge, out, want)
	}
}

// r3 N2, at 4 MB: a value of marker + joiner must not grow past the input plus one marker, and Redact on it must take
// no more than 3 times what it takes on plain text of the same size (best of three each, timed in turn; the time
// half is skipped with -short). The fault this guards against grows with the square of the size, which at 4 MB is
// far beyond 3x; the limit was 1.5x until a shared macOS runner measured 1.55x on a change to docs only (30 Nov 2026).
func TestRedactMarkerJoinerValueAt4MB(t *testing.T) {
	const size = 4 << 20
	in := "password=" + strings.Repeat("[REDACTED:jwt];", size/15)
	plain := strings.Repeat("lorem ipsum dolor sit amet ", len(in)/27+1)[:len(in)]
	out := Redact(in)
	if limit := len(in) + len("[REDACTED:secret-assignment]"); len(out) > limit {
		t.Fatalf("4 MB marker+joiner value: output %d bytes > input %d + one marker (%d)", len(out), len(in), limit)
	}
	if testing.Short() {
		return
	}
	// the two are timed in turn, so a change in the machine's load falls on both
	dv, dp := time.Duration(1<<62), time.Duration(1<<62)
	for i := 0; i < 3; i++ {
		t0 := time.Now()
		Redact(in)
		dv = min(dv, time.Since(t0))
		t0 = time.Now()
		Redact(plain)
		dp = min(dp, time.Since(t0))
	}
	t.Logf("4 MB: marker+joiner value %v (out %d bytes), plain %v", dv, len(out), dp)
	if float64(dv) > 3*float64(dp) {
		t.Errorf("Redact on a 4 MB marker+joiner value took %v, more than 3x plain text's %v", dv, dp)
	}
}

// The numbers for r3 N2, on the third check's shapes: RF_PERF=1 go test -run TestRedactPerfNumbers -v ./redact/
func TestRedactPerfNumbers(t *testing.T) {
	if os.Getenv("RF_PERF") == "" {
		t.Skip("RF_PERF not set")
	}
	j7, j8 := ";:=-_./", ";:=-_./,"
	pw := "password=" + "[REDACTED:own-key]"
	for _, c := range []struct{ name, in string }{
		{"one value: marker + 1 joiner, 4 MB", "password=" + strings.Repeat("[REDACTED:jwt];", (4<<20)/15)},
		{"one value: marker + 7 joiners, 4 MB", "password=" + strings.Repeat("[REDACTED:jwt]"+j7, (4<<20)/21)},
		{"7 joiners beside a marker, x N", strings.Repeat(pw+j7+" ", (4<<20)/(len(pw)+8))},
		{"8 joiners beside a marker, x N", strings.Repeat(pw+j8+" ", (4<<20)/(len(pw)+9))},
		{"plain 4 MB", strings.Repeat("lorem ipsum dolor sit amet ", (4<<20)/27)},
	} {
		best := time.Duration(1 << 62)
		var out string
		for i := 0; i < 3; i++ {
			t0 := time.Now()
			out = Redact(c.in)
			if d := time.Since(t0); d < best {
				best = d
			}
		}
		t.Logf("RFPERF %-38s in=%d out=%d best-of-3=%v idem=%v", c.name, len(c.in), len(out), best.Round(time.Millisecond), Redact(out) == out)
	}
}

// P1: a private key with no END line, whose body lines also hold prose, kept those lines: v3 takes pure base64 lines
// only. From BEGIN to the end of the base64-ish block is redacted now, prose and all.
func TestRedactPEMWithNoENDLineAndProse(t *testing.T) {
	l1 := "MIIBOgIBAAJBAKZq3Xw9Lp2Mn8Rt5Vb7Cd1Fg4Hj6Kl0PqWs2Ed4Rf6Tg8Yh0Uj2"
	l2 := "Ik4Ol6Pa8Sd0Fg2Hj4Kl6Zx8Cv0Bn2Mq4We6Rt8Yu0Io2Pa4Sd6Fg8Hj0Kl2Zx4"
	l3 := "Cv6Bn8Mq0We2Rt4Yu6Io8Pa0Sd2Fg4Hj6Kl8Zx0Cv2Bn4Mq6We8Rt0Yu2Io4Pa6"
	body := "-----BEGIN RSA " + "PRIVATE KEY-----\n" + l1 + "\nI ran go test and all tests pass " + l2 + "\nAll tests pass " + l3
	parts := []string{l1[:16], l1[len(l1)-16:], l2[:16], l2[len(l2)-16:], l3[:16], l3[len(l3)-16:]}
	for name, in := range map[string]string{
		"raw":               "I ran go test.\n" + body,
		"raw, a line after": "I ran go test.\n" + body + "\nok",
		"json-escaped":      `{"text":"I ran go test.\n` + strings.ReplaceAll(body, "\n", `\n`) + `"}`,
		"crlf":              "I ran go test.\r\n" + strings.ReplaceAll(body, "\n", "\r\n"),
	} {
		out := Redact(in)
		for _, p := range parts {
			if strings.Contains(out, p) {
				t.Errorf("%s: a body line is kept (%s…): %q", name, p[:6], out)
			}
		}
		if !strings.HasPrefix(out, strings.SplitN(in, "-----BEGIN", 2)[0]) {
			t.Errorf("%s: the text before the key is lost: %q", name, out)
		}
		if again := Redact(out); again != out {
			t.Errorf("%s: twice %q != once %q", name, again, out)
		}
	}
}

// P2: an AWS key id after a word character ("mcp__AKIA…", a tool name) or followed by a lower case letter, and a
// Slack token after a JSON-escaped line break ("\nxoxb-…"), were not found: \b needs a non-word character on each
// side. Scan finds them now, in one pass.
func TestScanFindsGluedAWSAndSlackTokens(t *testing.T) {
	aws := "AKIA" + "Q7RZ2W4X6Y8T3M5N"
	slack := "xoxb-" + "1234567890-1234567890123-AbCdEfGhIjKlMnOpQrStUvWx"
	for _, c := range []struct{ in, tok, rule string }{
		{"mcp__" + aws + "[REDACTED:own-key]", aws, "aws-access-key-id"},
		{"mcp__" + aws, aws, "aws-access-key-id"},
		{"key" + aws + " ok", aws, "aws-access-key-id"},
		{aws + "sk-ant-api03-" + strings.Repeat("Ab3dE", 18), aws, "aws-access-key-id"},
		{aws + "_backup", aws, "aws-access-key-id"},
		{`{"text":"done\n` + slack + `"}`, slack, "slack-token"},
		{"ok" + slack, slack, "slack-token"},
	} {
		at := strings.Index(c.in, c.tok)
		found := false
		for _, m := range Scan(c.in) {
			if m.RuleID == c.rule && m.Start <= at && m.End >= at+len(c.tok) {
				found = true
			}
		}
		if !found {
			t.Errorf("Scan(%q) does not find the %s", c.in, c.rule)
		}
		if out := Redact(c.in); strings.Contains(out, c.tok[4:14]) {
			t.Errorf("Redact(%q) = %q keeps it", c.in, out)
		}
	}
	// still not a key: more upper case letters or digits run on, so it is not 20 of them
	if ms := Scan("AKIA" + "Q7RZ2W4X6Y8T3M5NQ"); len(ms) != 0 {
		t.Errorf("21 characters read as an AWS id: %+v", ms)
	}
}
