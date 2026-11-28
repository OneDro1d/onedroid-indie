// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Private holdouts for the 9th independent check (20 Nov): kept out of git until it returns.
func TestHoldouts6(t *testing.T) {
	// a successful cd call cited from inside its folder is 🟢; the same call failed is not
	dir, tp := auditSession(t, []auditCall{{id: "toolu_ok", cmd: "cd sub && pwd", out: "/x/sub\n"}})
	sub := filepath.Join(dir, "sub")
	os.MkdirAll(sub, 0o700)
	chdirTest(t, sub)
	var o, e bytes.Buffer
	if code := run([]string{"claims", "hash", "pwd"}, nil, &o, &e); code != 0 || !strings.HasPrefix(o.String(), sha("/x/sub\n")) {
		t.Errorf("claims hash 'pwd' in sub for a successful `cd sub && pwd`: %d %q %q", code, o.String(), e.String())
	}
	a := stopWith(t, sub, tp, block(`{"id":"C-001","text":"x","kind":"process","evidence":[{"command":"pwd","output_sha256":"`+sha("/x/sub\n")+`"}]}`))
	if !strings.Contains(a["systemMessage"], "🟢 C-001") {
		t.Errorf("a successful cd call, cited from its folder: %v", a)
	}
	dir2, tp2 := auditSession(t, []auditCall{{id: "toolu_no", cmd: "cd sub && false", out: "", fail: true}})
	os.MkdirAll(filepath.Join(dir2, "sub"), 0o700)
	a = stopWith(t, filepath.Join(dir2, "sub"), tp2, block(`{"id":"C-002","text":"x","kind":"process","evidence":[{"command":"false","output_sha256":"`+sha("Exit code 1\n")+`"}]}`))
	if strings.Contains(a["systemMessage"], "🟢 C-002") {
		t.Errorf("the rest of a failed cd call: %v", a)
	}
	// a hash typed in upper case is not valid (the format is 64 lowercase hex)
	a = stopWith(t, dir, tp, block(`{"id":"C-003","text":"x","kind":"process","evidence":[{"command":"cd sub && pwd","output_sha256":"`+strings.ToUpper(sha("/x/sub\n"))+`"}]}`))
	if strings.Contains(a["systemMessage"]+a["reason"], "🟢 C-003") {
		t.Errorf("an upper-case hash: %v", a)
	}
}
