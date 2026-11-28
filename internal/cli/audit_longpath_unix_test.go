// SPDX-License-Identifier: Apache-2.0

//go:build unix

package cli

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The independent check of PR #13 (20 Nov) ran the suite with a 129-character TMPDIR: the reason sent back to the
// agent was cut at 160 characters, so with a long project folder it lost what was wrong ("… has 6 line(s), no line
// 50") and where a command ran. The agent needs all of it to fix the claim by itself. Both tests run here with
// their project folder deep in a long path.
func longTempDir(t *testing.T) {
	root, err := os.MkdirTemp("", "longpath")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(root) })
	long := filepath.Join(root, strings.Repeat("a-long-project-folder-name-", 6))
	if err := os.MkdirAll(long, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TMPDIR", long)
}

func TestSendBackKeepsTheWholeReasonInALongFolder(t *testing.T) {
	longTempDir(t)
	TestStopAuditMarksAndSendsBack(t)
}

func TestSendBackNamesTheOtherFolderInALongFolder(t *testing.T) {
	longTempDir(t)
	TestCommandClaimIsTheExactTextInTheCallsOwnFolder(t)
}

// The independent check of #14 (b5b66f1): one row with several failing file pointers repeated the whole project folder
// for each, so with a long folder the later ones lost "no line N". A file inside the project is named from it.
func TestSendBackNamesFilesFromTheProjectFolder(t *testing.T) {
	longTempDir(t)
	dir, tp := auditSession(t, []auditCall{{id: "toolu_h1", cmd: "go test ./...", out: "ok\n"}})
	var ptrs []string
	for n := 51; n <= 58; n++ {
		ptrs = append(ptrs, fmt.Sprintf(`{"file":"reverse.go","line":%d}`, n))
	}
	a := stopWith(t, dir, tp, block(`{"id":"C-001","text":"eight lines","kind":"rule","evidence":[`+strings.Join(ptrs, ",")+`]}`))
	r := a["reason"]
	for n := 51; n <= 58; n++ {
		if !strings.Contains(r, fmt.Sprintf("no line %d", n)) {
			t.Errorf("the send-back lost \"no line %d\":\n%s", n, r)
		}
	}
	if strings.Contains(r, dir) {
		t.Errorf("the send-back names the file with the whole project folder:\n%s", r)
	}
}

// The re-check of #14 (38f1596): with the project folder unknown ("" or "."), dropping the folder from a reason must
// not change the file name the agent wrote ("a./b.go" became "ab.go").
func TestFileReasonKeepsTheNameWhenTheFolderIsUnknown(t *testing.T) {
	for _, dir := range []string{"", "."} {
		for _, name := range []string{"a./b.go", "../../x/y.go", "./c.go"} {
			raw := json.RawMessage(fmt.Sprintf(`{"file":%q,"line":1}`, name))
			_, why, _ := pointerMark(raw, nil, 0, dir, nil, func(s string) string { return s })
			if base := filepath.Base(name); !strings.Contains(why, base) || strings.Contains(why, "ab.go") || strings.Contains(why, "..x") {
				t.Errorf("dir %q, file %q: the reason changed the name: %q", dir, name, why)
			}
		}
	}
}

// Only the project folder in front of the name is dropped: a name that repeats the folder inside it keeps it there.
func TestFileReasonDropsOnlyTheFolderInFront(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "proj")
	os.MkdirAll(dir, 0o700)
	name := filepath.Join("sub", strings.TrimPrefix(dir, string(filepath.Separator)), "a.go") // sub/<dir>/a.go
	raw := json.RawMessage(fmt.Sprintf(`{"file":%q,"line":1}`, name))
	_, why, _ := pointerMark(raw, nil, 0, dir, nil, func(s string) string { return s })
	if !strings.Contains(why, name) {
		t.Errorf("the reason changed the name %q: %q", name, why)
	}
}

// The final check of #14 (a815adb): a name outside the project that holds the folder in its middle lost it
// ("/a/x/proj/file.go" became "/afile.go"), and the folder after "is not a path inside" was erased. Only the path
// the kit itself joined (the folder in front) is dropped; a name the agent wrote, and the folder it is compared
// with, stay as they are.
func TestFileReasonKeepsANameOutsideTheProject(t *testing.T) {
	for _, dir := range []string{"/x/proj", "/x/proj/", "/x/proj/sub/.."} {
		for _, name := range []string{"/a/x/proj/file.go", "/home/u/x/proj/f.go", "/etc/passwd", "/x/proj2/file.go"} {
			raw := json.RawMessage(fmt.Sprintf(`{"file":%q,"line":1}`, name))
			_, why, _ := pointerMark(raw, nil, 0, dir, nil, func(s string) string { return s })
			if want := "not read: " + name + " is not a path inside " + dir; why != want {
				t.Errorf("dir %q, file %q:\n got %q\nwant %q", dir, name, why, want)
			}
		}
	}
}

