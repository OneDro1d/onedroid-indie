// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"bytes"
	"strings"
	"testing"
)

// keyPart is the longest run of the key's characters found in s, when it is eight or more.
func keyPart(s, key string) string {
	best := ""
	for i := range key {
		for j := i + 8; j <= len(key); j++ {
			if j-i > len(best) && strings.Contains(s, key[i:j]) {
				best = key[i:j]
			}
		}
	}
	return best
}

// A folder is computed from the call's `cd` (filepath.Clean), and a key that Clean changes no longer matches the key
// the person registered: `cd /srv/A//B && echo a` was said to have run "in /srv/A/B" (trilix's check of f6c531f, 1 Dec
// 2026; the same in v0.4.0). No part of a key is in what `claims hash` and the turn audit print, for the shapes below.
func TestNoPartOfAnOwnKeyIsShownInAFolder(t *testing.T) {
	a, b := "Xk9mZ2vQ"+"w7", "Lp3Rt"+"8Yb5N"
	keys := map[string]string{
		"plain": a + b, "one slash": a + "/" + b, "two slashes": a + "//" + b, "a slash at the end": a + b + "/",
		"a dot part": a + "/./" + b, "a dotdot part": a + "/../" + b, "a slash first": "/" + a + b,
	}
	lines := map[string]string{
		"absolute":   "cd /srv/KEY && echo a",
		"more after": "cd /srv/KEY/sub && echo a",
		"relative":   "cd sub/KEY && echo a",
		"quoted":     "cd '/srv/KEY' && echo a",
		"long":       "cd /" + strings.Repeat("d", 100) + "/KEY && echo a",
	}
	for kn, key := range keys {
		for ln, line := range lines {
			for _, mode := range []string{"known", "no folder", "run here too", "hash of the other run"} {
				t.Run(kn+"/"+ln+"/"+mode, func(t *testing.T) {
					ran := strings.ReplaceAll(line, "KEY", key)
					calls := []auditCall{{id: "toolu_1", cmd: ran, out: "a\n", noCwd: mode == "no folder"}}
					if mode == "run here too" {
						calls = append([]auditCall{{id: "toolu_0", cmd: "echo a", out: "b\n"}}, calls...)
					}
					hash := sha("z\n")
					if mode == "hash of the other run" {
						hash = sha("a\n")
					}
					dir, tp := auditSession(t, calls)
					chdirTest(t, dir)
					if code := run([]string{"keys", "add", "mine"}, strings.NewReader(key+"\n"), discard{}, discard{}); code != 0 {
						t.Fatalf("keys add: %d", code)
					}
					var o, e bytes.Buffer
					run([]string{"claims", "hash", "echo a"}, nil, &o, &e)
					au := stopWith(t, dir, tp, block(`{"id":"C-001","text":"a","kind":"process","evidence":[{"command":"echo a","output_sha256":"`+hash+`"}]}`))
					for from, s := range map[string]string{"claims hash": o.String() + e.String(), "the audit": au["reason"] + au["systemMessage"]} {
						if s == "" {
							t.Errorf("%s says nothing", from)
						}
						if p := keyPart(s, key); p != "" {
							t.Errorf("%s shows %q of the key: %q", from, p, s)
						}
					}
				})
			}
		}
	}
}

// The folder can also be that of a `cd` in an earlier call: the text of the call itself then holds no key.
func TestNoPartOfAnOwnKeyIsShownFromAnEarlierCd(t *testing.T) {
	a, b := "Xk9mZ2vQ"+"w7", "Lp3Rt"+"8Yb5N"
	for _, key := range []string{a + "//" + b, a + b + "/", a + "/./" + b} {
		for _, how := range []string{"cd ", "cd -- ", "pushd "} {
			folder := strings.TrimSuffix(strings.NewReplacer("//", "/", "/./", "/").Replace(key), "/")
			dir, tp := auditSession(t, []auditCall{
				{id: "toolu_c", cmd: how + key, out: ""},
				{id: "toolu_1", cmd: "echo a", out: "a\n", cwd: folder},
			})
			chdirTest(t, dir)
			if code := run([]string{"keys", "add", "mine"}, strings.NewReader(key+"\n"), discard{}, discard{}); code != 0 {
				t.Fatalf("keys add: %d", code)
			}
			var o, e bytes.Buffer
			run([]string{"claims", "hash", "echo a"}, nil, &o, &e)
			for _, hash := range []string{sha("a\n"), sha("z\n")} {
				au := stopWith(t, dir, tp, block(`{"id":"C-001","text":"a","kind":"process","evidence":[{"command":"echo a","output_sha256":"`+hash+`"}]}`))
				for from, s := range map[string]string{"claims hash": o.String() + e.String(), "the audit": au["reason"] + au["systemMessage"]} {
					if s == "" {
						t.Errorf("%s%s: %s says nothing", how, key, from)
					}
					if p := keyPart(s, key); p != "" {
						t.Errorf("%s%s: %s shows %q of the key: %q", how, key, from, p, s)
					}
				}
			}
		}
	}
}

