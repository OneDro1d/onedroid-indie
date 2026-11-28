// SPDX-License-Identifier: Apache-2.0

package cli

// #31's round-4 check, F1: keys with a current prefix tag still cost per text, with no bound per hook, so a Stop whose
// verdict redacts several large Bash commands paid the fast search for each (100 keys "sk-ant-api03"+random, two
// commands of 4 MB of "sk-ant-api03" repeated: 64 s, main 7.5 s). Through the hook command the hook binary runs, with
// keys.json as this kit writes it (current tags). Every key here is made up.

import (
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/OneDro1d/onedroid-indie/internal/recorder"
)

// The Stop hook with 100 keys "sk-ant-api03" + random of the lengths 14, 17, ..., 311 (current tags) and a transcript
// of five Bash commands of 1 MB of "sk-ant-api03" repeated, then one that holds a key as a whole token. On 369b2fa
// each 1 MB command cost about 8.7 million full HMACs. The hook ends within 25 s, says it searched the keys main's
// way on part of what it read, and the key is redacted from the verdict and from everything stored.
func TestStopHookLargeTextsTaggedKeysFinishesInTime(t *testing.T) {
	r := rand.New(rand.NewSource(7201))
	s := pbHome(t)
	keys := map[string]string{}
	for i := 0; i < 100; i++ {
		n := 14 + 3*i
		keys[fmt.Sprintf("sk%03d", n)] = "sk-ant-api03" + pbRand(r, n-12, pbAlnum)
	}
	for label, v := range keys {
		if err := recorder.AddKey(s, label, v, time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	again, err := recorder.KeysToAddAgain(s)
	if err != nil || len(again) != 0 {
		t.Fatalf("keys to add again: %v %v; want none (every key has a current tag)", again, err)
	}
	var cmds []string
	for i := 0; i < 5; i++ {
		cmds = append(cmds, fmt.Sprintf("printf %d ", i)+strings.Repeat("sk-ant-api03", (1<<20)/12))
	}
	cmds = append(cmds, "echo "+keys["sk050"]+" done")
	tp := pbTranscript(t, cmds, "Done.")
	var out []byte
	took := pbWithin(t, 25*time.Second, "the Stop hook, 100 tagged keys, 5 commands of 1 MB of a shared key prefix", func() {
		out = pbHook(t, "Stop", map[string]any{"last_assistant_message": "Done.", "transcript_path": tp})
	})
	t.Logf("took %v", took)
	a := pbAnswer(t, out)
	notice := "onedroid: this hook read more text than it can search in time: in the rest of it, 100 registered key(s) were looked for as whole tokens, path segments and after '=', not inside longer tokens."
	if !strings.Contains(a.SystemMessage, notice) {
		t.Errorf("the hook searched the keys main's way but does not say so; systemMessage = %q", a.SystemMessage)
	}
	err = filepath.Walk(s.Dir, func(p string, fi os.FileInfo, err error) error {
		if err != nil || fi.IsDir() {
			return err
		}
		b, rerr := os.ReadFile(p)
		if rerr != nil {
			return rerr
		}
		if strings.Contains(string(b), keys["sk050"][12:]) {
			t.Errorf("%s holds the key", strings.TrimPrefix(p, s.Dir))
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(out), keys["sk050"][12:]) {
		t.Errorf("the hook's answer holds the key")
	}
}
