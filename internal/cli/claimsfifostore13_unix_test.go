// SPDX-License-Identifier: Apache-2.0

//go:build unix

package cli

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// The eighth check of #28, its final report (F3/F4), G2: with the record store (VALOR_HOME) replaced by a FIFO after
// SessionStart, a claims call that opens the store with os.OpenRoot(dir) waits for a writer that never comes (the
// Stop hung 30 s at d970ed3). The store is opened as dir+"/." (openStore), which fails at once. `onedroid claims
// submit`, in both forms, then says NOT received and keeps the project's claims file, within a deadline.
func TestClaimsSubmitNeverBlocksOnAFIFOStore(t *testing.T) {
	row := `{"id":"C-001","text":"Reverse is defined","kind":"rule","evidence":[{"file":"reverse.go","line":4}]}`
	for _, form := range []string{"the heredoc form", "the file form"} {
		t.Run(form, func(t *testing.T) {
			store := filepath.Join(t.TempDir(), "valor")
			if err := syscall.Mkfifo(store, 0o600); err != nil {
				t.Skipf("mkfifo: %v", err)
			}
			t.Setenv("VALOR_HOME", store)
			t.Setenv("VALOR_CHECKPOINT", "off")
			t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
			t.Setenv("CLAUDE_CODE_SESSION_ID", "aaaaaaaa-1111-2222-3333-444444444444")
			file := filepath.Join(t.TempDir(), "onedroid-claims.jsonl")
			if err := os.WriteFile(file, []byte(row+"\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			args := []string{"claims", "submit"}
			var in io.Reader = strings.NewReader(row + "\n")
			if form == "the file form" {
				args, in = append(args, file), nil
			}
			var out, errb bytes.Buffer
			code := -1
			done := make(chan struct{})
			go func() { code = run(args, in, &out, &errb); close(done) }()
			select {
			case <-done:
			case <-time.After(5 * time.Second):
				if h, err := os.OpenFile(store, os.O_RDWR, 0); err == nil { // let a blocked open go, then fail
					h.Close()
				}
				<-done
				t.Fatalf("onedroid claims submit (%s) blocked on a FIFO store for 5 s", form)
			}
			said := out.String() + errb.String()
			if code == 0 || !strings.Contains(said, "NOT received") {
				t.Errorf("onedroid claims submit with the store a FIFO: %d %q, want NOT received", code, said)
			}
			if b, err := os.ReadFile(file); err != nil || string(b) != row+"\n" {
				t.Errorf("the project's claims file was removed or changed on NOT received: %v", err)
			}
			if fi, err := os.Lstat(store); err != nil || fi.Mode()&os.ModeNamedPipe == 0 {
				t.Errorf("the store is no longer the FIFO: %v", err)
			}
		})
	}
}