// The check of c78f1d7: a "not read" reason can hold the whole project folder before its cause ("open <folder>/f.go:
// permission denied"), so a cut at the end lost the cause once the folder passed about 340 characters. A long reason
// keeps its start (the name) and its end (the cause).
func TestFileReasonKeepsTheCauseInAVeryLongFolder(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root reads a mode-000 file")
	}
	dir := t.TempDir()
	for len(dir) < 420 {
		dir = filepath.Join(dir, strings.Repeat("d", 50))
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "noperm.go"), []byte("package x\n"), 0o000); err != nil {
		t.Fatal(err)
	}
	raw := json.RawMessage(`{"file":"noperm.go","line":1}`)
	_, why, _ := pointerMark(raw, nil, 0, dir, nil, func(s string) string { return s })
	if !strings.HasPrefix(why, "not read: noperm.go") || !strings.HasSuffix(why, "permission denied") {
		t.Errorf("folder of %d characters: the reason lost its name or its cause: %q", len(dir), why)
	}
	if n := len([]rune(why)); n > 400 {
		t.Errorf("the reason is %d characters, over 400", n)
	}
	outside := "/opt/some/other/project/src/module/file.go"
	_, why, _ = pointerMark(json.RawMessage(fmt.Sprintf(`{"file":%q,"line":1}`, outside)), nil, 0, dir, nil, func(s string) string { return s })
	if !strings.HasPrefix(why, "not read: "+outside+" is not a path inside ") || !strings.HasSuffix(why, filepath.Base(dir)) {
		t.Errorf("the outside reason lost the name or the end of the folder: %q", why)
	}
}

// The same check: text the agent writes (a file name, a command) must not make the send-back huge, whatever the
// number of rows. It is bounded as a whole, and says where to see the claims it leaves out.
func TestSendBackStaysBoundedWhateverTheClaims(t *testing.T) {
	for _, c := range []struct {
		name string
		row  func(i int) string
		n    int
	}{
		{"long file names", func(i int) string {
			return fmt.Sprintf(`{"id":"C-%03d","text":"row %d","kind":"rule","evidence":[{"file":"%s%d.go","line":1}]}`, i, i, strings.Repeat("f", 1000), i)
		}, 50},
		{"long commands", func(i int) string {
			return fmt.Sprintf(`{"id":"C-%03d","text":"row %d","kind":"process","evidence":[{"command":"echo %s%d","output_sha256":"%s"}]}`, i, i, strings.Repeat("c", 9000), i, strings.Repeat("ab", 32))
		}, 6},
		{"many short rows", func(i int) string {
			return fmt.Sprintf(`{"id":"C-%03d","text":"row %d","kind":"rule","evidence":[{"file":"reverse.go","line":%d}]}`, i, i, 100+i)
		}, 500},
		{"one claim over the bound alone", func(i int) string {
			return fmt.Sprintf(`{"id":"C-%03d","text":"row %d","kind":"process","evidence":[{"command":"echo %s","output_sha256":"%s"}]}`, i, i, strings.Repeat("c", 30000), strings.Repeat("ab", 32))
		}, 1},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir, tp := auditSession(t, []auditCall{{id: "toolu_h1", cmd: "go test ./...", out: "ok\n"}})
			var rows []string
			for i := 1; i <= c.n; i++ {
				rows = append(rows, c.row(i))
			}
			a := stopWith(t, dir, tp, block(rows...))
			r := a["reason"]
			if a["decision"] != "block" {
				t.Fatalf("not sent back: %v", a)
			}
			if n := len([]rune(r)); n > maxSendBack {
				t.Errorf("the send-back is %d characters, over %d", n, maxSendBack)
			}
			if !strings.Contains(r, "C-001") {
				t.Errorf("the send-back does not name the first claim:\n%.600s", r)
			}
			if c.n > 1 && !strings.Contains(r, "onedroid witness") {
				t.Errorf("the send-back leaves claims out without saying where to see them:\n%.600s", r)
			}
		})
	}
}