// The ways into a folder that are more than `cd <word>` (trilix's check of 2cf6507): each is a command of an earlier
// call, or the start of the call itself.
func TestNoPartOfAnOwnKeyIsShownHoweverTheFolderWasReached(t *testing.T) {
	a, b := "Xk9mZ2vQ"+"w7", "Lp3Rt"+"8Yb5N"
	keys := []string{a + "//" + b, a + b + "/", a + "/./" + b}
	ways := []string{
		"cd \\\nKEY", "cd\\\n KEY", "cd 2>&1 KEY", "cd &>/dev/null KEY", "\"cd\" KEY", "cd $(true; echo KEY)",
		"cd $'a\\'b'/../KEY", "D=KEY; cd $D", "for d in KEY; do cd $d; done", "mkdir -p KEY && cd \"$_\"", "chdir KEY",
		"g KEY", "mkcd KEY", ". ./go.sh KEY", "c''d KEY", "c\\d KEY", "popd KEY", "eval 'cd KEY'", "cd \"KEY\"", "true; cd KEY", "cd KEY && ls", "builtin cd KEY", "pushd KEY",
	}
	for _, key := range keys {
		folder := strings.TrimSuffix(strings.NewReplacer("//", "/", "/./", "/").Replace(key), "/")
		for _, w := range ways {
			for _, hash := range []string{sha("a\n"), sha("z\n")} {
				line := strings.ReplaceAll(w, "KEY", key)
				dir, tp := auditSession(t, []auditCall{
					{id: "toolu_c", cmd: line, out: ""},
					{id: "toolu_1", cmd: "echo a", out: "a\n", cwd: folder},
				})
				chdirTest(t, dir)
				if code := run([]string{"keys", "add", "mine"}, strings.NewReader(key+"\n"), discard{}, discard{}); code != 0 {
					t.Fatalf("keys add: %d", code)
				}
				var o, e bytes.Buffer
				run([]string{"claims", "hash", "echo a"}, nil, &o, &e)
				au := stopWith(t, dir, tp, block(`{"id":"C-001","text":"a","kind":"process","evidence":[{"command":"echo a","output_sha256":"`+hash+`"}]}`))
				for from, s := range map[string]string{"claims hash": o.String() + e.String(), "the audit": au["reason"] + au["systemMessage"]} {
					if s == "" {
						t.Errorf("%q: %s says nothing", line, from)
					}
					if p := keyPart(s, key); p != "" {
						t.Errorf("%q: %s shows %q of the key: %q", line, from, p, s)
					}
				}
			}
		}
	}
}

// One audit scrubs a text once, however many rows come to it, and each text gets its own answer.
func TestMemoScrubsATextOnce(t *testing.T) {
	calls := map[string]int{}
	f := memo(func(s string) string { calls[s]++; return s + "!" })
	for i := 0; i < 3; i++ {
		for _, s := range []string{"a", "b", ""} {
			if got := f(s); got != s+"!" {
				t.Errorf("memo(%q) = %q", s, got)
			}
		}
	}
	for s, n := range calls {
		if n != 1 {
			t.Errorf("%q was scrubbed %d times", s, n)
		}
	}
}

// With no key in any command of the session a folder is still named, and how to cite the run there: that is what the
// message is for.
func TestAFolderWithoutAKeyIsStillShown(t *testing.T) {
	key := "Xk9mZ2vQw7//" + "Lp3Rt8Yb5N"
	dir, _ := auditSession(t, []auditCall{
		{id: "toolu_k", cmd: "cd sub && echo x", out: "x\n"},
		{id: "toolu_1", cmd: "cd plain && echo a", out: "a\n"},
	})
	chdirTest(t, dir)
	if code := run([]string{"keys", "add", "mine"}, strings.NewReader(key+"\n"), discard{}, discard{}); code != 0 {
		t.Fatalf("keys add: %d", code)
	}
	if s := hashSays(t, "echo a"); !strings.Contains(s, "plain, not in ") || !strings.Contains(s, "&& echo a`") || strings.Contains(s, "not shown") {
		t.Errorf("%q", s)
	}
}
